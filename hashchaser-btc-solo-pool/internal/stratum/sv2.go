package stratum

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log"
	"math"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

// Stratum V2 standard message types (BIP / Stratum V2 Mining Protocol)
const (
	SV2MsgSetupConnection                uint8 = 0x00
	SV2MsgSetupConnectionSuccess         uint8 = 0x01
	SV2MsgOpenStandardMiningChannel      uint8 = 0x10
	SV2MsgOpenStandardMiningChannelOk    uint8 = 0x11
	SV2MsgOpenStandardMiningChannelErr   uint8 = 0x12
	SV2MsgNewMiningJob                   uint8 = 0x15
	SV2MsgSetNewPrevHash                 uint8 = 0x1a
	SV2MsgSubmitSharesStandard           uint8 = 0x1c
	SV2MsgSubmitSharesSuccess            uint8 = 0x1d
	SV2MsgSubmitSharesError              uint8 = 0x1e
)

type sv2Session struct {
	engine      *PoolEngine
	conn        net.Conn
	noise       *sv2NoiseConn
	portSpec    PortSpec
	id          string
	channelID   uint32
	extranonce1 []byte
	remoteIP    string

	mu           sync.Mutex
	authorized   bool
	worker       string
	address      string
	addrType     string
	userAgent    string
	currentDiff  float64
	jobs         map[uint32]*sv1Job
	connectedAt  time.Time
	lastShareAt  time.Time
	bestShare    float64
	accepted     int64
	rejected     int64
	stale        int64
	recentShares []shareWindowItem
}

func (s *sv2Session) writeFrame(msgType uint8, payload []byte) error {
	if s.noise != nil {
		return s.noise.WriteSV2Frame(msgType, payload)
	}
	return s.writeFrame(msgType, payload)
}

func (s *sv2Session) readFrame() (uint8, []byte, error) {
	if s.noise != nil {
		return s.noise.ReadSV2Frame()
	}
	return readSV2Frame(s.conn)
}

