package stratum

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log"
	"math"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

// Official Stratum V2 Mining Protocol message types (SV2 Spec 08-Message-Types.md / SRI mining_sv2)
const (
	SV2MsgSetupConnection                 uint8 = 0x00
	SV2MsgSetupConnectionSuccess          uint8 = 0x01
	SV2MsgSetupConnectionError            uint8 = 0x02
	SV2MsgOpenStandardMiningChannel       uint8 = 0x10
	SV2MsgOpenStandardMiningChannelOk     uint8 = 0x11
	SV2MsgOpenStandardMiningChannelErr    uint8 = 0x12
	SV2MsgOpenExtendedMiningChannel       uint8 = 0x13
	SV2MsgOpenExtendedMiningChannelOk     uint8 = 0x14
	SV2MsgNewMiningJob                    uint8 = 0x15
	SV2MsgSubmitSharesStandard            uint8 = 0x1a
	SV2MsgSubmitSharesExtended            uint8 = 0x1b
	SV2MsgSubmitSharesSuccess             uint8 = 0x1c
	SV2MsgSubmitSharesError               uint8 = 0x1d
	SV2MsgNewExtendedMiningJob            uint8 = 0x1f
	SV2MsgSetNewPrevHash                  uint8 = 0x20
	SV2MsgSetTarget                       uint8 = 0x21
)

type sv2Session struct {
	engine      *PoolEngine
	conn        net.Conn
	noise       *sv2NoiseConn
	portSpec    PortSpec
	id              string
	channelID       uint32
	extranonce1     []byte
	extranonce2Size int
	remoteIP        string

	sendMu         sync.Mutex // serializes job store + wire notify writes (lock order: sendMu -> mu, sendMu -> writeMu)
	mu             sync.Mutex
	writeMu        sync.Mutex
	authorized     bool
	isExtended     bool
	extranonceSize uint16
	worker         string
	address        string
	addrType       string
	userAgent      string
	currentDiff    float64
	prevDiff       float64
	prevDiffUntil  time.Time
	maxTarget      *big.Int
	jobs            map[uint32]*sv1Job
	retiredJobs     map[uint32]*retiredJob
	currentPrevHash [32]byte
	lastCleanAt     time.Time
	seenShares      map[string]struct{}
	connectedAt    time.Time
	lastShareAt    time.Time
	lastVarDiffAt  time.Time
	sharesSinceVD  int
	bestShare      float64
	accepted       int64
	rejected       int64
	stale          int64
	lastSwitchedHeight int64
	lastSwitchLagMs    float64
	avgSwitchLagMs     float64
	lastReject       string
	lastRejectAt     time.Time
	recentShares     []shareWindowItem
	kicked           bool
	disconnectReason string
}

type sv2Frame struct {
	msgType uint8
	payload []byte
}

func (s *sv2Session) en2Size() int {
	if s.extranonce2Size == 8 {
		return 8
	}
	return bitcoin.Extranonce2Size
}

func (s *sv2Session) writeFrame(msgType uint8, payload []byte) error {
	return s.writeFrames(sv2Frame{msgType: msgType, payload: payload})
}

// writeFrames serializes SV2 writes on the connection, refreshes and clears the TCP write
// deadline around every write, and closes the session if a write fails so a Noise NX cipher
// state can never continue with a drifted send nonce.
func (s *sv2Session) writeFrames(frames ...sv2Frame) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.conn != nil {
		_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		defer func() {
			_ = s.conn.SetWriteDeadline(time.Time{})
		}()
	}
	for _, f := range frames {
		var err error
		if s.noise != nil {
			err = s.noise.WriteSV2Frame(f.msgType, f.payload)
		} else {
			err = writeSV2Frame(s.conn, f.msgType, f.payload)
		}
		if err != nil {
			if s.engine != nil {
				s.engine.diagNotifyWriteFails.Add(1)
			}
			s.mu.Lock()
			worker := s.worker
			if s.disconnectReason == "" {
				s.disconnectReason = "write-error: " + err.Error()
			}
			s.mu.Unlock()
			if worker == "" {
				worker = s.remoteIP
			}
			log.Printf("[sv2] write frame 0x%02x failed for %s (%s): %v", f.msgType, worker, s.id, err)
			if s.conn != nil {
				_ = s.conn.Close()
			}
			return err
		}
	}
	return nil
}

func (s *sv2Session) readFrame() (uint8, []byte, error) {
	if s.noise != nil {
		return s.noise.ReadSV2Frame()
	}
	return readSV2Frame(s.conn)
}

func writeSV2Frame(w io.Writer, msgType uint8, payload []byte) error {
	var hdr [6]byte
	binary.LittleEndian.PutUint16(hdr[0:2], sv2FrameExtensionType(msgType))
	hdr[2] = msgType
	l := len(payload)
	hdr[3] = byte(l & 0xff)
	hdr[4] = byte((l >> 8) & 0xff)
	hdr[5] = byte((l >> 16) & 0xff)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}

