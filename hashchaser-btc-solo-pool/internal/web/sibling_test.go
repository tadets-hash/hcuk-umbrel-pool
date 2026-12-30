package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestSiblingSummaryAndTelemetryProxy(t *testing.T) {
	// Spin up BCH pool server (sibling)
	bchDir := t.TempDir()
	bchDB, err := storage.Open(bchDir)
	if err != nil {
		t.Fatalf("open bch db: %v", err)
	}
	defer bchDB.Close()

	bchCfg := config.Config{Coin: "bch", DataDir: bchDir, WebPort: 4340, Network: "mainnet", BindAddr: "127.0.0.1"}
	bchEngine, err := stratum.NewPoolEngine(bchCfg, bchDB, nil)
	if err != nil {
		t.Fatalf("bch engine: %v", err)
	}
	bchWeb := NewServer(bchCfg, bchDB, bchEngine, nil)
	bchTS := httptest.NewServer(bchWeb.srv.Handler)
	defer bchTS.Close()

	// Spin up BTC pool server configured to discover BCH sibling at bchTS.URL
	btcDir := t.TempDir()
	btcDB, err := storage.Open(btcDir)
	if err != nil {
		t.Fatalf("open btc db: %v", err)
	}
	defer btcDB.Close()

	btcCfg := config.Config{Coin: "btc", SiblingURL: bchTS.URL, DataDir: btcDir, WebPort: 4330, Network: "mainnet", BindAddr: "127.0.0.1"}
	btcEngine, err := stratum.NewPoolEngine(btcCfg, btcDB, nil)
	if err != nil {
		t.Fatalf("btc engine: %v", err)
	}
	btcWeb := NewServer(btcCfg, btcDB, btcEngine, nil)

	// 1. BTC fetches /api/sibling/telemetry -> gets live BCH summary
	rec := httptest.NewRecorder()
	btcWeb.srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sibling/telemetry", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("sibling telemetry status=%d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode telemetry: %v", err)
	}
	if payload["available"] != true || payload["coin"] != "bch" || payload["accent_hex"] != "#0AC18E" {
		t.Fatalf("unexpected sibling payload: %+v", payload)
	}

	// 2. Graceful degradation when sibling is disabled ("off")
	st := btcEngine.Settings()
	st.SiblingPoolURL = "off"
	_ = btcEngine.ApplySettings(st)
	rec2 := httptest.NewRecorder()
	btcWeb.srv.Handler.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/sibling/telemetry", nil))
	var offPayload map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &offPayload)
	if offPayload["available"] != false || offPayload["disabled"] != true {
		t.Fatalf("expected disabled sibling response, got %+v", offPayload)
	}
}

func TestBTCBeta16ToBeta17UpgradePreservesData(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	// Simulate a beta.16 DB with existing custom settings and shares
	s := config.DefaultSettings()
	s.CustomTag = "/Beta16Tag/"
	s.CosmosFocusTimeout = "" // absent in beta.16 JSON
	s.CosmosFocusScope = ""   // absent in beta.16 JSON
	if err := db.SaveSettings(s); err != nil {
		t.Fatalf("save beta.16 settings: %v", err)
	}
	if err := db.RecordShare(storage.ShareInput{
		Time:         time.Now().UTC(),
		Worker:       "Castor",
		Address:      "bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q",
		PortName:     "Orbit",
		AssignedDiff: 1024,
		ShareDiff:    98765.4,
		Accepted:     true,
	}); err != nil {
		t.Fatalf("record share: %v", err)
	}
	_ = db.Close()

	// Re-open under beta.17
	db2, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer db2.Close()

	loaded, err := db2.LoadSettings()
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	if loaded.CustomTag != "/Beta16Tag/" {
		t.Fatalf("expected CustomTag preserved, got %q", loaded.CustomTag)
	}
	if NormalizeCosmosFocusTimeout(loaded.CosmosFocusTimeout) != "30m" || NormalizeCosmosFocusScope(loaded.CosmosFocusScope) != "native" {
		t.Fatalf("expected sensible focus-swap defaults on upgrade")
	}
	if loaded.CosmosFocusBannerStyle != "pill" {
		t.Fatalf("expected default pill banner, got %q", loaded.CosmosFocusBannerStyle)
	}
	loaded.CosmosFocusBannerStyle = "bar"
	if err := db2.SaveSettings(loaded); err != nil {
		t.Fatal(err)
	}
	bannerReload, err := db2.LoadSettings()
	if err != nil || bannerReload.CosmosFocusBannerStyle != "bar" {
		t.Fatalf("bar banner setting did not persist: %q, %v", bannerReload.CosmosFocusBannerStyle, err)
	}
	health := db2.GetShareHealth("all")
	if health.Accepted != 1 {
		t.Fatalf("expected 1 preserved accepted share, got %d", health.Accepted)
	}
}


func TestThreeWaySiblingDiscovery(t *testing.T) {
	bchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(SiblingSummary{
			Available: true, Coin: "bch", Ticker: "BCH", Name: "Bitcoin Cash", AccentHex: "#0AC18E",
		})
	}))
	defer bchSrv.Close()

	dgbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(SiblingSummary{
			Available: true, Coin: "dgb", Ticker: "DGB", Name: "DigiByte", AccentHex: "#0088FF",
		})
	}))
	defer dgbSrv.Close()

	cfg := config.Config{
		Coin:        config.CoinBTC,
		SiblingURLs: "bch=" + bchSrv.URL + ",dgb=" + dgbSrv.URL,
	}
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	eng, err := stratum.NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatalf("NewPoolEngine: %v", err)
	}
	s := NewServer(cfg, db, eng, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/sibling/telemetry", nil)
	rec := httptest.NewRecorder()
	s.handleSiblingTelemetry(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var out struct {
		Available bool `json:"available"`
		Siblings  []struct {
			Available bool   `json:"available"`
			Coin      string `json:"coin"`
			Ticker    string `json:"ticker"`
		} `json:"siblings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !out.Available || len(out.Siblings) != 2 {
		t.Fatalf("expected 2 siblings available, got %+v", out)
	}
	if out.Siblings[0].Coin != "bch" || !out.Siblings[0].Available || out.Siblings[1].Coin != "dgb" || !out.Siblings[1].Available {
		t.Fatalf("unexpected siblings: %+v", out.Siblings)
	}
}
