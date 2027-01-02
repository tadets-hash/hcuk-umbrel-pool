package stratum

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

type sv1Job struct {
	id               string
	template         *bitcoin.BlockTemplate
	coinb1           []byte
	coinb2           []byte
	merkleBranch     [][32]byte
	prevHashInternal [32]byte
	nbits            uint32
	outputs          []bitcoin.TxOutput
	poolMode         string
	hasWitness       bool
	diff             float64
	en2Size          int
	createdAt        time.Time
	clean            bool
	auxTree          *bitcoin.AuxMerkleTree
}

const retiredJobRetention = 60 * time.Second

type retiredJob struct {
	job       *sv1Job
	retiredAt time.Time
}

type shareWindowItem struct {
	ts   time.Time
	diff float64
}

type sv1Session struct {
	engine      *PoolEngine
	conn        net.Conn
	portSpec    PortSpec
	id              string
	extranonce1     []byte
	extranonce2Size int
	remoteIP        string

	sendMu          sync.Mutex // serializes job store + wire notify writes (lock order: sendMu -> mu)
	mu              sync.Mutex
	writer          *bufio.Writer
	authorized      bool
	subscribed      bool
	worker          string
	address         string
	addrType        string
	userAgent       string
	currentDiff     float64
	prevDiff        float64
	prevDiffUntil   time.Time
	versionRolling  bool
	versionMask     uint32
	jobs            map[string]*sv1Job
	retiredJobs     map[string]*retiredJob
	currentPrevHash [32]byte
	lastCleanAt     time.Time
	seenShares      map[string]struct{}
	connectedAt     time.Time
	lastShareAt     time.Time
	bestShare       float64
	accepted        int64
	rejected        int64
	stale           int64
	latencySumMs    float64
	latencyCount       int64
	lastSwitchedHeight int64
	lastSwitchLagMs    float64
	avgSwitchLagMs     float64
	recentShares    []shareWindowItem
	lastVarDiffAt   time.Time
	sharesSinceVD   int
	suggestedDiff   float64
	startDiffTuned  bool
	lastReject       string
	lastRejectAt     time.Time
	kicked           bool
	disconnectReason string
}

type sv1Request struct {
	ID     any             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func (e *PoolEngine) handleSV1Conn(ctx context.Context, conn net.Conn, spec PortSpec) {
	en1 := e.nextExtranonce1()
	host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	sess := &sv1Session{
		engine:        e,
		conn:          conn,
		portSpec:      spec,
		id:              hex.EncodeToString(en1),
		extranonce1:     en1,
		extranonce2Size: e.PortExtranonce2Size(spec.Name),
		remoteIP:      host,
		writer:        bufio.NewWriter(conn),
		currentDiff:   spec.StartDiff,
		jobs:          make(map[string]*sv1Job),
		retiredJobs:   make(map[string]*retiredJob),
		seenShares:    make(map[string]struct{}),
		connectedAt:   time.Now().UTC(),
		lastVarDiffAt: time.Now().UTC(),
	}

	e.mu.Lock()
	e.sessions[sess.id] = sess
	e.mu.Unlock()

	defer func() {
		_ = conn.Close()
		e.mu.Lock()
		delete(e.sessions, sess.id)
		e.mu.Unlock()
		sess.mu.Lock()
		wasAuth := sess.authorized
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
		worker := sess.worker
		addr := sess.address
		ua := sess.userAgent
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

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 256*1024)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			sess.setDisconnectReason("server-shutdown")
			return
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req sv1Request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		sess.handleRequest(req)
	}
	if err := scanner.Err(); err != nil {
		sess.setDisconnectReason("read-error: " + err.Error())
	}
}

func (s *sv1Session) en2Size() int {
	if s.extranonce2Size == 8 {
		return 8
	}
	return bitcoin.Extranonce2Size
}

func (s *sv1Session) setDisconnectReason(reason string) {
	s.mu.Lock()
	if s.disconnectReason == "" {
		s.disconnectReason = reason
	}
	s.mu.Unlock()
}

func (s *sv1Session) sendJSON(v any) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	return s.sendJSONLocked(v)
}

func (s *sv1Session) sendJSONLocked(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if s.conn != nil {
		_ = s.conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
	}
	if _, err = s.writer.Write(b); err == nil {
		err = s.writer.Flush()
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
		log.Printf("[sv1] write failed for %s (%s), closing session: %v", worker, s.id, err)
		if s.conn != nil {
			_ = s.conn.Close()
		}
		return err
	}
	return nil
}