func readSV2Frame(r io.Reader) (uint8, []byte, error) {
	var hdr [6]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	msgType := hdr[2]
	l := int(hdr[3]) | (int(hdr[4]) << 8) | (int(hdr[5]) << 16)
	if l > 1<<20 {
		return 0, nil, io.ErrShortBuffer
	}
	payload := make([]byte, l)
	if l > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
	}
	return msgType, payload, nil
}

func (e *PoolEngine) handleSV2Conn(ctx context.Context, conn net.Conn, spec PortSpec) {
	en1 := e.nextExtranonce1()
	host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	now := time.Now().UTC()
	sess := &sv2Session{
		engine:        e,
		conn:          conn,
		portSpec:      spec,
		id:            "sv2-" + hex.EncodeToString(en1),
		channelID:       binary.BigEndian.Uint32(en1),
		extranonce1:     en1,
		extranonce2Size: e.PortExtranonce2Size(spec.Name),
		remoteIP:      host,
		userAgent:     "SV2-Miner",
		currentDiff:   spec.StartDiff,
		jobs:          make(map[uint32]*sv1Job),
		retiredJobs:   make(map[uint32]*retiredJob),
		seenShares:    make(map[string]struct{}),
		connectedAt:   now,
		lastVarDiffAt: now,
	}

	e.mu.Lock()
	e.sv2Sess[sess.id] = sess
	e.mu.Unlock()

	defer func() {
		_ = conn.Close()
		e.mu.Lock()
		delete(e.sv2Sess, sess.id)
		e.mu.Unlock()
		sess.mu.Lock()
		wasAuth := sess.authorized
		worker := sess.worker
		addr := sess.address
		ua := sess.userAgent
		evName := "disconnected"
		reason := sess.disconnectReason
		if sess.kicked {
			evName = "kicked"
			if reason == "" {
				reason = "kicked-by-admin"
			}
		}
		if reason == "" {
			reason = "client-closed"
		}
		sess.mu.Unlock()
		if wasAuth {
			e.db.RecordConnectionEvent(storage.ConnectionEvent{
				Worker:    worker,
				Address:   addr,
				PortName:  spec.Name,
				Event:     evName,
				UserAgent: ua,
				RemoteIP:  sess.remoteIP,
				Reason:    reason,
			})
		}
	}()

	// Auto-detect Stratum V2 Noise NX handshake vs legacy plaintext SV2 framing.
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	var first6 [6]byte
	if _, err := io.ReadFull(conn, first6[:]); err != nil {
		return
	}
	if isLikelyPlaintextSV2Setup(first6) {
		pldLen := int(first6[3]) | (int(first6[4]) << 8) | (int(first6[5]) << 16)
		payload := make([]byte, pldLen)
		if pldLen > 0 {
			if _, err := io.ReadFull(conn, payload); err != nil {
				return
			}
		}
		sess.handleFrame(first6[2], payload)
	} else {
		nc, err := SV2NoiseResponderHandshake(conn, first6[:], e.sv2AuthorityPriv)
		if err != nil {
			log.Printf("[sv2] Noise NX handshake failed from %s: %v", host, err)
			return
		}
		sess.noise = nc
	}

	for {
		select {
		case <-ctx.Done():
			sess.mu.Lock()
			if sess.disconnectReason == "" {
				sess.disconnectReason = "server-shutdown"
			}
			sess.mu.Unlock()
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Minute))
		msgType, payload, err := sess.readFrame()
		if err != nil {
			sess.mu.Lock()
			if sess.disconnectReason == "" {
				if err == io.EOF {
					sess.disconnectReason = "client-closed"
				} else {
					sess.disconnectReason = "read-error: " + err.Error()
				}
			}
			sess.mu.Unlock()
			return
		}
		sess.handleFrame(msgType, payload)
	}
}

func readStr0255(buf []byte, off int) (string, int, bool) {
	if off >= len(buf) {
		return "", off, false
	}
	n := int(buf[off])
	off++
	if off+n > len(buf) {
		return "", off, false
	}
	return string(buf[off : off+n]), off + n, true
}

func (s *sv2Session) sendOpenChannelError(reqID uint32, code string) {
	var errBuf []byte
	var rid [4]byte
	binary.LittleEndian.PutUint32(rid[:], reqID)
	errBuf = append(errBuf, rid[:]...)
	if len(code) > 255 {
		code = code[:255]
	}
	errBuf = append(errBuf, byte(len(code)))
	errBuf = append(errBuf, []byte(code)...)
	_ = s.writeFrame(SV2MsgOpenStandardMiningChannelErr, errBuf)
}

func (s *sv2Session) sendSubmitError(seqNum uint32, code string) {
	var buf []byte
	var u4 [4]byte
	binary.LittleEndian.PutUint32(u4[:], s.channelID)
	buf = append(buf, u4[:]...)
	binary.LittleEndian.PutUint32(u4[:], seqNum)
	buf = append(buf, u4[:]...)
	if len(code) > 255 {
		code = code[:255]
	}
	buf = append(buf, byte(len(code)))
	buf = append(buf, []byte(code)...)
	_ = s.writeFrame(SV2MsgSubmitSharesError, buf)
}

