package bitcoin

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCashAddrValidationAndCoinIsolation(t *testing.T) {
	// Official CashAddr spec test vectors (bitcoincash: P2PKH & P2SH)
	p2pkh := "bitcoincash:qpm2qsznhks23z7629mms6s4cwef74vcwvy22gdx6a"
	p2sh := "bitcoincash:ppm2qsznhks23z7629mms6s4cwef74vcwvn0h829pq"
	prefixless := "qpm2qsznhks23z7629mms6s4cwef74vcwvy22gdx6a"

	dec, err := DecodeAddressForCoin(p2pkh, "bch")
	if err != nil {
		t.Fatalf("DecodeAddressForCoin(p2pkh, bch) failed: %v", err)
	}
	if dec.Type != AddrCashP2PKH || dec.Network != "mainnet" {
		t.Fatalf("unexpected CashAddr P2PKH decode: %+v", dec)
	}
	if len(dec.ScriptPubKey) != 25 || dec.ScriptPubKey[0] != 0x76 || dec.ScriptPubKey[24] != 0xac {
		t.Fatalf("invalid P2PKH scriptPubKey: %x", dec.ScriptPubKey)
	}

	dec2, err := DecodeAddressForCoin(prefixless, "bch")
	if err != nil {
		t.Fatalf("prefixless CashAddr failed: %v", err)
	}
	if hex.EncodeToString(dec2.ScriptPubKey) != hex.EncodeToString(dec.ScriptPubKey) {
		t.Fatalf("prefixless CashAddr script mismatch")
	}

	decSH, err := DecodeAddressForCoin(p2sh, "bch")
	if err != nil {
		t.Fatalf("DecodeAddressForCoin(p2sh, bch) failed: %v", err)
	}
	if decSH.Type != AddrCashP2SH || len(decSH.ScriptPubKey) != 23 || decSH.ScriptPubKey[0] != 0xa9 || decSH.ScriptPubKey[22] != 0x87 {
		t.Fatalf("unexpected CashAddr P2SH decode: %+v", decSH)
	}

	// Legacy 1... address must still work on BCH
	if _, err := DecodeAddressForCoin("1BoatSLRHtKNngkdXEeobR76b53LETtpyT", "bch"); err != nil {
		t.Fatalf("legacy 1... address should be accepted on BCH: %v", err)
	}

	// SegWit / Taproot addresses MUST be rejected on BCH
	for _, bad := range []string{
		"bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q",
		"bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr",
		"bitcoincash:qpm2qsznhks23z7629mms6s4cwef74vcwvy22gdx6z", // corrupted checksum
		"bitcoincash:Qpm2qsznhks23z7629mms6s4cwef74vcwvy22gdx6a", // mixed case
	} {
		if _, err := DecodeAddressForCoin(bad, "bch"); err == nil {
			t.Fatalf("expected BCH to reject %q, but it succeeded", bad)
		}
	}

	// BTC MUST reject CashAddr
	if _, err := DecodeAddressForCoin(p2pkh, "btc"); err == nil {
		t.Fatalf("expected BTC to reject CashAddr")
	}

	// ShortenAddress handles bitcoincash: prefix cleanly
	short := ShortenAddress(p2pkh)
	if !strings.HasPrefix(short, "bitcoincash:qpm2q") || !strings.HasSuffix(short, "dx6a") {
		t.Fatalf("unexpected ShortenAddress(CashAddr): %q", short)
	}
}

func TestBCHGetBlockTemplateOmitsSegWitRule(t *testing.T) {
	var seenRules []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "getblocktemplate" && len(req.Params) > 0 {
			var arg struct {
				Rules []string `json:"rules"`
			}
			_ = json.Unmarshal(req.Params[0], &arg)
			seenRules = arg.Rules
		}
		_, _ = w.Write([]byte(`{"result":{"height":880001,"coinbasevalue":312500000,"bits":"18034567","curtime":1735550000,"previousblockhash":"0000000000000000000000000000000000000000000000000000000000000001","transactions":[]},"error":null,"id":1}`))
	}))
	defer srv.Close()

	parts := strings.Split(strings.TrimPrefix(srv.URL, "http://"), ":")
	port, _ := strconv.Atoi(parts[1])
	rpc := NewRPCClient(parts[0], port, "u", "p")
	rpc.SetCoin("bch")

	tpl, err := rpc.GetBlockTemplate(context.Background())
	if err != nil {
		t.Fatalf("BCH GetBlockTemplate failed: %v", err)
	}
	if tpl.Height != 880001 {
		t.Fatalf("unexpected height %d", tpl.Height)
	}
	if len(seenRules) != 0 {
		t.Fatalf("expected BCH GBT rules to be empty (no segwit), got %v", seenRules)
	}

	// Switch to BTC -> must include "segwit"
	rpc.SetCoin("btc")
	if _, err := rpc.GetBlockTemplate(context.Background()); err != nil {
		t.Fatalf("BTC GetBlockTemplate failed: %v", err)
	}
	if len(seenRules) != 1 || seenRules[0] != "segwit" {
		t.Fatalf("expected BTC GBT rules=[segwit], got %v", seenRules)
	}
}

func TestBCHCoinbaseNoSegWitAndDustLimit(t *testing.T) {
	addr := "bitcoincash:qpm2qsznhks23z7629mms6s4cwef74vcwvy22gdx6a"
	outs, err := ComputePayouts(312500000, addr, []MinerShareRecord{
		{Address: addr, Shares: 1000},
		{Address: "bitcoincash:ppm2qsznhks23z7629mms6s4cwef74vcwvn0h829pq", Shares: 0.000001}, // below 546 sat dust
	}, PayoutConfig{Coin: "bch", Mode: "prop", Now: time.Now()})
	if err != nil {
		t.Fatalf("BCH ComputePayouts failed: %v", err)
	}
	for _, o := range outs {
		if o.ValueSats < DustLimitSats {
			t.Fatalf("output %d sats violates 546-sat dust limit", o.ValueSats)
		}
	}

	cb1, cb2, err := BuildCoinbaseParts(880001, "/HashChaserUK/", outs, "")
	if err != nil {
		t.Fatalf("BCH BuildCoinbaseParts failed: %v", err)
	}
	raw := AssembleCoinbaseForBlock(cb1, []byte{1, 2, 3, 4}, []byte{5, 6, 7, 8}, cb2, false)
	// Byte 4..5 must NOT be SegWit marker/flag (0x00 0x01); byte 4 is vin count 0x01
	if len(raw) < 6 || raw[4] != 0x01 {
		t.Fatalf("BCH coinbase should be non-SegWit (vin count 0x01 at offset 4), got %x", raw[:6])
	}
}