func (s *sv1Session) sendResult(id any, result any, errObj any) {
	s.sendJSON(map[string]any{
		"id":     id,
		"result": result,
		"error":  errObj,
	})
}

func (s *sv1Session) handleRequest(req sv1Request) {
	switch req.Method {
	case "mining.configure":
		s.handleConfigure(req)
	case "mining.subscribe":
		s.handleSubscribe(req)
	case "mining.authorize":
		s.handleAuthorize(req)
	case "mining.submit":
		s.handleSubmit(req)
	case "mining.suggest_difficulty":
		var params []float64
		if json.Unmarshal(req.Params, &params) == nil && len(params) > 0 && params[0] > 0 {
			s.mu.Lock()
			minD, maxD := s.engine.diffLimits(s.portSpec)
			// ESP32 / NerdMiner class devices: honour any suggestion >= 0.001 (their own tuned start diff).
			if IsLowHashUA(s.userAgent) && params[0] >= 0.001 && params[0] < minD {
				minD = 0.001
			}
			s.suggestedDiff = params[0]
			d := math.Max(minD, math.Min(maxD, params[0]))
			if d > s.currentDiff && s.currentDiff > 0 {
				s.prevDiff = s.currentDiff
				s.prevDiffUntil = time.Now().UTC().Add(60 * time.Second)
			}
			s.currentDiff = d
			auth := s.authorized
			s.mu.Unlock()
			s.sendDifficulty(d)
			if auth {
				if tpl, _, _, _ := s.engine.TemplateState(); tpl != nil {
					s.pushJob(tpl, false)
				}
			}
		}
		s.sendResult(req.ID, true, nil)
	default:
		s.sendResult(req.ID, nil, []any{20, "unknown method", nil})
	}
}

func (s *sv1Session) handleConfigure(req sv1Request) {
	var params []json.RawMessage
	_ = json.Unmarshal(req.Params, &params)
	res := map[string]any{}
	var opts map[string]any
	if len(params) >= 2 {
		_ = json.Unmarshal(params[1], &opts)
	}
	if len(params) >= 1 {
		var exts []string
		if json.Unmarshal(params[0], &exts) == nil {
			for _, ext := range exts {
				if ext == "version-rolling" {
					mask := VersionRollingMask
					if opts != nil {
						if rawMask, ok := opts["version-rolling.mask"].(string); ok {
							cleaned := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rawMask), "0x"), "0X")
							if parsed, err := strconv.ParseUint(cleaned, 16, 32); err == nil {
								intersected := VersionRollingMask & uint32(parsed)
								if intersected != 0 {
									mask = intersected
								}
							}
						}
					}
					s.mu.Lock()
					s.versionRolling = true
					s.versionMask = mask
					s.mu.Unlock()
					res["version-rolling"] = true
					res["version-rolling.mask"] = fmt.Sprintf("%08x", mask)
				}
			}
		}
	}
	s.sendResult(req.ID, res, nil)
}

func (s *sv1Session) handleSubscribe(req sv1Request) {
	var params []any
	_ = json.Unmarshal(req.Params, &params)
	if len(params) > 0 {
		if ua, ok := params[0].(string); ok {
			s.mu.Lock()
			s.userAgent = ua
			s.mu.Unlock()
		}
	}
	s.tuneStartDiff()
	s.mu.Lock()
	s.subscribed = true
	en1Hex := hex.EncodeToString(s.extranonce1)
	s.mu.Unlock()

	en2Sz := s.en2Size()
	result := []any{
		[][]string{
			{"mining.set_difficulty", s.id},
			{"mining.notify", s.id},
		},
		en1Hex,
		en2Sz,
	}
	s.sendResult(req.ID, result, nil)
}