func (s *sv2Session) recordReject(now time.Time, worker, addr string, assignedDiff, shareDiff float64, stale bool, reason string) {
	s.mu.Lock()
	if stale {
		s.stale++
	} else {
		s.rejected++
	}
	s.lastReject = reason
	s.lastRejectAt = now
	s.mu.Unlock()
	_ = s.engine.db.RecordShare(storage.ShareInput{
		Time:         now,
		Worker:       worker,
		Address:      addr,
		PortName:     s.portSpec.Name,
		AssignedDiff: assignedDiff,
		ShareDiff:    shareDiff,
		Accepted:     false,
		Stale:        stale,
		RejectReason: reason,
		FamilyPool:   s.engine.PortIsFamily(s.portSpec.Name),
	})
}

func (s *sv2Session) sendTarget(diff float64) {
	target := bitcoin.DifficultyToTarget(diff)
	var out [36]byte
	binary.LittleEndian.PutUint32(out[0:4], s.channelID)
	tBytes := target.FillBytes(make([]byte, 32))
	copy(out[4:36], bitcoin.ReverseBytes(tBytes))
	_ = s.writeFrame(SV2MsgSetTarget, out[:])
}

func (s *sv2Session) pickStartDiff(nominalHashRate float32, maxTargetLE []byte) (float64, *big.Int) {
	minD, maxD := s.engine.diffLimits(s.portSpec)
	diff := s.currentDiff
	if nominalHashRate > 0 && !math.IsNaN(float64(nominalHashRate)) && !math.IsInf(float64(nominalHashRate), 0) {
		// Target ~10s per share based on declared nominal hashrate
		est := (float64(nominalHashRate) * vardiffTargetSec) / math.Pow(2, 32)
		if est >= minD {
			diff = est
		}
	}
	if diff < minD {
		diff = minD
	}
	if diff > maxD {
		diff = maxD
	}
	var maxT *big.Int
	if len(maxTargetLE) == 32 {
		// Convert 32-byte LE U256 to big.Int
		be := bitcoin.ReverseBytes(maxTargetLE)
		mt := new(big.Int).SetBytes(be)
		if mt.Sign() > 0 {
			maxT = mt
			// Ensure initial target <= max_target (spec 5.3.3 / 5.3.5)
			if bitcoin.DifficultyToTarget(diff).Cmp(maxT) > 0 {
				var mh [32]byte
				copy(mh[:], maxTargetLE)
				minRequiredDiff := bitcoin.HashToDifficulty(mh)
				if minRequiredDiff > diff {
					diff = math.Min(maxD, minRequiredDiff)
				}
			}
		}
	}
	return diff, maxT
}

func (s *sv2Session) handleOpenChannel(payload []byte, extended bool) {
	// Common fields:
	//   request_id (U32) + user_identity (STR0_255) + nominal_hash_rate (F32, optional for legacy test) + max_target (U256, optional for legacy test)
	// Extended adds:
	//   min_extranonce_size (U16)
	if len(payload) < 5 {
		return
	}
	reqID := binary.LittleEndian.Uint32(payload[0:4])
	userIdent, off, ok := readStr0255(payload, 4)
	if !ok {
		return
	}
	var nominalHR float32
	var maxTargetLE []byte
	if off+4 <= len(payload) {
		nominalHR = math.Float32frombits(binary.LittleEndian.Uint32(payload[off : off+4]))
		off += 4
	}
	if off+32 <= len(payload) {
		maxTargetLE = payload[off : off+32]
		off += 32
	}
	portEN2 := uint16(s.en2Size())
	var minExtranonceSize uint16 = portEN2
	if extended {
		if off+2 <= len(payload) {
			minExtranonceSize = binary.LittleEndian.Uint16(payload[off : off+2])
		}
		if minExtranonceSize > portEN2 {
			s.sendOpenChannelError(reqID, "min-extranonce-size-too-large")
			return
		}
	}

	addr, worker := bitcoin.ParseWorkerUser(userIdent)
	dec, err := bitcoin.DecodeAddressForCoin(addr, s.engine.Coin())
	if err != nil {
		s.sendOpenChannelError(reqID, "invalid-address")
		return
	}

	startDiff, maxT := s.pickStartDiff(nominalHR, maxTargetLE)

	s.mu.Lock()
	s.authorized = true
	s.isExtended = extended
	if extended {
		s.extranonceSize = portEN2
	} else {
		s.extranonceSize = 0
	}
	s.address = addr
	s.worker = worker
	s.addrType = string(dec.Type)
	s.currentDiff = startDiff
	s.maxTarget = maxT
	s.lastVarDiffAt = time.Now().UTC()
	target := bitcoin.DifficultyToTarget(s.currentDiff)
	ua := s.userAgent
	s.mu.Unlock()

	s.engine.db.RecordConnectionEvent(storage.ConnectionEvent{
		Worker:    worker,
		Address:   addr,
		PortName:  s.portSpec.Name,
		Event:     "connected",
		UserAgent: ua,
		RemoteIP:  s.remoteIP,
	})

	var out []byte
	var u4 [4]byte
	binary.LittleEndian.PutUint32(u4[:], reqID)
	out = append(out, u4[:]...)
	binary.LittleEndian.PutUint32(u4[:], s.channelID)
	out = append(out, u4[:]...)
	tBytes := target.FillBytes(make([]byte, 32))
	out = append(out, bitcoin.ReverseBytes(tBytes)...)

	if extended {
		// OpenExtendedMiningChannel.Success (0x14):
		//   request_id(4) + channel_id(4) + target(32 LE) + extranonce_size(2 LE) + extranonce_prefix(B0_32) + group_channel_id(4)
		var u2 [2]byte
		binary.LittleEndian.PutUint16(u2[:], portEN2)
		out = append(out, u2[:]...)
		out = append(out, byte(len(s.extranonce1)))
		out = append(out, s.extranonce1...)
		binary.LittleEndian.PutUint32(u4[:], 0)
		out = append(out, u4[:]...)
		_ = s.writeFrame(SV2MsgOpenExtendedMiningChannelOk, out)
	} else {
		// OpenStandardMiningChannel.Success (0x11):
		//   request_id(4) + channel_id(4) + target(32 LE) + extranonce_prefix(B0_32) + group_channel_id(4)
		out = append(out, byte(len(s.extranonce1)))
		out = append(out, s.extranonce1...)
		binary.LittleEndian.PutUint32(u4[:], 0)
		out = append(out, u4[:]...)
		_ = s.writeFrame(SV2MsgOpenStandardMiningChannelOk, out)
	}

	tpl, _, _, _ := s.engine.TemplateState()
	if tpl != nil {
		s.pushJob(tpl, true)
	}
}

