package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func newTestScryptServer(t *testing.T, explorerURL string) *Server {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cfg := config.Config{
		Coin:           config.CoinScrypt,
		DataDir:        dir,
		Network:        "mainnet",
		WebPort:        4360,
		SparkPort:      4361,
		OrbitPort:      4363,
		SupernovaPort:  4365,
		SV2Port:        4366,
		FamilyPort:     4367,
		CydPort:        4368,
		BitcoinRPCHost: "127.0.0.1",
		BitcoinRPCPort: 19999,
	}
	rpc := bitcoin.NewRPCClient("127.0.0.1", 19999, "u", "p")
	rpc.SetCoin(config.CoinScrypt)
	eng, err := stratum.NewPoolEngine(cfg, db, rpc)
	if err != nil {
		t.Fatalf("NewPoolEngine: %v", err)
	}
	t.Cleanup(func() { eng.Stop() })
	srv := NewServer(cfg, db, eng, nil)
	if explorerURL != "" {
		srv.scryptWallet = newScryptWalletTracker(explorerURL)
	}
	return srv
}

func TestScryptWalletPrivacyGateAndOutageFallback(t *testing.T) {
	var failMode atomic.Bool
	var seenPepSymbol atomic.Bool
	mockExp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failMode.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("migrating servers"))
			return
		}
		if r.URL.Path == "/api/address/PEPE/PTestAddr" {
			seenPepSymbol.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"type":"address","hash":"test","coinSymbol":"LTC","data":{"address":"LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr","balance":12.5,"received":25.0,"sent":12.5,"transactionCount":4,"utxoCount":2,"txs":[{"txid":"abc123","height":3240000,"time":1767300000,"delta":12.5}]}}`))
	}))
	defer mockExp.Close()

	srv := newTestScryptServer(t, mockExp.URL)
	// Set privacy lock password
	if err := srv.db.SetPrivacyPassword("secret-pass"); err != nil {
		t.Fatalf("SetPrivacyPassword: %v", err)
	}

	// 1. Locked request MUST return locked: true and empty coins
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/scrypt/wallet", nil)
	srv.handleScryptWallet(rec, req)
	var lockedResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &lockedResp)
	if lockedResp["locked"] != true {
		t.Fatalf("expected wallet to be privacy-locked, got %v", lockedResp)
	}

	// 2. Poll mock explorer for LTC + PEP (checks PEPE mapping)
	srv.scryptWallet.PollAll(context.Background(), map[string]string{
		"ltc": "LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr",
		"pep": "PTestAddr",
	}, true)
	if !seenPepSymbol.Load() {
		t.Fatalf("expected PEP to query /api/address/PEPE/...")
	}

	// 3. Simulate server migration outage (503) — cached LTC balance must survive in degraded mode!
	failMode.Store(true)
	srv.scryptWallet.PollAll(context.Background(), map[string]string{
		"ltc": "LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr",
	}, true)

	// 4. Unlocked request with X-Privacy-Password returns cached balance + outage flag
	set := srv.engine.Settings()
	set.ScryptPayoutAddresses = map[string]string{"ltc": "LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr"}
	_ = srv.engine.ApplySettings(set)

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/scrypt/wallet", nil)
	req2.Header.Set("X-Privacy-Password", "secret-pass")
	srv.handleScryptWallet(rec2, req2)
	var unlockedResp struct {
		Locked bool                      `json:"locked"`
		Outage bool                      `json:"outage"`
		Coins  []ScryptWalletCoinBalance `json:"coins"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &unlockedResp)
	if unlockedResp.Locked {
		t.Fatalf("expected wallet unlocked with valid password")
	}
	if !unlockedResp.Outage {
		t.Fatalf("expected outage=true during 503 migration")
	}
	if len(unlockedResp.Coins) == 0 || unlockedResp.Coins[0].Balance != 12.5 || unlockedResp.Coins[0].Status != "degraded" {
		t.Fatalf("expected cached balance 12.5 in degraded state, got %+v", unlockedResp.Coins[0])
	}
}