func (s *sv1Session) handleAuthorize(req sv1Request) {
	var params []string
	if err := json.Unmarshal(req.Params, &params); err != nil || len(params) < 1 {
		s.sendResult(req.ID, false, []any{24, "missing credentials", nil})
		return
	}
	addr, worker := bitcoin.ParseWorkerUser(params[0])
	dec, err := bitcoin.DecodeAddressForCoin(addr, s.engine.ActiveCoinCode())
	if err != nil {
		s.sendResult(req.ID, false, []any{24, fmt.Sprintf("invalid bitcoin payout address: %v", err), nil})
		return
	}

	s.mu.Lock()
	s.authorized = true
	s.address = addr
	s.worker = worker
	s.addrType = string(dec.Type)
	diff := s.currentDiff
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

	s.tuneStartDiff()
	s.mu.Lock()
	diff = s.currentDiff
	s.mu.Unlock()
	_ = diff

	s.sendResult(req.ID, true, nil)
	s.sendDifficulty(diff)

	tpl, _, _, _ := s.engine.TemplateState()
	if tpl != nil {
		s.pushJob(tpl, true)
	}
}

func (s *sv1Session) sendDifficulty(diff float64) {
	s.sendJSON(map[string]any{
		"id":     nil,
		"method": "mining.set_difficulty",
		"params": []any{diff},
	})
}

