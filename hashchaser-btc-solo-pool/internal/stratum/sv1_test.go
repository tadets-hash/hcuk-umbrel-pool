package stratum

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func newTestSV1Session(t *testing.T, startDiff float64) (*sv1Session, net.Conn, *bufio.Scanner) {
	t.Helper()
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open temp db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cfg := config.Config{Network: "mainnet"}
	engine, err := NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	tpl := &bitcoin.BlockTemplate{
		Version:           0x20000000,
		PreviousBlockHash: "000000000000000000024bead8df69990852c202db0e0097c1a12ea637d7e96d",
		Height:            981256,
		Bits:              "17034219",
		CurTime:           1766450000,
		CoinbaseValue:     312500000,
	}
	engine.mu.Lock()
	engine.template = tpl
	engine.mu.Unlock()

	srvConn, cliConn := net.Pipe()
	t.Cleanup(func() {
		_ = srvConn.Close()
		_ = cliConn.Close()
	})

	spec := PortSpec{
		Name:      "Orbit",
		Port:      4333,
		Protocol:  "SV1",
		StartDiff: startDiff,
		MinDiff:   0.000001,
		MaxDiff:   1e9,
	}
	sess := &sv1Session{
		engine:        engine,
		conn:          srvConn,
		portSpec:      spec,
		id:            "00000001",
		extranonce1:   []byte{0x00, 0x00, 0x00, 0x01},
		remoteIP:      "127.0.0.1",
		writer:        bufio.NewWriter(srvConn),
		currentDiff:   startDiff,
		jobs:          make(map[string]*sv1Job),
		seenShares:    make(map[string]struct{}),
		connectedAt:   time.Now().UTC(),
		lastVarDiffAt: time.Now().UTC(),
	}
	sc := bufio.NewScanner(cliConn)
	return sess, cliConn, sc
}

func readMessagesAsync(sc *bufio.Scanner, count int) chan []map[string]any {
	ch := make(chan []map[string]any, 1)
	go func() {
		var msgs []map[string]any
		for i := 0; i < count && sc.Scan(); i++ {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				msgs = append(msgs, m)
			}
		}
		ch <- msgs
	}()
	return ch
}

// mineShare finds a nonce for a given job whose difficulty is >= minDiff and (if maxDiff > 0) < maxDiff.
func mineShare(t *testing.T, job *sv1Job, en1 []byte, versionBits uint32, vMask uint32, minDiff, maxDiff float64) (en2Hex, ntimeHex, nonceHex string, foundDiff float64) {
	t.Helper()
	en2 := make([]byte, bitcoin.Extranonce2Size)
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job.coinb1, en1, en2, job.coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job.merkleBranch)
	version := job.template.Version
	if vMask != 0 {
		version = (version & ^vMask) | (versionBits & vMask)
	}
	ntime := uint32(job.template.CurTime)
	for nonce := uint32(0); nonce < 5_000_000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(version, job.prevHashInternal, merkleRoot, ntime, job.nbits, nonce)
		h := bitcoin.DoubleSHA256(hdr[:])
		d := bitcoin.HashToDifficulty(h)
		if d >= minDiff && (maxDiff <= 0 || d < maxDiff) {
			return hex.EncodeToString(en2), fmt.Sprintf("%08x", ntime), fmt.Sprintf("%08x", nonce), d
		}
	}
	t.Fatalf("could not find share in range [%f, %f)", minDiff, maxDiff)
	return "", "", "", 0
}

func TestSV1VarDiffStepUpGraceAcceptsInFlightShare(t *testing.T) {
	sess, _, sc := newTestSV1Session(t, 0.00001)

	// Authorize -> sends result, set_difficulty, notify (3 messages)
	authCh := readMessagesAsync(sc, 3)
	sess.handleRequest(sv1Request{
		ID:     1,
		Method: "mining.authorize",
		Params: json.RawMessage(`["bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit","x"]`),
	})
	msgs := <-authCh
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages on authorize, got %d", len(msgs))
	}
	var job1 *sv1Job
	for _, j := range sess.jobs {
		job1 = j
	}
	if job1 == nil || job1.diff != 0.00001 {
		t.Fatalf("expected job1 diff 0.00001, got %+v", job1)
	}

	// Simulate VarDiff ramp-up from 0.001 -> 5.0 (sets prevDiff grace, sends set_difficulty + non-clean notify)
	vdCh := readMessagesAsync(sc, 2)
	sess.mu.Lock()
	sess.lastVarDiffAt = time.Now().UTC().Add(-180 * time.Second) // beta.4: diff < 0.1 uses the gentle ESP32 profile (120 s cooldown)
	sess.sharesSinceVD = 20000 // forces large diff step-up
	sess.mu.Unlock()
	sess.maybeAdjustVarDiff()
	vdMsgs := <-vdCh
	if len(vdMsgs) != 2 {
		t.Fatalf("expected set_difficulty + notify on VarDiff step-up, got %d msgs", len(vdMsgs))
	}
	if vdMsgs[0]["method"] != "mining.set_difficulty" || vdMsgs[1]["method"] != "mining.notify" {
		t.Fatalf("unexpected VarDiff messages: %+v", vdMsgs)
	}
	if sess.currentDiff <= 0.0001 {
		t.Fatalf("expected currentDiff to increase, got %f", sess.currentDiff)
	}

	// Submit an in-flight share for OLD job1 with diff between 0.001 and currentDiff
	en2Hex, ntimeHex, nonceHex, d := mineShare(t, job1, sess.extranonce1, 0, 0, 0.00001, sess.currentDiff*0.5)
	subCh := readMessagesAsync(sc, 1)
	params, _ := json.Marshal([]string{"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit", job1.id, en2Hex, ntimeHex, nonceHex})
	sess.handleRequest(sv1Request{ID: 2, Method: "mining.submit", Params: params})
	subMsgs := <-subCh
	if res, ok := subMsgs[0]["result"].(bool); !ok || !res {
		t.Fatalf("expected in-flight share (diff=%f, job1.diff=%f, currentDiff=%f) to be ACCEPTED, got: %+v", d, job1.diff, sess.currentDiff, subMsgs[0])
	}
}

