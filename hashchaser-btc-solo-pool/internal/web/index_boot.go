package web

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// serveIndex serves the embedded index.html with the pool's own coin profile injected
// as window.HCUK_BOOT_COIN, so the very first paint (and any later render failure)
// never shows Bitcoin defaults on the BCH or DGB pools.
func (s *Server) serveIndex(indexHTML []byte) http.HandlerFunc {
	prof := s.cfg.CoinProfile()
	payload, err := json.Marshal(prof)
	if err != nil {
		payload = []byte("null")
	}
	boot := []byte("<script>window.HCUK_BOOT_COIN=" + string(payload) + ";window.HCUK_BOOT_VERSION=" + jsonString(s.cfg.AppVersion()) + ";</script>\n")
	page := indexHTML
	if i := bytes.Index(page, []byte("<head>")); i >= 0 {
		at := i + len("<head>")
		page = append(append(append([]byte{}, page[:at]...), boot...), page[at:]...)
	} else {
		page = append(append([]byte{}, boot...), page...)
	}
	coin := prof.Coin
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-HCUK-Coin", coin)
		_, _ = w.Write(page)
	}
}

func jsonString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return "\"\""
	}
	return string(b)
}