func (s *sv1Session) pushJob(tpl *bitcoin.BlockTemplate, clean bool) {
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

func (s *sv1Session) pushPreparedJob(prep *PreparedTemplate, clean bool) {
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
	jobDiff := s.currentDiff
	s.mu.Unlock()

	outputs, poolMode, err := s.engine.BuildPayoutOutputsWithSnapshot(s.portSpec, addr, tpl, prep.FamilyShares, prep.HasFamilySnap)
	if err != nil {
		log.Printf("[sv1] build payouts failed for %s: %v", addr, err)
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
	var auxTree *bitcoin.AuxMerkleTree
	var auxCommit []byte
	if s.engine.Coin() == "scrypt" && s.engine.aux != nil {
		auxTree = s.engine.aux.ActiveAuxTree()
		if auxTree != nil {
			auxCommit = auxTree.CoinbaseCommitment()
		}
	}
	coinb1, coinb2, err := bitcoin.BuildCoinbasePartsWithAux(tpl.Height, customTag, auxCommit, outputs, witnessHex, en2Sz)
	if err != nil {
		log.Printf("[sv1] build coinbase failed: %v", err)
		return
	}

	jobID := s.engine.nextJobID()
	job := &sv1Job{
		id:               jobID,
		template:         tpl,
		coinb1:           coinb1,
		coinb2:           coinb2,
		merkleBranch:     prep.MerkleBranch,
		prevHashInternal: prep.PrevHashInternal,
		nbits:            prep.NBits,
		outputs:          outputs,
		poolMode:         poolMode,
		hasWitness:       prep.HasWitness,
		diff:             jobDiff,
		en2Size:          en2Sz,
		createdAt:        time.Now().UTC(),
		clean:            clean,
		auxTree:          auxTree,
	}

	now := time.Now().UTC()
	s.sendMu.Lock()
	defer s.sendMu.Unlock()

	s.mu.Lock()
	if s.retiredJobs == nil {
		s.retiredJobs = make(map[string]*retiredJob)
	}
	if clean {
		for oldID, oldJob := range s.jobs {
			s.retiredJobs[oldID] = &retiredJob{job: oldJob, retiredAt: now}
		}
		s.jobs = make(map[string]*sv1Job)
		for oldID, rj := range s.retiredJobs {
			if now.Sub(rj.retiredAt) > retiredJobRetention {
				delete(s.retiredJobs, oldID)
			}
		}
		// Prune seenShares only for jobs that are no longer active or retired
		for k := range s.seenShares {
			jID, _, _ := strings.Cut(k, ":")
			if _, inRetired := s.retiredJobs[jID]; !inRetired {
				delete(s.seenShares, k)
			}
		}
		s.lastCleanAt = now
	}
	s.currentPrevHash = prep.PrevHashInternal
	s.jobs[jobID] = job
	s.mu.Unlock()

	_ = s.sendJSONLocked(map[string]any{
		"id":     nil,
		"method": "mining.notify",
		"params": []any{
			jobID,
			prep.StratumPrevHash,
			hex.EncodeToString(coinb1),
			hex.EncodeToString(coinb2),
			prep.MerkleBranchHex,
			fmt.Sprintf("%08x", tpl.Version),
			tpl.Bits,
			fmt.Sprintf("%08x", tpl.CurTime),
			clean,
		},
	})
}

func (s *sv1Session) handleSubmit(req sv1Request) {
	recvAt := time.Now().UTC()
	var params []string
	if err := json.Unmarshal(req.Params, &params); err != nil || len(params) < 5 {
		s.sendResult(req.ID, false, []any{20, "invalid submit params", nil})
		return
	}
	jobID := params[1]
	en2Hex := params[2]
	ntimeHex := params[3]
	nonceHex := params[4]
	var versionBitsHex string
	if len(params) >= 6 {
		versionBitsHex = params[5]
	}

	s.mu.Lock()
	if !s.authorized {
		s.mu.Unlock()
		s.sendResult(req.ID, false, []any{24, "unauthorized", nil})
		return
	}
	job, ok := s.jobs[jobID]
	retiredPrevBlock := false
	var heldIDs []string
	retiredCount := len(s.retiredJobs)
	lastCleanAt := s.lastCleanAt
	if !ok && s.retiredJobs != nil {
		if rj, found := s.retiredJobs[jobID]; found && recvAt.Sub(rj.retiredAt) <= retiredJobRetention {
			if rj.job.prevHashInternal == s.currentPrevHash {
				// Same block prevhash: accept retired job normally (protects against ordering races)
				job = rj.job
				ok = true
			} else {
				// Previous block: always stale, never credited to the new block
				retiredPrevBlock = true
			}
		}
	}
	if !ok && !retiredPrevBlock {
		heldIDs = make([]string, 0, len(s.jobs))
		for id := range s.jobs {
			heldIDs = append(heldIDs, id)
		}
	}
	jobDiff := s.currentDiff
	if ok && job.diff > 0 {
		jobDiff = job.diff
	}
	assignedDiff := jobDiff
	if s.prevDiff > 0 && recvAt.Before(s.prevDiffUntil) && s.prevDiff < assignedDiff {
		assignedDiff = s.prevDiff
	}
	worker := s.worker
	addr := s.address
	en1 := s.extranonce1
	vRoll := s.versionRolling
	vMask := s.versionMask
	connectedAt := s.connectedAt
	s.mu.Unlock()

	if retiredPrevBlock {
		s.engine.diagStalePrevBlock.Add(1)
		s.recordReject(worker, addr, assignedDiff, true, "stale-previous-block", 0)
		s.sendResult(req.ID, false, []any{21, "stale share (previous block)", nil})
		return
	}
	if !ok {
		s.engine.diagJobNotFound.Add(1)
		sinceClean := "never"
		if !lastCleanAt.IsZero() {
			sinceClean = recvAt.Sub(lastCleanAt).Round(time.Millisecond).String()
		}
		log.Printf("[sv1] job-not-found worker=%s port=%s submitted=%s held=%v retired=%d since_clean=%s",
			worker, s.portSpec.Name, jobID, heldIDs, retiredCount, sinceClean)
		s.recordReject(worker, addr, assignedDiff, true, "job-not-found", 0)
		s.sendResult(req.ID, false, []any{21, "job not found (stale)", nil})
		return
	}

	dupKey := jobID + ":" + en2Hex + ":" + ntimeHex + ":" + nonceHex + ":" + versionBitsHex
	s.mu.Lock()
	if _, dup := s.seenShares[dupKey]; dup {
		s.mu.Unlock()
		s.recordReject(worker, addr, assignedDiff, false, "duplicate-share", 0)
		s.sendResult(req.ID, false, []any{22, "duplicate share", nil})
		return
	}
	s.seenShares[dupKey] = struct{}{}
	s.mu.Unlock()

	expectedEN2 := job.en2Size
	if expectedEN2 <= 0 {
		expectedEN2 = s.en2Size()
	}
	en2, err := hex.DecodeString(en2Hex)
	if err != nil || len(en2) != expectedEN2 {
		s.recordReject(worker, addr, assignedDiff, false, "invalid-extranonce2", 0)
		s.sendResult(req.ID, false, []any{20, "invalid extranonce2", nil})
		return
	}
	ntimeVal, err := strconv.ParseUint(ntimeHex, 16, 32)
	if err != nil {
		s.recordReject(worker, addr, assignedDiff, false, "invalid-ntime", 0)
		s.sendResult(req.ID, false, []any{20, "invalid ntime", nil})
		return
	}
	nonceVal, err := strconv.ParseUint(nonceHex, 16, 32)
	if err != nil {
		s.recordReject(worker, addr, assignedDiff, false, "invalid-nonce", 0)
		s.sendResult(req.ID, false, []any{20, "invalid nonce", nil})
		return
	}

	version := job.template.Version
	if versionBitsHex != "" && vRoll {
		cleanedVB := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(versionBitsHex), "0x"), "0X")
		vb, verr := strconv.ParseUint(cleanedVB, 16, 32)
		if verr == nil {
			version = (version & ^vMask) | (uint32(vb) & vMask)
		}
	}

	// Reconstruct non-witness coinbase -> TXID -> Merkle root -> 80-byte header
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job.coinb1, en1, en2, job.coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job.merkleBranch)
	header := bitcoin.BuildBlockHeader(version, job.prevHashInternal, merkleRoot, uint32(ntimeVal), job.nbits, uint32(nonceVal))
	blockHashInternal := bitcoin.DoubleSHA256(header[:])
	powHashInternal := blockHashInternal
	var shareDiff float64
	var shareTarget = bitcoin.DifficultyToTarget(assignedDiff)
	if s.engine.Coin() == "scrypt" {
		powHashInternal = bitcoin.ScryptHash(header[:])
		shareDiff = bitcoin.ScryptHashToDifficulty(powHashInternal)
		shareTarget = bitcoin.ScryptDifficultyToTarget(assignedDiff)
	} else {
		shareDiff = bitcoin.HashToDifficulty(blockHashInternal)
	}
	hashBig := bitcoin.HashToBig(powHashInternal)
	blockTarget := bitcoin.CompactToBig(job.nbits)

	latencyMs := float64(time.Since(recvAt).Microseconds()) / 1000.0
	if latencyMs < 0.1 {
		latencyMs = 0.5
	}

	// Check share target (with tiny 0.1% float tolerance)
	isBlock := hashBig.Cmp(blockTarget) <= 0
	if !isBlock && hashBig.Cmp(shareTarget) > 0 && shareDiff < assignedDiff*0.999 {
		s.recordReject(worker, addr, assignedDiff, false, "difficulty-too-low", latencyMs)
		s.sendResult(req.ID, false, []any{23, "low difficulty share", nil})
		return
	}

	// Accepted share! Credit full job difficulty whenever the share meets jobDiff
	// (only fall back to prevDiff/assignedDiff for genuinely in-flight lower-diff shares).
	creditedDiff := assignedDiff
	if isBlock || shareDiff >= jobDiff*0.999 {
		creditedDiff = jobDiff
	}
	uptimeSec := int64(recvAt.Sub(connectedAt).Seconds())
	if uptimeSec < 0 {
		uptimeSec = 0
	}

	s.mu.Lock()
	s.accepted++
	s.lastShareAt = recvAt
	if shareDiff > s.bestShare {
		s.bestShare = shareDiff
	}
	s.latencySumMs += latencyMs
	s.latencyCount++
	s.recentShares = append(s.recentShares, shareWindowItem{ts: recvAt, diff: creditedDiff})
	s.sharesSinceVD++
	if blkH, blkAt := s.engine.lastNewBlockInfo(); blkH > 0 && job.template != nil && job.template.Height == blkH && s.lastSwitchedHeight != blkH && !blkAt.IsZero() {
		lagMs := float64(recvAt.Sub(blkAt).Microseconds()) / 1000.0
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
	s.mu.Unlock()

	_ = s.engine.db.RecordShare(storage.ShareInput{
		Time:            recvAt,
		Worker:          worker,
		Address:         addr,
		PortName:        s.portSpec.Name,
		AssignedDiff:    creditedDiff,
		ShareDiff:       shareDiff,
		Accepted:        true,
		NetDiffAtFind:   s.engine.NetworkDifficultyNow(),
		LatencyMs:       latencyMs,
		FamilyPool:      s.engine.PortIsFamily(s.portSpec.Name),
		WorkerUptimeSec: uptimeSec,
	})

	s.sendResult(req.ID, true, nil)

	pctOfDiff, isNearMiss := s.engine.onAcceptedShare(worker, s.portSpec.Name, shareDiff, creditedDiff, recvAt)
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

	// Check if this share meets the parent network block target!
	if hashBig.Cmp(blockTarget) <= 0 {
		s.submitFoundBlock(job, header, en1, en2, blockHashInternal, cbTxid, addr, worker)
	}
	// Check if this share meets any merge-mined AuxPoW chain's target!
	if s.engine.Coin() == "scrypt" && job.auxTree != nil && s.engine.aux != nil {
		s.engine.aux.SubmitAuxMatches(job.auxTree, hashBig, cbNonWit, header, job.merkleBranch, worker, s.portSpec.Name)
	}

	// Auto-VarDiff check
	s.maybeAdjustVarDiff()
}

