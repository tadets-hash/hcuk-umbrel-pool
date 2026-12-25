package stratum

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func TestSupernovaIdleVarDiffStepDownAndStepUp(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	eng, err := NewPoolEngine(config.Config{Network: "mainnet"}, db, nil)
	if err != nil {
		t.Fatal(err)
	}

	cliConn, srvConn := net.Pipe()
	defer cliConn.Close()
	defer srvConn.Close()

	// Drain client reads so net.Pipe writes never block, capturing every set_difficulty value.
	diffsCh := make(chan float64, 32)
	go func() {
		sc := bufio.NewScanner(cliConn)
		for sc.Scan() {
			var msg struct {
				Method string `json:"method"`
				Params []any  `json:"params"`
			}
			if err := json.Unmarshal(sc.Bytes(), &msg); err == nil && msg.Method == "mining.set_difficulty" && len(msg.Params) == 1 {
				if d, ok := msg.Params[0].(float64); ok {
					diffsCh <- d
				}
			}
		}
	}()

	spec := PortSpec{Name: "Supernova", Port: 4335, Protocol: "SV1", StartDiff: 65536, MinDiff: 1024, MaxDiff: 1e12}
	baseTime := time.Now().UTC().Add(-10 * time.Minute)
	sess := &sv1Session{
		engine:        eng,
		conn:          srvConn,
		portSpec:      spec,
		id:            "nova-test",
		writer:        bufio.NewWriter(srvConn),
		authorized:    true,
		worker:        "NovaRig",
		userAgent:     "Antminer/S21",
		currentDiff:   spec.StartDiff,
		jobs:          make(map[string]*sv1Job),
		seenShares:    make(map[string]struct{}),
		connectedAt:   baseTime,
		lastVarDiffAt: baseTime,
	}

	// Part A: Idle step-down from 65536 -> 32768 -> 16384 -> 8192 -> 4096 -> 2048 -> 1024 (clamped)
	expectedSteps := []float64{32768, 16384, 8192, 4096, 2048, 1024}
	tick := baseTime
	for _, want := range expectedSteps {
		// 15s idle should NOT step down yet
		if sess.maybeIdleStepDown(tick.Add(15 * time.Second)) {
			t.Fatalf("unexpected step-down after only 15s idle")
		}
		// 35s idle MUST step down
		tick = tick.Add(35 * time.Second)
		if !sess.maybeIdleStepDown(tick) {
			t.Fatalf("expected step-down to %.0f at +35s idle", want)
		}
		if sess.currentDiff != want {
			t.Fatalf("got currentDiff=%.1f, want %.1f", sess.currentDiff, want)
		}
		select {
		case got := <-diffsCh:
			if got != want {
				t.Fatalf("pushed set_difficulty=%.1f, want %.1f", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for mining.set_difficulty %.0f", want)
		}
	}

	// Once at MinDiff (1024), further idle ticks must stay clamped at 1024
	if sess.maybeIdleStepDown(tick.Add(60 * time.Second)) {
		t.Fatalf("expected no further step-down once clamped at MinDiff=1024")
	}
	if sess.currentDiff != 1024 {
		t.Fatalf("expected currentDiff clamped at 1024, got %.1f", sess.currentDiff)
	}

	// Part B: Fast shares arrive -> VarDiff must step difficulty RIGHT BACK UP past 65536!
	for step := 0; step < 3; step++ {
		sess.mu.Lock()
		sess.lastVarDiffAt = time.Now().UTC().Add(-35 * time.Second)
		sess.sharesSinceVD = 35 // 1s per share vs 15s target -> ~15x step-up per adjustment
		sess.mu.Unlock()
		sess.maybeAdjustVarDiff()
		select {
		case <-diffsCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for step-up mining.set_difficulty on step %d", step)
		}
	}
	if sess.currentDiff <= 65536 {
		t.Fatalf("expected Supernova difficulty to step back up past 65536 on fast shares, got %.1f", sess.currentDiff)
	}
	if sess.currentDiff > spec.MaxDiff {
		t.Fatalf("difficulty exceeded MaxDiff: %.1f > %.1f", sess.currentDiff, spec.MaxDiff)
	}
}