func TestSV1VarDiffNewJobEnforcesNewDiff(t *testing.T) {
	sess, _, sc := newTestSV1Session(t, 0.00001)

	authCh := readMessagesAsync(sc, 3)
	sess.handleRequest(sv1Request{
		ID:     1,
		Method: "mining.authorize",
		Params: json.RawMessage(`["bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit","x"]`),
	})
	<-authCh
	var job1ID string
	for id := range sess.jobs {
		job1ID = id
	}

	// Step up to 0.05 and push job2
	vdCh := readMessagesAsync(sc, 2)
	sess.mu.Lock()
	sess.currentDiff = 0.0005
	sess.prevDiff = 0.00001
	sess.prevDiffUntil = time.Now().UTC().Add(-1 * time.Second) // grace window expired
	sess.mu.Unlock()
	sess.sendDifficulty(0.0005)
	tpl, _, _, _ := sess.engine.TemplateState()
	sess.pushJob(tpl, false)
	<-vdCh

	var job2 *sv1Job
	for id, j := range sess.jobs {
		if id != job1ID {
			job2 = j
		}
	}
	if job2 == nil || job2.diff != 0.0005 {
		t.Fatalf("expected job2 diff 0.0005, got %+v", job2)
	}

	// 1) Low share (diff < 0.05) on job2 must be REJECTED
	en2Hex, ntimeHex, nonceHex, _ := mineShare(t, job2, sess.extranonce1, 0, 0, 0.00001, 0.0002)
	rejCh := readMessagesAsync(sc, 1)
	pLow, _ := json.Marshal([]string{"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit", job2.id, en2Hex, ntimeHex, nonceHex})
	sess.handleRequest(sv1Request{ID: 3, Method: "mining.submit", Params: pLow})
	rejMsgs := <-rejCh
	if res, _ := rejMsgs[0]["result"].(bool); res {
		t.Fatalf("expected low-diff share on job2 to be REJECTED, got accepted: %+v", rejMsgs[0])
	}

	// 2) Valid share (diff >= 0.05) on job2 must be ACCEPTED
	en2Hex2, ntimeHex2, nonceHex2, _ := mineShare(t, job2, sess.extranonce1, 0, 0, 0.0005, 0)
	accCh := readMessagesAsync(sc, 1)
	pHigh, _ := json.Marshal([]string{"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit", job2.id, en2Hex2, ntimeHex2, nonceHex2})
	sess.handleRequest(sv1Request{ID: 4, Method: "mining.submit", Params: pHigh})
	accMsgs := <-accCh
	if res, _ := accMsgs[0]["result"].(bool); !res {
		t.Fatalf("expected valid share on job2 to be ACCEPTED, got: %+v", accMsgs[0])
	}
}

func TestSV1VersionRollingConfigureAndSubmit(t *testing.T) {
	sess, _, sc := newTestSV1Session(t, 0.00001)

	// Configure with narrower mask 0x00ff0000 -> intersected with 0x1fffe000 = 0x00ff0000
	cfgCh := readMessagesAsync(sc, 1)
	sess.handleRequest(sv1Request{
		ID:     1,
		Method: "mining.configure",
		Params: json.RawMessage(`[["version-rolling"],{"version-rolling.mask":"00ff0000","version-rolling.min-bit-count":2}]`),
	})
	cfgMsgs := <-cfgCh
	resMap, ok := cfgMsgs[0]["result"].(map[string]any)
	if !ok || resMap["version-rolling"] != true || resMap["version-rolling.mask"] != "00ff0000" {
		t.Fatalf("unexpected configure response: %+v", cfgMsgs[0])
	}

	authCh := readMessagesAsync(sc, 3)
	sess.handleRequest(sv1Request{
		ID:     2,
		Method: "mining.authorize",
		Params: json.RawMessage(`["bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit","x"]`),
	})
	<-authCh
	var job *sv1Job
	for _, j := range sess.jobs {
		job = j
	}

	// Mine share using rolled version bits (0x00420000), submitted WITHOUT leading zeros ("420000")
	rolledBits := uint32(0x00420000)
	en2Hex, ntimeHex, nonceHex, _ := mineShare(t, job, sess.extranonce1, rolledBits, 0x00ff0000, 0.00001, 0)
	subCh := readMessagesAsync(sc, 1)
	params, _ := json.Marshal([]string{"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Tabit", job.id, en2Hex, ntimeHex, nonceHex, "420000"})
	sess.handleRequest(sv1Request{ID: 3, Method: "mining.submit", Params: params})
	subMsgs := <-subCh
	if res, _ := subMsgs[0]["result"].(bool); !res {
		t.Fatalf("expected version-rolling share to be ACCEPTED, got: %+v", subMsgs[0])
	}
}