func (s *sv2Session) handleSubmitShare(payload []byte, extended bool) {
	// SubmitSharesStandard (0x1a):
	//   channel_id(4) + sequence_number(4) + job_id(4) + nonce(4) + ntime(4) + version(4) = 24 bytes
	// SubmitSharesExtended (0x1b):
	//   same 24 bytes + extranonce(B0_32: 1-byte len + N bytes)
	if len(payload) < 24 {
		return
	}
	seqNum := binary.LittleEndian.Uint32(payload[4:8])
	jobID := binary.LittleEndian.Uint32(payload[8:12])
	nonce := binary.LittleEndian.Uint32(payload[12:16])
	ntime := binary.LittleEndian.Uint32(payload[16:20])
	version := binary.LittleEndian.Uint32(payload[20:24])

	en2Sz := s.en2Size()
	var en2 []byte
	if extended {
		if len(payload) < 25 {
			s.sendSubmitError(seqNum, "invalid-extranonce")
			return
		}
		enLen := int(payload[24])
		if len(payload) < 25+enLen || enLen != en2Sz {
			s.sendSubmitError(seqNum, "invalid-extranonce")
			return
		}
		en2 = payload[25 : 25+enLen]
	} else {
		en2 = make([]byte, en2Sz)
	}

	now := time.Now().UTC()
	s.mu.Lock()
	job, ok := s.jobs[jobID]
	retiredPrevBlock := false
	var heldIDs []uint32
	retiredCount := len(s.retiredJobs)
	lastCleanAt := s.lastCleanAt
	if !ok && s.retiredJobs != nil {
		if rj, found := s.retiredJobs[jobID]; found && now.Sub(rj.retiredAt) <= retiredJobRetention {
			if rj.job.prevHashInternal == s.currentPrevHash {
				job = rj.job
				ok = true
			} else {
				retiredPrevBlock = true
			}
		}
	}
	if !ok && !retiredPrevBlock {
		heldIDs = make([]uint32, 0, len(s.jobs))
		for id := range s.jobs {
			heldIDs = append(heldIDs, id)
		}
	}
	diff := s.currentDiff
	prevDiff := s.prevDiff
	prevDiffUntil := s.prevDiffUntil
	worker := s.worker
	addr := s.address
	s.mu.Unlock()
	if retiredPrevBlock {
		s.engine.diagStalePrevBlock.Add(1)
		s.recordReject(now, worker, addr, diff, 0, true, "stale-previous-block")
		s.sendSubmitError(seqNum, "stale-share")
		return
	}
	if !ok {
		s.engine.diagJobNotFound.Add(1)
		sinceClean := "never"
		if !lastCleanAt.IsZero() {
			sinceClean = now.Sub(lastCleanAt).Round(time.Millisecond).String()
		}
		log.Printf("[sv2] job-not-found worker=%s port=%s submitted=%d held=%v retired=%d since_clean=%s",
			worker, s.portSpec.Name, jobID, heldIDs, retiredCount, sinceClean)
		s.recordReject(now, worker, addr, diff, 0, true, "stale-share")
		s.sendSubmitError(seqNum, "stale-share")
		return
	}

	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job.coinb1, s.extranonce1, en2, job.coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job.merkleBranch)
	header := bitcoin.BuildBlockHeader(version, job.prevHashInternal, merkleRoot, ntime, job.nbits, nonce)
	blockHash := bitcoin.DoubleSHA256(header[:])
	shareDiff := bitcoin.HashToDifficulty(blockHash)
	hashBig := bitcoin.HashToBig(blockHash)
	blockTarget := bitcoin.CompactToBig(job.nbits)
	isBlock := hashBig.Cmp(blockTarget) <= 0

	// Grace window: accept in-flight shares against prevDiff after a VarDiff step-up
	effectiveDiff := diff
	if prevDiff > 0 && prevDiff < effectiveDiff && now.Before(prevDiffUntil) {
		effectiveDiff = prevDiff
	}

	// Duplicate share check
	dedupKey := strconv.FormatUint(uint64(jobID), 10) + ":" + hex.EncodeToString(en2) + ":" + strconv.FormatUint(uint64(ntime), 16) + ":" + strconv.FormatUint(uint64(nonce), 16) + ":" + strconv.FormatUint(uint64(version), 16)
	s.mu.Lock()
	if _, dup := s.seenShares[dedupKey]; dup {
		s.mu.Unlock()
		s.recordReject(now, worker, addr, diff, shareDiff, false, "duplicate-share")
		s.sendSubmitError(seqNum, "duplicate-share")
		return
	}
	s.mu.Unlock()

	if !isBlock && hashBig.Cmp(bitcoin.DifficultyToTarget(effectiveDiff)) > 0 {
		s.recordReject(now, worker, addr, diff, shareDiff, false, "difficulty-too-low")
		s.sendSubmitError(seqNum, "difficulty-too-low")
		return
	}

	s.mu.Lock()
	s.seenShares[dedupKey] = struct{}{}
	s.accepted++
	s.sharesSinceVD++
	s.lastShareAt = now
	if shareDiff > s.bestShare {
		s.bestShare = shareDiff
	}
	creditedDiff := effectiveDiff
	if isBlock || shareDiff >= diff*0.999 {
		creditedDiff = diff
		// First share meeting the new target confirms miner latched SetTarget -> end grace window
		if s.prevDiff > 0 && s.prevDiff < diff {
			s.prevDiff = 0
			s.prevDiffUntil = time.Time{}
		}
	}
	s.recentShares = append(s.recentShares, shareWindowItem{ts: now, diff: creditedDiff})
	if blkH, blkAt := s.engine.lastNewBlockInfo(); blkH > 0 && job.template != nil && job.template.Height == blkH && s.lastSwitchedHeight != blkH && !blkAt.IsZero() {
		lagMs := float64(now.Sub(blkAt).Microseconds()) / 1000.0
		if lagMs >= 0 && lagMs < 120000 {
			s.lastSwitchedHeight = blkH
			s.lastSwitchLagMs = math.Round(lagMs*10) / 10
			if s.avgSwitchLagMs == 0 {
				s.avgSwitchLagMs = s.lastSwitchLagMs
			} else {
				s.avgSwitchLagMs = math.Round((s.avgSwitchLagMs*0.8+s.lastSwitchLagMs*0.2)*10) / 10
			}
		}
	}
	uptimeSec := int64(now.Sub(s.connectedAt).Seconds())
	if uptimeSec < 0 {
		uptimeSec = 0
	}
	s.mu.Unlock()

	_ = s.engine.db.RecordShare(storage.ShareInput{
		Time:            now,
		Worker:          worker,
		Address:         addr,
		PortName:        s.portSpec.Name,
		AssignedDiff:    creditedDiff,
		ShareDiff:       shareDiff,
		Accepted:        true,
		NetDiffAtFind:   s.engine.NetworkDifficultyNow(),
		LatencyMs:       0.4,
		FamilyPool:      s.engine.PortIsFamily(s.portSpec.Name),
		WorkerUptimeSec: uptimeSec,
	})

	// SubmitShares.Success (0x1c): channel_id(4) + last_seq(4) + new_submits_accepted_count(4) + new_shares_sum(8)
	var resp [20]byte
	binary.LittleEndian.PutUint32(resp[0:4], s.channelID)
	binary.LittleEndian.PutUint32(resp[4:8], seqNum)
	binary.LittleEndian.PutUint32(resp[8:12], 1)
	binary.LittleEndian.PutUint64(resp[12:20], uint64(math.Max(1, creditedDiff)))
	_ = s.writeFrame(SV2MsgSubmitSharesSuccess, resp[:])

	pctOfDiff, isNearMiss := s.engine.onAcceptedShare(worker, s.portSpec.Name, shareDiff, creditedDiff, now)
	s.engine.emit(LiveEvent{
		Type: "share",
		Payload: map[string]any{
			"worker":       worker,
			"port":         s.portSpec.Name,
			"share_diff":   shareDiff,
			"pct_of_diff":  pctOfDiff,
			"is_near_miss": isNearMiss,
		},
	})

	if isBlock && s.engine.rpc != nil {
		cbBlock := bitcoin.AssembleCoinbaseForBlock(job.coinb1, s.extranonce1, en2, job.coinb2, job.hasWitness)
		txHexes := make([]string, len(job.template.Transactions))
		for i, tx := range job.template.Transactions {
			txHexes[i] = tx.Data
		}
		if rawHex, err := bitcoin.SerializeBlock(header, cbBlock, txHexes); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			rej, rerr := s.engine.rpc.SubmitBlock(ctx, rawHex)
			cancel()
			if rerr == nil && rej == "" {
				bhDisp := hex.EncodeToString(bitcoin.ReverseBytes(blockHash[:]))
				txDisp := hex.EncodeToString(bitcoin.ReverseBytes(cbTxid[:]))
				log.Printf("[sv2] *** BLOCK FOUND & ACCEPTED! Height=%d Hash=%s Worker=%s ***", job.template.Height, bhDisp, worker)
				s.engine.recordFoundBlock(job.template, bhDisp, txDisp, addr, worker, s.portSpec.Name, job.poolMode, job.outputs)
				go s.engine.RefreshTemplateWithSource("block_found", time.Now())
			}
		}
	}

	s.maybeAdjustVarDiff()
}

