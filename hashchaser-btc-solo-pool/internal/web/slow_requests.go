package web

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"sync/atomic"
	"time"
)

// Diagnostic output contains function names and file locations only.
var lastSlowRequestDump atomic.Int64

func watchedPath(p string) bool {
	switch p {
	case "/api/dashboard", "/api/clients", "/api/best-shares", "/api/heatmap",
		"/api/blocks", "/api/settings", "/api/coinbase", "/api/export/pool-log.json":
		return true
	}
	return false
}

func watchSlowRequests(next http.Handler, threshold time.Duration) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !watchedPath(r.URL.Path) {
			next.ServeHTTP(rw, r)
			return
		}
		start := time.Now()
		path := r.URL.Path
		var reported atomic.Bool
		timer := time.AfterFunc(threshold, func() {
			reported.Store(true)
			log.Printf("[web] request %s still waiting after %s", path, threshold)
			now := time.Now().UnixNano()
			prev := lastSlowRequestDump.Load()
			if now-prev >= int64(10*time.Minute) && lastSlowRequestDump.CompareAndSwap(prev, now) {
				buf := make([]byte, 2<<20)
				n := runtime.Stack(buf, true)
				fmt.Fprintf(os.Stderr, "[web] goroutine stacks during slow request:\n%s\n[web] end of goroutine stacks\n", buf[:n])
			}
		})
		defer func() {
			timer.Stop()
			if reported.Load() {
				log.Printf("[web] slow request %s finished after %s", path, time.Since(start).Round(time.Millisecond))
			}
		}()
		next.ServeHTTP(rw, r)
	})
}