func (s *sv1Session) submitFoundBlock(job *sv1Job, header [80]byte, en1, en2 []byte, blockHashInternal, cbTxid [32]byte, addr, worker string) {
	cbBlock := bitcoin.AssembleCoinbaseForBlock(job.coinb1, en1, en2, job.coinb2, job.hasWitness)
	txHexes := make([]string, len(job.template.Transactions))
	for i, tx := range job.template.Transactions {
		txHexes[i] = tx.Data
	}
	rawBlockHex, err := bitcoin.SerializeBlock(header, cbBlock, txHexes)
	if err != nil {
		log.Printf("[sv1] serialize block error: %v", err)
		return
	}
	blockHashDisplay := hex.EncodeToString(bitcoin.ReverseBytes(blockHashInternal[:]))
	cbTxidDisplay := hex.EncodeToString(bitcoin.ReverseBytes(cbTxid[:]))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rejectReason, err := s.engine.ActiveRPC().SubmitBlock(ctx, rawBlockHex)
	if err != nil {
		log.Printf("[sv1] submitblock RPC error (height %d, hash %s): %v", job.template.Height, blockHashDisplay, err)
		return
	}
	if rejectReason != "" {
		log.Printf("[sv1] submitblock REJECTED (height %d, hash %s): %s", job.template.Height, blockHashDisplay, rejectReason)
		return
	}

	log.Printf("[sv1] *** BLOCK FOUND & ACCEPTED! Height=%d Hash=%s Worker=%s Port=%s Mode=%s ***",
		job.template.Height, blockHashDisplay, worker, s.portSpec.Name, job.poolMode)

	s.engine.recordFoundBlock(job.template, blockHashDisplay, cbTxidDisplay, addr, worker, s.portSpec.Name, job.poolMode, job.outputs)
	go s.engine.RefreshTemplateWithSource("block_found", time.Now())
}

