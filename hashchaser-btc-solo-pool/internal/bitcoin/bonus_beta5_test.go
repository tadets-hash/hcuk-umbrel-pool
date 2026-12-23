package bitcoin

import (
	"testing"
	"time"
)

// beta.5: Trusted Pool BONUS = pool fee first, then finder bonus % of the AFTER-FEE amount,
// then the rest split proportionally by PPLNS difficulty-weighted shares (finder included).
func TestTrustedPoolBonusAfterFeePPLNSSplit(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	alice := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4" // finder
	bob := "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"
	carol := "3J98t1WpEZ73CNmQviecrnyiWrnqRhWNLy"
	fee := "bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q"
	recent := now.Add(-5 * time.Minute)

	sum := func(outs []TxOutput) int64 {
		var s int64
		for _, o := range outs {
			s += o.ValueSats
		}
		return s
	}
	byAddr := func(outs []TxOutput) map[string]int64 {
		m := map[string]int64{}
		for _, o := range outs {
			m[o.Address] = o.ValueSats
		}
		return m
	}

	// Unequal PPLNS weights: Alice 10, Bob 30, Carol 10 (total 50) -> 20% / 60% / 20%.
	miners := []MinerShareRecord{
		{Address: alice, Worker: "Alice", Shares: 10, LastShare: recent},
		{Address: bob, Worker: "Bob", Shares: 30, LastShare: recent},
		{Address: carol, Worker: "Carol", Shares: 10, LastShare: recent},
	}
	const total = int64(5000000000)
	outs, err := ComputePayouts(total, alice, miners, PayoutConfig{
		Mode: "bonus", FeePct: 5, FeeAddress: fee, FinderBonusPct: 25, Now: now,
	})
	if err != nil {
		t.Fatalf("ComputePayouts: %v", err)
	}
	m := byAddr(outs)
	// fee = 250,000,000; after_fee = 4,750,000,000; bonus = 25% of after_fee = 1,187,500,000
	// pot = 3,562,500,000 -> Alice 712,500,000 / Bob 2,137,500,000 / Carol 712,500,000
	if m[fee] != 250000000 {
		t.Errorf("fee = %d, want 250000000", m[fee])
	}
	if m[alice] != 1187500000+712500000 {
		t.Errorf("finder Alice = %d, want %d (bonus + own PPLNS share)", m[alice], 1187500000+712500000)
	}
	if m[bob] != 2137500000 {
		t.Errorf("Bob = %d, want 2137500000 (60%% PPLNS, not equal split)", m[bob])
	}
	if m[carol] != 712500000 {
		t.Errorf("Carol = %d, want 712500000 (20%% PPLNS, not equal split)", m[carol])
	}
	if s := sum(outs); s != total {
		t.Errorf("sum = %d, want %d", s, total)
	}
	if outs[0].Address != alice {
		t.Errorf("finder should be first output, got %s", outs[0].Address)
	}

	// No fee: bonus is % of the full reward; finder not in window still gets the bonus.
	outs, err = ComputePayouts(total, carol, []MinerShareRecord{
		{Address: alice, Worker: "Alice", Shares: 1, LastShare: recent},
		{Address: bob, Worker: "Bob", Shares: 3, LastShare: recent},
	}, PayoutConfig{Mode: "bonus", FinderBonusPct: 10, Now: now})
	if err != nil {
		t.Fatalf("ComputePayouts: %v", err)
	}
	m = byAddr(outs)
	// bonus = 500,000,000 to Carol; pot 4,500,000,000 -> Alice 1,125,000,000 / Bob 3,375,000,000
	if m[carol] != 500000000 || m[alice] != 1125000000 || m[bob] != 3375000000 {
		t.Errorf("no-fee bonus unexpected: %+v", m)
	}
	if s := sum(outs); s != total {
		t.Errorf("sum = %d, want %d", s, total)
	}

	// No PPLNS shares yet -> 100% of after_fee to the finder.
	outs, err = ComputePayouts(total, alice, nil, PayoutConfig{
		Mode: "bonus", FeePct: 5, FeeAddress: fee, FinderBonusPct: 25, Now: now,
	})
	if err != nil {
		t.Fatalf("ComputePayouts: %v", err)
	}
	m = byAddr(outs)
	if m[fee] != 250000000 || m[alice] != 4750000000 || sum(outs) != total {
		t.Errorf("fallback unexpected: %+v (sum %d)", m, sum(outs))
	}

	// Awkward amounts: outputs must still sum exactly to the coinbase value.
	for _, v := range []int64{312500001, 312845678, 999999937, 1234567891} {
		outs, err = ComputePayouts(v, alice, []MinerShareRecord{
			{Address: alice, Worker: "Alice", Shares: 7, LastShare: recent},
			{Address: bob, Worker: "Bob", Shares: 11, LastShare: recent},
			{Address: carol, Worker: "Carol", Shares: 13, LastShare: recent},
		}, PayoutConfig{Mode: "bonus", FeePct: 1.5, FeeAddress: fee, FinderBonusPct: 33, Now: now})
		if err != nil {
			t.Fatalf("ComputePayouts(%d): %v", v, err)
		}
		if s := sum(outs); s != v {
			t.Errorf("value %d: sum = %d", v, s)
		}
	}
}
