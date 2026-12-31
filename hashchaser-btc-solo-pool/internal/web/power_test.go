package web

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestParseAxeOSPower(t *testing.T) {
	tabit := []byte(`{"power":120.6,"hostname":"Tabit","ASICModel":"BM1370"}`)
	w, model, ok := ParseAxeOSPower(tabit)
	if !ok || math.Abs(w-120.6) > 0.01 || model != "BM1370" {
		t.Fatalf("unexpected AxeOS parse: w=%v model=%q ok=%v", w, model, ok)
	}
	iota := []byte(`{"power":85.3,"deviceModel":"Avalon Nano 3S","ASICModel":"A3197S"}`)
	w, model, ok = ParseAxeOSPower(iota)
	if !ok || math.Abs(w-85.3) > 0.01 || model != "Avalon Nano 3S" {
		t.Fatalf("unexpected Nano 3S parse: w=%v model=%q ok=%v", w, model, ok)
	}
}

func TestParseThorOSPower(t *testing.T) {
	thor := []byte(`{"ok":true,"data":{"power_consumption":201.8,"power_chain_0_w":101.6,"power_chain_1_w":100.2,"chains":[{"power_w":101.2},{"power_w":100.0}]}}`)
	w, model, ok := ParseThorOSPower(thor)
	if !ok || math.Abs(w-201.8) > 0.01 || model != "Thor OS" {
		t.Fatalf("unexpected Thor parse: w=%v model=%q ok=%v", w, model, ok)
	}
	// Fallback to chains sum when power_consumption is omitted
	thorChains := []byte(`{"ok":true,"data":{"chains":[{"power_w":101.8},{"power_w":101.2}]}}`)
	w, _, ok = ParseThorOSPower(thorChains)
	if !ok || math.Abs(w-203.0) > 0.01 {
		t.Fatalf("unexpected Thor chains fallback: w=%v ok=%v", w, ok)
	}
}

func TestComputeFleetPowerGroupsByIPAndPriority(t *testing.T) {
	pt := newPowerTracker()
	pt.probe = func(ctx context.Context, ip string) (float64, string, bool) {
		switch ip {
		case "192.168.50.154":
			return 120.6, "BM1370", true
		case "192.168.50.235":
			return 201.8, "Thor OS", true
		default:
			return 0, "", false
		}
	}

	// Pre-populate cache cleanly via refreshIP so we test deterministic totals
	pt.refreshIP("192.168.50.154")
	pt.refreshIP("192.168.50.235")

	// 6 workers on Tabit (.154) + 1 worker on Procyon (.235) + 1 unknown device (.99)
	miners := []stratum.MinerSnapshot{
		{Worker: "42 Orionis", RemoteIP: "192.168.50.154"},
		{Worker: "Elnath", RemoteIP: "192.168.50.154"},
		{Worker: "Trapezium A", RemoteIP: "192.168.50.154"},
		{Worker: "Trapezium B", RemoteIP: "192.168.50.154"},
		{Worker: "Trapezium C", RemoteIP: "192.168.50.154"},
		{Worker: "Trapezium D", RemoteIP: "192.168.50.154"},
		{Worker: "Procyon", RemoteIP: "192.168.50.235"},
		{Worker: "MysteryRig", RemoteIP: "192.168.50.99"},
	}

	sum := pt.ComputeFleetPower(miners, map[string]float64{})
	// Expect 3 devices, NOT 8! Total = 120.6 + 201.8 + 120.0 = 442.4 W
	if sum.DeviceCount != 3 {
		t.Fatalf("expected 3 physical devices, got %d", sum.DeviceCount)
	}
	if math.Abs(sum.TotalWatts-442.4) > 0.1 {
		t.Fatalf("expected 442.4 W, got %.2f W", sum.TotalWatts)
	}
	if sum.MeasuredCount != 2 || sum.EstimatedCount != 1 || sum.ManualCount != 0 {
		t.Fatalf("unexpected source counts: measured=%d manual=%d est=%d", sum.MeasuredCount, sum.ManualCount, sum.EstimatedCount)
	}

	// Manual override by worker name overrides measured value for that device
	sum2 := pt.ComputeFleetPower(miners, map[string]float64{"Procyon": 250})
	if math.Abs(sum2.TotalWatts-(120.6+250.0+120.0)) > 0.1 {
		t.Fatalf("expected manual override total 490.6 W, got %.2f W", sum2.TotalWatts)
	}
	if sum2.ManualCount != 1 || sum2.MeasuredCount != 1 || sum2.EstimatedCount != 1 {
		t.Fatalf("unexpected manual override counts: %+v", sum2)
	}
	// Let any background goroutine settle
	time.Sleep(10 * time.Millisecond)
}