func (s *sv2Session) handleFrame(msgType uint8, payload []byte) {
	switch msgType {
	case SV2MsgSetupConnection:
		// Parse optional vendor/firmware strings from SetupConnection to populate userAgent
		// Layout: protocol(1) + min_ver(2) + max_ver(2) + flags(4) + endpoint_host(STR0_255) + endpoint_port(2) + vendor(STR0_255) + hw_ver(STR0_255) + firmware(STR0_255)
		if len(payload) > 9 {
			if _, off, ok := readStr0255(payload, 9); ok && off+2 <= len(payload) {
				off += 2 // endpoint_port
				vendor, off, ok1 := readStr0255(payload, off)
				hwVer, off, ok2 := readStr0255(payload, off)
				fw, _, ok3 := readStr0255(payload, off)
				if ok1 && ok2 && ok3 {
					var parts []string
					for _, p := range []string{strings.TrimSpace(vendor), strings.TrimSpace(hwVer), strings.TrimSpace(fw)} {
						if p != "" {
							parts = append(parts, p)
						}
					}
					if len(parts) > 0 {
						s.mu.Lock()
						s.userAgent = strings.Join(parts, "/")
						s.mu.Unlock()
					}
				}
			}
		}
		// Reply SetupConnectionSuccess (0x01): used_version=2 (u16 LE), flags=0 (u32 LE)
		var resp [6]byte
		binary.LittleEndian.PutUint16(resp[0:2], 2)
		binary.LittleEndian.PutUint32(resp[2:6], 0)
		_ = s.writeFrame(SV2MsgSetupConnectionSuccess, resp[:])

	case SV2MsgOpenStandardMiningChannel:
		s.handleOpenChannel(payload, false)

	case SV2MsgOpenExtendedMiningChannel:
		s.handleOpenChannel(payload, true)

	case SV2MsgSubmitSharesStandard:
		s.handleSubmitShare(payload, false)

	case SV2MsgSubmitSharesExtended:
		s.handleSubmitShare(payload, true)
	}
}

