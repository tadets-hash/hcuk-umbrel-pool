package bitcoin

import (
	"strings"
	"testing"
	"time"
)

func TestDecodeAll4MainnetAddressFormats(t *testing.T) {
	cases := []struct {
		name     string
		addr     string
		wantType AddressType
		wantLen  int
	}{
		{"Legacy P2PKH", "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa", AddrP2PKH, 25},
		{"Nested SegWit P2SH", "3J98t1WpEZ73CNmQviecrnyiWrnqRhWNLy", AddrP2SH, 23},
		{"Native SegWit P2WPKH", "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4", AddrP2WPKH, 22},
		{"Taproot P2TR", "bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr", AddrP2TR, 34},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec, err := DecodeAddress(tc.addr)
			if err != nil {
				t.Fatalf("DecodeAddress(%s) error: %v", tc.addr, err)
			}
			if dec.Type != tc.wantType {
				t.Fatalf("got type %q, want %q", dec.Type, tc.wantType)
			}
			if len(dec.ScriptPubKey) != tc.wantLen {
				t.Fatalf("got scriptPubKey len %d, want %d", len(dec.ScriptPubKey), tc.wantLen)
			}
		})
	}
}

func TestCoinbaseTagStrict100ByteLimit(t *testing.T) {
	tag, total, maxCustom, err := CoinbaseTagBytes(928410, "/HashChaserUK/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(string(tag), "Sortem Venor") || !strings.Contains(string(tag), "/HashChaserUK/") {
		t.Fatalf("dual tag missing expected parts: %q", string(tag))
	}
	if total > 100 {
		t.Fatalf("scriptSig %d exceeds 100", total)
	}
	// Exceeding maxCustom must fail strictly
	tooLong := strings.Repeat("X", maxCustom+5)
	if _, _, _, err := CoinbaseTagBytes(928410, tooLong); err == nil {
		t.Fatalf("expected error for >100 byte coinbase scriptSig, got nil")
	}
}

func TestAntiRentedHashDecayMath(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if w := DecayWeight(now.Add(-1*time.Hour), now); w != 1.0 {
		t.Fatalf("1h idle weight = %v, want 1.0", w)
	}
	if w := DecayWeight(now.Add(-12*time.Hour), now); w != 1.0 {
		t.Fatalf("12h idle weight = %v, want 1.0", w)
	}
	if w := DecayWeight(now.Add(-36*time.Hour), now); w < 0.499 || w > 0.501 {
		t.Fatalf("36h idle (24h into 48h decay) weight = %v, want 0.5", w)
	}
	if w := DecayWeight(now.Add(-60*time.Hour), now); w != 0.0 {
		t.Fatalf("60h idle weight = %v, want 0.0", w)
	}

	// Verify redistribution in PROP mode: Alice active (100 shares), Bob 36h idle (100 shares -> 50 effective), Carol 65h idle (100 shares -> 0 effective)
	alice := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	bob := "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa"
	carol := "3J98t1WpEZ73CNmQviecrnyiWrnqRhWNLy"
	outs, err := ComputePayouts(300000000, alice, []MinerShareRecord{
		{Address: alice, Worker: "Alice", Shares: 100, LastShare: now.Add(-5 * time.Minute)},
		{Address: bob, Worker: "Bob", Shares: 100, LastShare: now.Add(-36 * time.Hour)},
		{Address: carol, Worker: "Carol", Shares: 100, LastShare: now.Add(-65 * time.Hour)},
	}, PayoutConfig{Mode: "prop", DecayEnabled: true, Now: now})
	if err != nil {
		t.Fatalf("ComputePayouts error: %v", err)
	}
	byAddr := map[string]int64{}
	var sum int64
	for _, o := range outs {
		byAddr[o.Address] = o.ValueSats
		sum += o.ValueSats
	}
	if sum != 300000000 {
		t.Fatalf("sum = %d, want 300000000", sum)
	}
	// Alice has 100/(100+50) = 2/3 = 200,000,000; Bob has 1/3 = 100,000,000; Carol = 0
	if byAddr[alice] != 200000000 || byAddr[bob] != 100000000 || byAddr[carol] != 0 {
		t.Fatalf("unexpected decayed payouts: alice=%d bob=%d carol=%d", byAddr[alice], byAddr[bob], byAddr[carol])
	}
}
