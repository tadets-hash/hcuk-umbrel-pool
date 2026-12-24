package stratum

import (
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func TestActiveMinersDeterministicSort(t *testing.T) {
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	eng, err := NewPoolEngine(config.LoadFromEnv(), db, nil)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	now := time.Now().UTC()
	names := []string{"Tabit", "alnilam", "Castor", "Alnitak", "CYD01"}
	eng.mu.Lock()
	for i, w := range names {
		id := w + "-id"
		eng.sessions[id] = &sv1Session{
			id:          id,
			engine:      eng,
			worker:      w,
			address:     "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
			portSpec:    PortSpec{Name: "Orbit"},
			authorized:  true,
			connectedAt: now.Add(-time.Duration(i+1) * time.Minute),
			lastShareAt: now,
		}
	}
	eng.mu.Unlock()

	want := []string{"alnilam", "Alnitak", "Castor", "CYD01", "Tabit"}
	for run := 0; run < 20; run++ {
		got := eng.ActiveMiners("all")
		if len(got) != len(want) {
			t.Fatalf("len=%d want %d", len(got), len(want))
		}
		for i := range want {
			if got[i].Worker != want[i] {
				t.Fatalf("run %d idx %d: got %q want %q", run, i, got[i].Worker, want[i])
			}
		}
	}
}

func TestPrepareTemplateAndSwitchTelemetry(t *testing.T) {
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	eng, err := NewPoolEngine(config.LoadFromEnv(), db, nil)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	tpl := &bitcoin.BlockTemplate{
		Version:           0x20000000,
		PreviousBlockHash: "0000000000000000000123456789abcdef0123456789abcdef0123456789abcd",
		CoinbaseValue:     313500000,
		Bits:              "17034219",
		Height:            981453,
		CurTime:           uint32(time.Now().Unix()),
		Transactions: []bitcoin.TemplateTx{
			{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Fee: 1000000},
		},
	}

	prep, err := eng.PrepareTemplate(tpl)
	if err != nil || prep == nil {
		t.Fatalf("PrepareTemplate failed: %v", err)
	}
	if len(prep.MerkleBranch) != 1 || len(prep.MerkleBranchHex) != 1 {
		t.Fatalf("expected 1-element merkle branch, got %d", len(prep.MerkleBranch))
	}
	if prep.TotalFeesSats != 1000000 {
		t.Fatalf("expected 1000000 fee sats, got %d", prep.TotalFeesSats)
	}

	eng.applyFetchedTemplate(tpl, "zmq", time.Now().Add(-3*time.Millisecond))
	tele := eng.SwitchTelemetry()
	if tele.WakeSource != "zmq" {
		t.Fatalf("expected wake_source=zmq, got %q", tele.WakeSource)
	}
	if tele.LastBlockHeight != 981453 {
		t.Fatalf("expected height 981453, got %d", tele.LastBlockHeight)
	}
	if len(tele.RecentSwitches) != 1 || tele.TotalSwitchMs < 0 {
		t.Fatalf("unexpected switch telemetry: %+v", tele)
	}

	// Verify reject-reason breakdown from SQLite
	_ = db.RecordShare(storage.ShareInput{
		Worker:       "Tabit",
		PortName:     "Orbit",
		Accepted:     false,
		Stale:        true,
		RejectReason: "stale-job",
	})
	_ = db.RecordShare(storage.ShareInput{
		Worker:       "Tabit",
		PortName:     "Orbit",
		Accepted:     false,
		Stale:        false,
		RejectReason: "low-difficulty-share",
	})
	reasons := db.GetRejectBreakdown("all")
	if len(reasons) != 2 {
		t.Fatalf("expected 2 reject reasons, got %+v", reasons)
	}
}