func (s *sv2Session) maybeAdjustVarDiff() {
	s.mu.Lock()
	elapsed := time.Since(s.lastVarDiffAt).Seconds()
	if elapsed < vardiffMinIntervalSec || s.sharesSinceVD < 4 {
		s.mu.Unlock()
		return
	}
	avgTime := elapsed / float64(s.sharesSinceVD)
	ratio := vardiffTargetSec / avgTime
	// Cap per-step factor to [0.5x .. 2.0x] so steady rigs converge smoothly without oscillating.
	if ratio > 2.0 {
		ratio = 2.0
	} else if ratio < 0.5 {
		ratio = 0.5
	}
	newDiff := s.currentDiff * ratio
	minD, maxD := s.engine.diffLimits(s.portSpec)
	if newDiff < minD {
		newDiff = minD
	}
	if newDiff > maxD {
		newDiff = maxD
	}
	if s.maxTarget != nil && bitcoin.DifficultyToTarget(newDiff).Cmp(s.maxTarget) > 0 {
		newDiff = s.currentDiff
	}
	changed := s.currentDiff > 0 && math.Abs(newDiff-s.currentDiff)/s.currentDiff > vardiffDeadband
	if changed {
		if newDiff > s.currentDiff {
			s.prevDiff = s.currentDiff
			s.prevDiffUntil = time.Now().UTC().Add(90 * time.Second)
		} else {
			s.prevDiff = 0
			s.prevDiffUntil = time.Time{}
		}
		s.currentDiff = newDiff
	}
	s.lastVarDiffAt = time.Now().UTC()
	s.sharesSinceVD = 0
	s.mu.Unlock()

	if changed {
		s.sendTarget(newDiff)
		// Push a fresh active job right after SetTarget so miners that apply target at job boundaries switch promptly
		if tpl, _, _, _ := s.engine.TemplateState(); tpl != nil {
			s.pushJob(tpl, false)
		}
	}
}

