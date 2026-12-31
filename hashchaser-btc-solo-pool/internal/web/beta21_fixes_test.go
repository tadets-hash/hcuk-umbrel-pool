package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestExportFilenamesIncludeCoinPrefixAndUTC(t *testing.T) {
	for _, tc := range []struct {
		coin   string
		ticker string
	}{
		{config.CoinBTC, "BTC"},
		{config.CoinBCH, "BCH"},
		{config.CoinDGB, "DGB"},
	} {
		t.Run(tc.ticker, func(t *testing.T) {
			dir := t.TempDir()
			db, err := storage.Open(filepath.Join(dir, "pool.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			cfg := config.Config{Coin: tc.coin, DataDir: dir, WebPort: 0}
			eng, err := stratum.NewPoolEngine(cfg, db, nil)
			if err != nil {
				t.Fatal(err)
			}
			s := NewServer(cfg, db, eng, nil)

			// 1. Best shares CSV
			req := httptest.NewRequest(http.MethodGet, "/api/export/best-shares.csv", nil)
			rr := httptest.NewRecorder()
			s.handleExportBestSharesCSV(rr, req)
			cd := rr.Header().Get("Content-Disposition")
			if !strings.Contains(cd, "hcukPOOL-"+tc.ticker+"-best-shares-") {
				t.Fatalf("best-shares filename missing coin prefix: %s", cd)
			}

			// 2. Blocks CSV
			req = httptest.NewRequest(http.MethodGet, "/api/export/blocks.csv", nil)
			rr = httptest.NewRecorder()
			s.handleExportBlocksCSV(rr, req)
			cd = rr.Header().Get("Content-Disposition")
			if !strings.Contains(cd, "hcukPOOL-"+tc.ticker+"-blocks-earnings-") {
				t.Fatalf("blocks filename missing coin prefix: %s", cd)
			}

			// 3. Pool log JSON (UTC timestamp)
			req = httptest.NewRequest(http.MethodGet, "/api/export/pool-log.json", nil)
			rr = httptest.NewRecorder()
			s.handleExportPoolLog(rr, req)
			cd = rr.Header().Get("Content-Disposition")
			if !strings.Contains(cd, "hcukPOOL-"+tc.ticker+"-pool-log-") || !strings.Contains(cd, "UTC.json") {
				t.Fatalf("pool-log filename missing coin prefix or UTC: %s", cd)
			}

			// 4. Connection events CSV (UTC timestamp)
			req = httptest.NewRequest(http.MethodGet, "/api/export/connection-events.csv", nil)
			rr = httptest.NewRecorder()
			s.handleExportConnectionEventsCSV(rr, req)
			cd = rr.Header().Get("Content-Disposition")
			if !strings.Contains(cd, "hcukPOOL-"+tc.ticker+"-connection-events-") || !strings.Contains(cd, "UTC.csv") {
				t.Fatalf("connection-events filename missing coin prefix or UTC: %s", cd)
			}
		})
	}
}

func TestCoinProfilesAndDashboardAcrossAllThreeCoins(t *testing.T) {
	for _, tc := range []struct {
		coin       string
		ticker     string
		accent     string
		addrPrefix string
		staleMax   float64
	}{
		{config.CoinBTC, "BTC", "#F7931A", "bc1q", 0.1},
		{config.CoinBCH, "BCH", "#0AC18E", "bitcoincash:q", 0.1},
		{config.CoinDGB, "DGB", "#0088FF", "dgb1q", 3.0},
	} {
		t.Run(tc.ticker, func(t *testing.T) {
			prof := config.ProfileForCoin(tc.coin)
			if prof.Ticker != tc.ticker || prof.AccentHex != tc.accent {
				t.Fatalf("unexpected profile: %+v", prof)
			}
			if !strings.HasPrefix(prof.AddressExample, tc.addrPrefix) {
				t.Fatalf("expected AddressExample prefix %q, got %q", tc.addrPrefix, prof.AddressExample)
			}
			if prof.StaleNormalMaxPct != tc.staleMax {
				t.Fatalf("expected StaleNormalMaxPct=%v, got %v", tc.staleMax, prof.StaleNormalMaxPct)
			}
			if tc.coin != config.CoinBTC && coinFallbackSubsidy(tc.coin) != 0 {
				t.Fatalf("expected 0 fallback subsidy for %s, got %d", tc.coin, coinFallbackSubsidy(tc.coin))
			}

			dir := t.TempDir()
			db, err := storage.Open(filepath.Join(dir, "pool.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := db.RecordNearMiss(time.Now().UTC().Unix(), "Trapezium D", "Orbit", 139600000, 428000000, 32.6, 24831522); err != nil {
				t.Fatal(err)
			}

			cfg := config.Config{Coin: tc.coin, DataDir: dir, WebPort: 0}
			eng, err := stratum.NewPoolEngine(cfg, db, nil)
			if err != nil {
				t.Fatal(err)
			}
			s := NewServer(cfg, db, eng, nil)

			req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
			rr := httptest.NewRecorder()
			s.srv.Handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("dashboard returned %d", rr.Code)
			}
			var dash map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &dash); err != nil {
				t.Fatalf("invalid dashboard JSON: %v", err)
			}
			if dash["coin"] != tc.coin {
				t.Fatalf("expected coin %s, got %v", tc.coin, dash["coin"])
			}
			nms, ok := dash["near_misses"].([]any)
			if !ok || len(nms) != 1 {
				t.Fatalf("expected 1 near_miss, got %#v", dash["near_misses"])
			}
			if _, ok := dash["system_health"].(map[string]any); !ok {
				t.Fatal("expected system_health object in dashboard")
			}

			// Verify embedded audio & JS assets serve HTTP 200
			for _, asset := range []string{
				"/", "/sound.js", "/cosmos.js", "/app.js",
				"/sounds/meteor-whoosh.mp3",
				"/sounds/sonar-ping.mp3",
				"/sounds/pb-swell.mp3",
				"/sounds/supernova-A-deep-boom.mp3",
				"/sounds/supernova-B-implosion-blast.mp3",
			} {
				areq := httptest.NewRequest(http.MethodGet, asset, nil)
				arr := httptest.NewRecorder()
				s.srv.Handler.ServeHTTP(arr, areq)
				if arr.Code != http.StatusOK || arr.Body.Len() == 0 {
					t.Fatalf("asset %s failed: status=%d len=%d", asset, arr.Code, arr.Body.Len())
				}
			}
		})
	}
}
