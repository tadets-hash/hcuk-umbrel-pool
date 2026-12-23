package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestFormatBTC8Exact(t *testing.T) {
	cases := map[int64]string{0: "0.00000000", 1: "0.00000001", 312500000: "3.12500000", 312345678: "3.12345678", 100000000: "1.00000000"}
	for sats, want := range cases {
		if got := FormatBTC8(sats); got != want {
			t.Errorf("FormatBTC8(%d) = %s want %s", sats, got, want)
		}
	}
}

func newBeta4Web(t *testing.T) (*Server, *storage.DB, *stratum.PoolEngine) {
	t.Helper()
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	engine, err := stratum.NewPoolEngine(config.Config{Network: "mainnet"}, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(config.Config{Network: "mainnet"}, db, engine, nil), db, engine
}

func getJSON(t *testing.T, h http.HandlerFunc, url string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, url, nil))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCoinbasePayoutProofAPI(t *testing.T) {
	srv, _, engine := newBeta4Web(t)
	tpl := &bitcoin.BlockTemplate{
		Version: 0x20000000, PreviousBlockHash: "000000000000000000024bead8df69990852c202db0e0097c1a12ea637d7e96d",
		Height: 981256, Bits: "17034219", CurTime: 1766450000, CoinbaseValue: 312845678,
		DefaultWitnessCommitment: "6a24aa21a9ed0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	engine.SetTemplateForTest(tpl, &bitcoin.BlockchainInfo{Blocks: 981255, Difficulty: 1.1e14})

	st := engine.Settings()
	st.FamilyMode = "prop"
	engine.SetSettingsForTest(st)

	// Family port preview: proof fields present and exact 8-decimal amounts.
	code, d := getJSON(t, srv.handleCoinbaseProof, "/api/coinbase/proof?port=Family&address=bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q")
	if code != 200 {
		t.Fatalf("status %d: %+v", code, d)
	}
	if d["reward_btc"] != "3.12845678" || d["height"].(float64) != 981256 {
		t.Fatalf("reward/height wrong: %v %v", d["reward_btc"], d["height"])
	}
	if d["live_port_role"] != "family" || d["preview_role"] != "family" || d["pool_mode"] != "prop" {
		t.Fatalf("family role wrong: %v %v %v", d["live_port_role"], d["preview_role"], d["pool_mode"])
	}
	if tag, _ := d["witness_commitment_tag"].(string); len(tag) < 8 || tag[:8] != "aa21a9ed" {
		t.Fatalf("witness tag wrong: %v", d["witness_commitment_tag"])
	}
	if d["outputs_match_reward"] != true {
		t.Fatalf("outputs should equal reward: %+v", d["outputs"])
	}
	for _, o := range d["outputs"].([]any) {
		m := o.(map[string]any)
		btc := m["btc"].(string)
		if len(btc) < 10 || btc[len(btc)-9] != '.' {
			t.Fatalf("output btc not 8 decimals: %s", btc)
		}
	}

	// Solo preview on the Family port forces a single 100% output.
	_, d = getJSON(t, srv.handleCoinbaseProof, "/api/coinbase/proof?port=Family&address=bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q&preview=solo")
	if d["preview_role"] != "solo" || d["output_count"].(float64) != 1 {
		t.Fatalf("solo preview wrong: %v %v", d["preview_role"], d["output_count"])
	}
	// Orbit defaults to Solo live role.
	_, d = getJSON(t, srv.handleCoinbaseProof, "/api/coinbase/proof?port=Orbit")
	if d["live_port_role"] != "solo" || d["output_count"].(float64) != 1 {
		t.Fatalf("orbit live role wrong: %v %v", d["live_port_role"], d["output_count"])
	}
	if d["solo_preview"] == nil || d["family_preview"] == nil || d["port_roles"] == nil {
		t.Fatalf("missing side-by-side previews or port roles")
	}
	if code, _ := getJSON(t, srv.handleCoinbaseProof, "/api/coinbase/proof?port=Orbit&address=notanaddress"); code != 400 {
		t.Fatalf("invalid address should 400, got %d", code)
	}
}

func TestClientKickRespectsPasswordLock(t *testing.T) {
	srv, db, _ := newBeta4Web(t)
	post := func(body string, hdr string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/clients/kick", bytes.NewBufferString(body))
		if hdr != "" {
			req.Header.Set("X-Privacy-Password", hdr)
		}
		rec := httptest.NewRecorder()
		srv.handleClientKick(rec, req)
		return rec.Code
	}
	if c := post(`{"id":"nope"}`, ""); c != 404 {
		t.Fatalf("unknown client without lock should be 404, got %d", c)
	}
	if err := db.SetPrivacyPassword("secret"); err != nil {
		t.Fatal(err)
	}
	if c := post(`{"id":"nope"}`, ""); c != 401 {
		t.Fatalf("locked kick without password should be 401, got %d", c)
	}
	if c := post(`{"id":"nope","password":"wrong"}`, ""); c != 401 {
		t.Fatalf("locked kick with wrong password should be 401, got %d", c)
	}
	if c := post(`{"id":"nope","password":"secret"}`, ""); c != 404 {
		t.Fatalf("locked kick with correct password should reach kick (404 unknown), got %d", c)
	}
	if c := post(`{"id":"nope"}`, "secret"); c != 404 {
		t.Fatalf("header password should be accepted, got %d", c)
	}
	code, d := getJSON(t, srv.handleClients, "/api/clients")
	if code != 200 || d["privacy_locked"] != true {
		t.Fatalf("clients endpoint: %d %+v", code, d)
	}
}