func TestSV1VarDiffStepUpCreditsFullJobDiffForHashrate(t *testing.T) {
	sess, _, sc := newTestSV1Session(t, 0.00001)

	authCh := readMessagesAsync(sc, 3)
	sess.handleRequest(sv1Request{
		ID:     1,
		Method: "mining.authorize",
		Params: json.RawMessage(`["bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Alnitak","x"]`),
	})
	<-authCh

	var job1ID string
	for id := range sess.jobs {
		job1ID = id
	}

	// Simulate VarDiff stepping up 4x (0.00005 -> 0.0002) with active 60s prevDiff grace window
	vdCh := readMessagesAsync(sc, 2)
	sess.mu.Lock()
	sess.prevDiff = 0.00005
	sess.prevDiffUntil = time.Now().UTC().Add(60 * time.Second)
	sess.currentDiff = 0.0002
	sess.connectedAt = time.Now().UTC().Add(-100 * time.Second)
	sess.mu.Unlock()
	sess.sendDifficulty(0.0002)
	tpl, _, _, _ := sess.engine.TemplateState()
	sess.pushJob(tpl, false)
	<-vdCh

	var job2 *sv1Job
	for id, j := range sess.jobs {
		if id != job1ID {
			job2 = j
		}
	}
	if job2 == nil || job2.diff != 0.0002 {
		t.Fatalf("expected job2 diff 0.0002, got %+v", job2)
	}

	// 1) Share meeting full job2.diff (0.0002) during grace window MUST credit 0.0002 (NOT prevDiff 0.00005)!
	en2High, ntimeHigh, nonceHigh, _ := mineShare(t, job2, sess.extranonce1, 0, 0, 0.0002, 0)
	ch1 := readMessagesAsync(sc, 1)
	p1, _ := json.Marshal([]string{"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Alnitak", job2.id, en2High, ntimeHigh, nonceHigh})
	sess.handleRequest(sv1Request{ID: 2, Method: "mining.submit", Params: p1})
	m1 := <-ch1
	if res, _ := m1[0]["result"].(bool); !res {
		t.Fatalf("expected high share to be ACCEPTED, got: %+v", m1[0])
	}

	sess.mu.Lock()
	if len(sess.recentShares) != 1 || sess.recentShares[0].diff != 0.0002 {
		got := sess.recentShares
		sess.mu.Unlock()
		t.Fatalf("expected credited diff 0.0002 for high share during grace window, got %+v", got)
	}
	sess.mu.Unlock()

	snapAfterHigh := sess.snapshot(time.Now().UTC())
	expectedHPS := (0.0002 * 4294967296.0) / 100.0
	if snapAfterHigh.HashrateHPS < expectedHPS*0.85 {
		t.Fatalf("expected snapshot hashrate ~%.1f H/s (full jobDiff), got %.1f H/s", expectedHPS, snapAfterHigh.HashrateHPS)
	}

	// 2) In-flight share meeting prevDiff (0.00005) but < job2.diff (0.0002) MUST still be ACCEPTED and credited at prevDiff
	en2Low, ntimeLow, nonceLow, _ := mineShare(t, job2, sess.extranonce1, 0, 0, 0.00005, 0.00018)
	ch2 := readMessagesAsync(sc, 1)
	p2, _ := json.Marshal([]string{"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q.Alnitak", job2.id, en2Low, ntimeLow, nonceLow})
	sess.handleRequest(sv1Request{ID: 3, Method: "mining.submit", Params: p2})
	m2 := <-ch2
	if res, _ := m2[0]["result"].(bool); !res {
		t.Fatalf("expected in-flight prevDiff share to be ACCEPTED, got: %+v", m2[0])
	}

	sess.mu.Lock()
	if len(sess.recentShares) != 2 || sess.recentShares[1].diff != 0.00005 {
		got := sess.recentShares
		sess.mu.Unlock()
		t.Fatalf("expected credited diff 0.00005 for in-flight lower-diff share, got %+v", got)
	}
	sess.mu.Unlock()
}
