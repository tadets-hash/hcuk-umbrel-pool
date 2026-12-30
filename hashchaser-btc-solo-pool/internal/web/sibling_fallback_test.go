package web

import (
	"encoding/json"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

func TestSiblingFallbackUsesAlternateHostAndChecksCoin(t *testing.T) {
	btc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(SiblingSummary{Available: true, Coin: "btc", Ticker: "BTC", AccentHex: "#F7931A"})
	}))
	defer btc.Close()

	wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(SiblingSummary{Available: true, Coin: "dgb", Ticker: "DGB"})
	}))
	defer wrong.Close()

	rs := resolvedSibling{
		Target: config.SiblingTarget{Coin: "btc", Ticker: "BTC", DefaultDockerHost: strings.TrimPrefix(btc.URL, "http://"), DefaultPort: 4330},
		URL:    wrong.URL,
	}
	got := fetchOneSibling(context.Background(), rs)
	if avail, _ := got["available"].(bool); !avail {
		t.Fatalf("expected fallback to BTC, got %#v", got)
	}
	if coin, _ := got["coin"].(string); coin != "btc" {
		t.Fatalf("coin=%v", got["coin"])
	}
}