func (s *sv2Session) maybeIdleStepDown(now time.Time) bool {
	s.mu.Lock()
	if !s.authorized {
		s.mu.Unlock()
		return false
	}
	minD, _ := s.engine.diffLimits(s.portSpec)
	if s.currentDiff <= minD {
		s.mu.Unlock()
		return false
	}
	ref := s.connectedAt
	if s.lastVarDiffAt.After(ref) {
		ref = s.lastVarDiffAt
	}
	if s.lastShareAt.After(ref) {
		ref = s.lastShareAt
	}
	if now.Sub(ref).Seconds() < vardiffIdleTimeoutSec {
		s.mu.Unlock()
		return false
	}
	newDiff := s.currentDiff * 0.5
	if newDiff < minD {
		newDiff = minD
	}
	if s.maxTarget != nil && bitcoin.DifficultyToTarget(newDiff).Cmp(s.maxTarget) > 0 {
		s.mu.Unlock()
		return false
	}
	if newDiff >= s.currentDiff {
		s.mu.Unlock()
		return false
	}
	s.currentDiff = newDiff
	s.prevDiff = 0
	s.prevDiffUntil = time.Time{}
	s.lastVarDiffAt = now
	s.sharesSinceVD = 0
	s.mu.Unlock()

	s.sendTarget(newDiff)
	// Push a fresh active job right after SetTarget so miners latching target on job boundaries step down promptly.
	if tpl, _, _, _ := s.engine.TemplateState(); tpl != nil {
		s.pushJob(tpl, false)
	}
	return true
}

func (s *sv2Session) pushJob(tpl *bitcoin.BlockTemplate, clean bool) {
	if tpl == nil {
		return
	}
	if prep := s.engine.PreparedTemplateState(); prep != nil && prep.Template == tpl {
		s.pushPreparedJob(prep, clean)
		return
	}
	prep, err := s.engine.PrepareTemplate(tpl)
	if err != nil || prep == nil {
		return
	}
	s.pushPreparedJob(prep, clean)
}

