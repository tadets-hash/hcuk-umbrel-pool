package stratum

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func makeTestBlockTemplate(height int64, prevHashHex string, curTime uint32) *bitcoin.BlockTemplate {
	return &bitcoin.BlockTemplate{
		Version:           0x20000000,
		PreviousBlockHash: prevHashHex,
		Height:            height,
		CoinbaseValue:     312500000,
		Bits:              "1d00ffff", // diff-1 block target so normal shares don't trigger SubmitBlock
		CurTime:           curTime,
	}
}

// TestBeta15SV1RetiredJobsAndStalePrevBlock proves:
// 1) A retired job on the SAME prevHash is accepted and credited normally.
// 2) A retired job on a PREVIOUS block prevHash is rejected as stale-previous-block,
//    NEVER credited to the new block, and NEVER triggers block submission.
// 3) An unknown job id logs diagnostics and increments diagJobNotFound.
func TestBeta15SV1RetiredJobsAndStalePrevBlock(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	db := eng.db
	defer cleanup()

	cliConn, srvConn := net.Pipe()
	defer cliConn.Close()
	defer srvConn.Close()

	// Drain responses from server
	respCh := make(chan map[string]any, 32)
	go func() {
		sc := bufio.NewScanner(cliConn)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				respCh <- m
			}
		}
	}()

	prevHashA := "000000000000000000000000000000000000000000000000000000000000aaaa"
	prevHashB := "000000000000000000000000000000000000000000000000000000000000bbbb"
	tplA := makeTestBlockTemplate(100, prevHashA, 1700000100)
	tplB := makeTestBlockTemplate(101, prevHashB, 1700000200)

	en1 := []byte{0x01, 0x02, 0x03, 0x04}
	sess := &sv1Session{
		engine:        eng,
		conn:          srvConn,
		portSpec:      PortSpec{Name: "Orbit", Port: 4333, StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 1e9},
		id:            "test-retired",
		extranonce1:   en1,
		remoteIP:      "127.0.0.1",
		writer:        bufio.NewWriter(srvConn),
		authorized:    true,
		subscribed:    true,
		worker:        "TestRig",
		address:       "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
		currentDiff:   0.000001,
		jobs:          make(map[string]*sv1Job),
		retiredJobs:   make(map[string]*retiredJob),
		seenShares:    make(map[string]struct{}),
		connectedAt:   time.Now().UTC(),
		lastVarDiffAt: time.Now().UTC(),
	}

	// Push job 1 on block A (clean=true)
	sess.pushJob(tplA, true)
	<-respCh // notify 1
	var job1ID string
	var job1 *sv1Job
	sess.mu.Lock()
	for id, j := range sess.jobs {
		job1ID = id
		job1 = j
	}
	sess.mu.Unlock()

	// Push job 2 on SAME block A with easy block target (207fffff) so when we later advance to block B,
	// submitting a block-solving nonce for job2 proves submitFoundBlock is NEVER called on previous-block retired jobs!
	tplAEasy := makeTestBlockTemplate(100, prevHashA, 1700000105)
	tplAEasy.Bits = "207fffff"
	sess.pushJob(tplAEasy, true)
	<-respCh // notify 2

	// Find a valid nonce for job1
	en2 := []byte{0x00, 0x00, 0x00, 0x01}
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job1.coinb1, en1, en2, job1.coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job1.merkleBranch)
	var validNonce uint32
	found := false
	target := bitcoin.DifficultyToTarget(0.000001)
	for n := uint32(0); n < 100000; n++ {
		hdr := bitcoin.BuildBlockHeader(job1.template.Version, job1.prevHashInternal, merkleRoot, job1.template.CurTime, job1.nbits, n)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(target) <= 0 {
			validNonce = n
			found = true
			break
		}
	}
	if !found {
		t.Fatal("could not find nonce for job1")
	}

	// 1) Submit retired job1 while still on block A -> MUST BE ACCEPTED
	submitParams, _ := json.Marshal([]string{
		"bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4.TestRig",
		job1ID,
		hex.EncodeToString(en2),
		fmt.Sprintf("%08x", job1.template.CurTime),
		fmt.Sprintf("%08x", validNonce),
	})
	sess.handleSubmit(sv1Request{ID: 1, Method: "mining.submit", Params: submitParams})
	res1 := <-respCh
	if res1["result"] != true {
		t.Fatalf("expected retired same-prevhash job to be accepted, got %+v", res1)
	}
	if sess.accepted != 1 {
		t.Fatalf("expected accepted=1, got %d", sess.accepted)
	}

	// 2) Now advance to NEW block B (clean=true) -> job2 (and job1) are on previous block prevHashA!
	var job2ID string
	var job2 *sv1Job
	sess.mu.Lock()
	for id, j := range sess.jobs {
		job2ID = id
		job2 = j
	}
	sess.mu.Unlock()
	sess.pushJob(tplB, true)
	<-respCh // notify 3 (block B)

	// Submit a share for job2 (which is from previous block A) -> MUST BE STALE (stale-previous-block), NOT ACCEPTED!
	en2b := []byte{0x00, 0x00, 0x00, 0x02}
	cbNonWit2 := bitcoin.AssembleCoinbaseNonWitness(job2.coinb1, en1, en2b, job2.coinb2)
	cbTxid2 := bitcoin.DoubleSHA256(cbNonWit2)
	merkleRoot2 := bitcoin.ComputeMerkleRoot(cbTxid2, job2.merkleBranch)
	var prevBlockNonce uint32
	for n := uint32(0); n < 100000; n++ {
		hdr := bitcoin.BuildBlockHeader(job2.template.Version, job2.prevHashInternal, merkleRoot2, job2.template.CurTime, job2.nbits, n)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(bitcoin.CompactToBig(job2.nbits)) <= 0 {
			prevBlockNonce = n
			break
		}
	}
	submitParams2, _ := json.Marshal([]string{
		"bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4.TestRig",
		job2ID,
		hex.EncodeToString(en2b),
		fmt.Sprintf("%08x", job2.template.CurTime),
		fmt.Sprintf("%08x", prevBlockNonce),
	})
	sess.handleSubmit(sv1Request{ID: 2, Method: "mining.submit", Params: submitParams2})
	res2 := <-respCh
	if res2["result"] != false {
		t.Fatalf("expected previous-block retired job to be REJECTED as stale, got %+v", res2)
	}
	if sess.accepted != 1 || sess.stale != 1 {
		t.Fatalf("previous-block share must NEVER be credited: accepted=%d stale=%d", sess.accepted, sess.stale)
	}
	if eng.Diagnostics().StalePreviousBlock != 1 {
		t.Fatalf("expected StalePreviousBlock=1, got %d", eng.Diagnostics().StalePreviousBlock)
	}
	if blocks := db.ListBlocks(0, 0); len(blocks) != 0 {
		t.Fatalf("previous-block share must NEVER record a found block, got %d blocks", len(blocks))
	}

	// 3) Submit totally unknown job id -> increments JobNotFound diagnostic
	submitParams3, _ := json.Marshal([]string{
		"bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4.TestRig",
		"deadbeef",
		hex.EncodeToString(en2b),
		fmt.Sprintf("%08x", tplB.CurTime),
		"00000001",
	})
	sess.handleSubmit(sv1Request{ID: 3, Method: "mining.submit", Params: submitParams3})
	res3 := <-respCh
	if res3["result"] != false {
		t.Fatalf("expected unknown job to be rejected, got %+v", res3)
	}
	if eng.Diagnostics().JobNotFound != 1 {
		t.Fatalf("expected JobNotFound=1, got %d", eng.Diagnostics().JobNotFound)
	}
}