func (s *sv1Session) recordReject(worker, addr string, assignedDiff float64, stale bool, reason string, latencyMs float64) {
	s.mu.Lock()
	if stale {
		s.stale++
	} else {
		s.rejected++
	}
	s.lastReject = reason
	s.lastRejectAt = time.Now().UTC()
	s.mu.Unlock()
	_ = s.engine.db.RecordShare(storage.ShareInput{
		Worker:       worker,
		Address:      addr,
		PortName:     s.portSpec.Name,
		AssignedDiff: assignedDiff,
		ShareDiff:    0,
		Accepted:     false,
		Stale:        stale,
		RejectReason: reason,
		LatencyMs:    latencyMs,
		FamilyPool:   s.engine.PortIsFamily(s.portSpec.Name),
	})
}

// VarDiff profile constants.
const (
	vardiffTargetSec       = 10.0
	vardiffMinIntervalSec  = 30.0
	vardiffDeadband        = 0.25
	lowHashTargetSec       = 30.0
	lowHashMinIntervalSec  = 120.0
	lowHashDeadband        = 0.50
	lowHashStartDiff       = 0.002
	lowHashDiffThreshold   = 0.1
)

// lowHashProfile reports whether this session should use the gentle ESP32/NerdMiner VarDiff profile.
func lowHashProfile(ua string, currentDiff float64) bool {
	return IsLowHashUA(ua) || (currentDiff > 0 && currentDiff < lowHashDiffThreshold)
}

// tuneStartDiff applies smart User-Agent starting difficulty once, before the first share:
//   - ESP32 / NerdMiner class devices start at ~0.002 on any port (unless they suggested >= 0.001).
//   - On Family ports, Bitaxe-class devices start around 1024 and commercial ASICs around 16384.
func (s *sv1Session) tuneStartDiff() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.startDiffTuned || s.accepted > 0 || s.sharesSinceVD > 0 {
		return
	}
	ua := s.userAgent
	if ua == "" {
		return
	}
	s.startDiffTuned = true
	if s.suggestedDiff > 0 {
		return // miner told us its preferred difficulty
	}
	minD, maxD := s.engine.diffLimits(s.portSpec)
	if IsLowHashUA(ua) {
		s.currentDiff = math.Max(minD, math.Min(maxD, lowHashStartDiff))
		return
	}
	if s.engine.PortIsFamily(s.portSpec.Name) {
		if d, ok := SmartFamilyStartDiff(ua); ok {
			s.currentDiff = math.Max(minD, math.Min(maxD, d))
		}
	}
}

