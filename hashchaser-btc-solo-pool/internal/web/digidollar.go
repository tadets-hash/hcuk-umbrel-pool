package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// DigiDollar view-only network card (DGB only, beta.23). Reads getdigidollarstats from the
// pool's own DigiByte Core node. Never mints, redeems or touches a wallet.

type ddCache struct {
	mu   sync.Mutex
	at   time.Time
	data map[string]any
}

var ddState ddCache

func (s *Server) handleDigiDollar(w http.ResponseWriter, r *http.Request) {
	if s.engine.Coin() != "dgb" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "DigiDollar is DigiByte-only"})
		return
	}
	ddState.mu.Lock()
	if ddState.data != nil && time.Since(ddState.at) < 60*time.Second {
		d := ddState.data
		ddState.mu.Unlock()
		writeJSON(w, http.StatusOK, d)
		return
	}
	ddState.mu.Unlock()

	out := map[string]any{"available": false, "source": "DigiByte Core node (getdigidollarstats)"}
	rpc := s.engine.RPC()
	if rpc != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		var stats map[string]any
		if err := rpc.Call(ctx, "getdigidollarstats", nil, &stats); err != nil {
			out["error"] = err.Error()
		} else {
			num := func(k string) (float64, bool) {
				switch v := stats[k].(type) {
				case float64:
					return v, true
				case json.Number:
					f, err := v.Float64()
					return f, err == nil
				}
				return 0, false
			}
			out["available"] = true
			if v, ok := num("total_dd_supply"); ok {
				out["dd_supply_usd"] = v / 100.0 // cents
			}
			collateral, hasColl := num("total_collateral_dgb")
			if hasColl {
				out["collateral_dgb"] = collateral
			}
			priceMicro, hasPrice := num("oracle_price_micro_usd")
			if hasPrice && priceMicro > 0 {
				price := priceMicro / 1e6
				out["oracle_price_usd"] = price
				if supply, ok := num("total_dd_supply"); ok && supply > 0 && hasColl {
					out["collateral_ratio_pct"] = (collateral * price) / (supply / 100.0) * 100.0
				}
			}
			if v, ok := num("health_percentage"); ok {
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
			if v, ok := num("active_positions"); ok {
				out["active_positions"] = v
			}
		}
	}
	out["updated_at"] = time.Now().UTC().Unix()
	ddState.mu.Lock()
	ddState.data = out
	ddState.at = time.Now()
	ddState.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}