// TestBeta15SV1NotifyOrderingAndWriteFailure proves:
// 1) Concurrent pushPreparedJob calls serialize store+send so notifies arrive in exact stored order.
// 2) A write failure on notify closes the session, increments NotifyWriteFailures, and sets disconnectReason.
func TestBeta15SV1NotifyOrderingAndWriteFailure(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	cliConn, srvConn := net.Pipe()
	defer cliConn.Close()
	defer srvConn.Close()

	notifyCh := make(chan string, 16)
	doneRead := make(chan struct{})
	go func() {
		defer close(doneRead)
		sc := bufio.NewScanner(cliConn)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil && m["method"] == "mining.notify" {
				params := m["params"].([]any)
				notifyCh <- params[0].(string)
			}
		}
	}()

	tpl := makeTestBlockTemplate(200, "000000000000000000000000000000000000000000000000000000000000cccc", 1700000300)
	sess := &sv1Session{
		engine:        eng,
		conn:          srvConn,
		portSpec:      PortSpec{Name: "Orbit", Port: 4333, StartDiff: 1, MinDiff: 1, MaxDiff: 1e9},
		id:            "test-order",
		extranonce1:   []byte{0x11, 0x22, 0x33, 0x44},
		remoteIP:      "127.0.0.1",
		writer:        bufio.NewWriter(srvConn),
		authorized:    true,
		subscribed:    true,
		worker:        "OrderRig",
		address:       "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
		currentDiff:   1,
		jobs:          make(map[string]*sv1Job),
		retiredJobs:   make(map[string]*retiredJob),
		seenShares:    make(map[string]struct{}),
		connectedAt:   time.Now().UTC(),
		lastVarDiffAt: time.Now().UTC(),
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		clean := i%3 == 0
		go func(c bool) {
			defer wg.Done()
			sess.pushJob(tpl, c)
		}(clean)
	}
	wg.Wait()

	// Collect all 8 notifies in wire order
	var notifies []string
	for i := 0; i < 8; i++ {
		select {
		case id := <-notifyCh:
			notifies = append(notifies, id)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for notify %d", i+1)
		}
	}
	lastID := notifies[len(notifies)-1]

	sess.mu.Lock()
	_, inActive := sess.jobs[lastID]
	sess.mu.Unlock()
	if !inActive {
		t.Fatalf("last announced job %s missing from active jobs map (store/send ordering violation)", lastID)
	}

	// Now close client side to force a write failure on next notify
	_ = cliConn.Close()
	<-doneRead
	sess.pushJob(tpl, false)

	if eng.Diagnostics().NotifyWriteFailures < 1 {
		t.Fatalf("expected NotifyWriteFailures >= 1 after closed peer write, got %d", eng.Diagnostics().NotifyWriteFailures)
	}
	sess.mu.Lock()
	reason := sess.disconnectReason
	sess.mu.Unlock()
	if reason == "" {
		t.Fatal("expected disconnectReason to be set on notify write failure")
	}
}