func TestScryptCoinsPickerPauseDeleteAndTheme(t *testing.T) {
	srv := newTestScryptServer(t, "")

	// Reject invalid DOGE payout address
	badBody := []byte(`{"payout_addresses":{"doge":"LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr"}}`)
	rec := httptest.NewRecorder()
	srv.handleScryptCoins(rec, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins", bytes.NewReader(badBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for LTC address in DOGE field, got %d", rec.Code)
	}

	// Reject standalone mode on DOGE (fAllowLegacyBlocks=false on mainnet)
	badMode := []byte(`{"mining_mode":"solo_standalone","standalone_coin":"doge"}`)
	recM := httptest.NewRecorder()
	srv.handleScryptCoins(recM, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins", bytes.NewReader(badMode)))
	if recM.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for standalone DOGE mode, got %d", recM.Code)
	}

	// Accept valid LTC + DOGE addresses and complete setup
	goodBody := []byte(`{"mining_mode":"merged","setup_complete":true,"payout_addresses":{"ltc":"LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr","doge":"D8vFz4p1L37jdg47HXKtSujChhP9f3doTK"}}`)
	rec2 := httptest.NewRecorder()
	srv.handleScryptCoins(rec2, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins", bytes.NewReader(goodBody)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid LTC+DOGE setup, got %d: %s", rec2.Code, rec2.Body.String())
	}

	// Pause DOGE (keeps data)
	pauseBody := []byte(`{"coin":"doge","action":"pause"}`)
	rec3 := httptest.NewRecorder()
	srv.handleScryptCoinAction(rec3, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins/action", bytes.NewReader(pauseBody)))
	if rec3.Code != http.StatusOK {
		t.Fatalf("pause DOGE failed: %d %s", rec3.Code, rec3.Body.String())
	}
	for _, st := range srv.engine.Aux().CoinStatuses() {
		if st.Spec.Code == "doge" && (st.State != "paused" || !st.DataKept) {
			t.Fatalf("expected DOGE paused with DataKept=true, got %+v", st)
		}
	}

	// Delete DOGE (clears DataKept)
	delBody := []byte(`{"coin":"doge","action":"delete"}`)
	rec4 := httptest.NewRecorder()
	srv.handleScryptCoinAction(rec4, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins/action", bytes.NewReader(delBody)))
	if rec4.Code != http.StatusOK {
		t.Fatalf("delete DOGE failed: %d %s", rec4.Code, rec4.Body.String())
	}
	for _, st := range srv.engine.Aux().CoinStatuses() {
		if st.Spec.Code == "doge" && (st.State != "disabled" || st.DataKept) {
			t.Fatalf("expected DOGE disabled with DataKept=false, got %+v", st)
		}
	}

	// Theme persistence
	themeBody := []byte(`{"theme":"midnight_gold","focus_coin":"soq"}`)
	rec5 := httptest.NewRecorder()
	srv.handleScryptTheme(rec5, httptest.NewRequest(http.MethodPost, "/api/scrypt/theme", bytes.NewReader(themeBody)))
	if rec5.Code != http.StatusOK {
		t.Fatalf("theme update failed: %d", rec5.Code)
	}
	if srv.engine.Settings().ScryptTheme != "midnight_gold" {
		t.Fatalf("expected midnight_gold persisted, got %s", srv.engine.Settings().ScryptTheme)
	}

	// CYD summary + health on Scrypt pool
	recH := httptest.NewRecorder()
	srv.handleHealth(recH, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if recH.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/health, got %d", recH.Code)
	}
	recC := httptest.NewRecorder()
	srv.handleCydSummary(recC, httptest.NewRequest(http.MethodGet, "/api/cyd-summary", nil))
	if recC.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/cyd-summary, got %d", recC.Code)
	}
}


func TestScryptStage2PayoutAddressEnforcementAndProfiles(t *testing.T) {
	srv := newTestScryptServer(t, "")

	// Active coin WITHOUT payout address MUST be rejected (HTTP 400)
	missingAddr := []byte(`{"mining_mode":"merged","setup_complete":true,"coin_states":{"ltc":"active","doge":"active"},"payout_addresses":{"ltc":"LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr"}}`)
	rec := httptest.NewRecorder()
	srv.handleScryptCoins(rec, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins", bytes.NewReader(missingAddr)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when DOGE is active with no payout address, got %d: %s", rec.Code, rec.Body.String())
	}

	// Enabling opt-in coin (SOQ) from Settings without payout address MUST be rejected
	enNoAddr := []byte(`{"coin":"soq","action":"enable"}`)
	rec2 := httptest.NewRecorder()
	srv.handleScryptCoinAction(rec2, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins/action", bytes.NewReader(enNoAddr)))
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when enabling SOQ without payout address, got %d: %s", rec2.Code, rec2.Body.String())
	}

	// Enabling SOQ WITH valid payout address succeeds and adds "soq" to COMPOSE_PROFILES!
	enGood := []byte(`{"coin":"soq","action":"enable","payout_address":"mguVg6sAXYeQzigTd8qbaCQTiRB45ESP4C"}`)
	rec3 := httptest.NewRecorder()
	srv.handleScryptCoinAction(rec3, httptest.NewRequest(http.MethodPost, "/api/scrypt/coins/action", bytes.NewReader(enGood)))
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 when enabling SOQ with valid address, got %d: %s", rec3.Code, rec3.Body.String())
	}
	var resp struct {
		ComposeProfiles []string `json:"compose_profiles"`
		RestartRequired bool     `json:"restart_required"`
	}
	_ = json.Unmarshal(rec3.Body.Bytes(), &resp)
	if len(resp.ComposeProfiles) != 1 || resp.ComposeProfiles[0] != "soq" || !resp.RestartRequired {
		t.Fatalf("expected compose_profiles=[soq] restart_required=true, got %+v", resp)
	}
}
