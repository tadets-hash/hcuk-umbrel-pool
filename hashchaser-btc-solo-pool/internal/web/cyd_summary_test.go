package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestCydDefaultPortsAllCoins(t *testing.T) {
	cases := []struct {
		coin string
		port int
	}{
		{config.CoinBTC, 4338},
		{config.CoinBCH, 4348},
		{config.CoinDGB, 4358},
	}
	for _, tc := range cases {
		p := config.ProfileForCoin(tc.coin)
		if p.DefaultCydPort != tc.port {
			t.Fatalf("coin %s: expected DefaultCydPort %d, got %d", tc.coin, tc.port, p.DefaultCydPort)
		}
	}
}

func TestCydSummaryEndpointAndIsolation(t *testing.T) {
	for _, coin := range []string{config.CoinBTC, config.CoinBCH, config.CoinDGB} {
		t.Run(coin, func(t *testing.T) {
			dir := t.TempDir()
			db, err := storage.Open(dir)
			if err != nil {
				t.Fatalf("open db: %v", err)
			}
			defer db.Close()

			cfg := config.LoadFromEnv()
			cfg.Coin = coin
			cfg.DataDir = dir
			cfg.WebPort = 0
			cfg.CydPort = 0
			rpc := bitcoin.NewRPCClient("127.0.0.1", 1, "secret_rpc_user", "super_secret_rpc_pass")
			engine, err := stratum.NewPoolEngine(cfg, db, rpc)
			if err != nil {
				t.Fatalf("new engine: %v", err)
			}

			// Record a share with a payout address to verify address is NEVER leaked
			_ = db.RecordShare(storage.ShareInput{
				Time:          time.Now(),
				Worker:        "test-miner-1",
				Address:       "bc1qsecretpayoutaddress000000000000000",
				PortName:      "Orbit",
				ShareDiff:     123456.5,
				NetDiffAtFind: 1000000,
				Accepted:      true,
			})
			_ = db.RecordBlock(storage.BlockRecord{
				FoundAt:      time.Now().Unix() - 60,
				Coin:         strings.ToUpper(coin),
				Height:       880000,
				BlockHash:    "000000000000000000012345",
				PayoutWallet: "bc1qsecretpayoutaddress000000000000000",
				FinderWorker: "test-miner-1",
				PortName:     "Orbit",
				IsTest:       false,
			})

			srv := NewServer(cfg, db, engine, nil)
			cydMux := srv.newCydMux()

			// 1. GET /api/cyd-summary succeeds
			req := httptest.NewRequest(http.MethodGet, "/api/cyd-summary", nil)
			rec := httptest.NewRecorder()
			cydMux.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}

			raw := rec.Body.String()
			for _, forbidden := range []string{
				"bc1qsecretpayoutaddress",
				"super_secret_rpc_pass",
				"secret_rpc_user",
				"remote_ip",
				"primary_wallet",
				"payout_wallet",
			} {
				if strings.Contains(raw, forbidden) {
					t.Fatalf("cyd-summary leaked forbidden string %q", forbidden)
				}
			}

			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("invalid json: %v", err)
			}
			if payload["schema"] != "hcuk-cyd-summary-v1" {
				t.Fatalf("unexpected schema: %v", payload["schema"])
			}
			if payload["coin"] != coin {
				t.Fatalf("expected coin %s, got %v", coin, payload["coin"])
			}
			poolObj := payload["pool"].(map[string]any)
			if int(poolObj["blocks_found"].(float64)) != 1 {
				t.Fatalf("expected blocks_found=1, got %v", poolObj["blocks_found"])
			}
			if poolObj["best_share"].(float64) < 123456 {
				t.Fatalf("expected best_share >= 123456, got %v", poolObj["best_share"])
			}

			// 2. POST is rejected with 405
			postReq := httptest.NewRequest(http.MethodPost, "/api/cyd-summary", nil)
			postRec := httptest.NewRecorder()
			cydMux.ServeHTTP(postRec, postReq)
			if postRec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("expected 405 on POST, got %d", postRec.Code)
			}

			// 3. Admin / dashboard routes are NOT served on the CYD mux
			for _, blocked := range []string{"/api/settings", "/api/dashboard", "/api/clients/kick", "/"} {
				r2 := httptest.NewRequest(http.MethodGet, blocked, nil)
				w2 := httptest.NewRecorder()
				cydMux.ServeHTTP(w2, r2)
				if w2.Code != http.StatusNotFound {
					t.Fatalf("expected 404 on CYD mux for %s, got %d", blocked, w2.Code)
				}
			}
		})
	}
}