// TestBeta15SV2GraceSurvivesCleanAndPushesJobAfterSetTarget proves:
// 1) SV2 maybeAdjustVarDiff pushes a fresh active job right after SetTarget.
// 2) SV2 prevDiff grace survives a clean=true new-block job.
// 3) Grace clears once the first share meeting the new target arrives.
func TestBeta15SV2GraceSurvivesCleanAndPushesJobAfterSetTarget(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	tpl := makeTestBlockTemplate(300, "000000000000000000000000000000000000000000000000000000000000dddd", 1700000400)
	eng.mu.Lock()
	eng.template = tpl
	eng.mu.Unlock()

	cliNet, srvNet := net.Pipe()
	defer cliNet.Close()
	defer srvNet.Close()

	type frame struct {
		msgType uint8
		payload []byte
	}
	frameCh := make(chan frame, 16)
	go func() {
		for {
			mt, p, err := readSV2Frame(cliNet)
			if err != nil {
				return
			}
			frameCh <- frame{mt, p}
		}
	}()

	sess := &sv2Session{
		engine:        eng,
		conn:          srvNet,
		portSpec:      PortSpec{Name: "SV2", Port: 4336, Protocol: "SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 1e9},
		id:            "sv2-grace-test",
		channelID:     1,
		extranonce1:   []byte{0xaa, 0xbb, 0xcc, 0xdd},
		remoteIP:      "127.0.0.1",
		authorized:    true,
		worker:        "SV2GraceRig",
		address:       "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
		currentDiff:   0.000001,
		jobs:          make(map[uint32]*sv1Job),
		retiredJobs:   make(map[uint32]*retiredJob),
		seenShares:    make(map[string]struct{}),
		connectedAt:   time.Now().UTC().Add(-2 * time.Minute),
		lastVarDiffAt: time.Now().UTC().Add(-40 * time.Second),
		sharesSinceVD: 20, // fast shares -> triggers step-up
	}

	sess.maybeAdjustVarDiff()
	f1 := <-frameCh
	f2 := <-frameCh
	if f1.msgType != SV2MsgSetTarget {
		t.Fatalf("expected SetTarget (0x21) first, got 0x%02x", f1.msgType)
	}
	if f2.msgType != SV2MsgNewMiningJob {
		t.Fatalf("expected fresh NewMiningJob (0x15) right after SetTarget, got 0x%02x", f2.msgType)
	}

	// Now push a clean=true new-block job -> prevDiff grace MUST survive
	sess.pushJob(tpl, true)
	<-frameCh // NewMiningJob
	<-frameCh // SetNewPrevHash

	sess.mu.Lock()
	if sess.prevDiff <= 0 || sess.prevDiffUntil.IsZero() {
		t.Fatalf("expected prevDiff grace to survive clean job, got prevDiff=%v until=%v", sess.prevDiff, sess.prevDiffUntil)
	}
	newDiff := sess.currentDiff
	var jobID uint32
	var job *sv1Job
	for id, j := range sess.jobs {
		jobID = id
		job = j
	}
	sess.mu.Unlock()

	// Find a share meeting the NEW target -> submitting it must succeed AND clear prevDiff grace
	en2 := make([]byte, bitcoin.Extranonce2Size)
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(job.coinb1, sess.extranonce1, en2, job.coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, job.merkleBranch)
	newTarget := bitcoin.DifficultyToTarget(newDiff)
	var goodNonce uint32
	found := false
	for n := uint32(0); n < 200000; n++ {
		hdr := bitcoin.BuildBlockHeader(job.template.Version, job.prevHashInternal, merkleRoot, job.template.CurTime, job.nbits, n)
		if bitcoin.HashToBig(bitcoin.DoubleSHA256(hdr[:])).Cmp(newTarget) <= 0 {
			goodNonce = n
			found = true
			break
		}
	}
	if !found {
		t.Fatal("failed to find nonce meeting newDiff")
	}

	pld := make([]byte, 24)
	binary.LittleEndian.PutUint32(pld[0:4], sess.channelID)
	binary.LittleEndian.PutUint32(pld[4:8], 1)
	binary.LittleEndian.PutUint32(pld[8:12], jobID)
	binary.LittleEndian.PutUint32(pld[12:16], goodNonce)
	binary.LittleEndian.PutUint32(pld[16:20], job.template.CurTime)
	binary.LittleEndian.PutUint32(pld[20:24], job.template.Version)
	sess.handleSubmitShare(pld, false)
	resp := <-frameCh
	if resp.msgType != SV2MsgSubmitSharesSuccess {
		t.Fatalf("expected SubmitSharesSuccess, got 0x%02x", resp.msgType)
	}
	sess.mu.Lock()
	if sess.prevDiff != 0 || !sess.prevDiffUntil.IsZero() {
		t.Fatalf("expected grace to clear after first share at new target, got prevDiff=%v", sess.prevDiff)
	}
	sess.mu.Unlock()
}

// TestBeta15ConnectionEventsReasonAndHistory verifies connection events store reasons and return >20 events.
func TestBeta15ConnectionEventsReasonAndHistory(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	db := eng.db
	defer cleanup()

	for i := 0; i < 35; i++ {
		db.RecordConnectionEvent(storage.ConnectionEvent{
			Worker:   "Procyon",
			Address:  "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
			PortName: "Supernova",
			Event:    "disconnected",
			RemoteIP: "192.168.50.99",
			Reason:   fmt.Sprintf("write-error: i/o timeout #%d", i),
		})
	}
	evs := db.ListConnectionEvents(200)
	if len(evs) != 35 {
		t.Fatalf("expected 35 connection events, got %d", len(evs))
	}
	if evs[0].Reason == "" {
		t.Fatal("expected disconnect reason to be stored and returned")
	}
}
