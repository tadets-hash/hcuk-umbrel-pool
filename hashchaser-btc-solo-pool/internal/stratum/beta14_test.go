package stratum

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func TestBeta14IsLikelySV1Prefix(t *testing.T) {
	if !isLikelySV1Prefix([]byte(`{"id":`)) {
		t.Fatal("expected JSON-RPC prefix to be detected as SV1")
	}
	if !isLikelySV1Prefix([]byte(`{ "id"`)) {
		t.Fatal("expected JSON-RPC prefix with space to be detected as SV1")
	}
	if isLikelySV1Prefix([]byte{0x00, 0x00, 0x00, 0x0c, 0x00, 0x00}) {
		t.Fatal("expected plaintext SV2 frame not to be detected as SV1")
	}
	// Binary Noise NX handshake whose first byte happens to be '{' (0x7b)
	if isLikelySV1Prefix([]byte{0x7b, 0x00, 0xff, 0x12, 0x99, 0x01}) {
		t.Fatal("expected binary Noise NX payload starting with 0x7b not to be detected as SV1")
	}
	if isLikelySV1Prefix(nil) {
		t.Fatal("expected empty slice not to be detected as SV1")
	}
}

// TestBeta14DualProtocolFamilyAndSupernova verifies that a single port listener
// accepts both SV1 (JSON-RPC) and SV2 (Noise NX) connections, preserving the port's
// exact PortSpec (including Trusted Family coinbase outputs on :4337 and high-diff
// Supernova settings on :4335).
func TestBeta14DualProtocolFamilyAndSupernova(t *testing.T) {
	eng, tpl, cleanup := newTestSV2Engine(t)
	defer cleanup()

	// Configure Family (:4337) in PROP mode with a second member having shares
	settings := eng.Settings()
	settings.FamilyMode = "prop"
	settings.FamilyFeePct = 0
	eng.mu.Lock()
	eng.settings = settings
	eng.mu.Unlock()

	addrA := "bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q"
	addrB := "bc1pl45d55p3jpfmqtynj5ksmmw5j6ma9pvd290c9sefvh4paydncxdq623fme"

	// Seed existing Family shares for both members so PROP coinbase splits across 2 outputs
	_ = eng.db.RecordShare(storage.ShareInput{
		Time: time.Now().UTC(), Worker: "RigA", Address: addrA, PortName: "Family",
		AssignedDiff: 100, ShareDiff: 100, Accepted: true, FamilyPool: true,
	})
	_ = eng.db.RecordShare(storage.ShareInput{
		Time: time.Now().UTC(), Worker: "RigB", Address: addrB, PortName: "Family",
		AssignedDiff: 100, ShareDiff: 100, Accepted: true, FamilyPool: true,
	})

	famSpec := PortSpec{Name: "Family", Port: 4337, Protocol: "SV1+SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 1e12, IsFamily: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1) SV1 client routed through dispatchConn on Family :4337
	sv1Cli, sv1Srv := net.Pipe()
	defer sv1Cli.Close()
	defer sv1Srv.Close()
	go eng.dispatchConn(ctx, sv1Srv, famSpec)

	_, _ = sv1Cli.Write([]byte(`{"id":1,"method":"mining.subscribe","params":["hcukOS/2.1"]}` + "\n"))
	r1 := bufio.NewReader(sv1Cli)
	line1, err := r1.ReadBytes('\n')
	if err != nil {
		t.Fatalf("SV1 subscribe read failed: %v", err)
	}
	var subResp map[string]any
	if err := json.Unmarshal(line1, &subResp); err != nil || subResp["error"] != nil {
		t.Fatalf("unexpected SV1 subscribe response: %s (err=%v)", string(line1), err)
	}

	// 2) SV2 Noise NX Extended client routed through dispatchConn on the SAME Family :4337 spec
	authXOnly, err := DecodeSV2AuthorityPubKey(eng.SV2AuthorityPublicKey())
	if err != nil {
		t.Fatal(err)
	}
	sv2Cli, sv2Srv := net.Pipe()
	defer sv2Cli.Close()
	defer sv2Srv.Close()
	go eng.dispatchConn(ctx, sv2Srv, famSpec)

	nc, err := SV2NoiseInitiatorHandshake(sv2Cli, &authXOnly)
	if err != nil {
		t.Fatalf("SV2 Noise NX on Family port failed: %v", err)
	}
	var setupPld [12]byte
	binary.LittleEndian.PutUint16(setupPld[1:3], 2)
	binary.LittleEndian.PutUint16(setupPld[3:5], 2)
	if err := nc.WriteSV2Frame(SV2MsgSetupConnection, setupPld[:]); err != nil {
		t.Fatal(err)
	}
	if mt, _, err := nc.ReadSV2Frame(); err != nil || mt != SV2MsgSetupConnectionSuccess {
		t.Fatalf("expected SetupConnectionSuccess, got 0x%02x err=%v", mt, err)
	}

	// Open Extended channel on Family :4337
	user := addrB + ".AlnilamFam"
	var openPld []byte
	var u4 [4]byte
	binary.LittleEndian.PutUint32(u4[:], 7)
	openPld = append(openPld, u4[:]...)
	openPld = append(openPld, byte(len(user)))
	openPld = append(openPld, []byte(user)...)
	binary.LittleEndian.PutUint32(u4[:], math.Float32bits(100))
	openPld = append(openPld, u4[:]...)
	maxT := make([]byte, 32)
	for i := range maxT {
		maxT[i] = 0xff
	}
	openPld = append(openPld, maxT...)
	var u2 [2]byte
	binary.LittleEndian.PutUint16(u2[:], bitcoin.Extranonce2Size)
	openPld = append(openPld, u2[:]...)
	if err := nc.WriteSV2Frame(SV2MsgOpenExtendedMiningChannel, openPld); err != nil {
		t.Fatal(err)
	}
	if mt, _, err := nc.ReadSV2Frame(); err != nil || mt != SV2MsgOpenExtendedMiningChannelOk {
		t.Fatalf("expected OpenExtendedMiningChannelOk, got 0x%02x err=%v", mt, err)
	}
	// Read NewExtendedMiningJob + SetNewPrevHash
	if mt, _, err := nc.ReadSV2Frame(); err != nil || mt != SV2MsgNewExtendedMiningJob {
		t.Fatalf("expected NewExtendedMiningJob, got 0x%02x err=%v", mt, err)
	}
	if mt, _, err := nc.ReadSV2Frame(); err != nil || mt != SV2MsgSetNewPrevHash {
		t.Fatalf("expected SetNewPrevHash, got 0x%02x err=%v", mt, err)
	}

	// Verify the SV2 session inherited Family PortSpec and built PROP multi-output coinbase!
	eng.mu.RLock()
	var famSV2 *sv2Session
	for _, s := range eng.sv2Sess {
		if s.portSpec.Name == "Family" {
			famSV2 = s
		}
	}
	eng.mu.RUnlock()
	if famSV2 == nil {
		t.Fatal("expected SV2 session registered on Family port")
	}
	famSV2.mu.Lock()
	var gotJob *sv1Job
	for _, j := range famSV2.jobs {
		gotJob = j
	}
	famSV2.mu.Unlock()
	if gotJob == nil {
		t.Fatal("expected SV2 Family session to have an active job")
	}
	if gotJob.poolMode != "prop" {
		t.Fatalf("expected Family SV2 job poolMode=prop, got %q", gotJob.poolMode)
	}
	if len(gotJob.outputs) != 2 {
		t.Fatalf("expected Family SV2 PROP coinbase to have 2 member outputs, got %d", len(gotJob.outputs))
	}

	// 3) SV2 connection routed through dispatchConn on Supernova :4335 inherits Supernova diff tier
	novaSpec := PortSpec{Name: "Supernova", Port: 4335, Protocol: "SV1+SV2", StartDiff: 65536, MinDiff: 1024, MaxDiff: 1e12}
	nCli, nSrv := net.Pipe()
	defer nCli.Close()
	defer nSrv.Close()
	go eng.dispatchConn(ctx, nSrv, novaSpec)

	nc2, err := SV2NoiseInitiatorHandshake(nCli, &authXOnly)
	if err != nil {
		t.Fatalf("SV2 Noise NX on Supernova port failed: %v", err)
	}
	if err := nc2.WriteSV2Frame(SV2MsgSetupConnection, setupPld[:]); err != nil {
		t.Fatal(err)
	}
	if mt, _, err := nc2.ReadSV2Frame(); err != nil || mt != SV2MsgSetupConnectionSuccess {
		t.Fatalf("expected SetupConnectionSuccess on Supernova, got 0x%02x err=%v", mt, err)
	}
	// Open Standard channel with 0 nominal_hash_rate -> should inherit Supernova StartDiff=65536
	var openStd []byte
	binary.LittleEndian.PutUint32(u4[:], 9)
	openStd = append(openStd, u4[:]...)
	novaUser := addrA + ".NovaSV2"
	openStd = append(openStd, byte(len(novaUser)))
	openStd = append(openStd, []byte(novaUser)...)
	binary.LittleEndian.PutUint32(u4[:], 0) // nominal_hash_rate = 0
	openStd = append(openStd, u4[:]...)
	openStd = append(openStd, maxT...)
	if err := nc2.WriteSV2Frame(SV2MsgOpenStandardMiningChannel, openStd); err != nil {
		t.Fatal(err)
	}
	if mt, _, err := nc2.ReadSV2Frame(); err != nil || mt != SV2MsgOpenStandardMiningChannelOk {
		t.Fatalf("expected OpenStandardMiningChannelOk on Supernova, got 0x%02x err=%v", mt, err)
	}
	_, _, _ = nc2.ReadSV2Frame() // NewMiningJob
	_, _, _ = nc2.ReadSV2Frame() // SetNewPrevHash

	eng.mu.RLock()
	var novaSV2 *sv2Session
	for _, s := range eng.sv2Sess {
		if s.portSpec.Name == "Supernova" {
			novaSV2 = s
		}
	}
	eng.mu.RUnlock()
	if novaSV2 == nil {
		t.Fatal("expected SV2 session registered on Supernova port")
	}
	novaSV2.mu.Lock()
	gotDiff := novaSV2.currentDiff
	novaSV2.mu.Unlock()
	if gotDiff != 65536 {
		t.Fatalf("expected Supernova SV2 StartDiff=65536, got %.1f", gotDiff)
	}
	_ = tpl
}

// TestBeta14SV2GraceWindowLivePulseAndRejectReason verifies:
// - SV2 SetTarget previous-target grace window accepts in-flight shares and clears on expiry/clean job
// - SV2 accepted shares emit a Cosmos LiveEvent{Type: "share"}
// - SV2 rejected shares populate last_reject_reason in ListClients() with unified "difficulty-too-low"
func TestBeta14SV2GraceWindowLivePulseAndRejectReason(t *testing.T) {
	eng, tpl, cleanup := newTestSV2Engine(t)
	defer cleanup()

	evCh := eng.SubscribeEvents()
	defer eng.UnsubscribeEvents(evCh)

	cliNet, srvNet := net.Pipe()
	defer cliNet.Close()
	defer srvNet.Close()

	spec := PortSpec{Name: "SV2", Port: 4336, Protocol: "SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 1e12}
	sess := &sv2Session{
		engine:        eng,
		conn:          srvNet,
		portSpec:      spec,
		id:            "sv2-grace-test",
		channelID:     1,
		extranonce1:   []byte{0x01, 0x02, 0x03, 0x04},
		remoteIP:      "192.168.50.104",
		authorized:    true,
		worker:        "Alnitak",
		address:       "bc1pl45d55p3jpfmqtynj5ksmmw5j6ma9pvd290c9sefvh4paydncxdq623fme",
		userAgent:     "hcukOS/2.1",
		currentDiff:   0.000001,
		jobs:          make(map[uint32]*sv1Job),
		seenShares:    make(map[string]struct{}),
		connectedAt:   time.Now().UTC().Add(-2 * time.Minute),
		lastVarDiffAt: time.Now().UTC().Add(-2 * time.Minute),
	}
	eng.mu.Lock()
	eng.sv2Sess[sess.id] = sess
	eng.mu.Unlock()

	// Drain server frames on client pipe
	msgCh := make(chan uint8, 16)
	go func() {
		for {
			mt, _, err := readSV2Frame(cliNet)
			if err != nil {
				return
			}
			msgCh <- mt
		}
	}()

	sess.pushJob(tpl, true)
	<-msgCh // NewMiningJob
	<-msgCh // SetNewPrevHash

	sess.mu.Lock()
	var jobID uint32
	var job *sv1Job
	for id, j := range sess.jobs {
		jobID = id
		job = j
	}
	// Simulate an upward SetTarget bump: currentDiff is impossibly high (1e6),
	// while prevDiff is easy (0.000001) within a 45s grace window.
	sess.prevDiff = 0.000001
	sess.prevDiffUntil = time.Now().UTC().Add(45 * time.Second)
	sess.currentDiff = 1e6
	sess.mu.Unlock()

	// Find a real nonce that meets prevDiff=0.000001 but fails currentDiff=1e6
	en2 := make([]byte, bitcoin.Extranonce2Size)
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job.coinb1, sess.extranonce1, en2, job.coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job.merkleBranch)
	prevTarget := bitcoin.DifficultyToTarget(0.000001)
	curTarget := bitcoin.DifficultyToTarget(1e6)
	var graceNonce uint32
	foundNonce := false
	for n := uint32(1); n < 500000; n++ {
		hdr := bitcoin.BuildBlockHeader(tpl.Version, job.prevHashInternal, merkleRoot, tpl.CurTime, job.nbits, n)
		hb := bitcoin.HashToBig(bitcoin.DoubleSHA256(hdr[:]))
		if hb.Cmp(prevTarget) <= 0 && hb.Cmp(curTarget) > 0 {
			graceNonce = n
			foundNonce = true
			break
		}
	}
	if !foundNonce {
		t.Fatal("failed to find valid test nonce for prevDiff")
	}

	// Submit a share at graceNonce: fails currentDiff=1e6, meets prevDiff=0.000001 -> MUST BE ACCEPTED!
	var submit [24]byte
	binary.LittleEndian.PutUint32(submit[0:4], sess.channelID)
	binary.LittleEndian.PutUint32(submit[4:8], 1) // seq=1
	binary.LittleEndian.PutUint32(submit[8:12], jobID)
	binary.LittleEndian.PutUint32(submit[12:16], graceNonce)
	binary.LittleEndian.PutUint32(submit[16:20], tpl.CurTime)
	binary.LittleEndian.PutUint32(submit[20:24], tpl.Version)
	sess.handleSubmitShare(submit[:], false)

	select {
	case mt := <-msgCh:
		if mt != SV2MsgSubmitSharesSuccess {
			t.Fatalf("expected grace-window share to be accepted (0x1c), got 0x%02x", mt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SubmitSharesSuccess")
	}

	// Verify Cosmos live share pulse event was emitted!
	select {
	case ev := <-evCh:
		if ev.Type != "share" {
			t.Fatalf("expected LiveEvent type=share, got %q", ev.Type)
		}
		pld, _ := ev.Payload.(map[string]any)
		if pld["worker"] != "Alnitak" || pld["port"] != "SV2" {
			t.Fatalf("unexpected share event payload: %+v", pld)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected Cosmos LiveEvent share pulse on SV2 accepted share")
	}

	// Now expire the grace window and submit nonce=2 -> MUST BE REJECTED with difficulty-too-low
	// and populate last_reject_reason in ListClients()!
	sess.mu.Lock()
	sess.prevDiffUntil = time.Now().UTC().Add(-1 * time.Second)
	sess.mu.Unlock()

	binary.LittleEndian.PutUint32(submit[4:8], 2)  // seq=2
	binary.LittleEndian.PutUint32(submit[12:16], 2) // nonce=2
	sess.handleSubmitShare(submit[:], false)

	select {
	case mt := <-msgCh:
		if mt != SV2MsgSubmitSharesError {
			t.Fatalf("expected expired-grace share to be rejected (0x1d), got 0x%02x", mt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SubmitSharesError")
	}

	clients := eng.StratumClients()
	found := false
	for _, c := range clients {
		if c.ID == sess.id {
			found = true
			if c.LastReject != "difficulty-too-low" {
				t.Fatalf("expected SV2 client last_reject_reason=difficulty-too-low, got %q", c.LastReject)
			}
			if c.Rejected != 1 || c.Accepted != 1 {
				t.Fatalf("expected accepted=1 rejected=1, got accepted=%d rejected=%d", c.Accepted, c.Rejected)
			}
		}
	}
	if !found {
		t.Fatal("SV2 session missing from ListClients()")
	}

	// beta.15: Verify clean=true new-block job PRESERVES prevDiff grace window
	sess.mu.Lock()
	sess.prevDiff = 512
	sess.prevDiffUntil = time.Now().UTC().Add(90 * time.Second)
	sess.mu.Unlock()
	sess.pushJob(tpl, true)
	<-msgCh
	<-msgCh
	sess.mu.Lock()
	if sess.prevDiff != 512 || sess.prevDiffUntil.IsZero() {
		t.Fatalf("expected clean=true job to preserve prevDiff grace window in beta.15, got prevDiff=%.1f", sess.prevDiff)
	}
	sess.mu.Unlock()
}

// TestBeta14SV2VarDiffDampingAndSupernovaStepBackUp verifies:
// - SV2 VarDiff caps step factor to [0.5x, 2.0x] per adjustment (smooth convergence, no wild oscillation)
// - Supernova (:4335) SV2 idle step-down from 65536 toward MinDiff=1024 AND smooth step-back-up on fast shares
func TestBeta14SV2VarDiffDampingAndSupernovaStepBackUp(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	cliNet, srvNet := net.Pipe()
	defer cliNet.Close()
	defer srvNet.Close()

	spec := PortSpec{Name: "Supernova", Port: 4335, Protocol: "SV1+SV2", StartDiff: 65536, MinDiff: 1024, MaxDiff: 1e12}
	baseTime := time.Now().UTC().Add(-10 * time.Minute)
	sess := &sv2Session{
		engine:        eng,
		conn:          srvNet,
		portSpec:      spec,
		id:            "sv2-nova-vd",
		channelID:     2,
		extranonce1:   []byte{0x05, 0x06, 0x07, 0x08},
		authorized:    true,
		worker:        "NovaMiner",
		currentDiff:   65536,
		jobs:          make(map[uint32]*sv1Job),
		seenShares:    make(map[string]struct{}),
		connectedAt:   baseTime,
		lastVarDiffAt: baseTime,
	}

	targetsCh := make(chan int, 32)
	go func() {
		for {
			mt, _, err := readSV2Frame(cliNet)
			if err != nil {
				return
			}
			if mt == SV2MsgSetTarget {
				targetsCh <- 1
			}
		}
	}()

	// Step A: Idle step-down 65536 -> 32768 -> 16384 -> 8192 -> 4096 -> 2048 -> 1024
	tick := baseTime
	for _, want := range []float64{32768, 16384, 8192, 4096, 2048, 1024} {
		tick = tick.Add(35 * time.Second)
		if !sess.maybeIdleStepDown(tick) {
			t.Fatalf("expected SV2 idle step-down to %.0f", want)
		}
		<-targetsCh
		if sess.currentDiff != want {
			t.Fatalf("got currentDiff=%.1f, want %.1f", sess.currentDiff, want)
		}
	}

	// Step B: Fast shares arrive -> each step MUST be damped to at most 2.0x per adjustment,
	// smoothly stepping back up from 1024 -> 2048 -> 4096 -> 8192 -> ... -> 65536 -> 131072!
	prev := sess.currentDiff
	for i := 0; i < 7; i++ {
		sess.mu.Lock()
		sess.lastVarDiffAt = time.Now().UTC().Add(-35 * time.Second)
		sess.sharesSinceVD = 35 // 1s/share vs 10s target -> raw 10x, MUST be capped at 2.0x
		sess.mu.Unlock()
		sess.maybeAdjustVarDiff()
		<-targetsCh
		sess.mu.Lock()
		cur := sess.currentDiff
		pDiff := sess.prevDiff
		sess.mu.Unlock()
		if cur > prev*2.001 {
			t.Fatalf("SV2 VarDiff exceeded 2x damping cap: prev=%.1f cur=%.1f", prev, cur)
		}
		if pDiff != prev {
			t.Fatalf("expected prevDiff=%.1f after upward bump, got %.1f", prev, pDiff)
		}
		prev = cur
	}
	if prev <= 65536 {
		t.Fatalf("expected Supernova SV2 to step smoothly back up past 65536, got %.1f", prev)
	}
}
