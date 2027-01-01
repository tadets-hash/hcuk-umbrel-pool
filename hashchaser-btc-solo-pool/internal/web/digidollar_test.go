package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func ddTestServer(t *testing.T, coin, rpcURL string) *Server {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	host, port := "127.0.0.1", 1
	if rpcURL != "" {
		u, err := url.Parse(rpcURL)
		if err != nil {
			t.Fatal(err)
		}
		host = u.Hostname()
		p, _ := strconv.Atoi(u.Port())
		port = p
	}
	cfg := config.Config{Coin: coin, DataDir: dir, Network: "mainnet", BindAddr: "127.0.0.1"}
	eng, err := stratum.NewPoolEngine(cfg, db, bitcoin.NewRPCClient(host, port, "u", "p"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(cfg, db, eng, nil)
}

func ddGet(t *testing.T, s *Server) (map[string]any, time.Duration) {
	t.Helper()
	rec := httptest.NewRecorder()
	start := time.Now()
	s.handleDigiDollar(rec, httptest.NewRequest(http.MethodGet, "/api/digidollar", nil))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, time.Since(start)
}

func ddReset() {
	ddState.mu.Lock()
	ddState.started = true // tests drive refreshDigiDollar directly; no background loop
	ddState.good = nil
	ddState.goodAt = time.Time{}
	ddState.lastErr = ""
	ddState.calls = 0
	ddState.refreshing = false
	ddState.mu.Unlock()
}

// A slow getdigidollarstats (pruned-node UTXO scan) must not delay the dashboard
// request, and once the background refresh completes the card shows the stats.
func TestDigiDollarSlowNodeDoesNotBlockDashboard(t *testing.T) {
	ddReset()
	var calls atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(8 * time.Second) // longer than the old 6 s request timeout
		_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{
			"total_dd_supply": 123456789, "total_collateral_dgb": 5000000.0,
			"oracle_price_micro_usd": 6500, "health_percentage": 263, "health_status": "Healthy",
			"oracle_available": true, "active_positions": 42,
		}, "error": nil, "id": 1})
	}))
	defer node.Close()
	s := ddTestServer(t, "dgb", node.URL)
	rpc := s.engine.RPC()

	out, took := ddGet(t, s)
	if took > time.Second {
		t.Fatalf("digidollar request blocked for %v", took)
	}
	if out["available"] != false || out["pending"] != true {
		t.Fatalf("expected pending state before first refresh, got %v", out)
	}

	done := make(chan struct{})
	go func() { s.refreshDigiDollar(rpc); close(done) }()
	time.Sleep(500 * time.Millisecond)
	if _, took := ddGet(t, s); took > time.Second {
		t.Fatalf("digidollar request blocked during slow refresh: %v", took)
	}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("background refresh did not finish")
	}
	out, took = ddGet(t, s)
	if took > time.Second {
		t.Fatalf("cached digidollar request slow: %v", took)
	}
	if out["available"] != true {
		t.Fatalf("expected stats after slow refresh, got %v", out)
	}
	if v, _ := out["dd_supply_usd"].(float64); v < 1234567.88 || v > 1234567.90 {
		t.Fatalf("dd supply wrong: %v", out["dd_supply_usd"])
	}

	// A later failure keeps the last good stats (marked stale) instead of blanking the card.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"result": nil, "error": map[string]any{"code": -1, "message": "DigiDollar canonical health state not ready"}, "id": 1})
	}))
	defer bad.Close()
	s2 := ddTestServer(t, "dgb", bad.URL)
	s.refreshDigiDollar(s2.engine.RPC())
	out, _ = ddGet(t, s)
	if out["available"] != true || out["stale"] != true {
		t.Fatalf("expected last good stats marked stale, got %v", out)
	}
}

func TestDigiDollarUnavailableAfterFailure(t *testing.T) {
	ddReset()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"result": nil, "error": map[string]any{"code": -1, "message": "DigiDollar is not yet active on this blockchain"}, "id": 1})
	}))
	defer bad.Close()
	s := ddTestServer(t, "dgb", bad.URL)
	s.refreshDigiDollar(s.engine.RPC())
	out, took := ddGet(t, s)
	if took > time.Second || out["available"] != false || out["status"] != "unavailable" {
		t.Fatalf("expected unavailable, got %v (%v)", out, took)
	}
	ddReset()
}

func TestDigiDollarBTCReturns404(t *testing.T) {
	s := ddTestServer(t, "btc", "")
	rec := httptest.NewRecorder()
	s.handleDigiDollar(rec, httptest.NewRequest(http.MethodGet, "/api/digidollar", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on BTC, got %d", rec.Code)
	}
}
