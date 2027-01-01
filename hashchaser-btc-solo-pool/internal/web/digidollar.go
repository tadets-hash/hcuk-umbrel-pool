package web

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// DigiDollar view-only network card (DGB only, beta.23). Reads getdigidollarstats from the
// pool's own DigiByte Core node. Never mints, redeems or touches a wallet.
//
// beta.7 (DGB): the bundled DigiByte Core runs pruned (-prune), and DigiByte Core turns the
// DigiDollar stats index off on pruned nodes. getdigidollarstats then falls back to flushing
// and scanning the whole UTXO set (under cs_main), which regularly takes longer than the old
// 6 s request timeout, so the card showed "unavailable" (context deadline exceeded).
// The stats are now refreshed in the background with a long timeout, cached, and the
// dashboard request only ever reads the cache, so it never waits on the node.

const (
	ddRPCTimeout      = 3 * time.Minute  // background only; pruned-node UTXO scan can be slow
	ddRefreshInterval = 2 * time.Minute  // pause after a successful refresh
	ddRetryInterval   = 30 * time.Second // pause after a failed refresh
	ddStaleAfter      = 30 * time.Minute // keep showing the last good stats this long after failures
)

type ddCache struct {
	mu         sync.Mutex
	good       map[string]any // last successful stats (without updated_at)
	goodAt     time.Time
	lastErr    string
	lastTry    time.Time
	lastDone   time.Time
	refreshing bool
	started    bool
	calls      int
}

var ddState ddCache

func ddNum(stats map[string]any, k string) (float64, bool) {
	switch v := stats[k].(type) {
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

// ddBuildStats converts a getdigidollarstats result into the card payload.
func ddBuildStats(stats map[string]any) map[string]any {
	out := map[string]any{"available": true}
	if v, ok := ddNum(stats, "total_dd_supply"); ok {
		out["dd_supply_usd"] = v / 100.0 // cents
	}
	collateral, hasColl := ddNum(stats, "total_collateral_dgb")
	if hasColl {
		out["collateral_dgb"] = collateral
	}
	priceMicro, hasPrice := ddNum(stats, "oracle_price_micro_usd")
	if hasPrice && priceMicro > 0 {
		price := priceMicro / 1e6
		out["oracle_price_usd"] = price
		if supply, ok := ddNum(stats, "total_dd_supply"); ok && supply > 0 && hasColl {
			out["collateral_ratio_pct"] = (collateral * price) / (supply / 100.0) * 100.0
		}
	}
	if v, ok := ddNum(stats, "health_percentage"); ok {
		out["health_percentage"] = v
		if _, has := out["collateral_ratio_pct"]; !has && v > 0 {
			out["collateral_ratio_pct"] = v
		}
	}
	if v, ok := stats["health_status"].(string); ok {
		out["health_status"] = v
	}
	if v, ok := stats["oracle_available"].(bool); ok {
		out["oracle_available"] = v
	}
	if v, ok := stats["active_positions"]; ok {
		out["active_positions"] = v
	}
	return out
}

func ddCopy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+6)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// refreshDigiDollar performs one background getdigidollarstats call.
func (s *Server) refreshDigiDollar(rpc *bitcoin.RPCClient) {
	ctx, cancel := context.WithTimeout(context.Background(), ddRPCTimeout)
	defer cancel()
	start := time.Now()
	var stats map[string]any
	err := rpc.CallSlow(ctx, "getdigidollarstats", nil, &stats)
	took := time.Since(start)

	ddState.mu.Lock()
	defer ddState.mu.Unlock()
	ddState.refreshing = false
	ddState.lastDone = time.Now()
	ddState.calls++
	if err != nil || stats == nil {
		if err != nil {
			ddState.lastErr = err.Error()
		} else {
			ddState.lastErr = "empty getdigidollarstats result"
		}
		log.Printf("[digidollar] getdigidollarstats failed after %.1fs: %s", took.Seconds(), ddState.lastErr)
		return
	}
	ddState.good = ddBuildStats(stats)
	ddState.goodAt = time.Now()
	ddState.lastErr = ""
	if took > 5*time.Second {
		log.Printf("[digidollar] getdigidollarstats refreshed in %.1fs (background)", took.Seconds())
	}
}

// startDigiDollarRefresher launches the background refresher once (DGB only).
func (s *Server) startDigiDollarRefresher() {
	if s.engine == nil || s.engine.Coin() != "dgb" {
		return
	}
	rpc := s.engine.RPC()
	if rpc == nil {
		return
	}
	ddState.mu.Lock()
	if ddState.started {
		ddState.mu.Unlock()
		return
	}
	ddState.started = true
	ddState.mu.Unlock()
	go func() {
		for {
			ddState.mu.Lock()
			ddState.refreshing = true
			ddState.lastTry = time.Now()
			ddState.mu.Unlock()
			s.refreshDigiDollar(rpc)
			ddState.mu.Lock()
			wait := ddRefreshInterval
			if ddState.lastErr != "" {
				wait = ddRetryInterval
			}
			ddState.mu.Unlock()
			time.Sleep(wait)
		}
	}()
}

func (s *Server) handleDigiDollar(w http.ResponseWriter, r *http.Request) {
	if s.engine.Coin() != "dgb" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "DigiDollar is DigiByte-only"})
		return
	}
	s.startDigiDollarRefresher()

	ddState.mu.Lock()
	defer ddState.mu.Unlock()
	out := map[string]any{"available": false, "source": "DigiByte Core node (getdigidollarstats)"}
	if ddState.good != nil && time.Since(ddState.goodAt) < ddStaleAfter {
		out = ddCopy(ddState.good)
		out["source"] = "DigiByte Core node (getdigidollarstats)"
		out["updated_at"] = ddState.goodAt.UTC().Unix()
		if ddState.lastErr != "" {
			out["stale"] = true
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if ddState.calls == 0 || ddState.lastErr == "" {
		// No refresh has finished yet (or the last good stats aged out): still loading.
		out["pending"] = true
		out["status"] = "loading"
	} else {
		out["status"] = "unavailable"
	}
	if ddState.lastErr != "" {
		out["error"] = ddState.lastErr
	}
	out["updated_at"] = time.Now().UTC().Unix()
	writeJSON(w, http.StatusOK, out)
}