func (s *sv1Session) maybeAdjustVarDiff() {
	s.mu.Lock()
	targetTimePerShare := vardiffTargetSec
	minInterval := vardiffMinIntervalSec
	deadband := vardiffDeadband
	if lowHashProfile(s.userAgent, s.currentDiff) {
		// Gentle profile: fewer shares/sec and far fewer set_difficulty + notify pushes,
		// which otherwise stall ESP32 hashing loops.
		targetTimePerShare = lowHashTargetSec
		minInterval = lowHashMinIntervalSec
		deadband = lowHashDeadband
	}
	elapsed := time.Since(s.lastVarDiffAt).Seconds()
	if elapsed < minInterval || s.sharesSinceVD < 4 {
		s.mu.Unlock()
		return
	}
	avgTime := elapsed / float64(s.sharesSinceVD)
	newDiff := s.currentDiff * (targetTimePerShare / avgTime)
	minD, maxD := s.engine.diffLimits(s.portSpec)
	if newDiff < minD {
		newDiff = minD
	}
	if newDiff > maxD {
		newDiff = maxD
	}
	changed := math.Abs(newDiff-s.currentDiff)/s.currentDiff > deadband
	if changed {
		if newDiff > s.currentDiff && s.currentDiff > 0 {
			s.prevDiff = s.currentDiff
			s.prevDiffUntil = time.Now().UTC().Add(60 * time.Second)
		}
		s.currentDiff = newDiff
	}
	s.lastVarDiffAt = time.Now().UTC()
	s.sharesSinceVD = 0
	s.mu.Unlock()

	if changed {
		s.sendDifficulty(newDiff)
		if tpl, _, _, _ := s.engine.TemplateState(); tpl != nil {
			s.pushJob(tpl, false)
		}
	}
}

const (
	vardiffIdleTimeoutSec = 30.0
	lowHashIdleTimeoutSec = 90.0
)

// maybeIdleStepDown lowers difficulty toward MinDiff when an authorized miner submits
// no shares for >= 30s (90s for low-hash ESP32 profile). Especially helpful on high-start
// ports like Supernova (:4335, StartDiff=65536, MinDiff=1024). Once fast shares arrive,
// maybeAdjustVarDiff steps difficulty smoothly back up toward MaxDiff.
func (s *sv1Session) maybeIdleStepDown(now time.Time) bool {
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
	idleTimeout := vardiffIdleTimeoutSec
	if lowHashProfile(s.userAgent, s.currentDiff) {
		idleTimeout = lowHashIdleTimeoutSec
	}
	ref := s.connectedAt
	if s.lastVarDiffAt.After(ref) {
		ref = s.lastVarDiffAt
	}
	if s.lastShareAt.After(ref) {
		ref = s.lastShareAt
	}
	if now.Sub(ref).Seconds() < idleTimeout {
		s.mu.Unlock()
		return false
	}
	newDiff := s.currentDiff * 0.5
	if newDiff < minD {
		newDiff = minD
	}
	if newDiff >= s.currentDiff {
		s.mu.Unlock()
		return false
	}
	s.currentDiff = newDiff
	s.lastVarDiffAt = now
	s.sharesSinceVD = 0
	s.mu.Unlock()

	s.sendDifficulty(newDiff)
	if tpl, _, _, _ := s.engine.TemplateState(); tpl != nil {
		s.pushJob(tpl, false)
	}
	return true
}

func (s *sv1Session) snapshot(now time.Time) MinerSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Prune shares older than 10 minutes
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
	windowSec := now.Sub(s.connectedAt).Seconds()
	if windowSec > 600 {
		windowSec = 600
	}
	if windowSec < 1 {
		windowSec = 1
	}
	hps := (sumDiff * s.engine.DiffHashMultiplier()) / windowSec
	avgLat := 0.0
	if s.latencyCount > 0 {
		avgLat = s.latencySumMs / float64(s.latencyCount)
	}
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
		AvgLatencyMs:    avgLat,
		LastSwitchLagMs: s.lastSwitchLagMs,
		AvgSwitchLagMs:  s.avgSwitchLagMs,
		ConnectedAt:  s.connectedAt.Unix(),
		LastShareAt:  s.lastShareAt.Unix(),
		Online:       s.authorized,
	}
}