func (s *sv2Session) pushPreparedJob(prep *PreparedTemplate, clean bool) {
	if prep == nil || prep.Template == nil {
		return
	}
	tpl := prep.Template
	s.mu.Lock()
	if !s.authorized {
		s.mu.Unlock()
		return
	}
	addr := s.address
	extended := s.isExtended
	jobDiff := s.currentDiff
	s.mu.Unlock()

	outputs, poolMode, err := s.engine.BuildPayoutOutputsWithSnapshot(s.portSpec, addr, tpl, prep.FamilyShares, prep.HasFamilySnap)
	if err != nil {
		return
	}
	customTag := prep.CustomTag
	if customTag == "" {
		customTag = s.engine.Settings().CustomTag
	}
	en2Sz := s.en2Size()
	witnessHex := tpl.DefaultWitnessCommitment
	if s.engine.Coin() == "bch" {
		witnessHex = ""
	}
	coinb1, coinb2, err := bitcoin.BuildCoinbasePartsWithExtranonce(tpl.Height, customTag, outputs, witnessHex, en2Sz)
	if err != nil {
		return
	}
	en2 := make([]byte, en2Sz)
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(coinb1, s.extranonce1, en2, coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, prep.MerkleBranch)

	jobNum := uint32(s.engine.jobSeq.Add(1))
	job := &sv1Job{
		id:               strconv.FormatUint(uint64(jobNum), 10),
		template:         tpl,
		coinb1:           coinb1,
		coinb2:           coinb2,
		merkleBranch:     prep.MerkleBranch,
		prevHashInternal: prep.PrevHashInternal,
		nbits:            prep.NBits,
		diff:             jobDiff,
		outputs:          outputs,
		poolMode:         poolMode,
		hasWitness:       prep.HasWitness,
		createdAt:        time.Now().UTC(),
		clean:            clean,
	}
	now := time.Now().UTC()
	s.sendMu.Lock()
	defer s.sendMu.Unlock()

	s.mu.Lock()
	if s.retiredJobs == nil {
		s.retiredJobs = make(map[uint32]*retiredJob)
	}
	if clean {
		for oldID, oldJob := range s.jobs {
			s.retiredJobs[oldID] = &retiredJob{job: oldJob, retiredAt: now}
		}
		s.jobs = make(map[uint32]*sv1Job)
		for oldID, rj := range s.retiredJobs {
			if now.Sub(rj.retiredAt) > retiredJobRetention {
				delete(s.retiredJobs, oldID)
			}
		}
		for k := range s.seenShares {
			jStr, _, _ := strings.Cut(k, ":")
			if u, err := strconv.ParseUint(jStr, 10, 32); err != nil {
				delete(s.seenShares, k)
			} else if _, inRetired := s.retiredJobs[uint32(u)]; !inRetired {
				delete(s.seenShares, k)
			}
		}
		s.lastCleanAt = now
		// beta.15: keep prevDiff grace alive across clean=true new-block jobs until first share at new target or expiry cap
	}
	s.currentPrevHash = prep.PrevHashInternal
	s.jobs[jobNum] = job
	s.mu.Unlock()

	// SV2 Spec 5.3.15 / 5.3.16 / 5.3.17:
	// - clean=true (initial channel job or new block): send future job with ntime_start = OPTION[U32] None (0x00, 1 byte),
	//   followed immediately by SetNewPrevHash (0x20) referencing job_id.
	// - clean=false (mid-block fee/template refresh): send active job with ntime_start = OPTION[U32] Some (0x01 + u32 LE, 5 bytes).
	var frames []sv2Frame
	var u4 [4]byte
	if extended {
		// NewExtendedMiningJob (0x1f):
		//   channel_id(4) + job_id(4) + ntime_start(OPTION[U32]) + version(4) + version_rolling_allowed(1)
		//   + merkle_path(SEQ0_255[U256]) + coinbase_tx_prefix(B0_64K) + coinbase_tx_suffix(B0_64K)
		var buf []byte
		binary.LittleEndian.PutUint32(u4[:], s.channelID)
		buf = append(buf, u4[:]...)
		binary.LittleEndian.PutUint32(u4[:], jobNum)
		buf = append(buf, u4[:]...)
		if clean {
			buf = append(buf, 0x00) // future job (OPTION[U32] = None)
		} else {
			buf = append(buf, 0x01) // active job (OPTION[U32] = Some(ntime))
			binary.LittleEndian.PutUint32(u4[:], tpl.CurTime)
			buf = append(buf, u4[:]...)
		}
		binary.LittleEndian.PutUint32(u4[:], tpl.Version)
		buf = append(buf, u4[:]...)
		buf = append(buf, 0x01) // version_rolling_allowed = true

		// merkle_path: SEQ0_255[U256]
		buf = append(buf, byte(len(prep.MerkleBranch)))
		for _, h := range prep.MerkleBranch {
			buf = append(buf, h[:]...)
		}

		// coinbase_tx_prefix: B0_64K (2-byte LE len + bytes)
		var u2 [2]byte
		binary.LittleEndian.PutUint16(u2[:], uint16(len(coinb1)))
		buf = append(buf, u2[:]...)
		buf = append(buf, coinb1...)

		// coinbase_tx_suffix: B0_64K (2-byte LE len + bytes)
		binary.LittleEndian.PutUint16(u2[:], uint16(len(coinb2)))
		buf = append(buf, u2[:]...)
		buf = append(buf, coinb2...)

		frames = append(frames, sv2Frame{msgType: SV2MsgNewExtendedMiningJob, payload: buf})
	} else {
		// NewMiningJob (0x15):
		//   channel_id(4) + job_id(4) + ntime_start(OPTION[U32]: 1B or 5B) + version(4) + merkle_root(32)
		var buf []byte
		binary.LittleEndian.PutUint32(u4[:], s.channelID)
		buf = append(buf, u4[:]...)
		binary.LittleEndian.PutUint32(u4[:], jobNum)
		buf = append(buf, u4[:]...)
		if clean {
			buf = append(buf, 0x00) // future job -> 45 bytes total
		} else {
			buf = append(buf, 0x01) // active job -> 49 bytes total
			binary.LittleEndian.PutUint32(u4[:], tpl.CurTime)
			buf = append(buf, u4[:]...)
		}
		binary.LittleEndian.PutUint32(u4[:], tpl.Version)
		buf = append(buf, u4[:]...)
		buf = append(buf, merkleRoot[:]...)
		frames = append(frames, sv2Frame{msgType: SV2MsgNewMiningJob, payload: buf})
	}

	if clean {
		// SetNewPrevHash (0x20): channel_id(4) + job_id(4) + prev_hash(32) + min_ntime(4) + nbits(4) = 48 bytes
		prevBuf := make([]byte, 48)
		binary.LittleEndian.PutUint32(prevBuf[0:4], s.channelID)
		binary.LittleEndian.PutUint32(prevBuf[4:8], jobNum)
		copy(prevBuf[8:40], prep.PrevHashInternal[:])
		binary.LittleEndian.PutUint32(prevBuf[40:44], tpl.CurTime)
		binary.LittleEndian.PutUint32(prevBuf[44:48], prep.NBits)
		frames = append(frames, sv2Frame{msgType: SV2MsgSetNewPrevHash, payload: prevBuf})
	}
	_ = s.writeFrames(frames...)
}

func (s *sv2Session) snapshot(now time.Time) MinerSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now.Add(-10 * time.Minute)
	kept := s.recentShares[:0]
	var sumDiff float64
	for _, it := range s.recentShares {
		if it.ts.After(cutoff) {
			kept = append(kept, it)
			sumDiff += it.diff
		}
	}
	s.recentShares = kept
	windowSec := math.Min(600, math.Max(1, now.Sub(s.connectedAt).Seconds()))
	hps := (sumDiff * math.Pow(2, 32)) / windowSec
	return MinerSnapshot{
		ID:           s.id,
		Worker:       s.worker,
		Address:      s.address,
		ShortAddress: bitcoin.ShortenAddress(s.address),
		AddressType:  s.addrType,
		PortName:     s.portSpec.Name,
		UserAgent:    s.userAgent,
		RemoteIP:     s.remoteIP,
		HashrateHPS:  hps,
		CurrentDiff:  s.currentDiff,
		BestShare:    s.bestShare,
		Accepted:     s.accepted,
		Rejected:     s.rejected,
		Stale:        s.stale,
		AvgLatencyMs:    0.4,
		LastSwitchLagMs: s.lastSwitchLagMs,
		AvgSwitchLagMs:  s.avgSwitchLagMs,
		ConnectedAt:  s.connectedAt.Unix(),
		LastShareAt:  s.lastShareAt.Unix(),
		Online:       s.authorized,
	}
}