func writeSV2Frame(w io.Writer, msgType uint8, payload []byte) error {
	var hdr [6]byte
	binary.LittleEndian.PutUint16(hdr[0:2], 0) // extension_type = 0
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
	sess := &sv2Session{
		engine:      e,
		conn:        conn,
		portSpec:    spec,
		id:          "sv2-" + hex.EncodeToString(en1),
		channelID:   binary.BigEndian.Uint32(en1),
		extranonce1: en1,
		remoteIP:    host,
		userAgent:   "SV2-Miner",
		currentDiff: spec.StartDiff,
		jobs:        make(map[uint32]*sv1Job),
		connectedAt: time.Now().UTC(),
	}

	e.mu.Lock()
	e.sv2Sess[sess.id] = sess
	e.mu.Unlock()

	defer func() {
		_ = conn.Close()
		e.mu.Lock()
		delete(e.sv2Sess, sess.id)
		e.mu.Unlock()
		if sess.authorized {
			e.db.RecordConnectionEvent(storage.ConnectionEvent{
				Worker:    sess.worker,
				Address:   sess.address,
				PortName:  spec.Name,
				Event:     "disconnected",
				UserAgent: sess.userAgent,
				RemoteIP:  sess.remoteIP,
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
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Minute))
		msgType, payload, err := sess.readFrame()
		if err != nil {
			return
		}
		sess.handleFrame(msgType, payload)
	}
}

func (s *sv2Session) handleFrame(msgType uint8, payload []byte) {
	switch msgType {
	case SV2MsgSetupConnection:
		// Reply SetupConnectionSuccess: used_version=2 (u16 LE), flags=0 (u32 LE)
		var resp [6]byte
		binary.LittleEndian.PutUint16(resp[0:2], 2)
		binary.LittleEndian.PutUint32(resp[2:6], 0)
		_ = s.writeFrame(SV2MsgSetupConnectionSuccess, resp[:])

	case SV2MsgOpenStandardMiningChannel:
		// Payload: request_id (u32 LE) + user_identity (STR0_255: len byte + utf8)
		if len(payload) < 5 {
			return
		}
		reqID := binary.LittleEndian.Uint32(payload[0:4])
		uLen := int(payload[4])
		if len(payload) < 5+uLen {
			return
		}
		userIdent := string(payload[5 : 5+uLen])
		addr, worker := bitcoin.ParseWorkerUser(userIdent)
		dec, err := bitcoin.DecodeAddress(addr)
		if err != nil {
			var errBuf []byte
			var rid [4]byte
			binary.LittleEndian.PutUint32(rid[:], reqID)
			errBuf = append(errBuf, rid[:]...)
			msg := "invalid-address"
			errBuf = append(errBuf, byte(len(msg)))
			errBuf = append(errBuf, []byte(msg)...)
			_ = s.writeFrame(SV2MsgOpenStandardMiningChannelErr, errBuf)
			return
		}

		s.mu.Lock()
		s.authorized = true
		s.address = addr
		s.worker = worker
		s.addrType = string(dec.Type)
		target := bitcoin.DifficultyToTarget(s.currentDiff)
		s.mu.Unlock()

		s.engine.db.RecordConnectionEvent(storage.ConnectionEvent{
			Worker:    worker,
			Address:   addr,
			PortName:  s.portSpec.Name,
			Event:     "connected",
			UserAgent: s.userAgent,
			RemoteIP:  s.remoteIP,
		})

		// OpenStandardMiningChannelSuccess: req_id(4) + channel_id(4) + target(32 LE) + extranonce_prefix(1+4) + group_channel_id(4)
		var out []byte
		var u4 [4]byte
		binary.LittleEndian.PutUint32(u4[:], reqID)
		out = append(out, u4[:]...)
		binary.LittleEndian.PutUint32(u4[:], s.channelID)
		out = append(out, u4[:]...)
		tBytes := target.FillBytes(make([]byte, 32))
		out = append(out, bitcoin.ReverseBytes(tBytes)...)
		out = append(out, byte(len(s.extranonce1)))
		out = append(out, s.extranonce1...)
		binary.LittleEndian.PutUint32(u4[:], 0)
		out = append(out, u4[:]...)
		_ = s.writeFrame(SV2MsgOpenStandardMiningChannelOk, out)

		tpl, _, _, _ := s.engine.TemplateState()
		if tpl != nil {
			s.pushJob(tpl, true)
		}

	case SV2MsgSubmitSharesStandard:
		// channel_id(4) + sequence_number(4) + job_id(4) + nonce(4) + ntime(4) + version(4)
		if len(payload) < 24 {
			return
		}
		seqNum := binary.LittleEndian.Uint32(payload[4:8])
		jobID := binary.LittleEndian.Uint32(payload[8:12])
		nonce := binary.LittleEndian.Uint32(payload[12:16])
		ntime := binary.LittleEndian.Uint32(payload[16:20])
		version := binary.LittleEndian.Uint32(payload[20:24])

		s.mu.Lock()
		job, ok := s.jobs[jobID]
		diff := s.currentDiff
		worker := s.worker
		addr := s.address
		s.mu.Unlock()
		if !ok {
			return
		}
		en2 := make([]byte, bitcoin.Extranonce2Size)
		cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job.coinb1, s.extranonce1, en2, job.coinb2)
		cbTxid := bitcoin.DoubleSHA256(cbNonWit)
		merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job.merkleBranch)
		header := bitcoin.BuildBlockHeader(version, job.prevHashInternal, merkleRoot, ntime, job.nbits, nonce)
		blockHash := bitcoin.DoubleSHA256(header[:])
		shareDiff := bitcoin.HashToDifficulty(blockHash)
		hashBig := bitcoin.HashToBig(blockHash)
		blockTarget := bitcoin.CompactToBig(job.nbits)
		isBlock := hashBig.Cmp(blockTarget) <= 0
		if !isBlock && hashBig.Cmp(bitcoin.DifficultyToTarget(diff)) > 0 {
			return
		}

		now := time.Now().UTC()
		s.mu.Lock()
		s.accepted++
		s.lastShareAt = now
		if shareDiff > s.bestShare {
			s.bestShare = shareDiff
		}
		s.recentShares = append(s.recentShares, shareWindowItem{ts: now, diff: diff})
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
			AssignedDiff:    diff,
			ShareDiff:       shareDiff,
			Accepted:        true,
			LatencyMs:       0.4,
			WorkerUptimeSec: uptimeSec,
		})

		// SubmitSharesSuccess: channel_id(4) + last_seq(4) + new_submits_accepted_count(4) + new_shares_sum(8)
		var resp [20]byte
		binary.LittleEndian.PutUint32(resp[0:4], s.channelID)
		binary.LittleEndian.PutUint32(resp[4:8], seqNum)
		binary.LittleEndian.PutUint32(resp[8:12], 1)
		binary.LittleEndian.PutUint64(resp[12:20], uint64(math.Max(1, diff)))
		_ = s.writeFrame(SV2MsgSubmitSharesSuccess, resp[:])

		if hashBig.Cmp(bitcoin.CompactToBig(job.nbits)) <= 0 {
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
					s.engine.recordFoundBlock(job.template, bhDisp, txDisp, addr, worker, s.portSpec.Name, "solo", job.outputs)
					go s.engine.RefreshTemplateWithSource("block_found", time.Now())
				}
			}
		}
	}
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
	s.mu.Unlock()

	outputs, poolMode, err := s.engine.BuildPayoutOutputsWithSnapshot(s.portSpec, addr, tpl, prep.FamilyShares, prep.HasFamilySnap)
	if err != nil {
		return
	}
	customTag := prep.CustomTag
	if customTag == "" {
		customTag = s.engine.Settings().CustomTag
	}
	coinb1, coinb2, err := bitcoin.BuildCoinbaseParts(tpl.Height, customTag, outputs, tpl.DefaultWitnessCommitment)
	if err != nil {
		return
	}
	en2 := make([]byte, bitcoin.Extranonce2Size)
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
		outputs:          outputs,
		poolMode:         poolMode,
		hasWitness:       prep.HasWitness,
		createdAt:        time.Now().UTC(),
		clean:            clean,
	}
	s.mu.Lock()
	if clean {
		s.jobs = make(map[uint32]*sv1Job)
	}
	s.jobs[jobNum] = job
	_ = s.conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
	// SV2 spec ordering:
	// - New block (clean=true): send NewMiningJob (future_job=1) then SetNewPrevHash referencing job_id.
	// - Mid-block fee update (clean=false): send only NewMiningJob (future_job=0).
	var jobBuf [45]byte
	binary.LittleEndian.PutUint32(jobBuf[0:4], s.channelID)
	binary.LittleEndian.PutUint32(jobBuf[4:8], jobNum)
	if clean {
		jobBuf[8] = 1
	} else {
		jobBuf[8] = 0
	}
	binary.LittleEndian.PutUint32(jobBuf[9:13], tpl.Version)
	copy(jobBuf[13:45], merkleRoot[:])
	_ = s.writeFrame(SV2MsgNewMiningJob, jobBuf[:])

	if clean {
		var prevBuf [48]byte
		binary.LittleEndian.PutUint32(prevBuf[0:4], s.channelID)
		binary.LittleEndian.PutUint32(prevBuf[4:8], jobNum)
		copy(prevBuf[8:40], prep.PrevHashInternal[:])
		binary.LittleEndian.PutUint32(prevBuf[40:44], tpl.CurTime)
		binary.LittleEndian.PutUint32(prevBuf[44:48], prep.NBits)
		_ = s.writeFrame(SV2MsgSetNewPrevHash, prevBuf[:])
	}
	s.mu.Unlock()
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
		AvgLatencyMs: 0.4,
		ConnectedAt:  s.connectedAt.Unix(),
		LastShareAt:  s.lastShareAt.Unix(),
		Online:       s.authorized,
	}
}
