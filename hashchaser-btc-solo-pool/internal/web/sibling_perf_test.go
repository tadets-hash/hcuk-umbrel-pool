package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestSiblingSummaryLargeHistory(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	raw, err := sql.Open("sqlite", filepath.Join(dir, "hcuk-pool.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	// 150,000 shares: the oldest shares hold the best results, so recent
	// rolling windows cannot find their best share near the top of the index.
	now := time.Now().UTC().Unix()
	_, err = raw.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 150000)
	INSERT INTO shares(ts, worker, address, port_name, assigned_diff, share_diff, accepted, stale, latency_ms)
	SELECT ? - (150000-i)*2, 'Castor', 'test-address', 'Orbit', 1024, 150001-i, 1, 0, 1.5 FROM n`, now)
	if err != nil {
		t.Fatal(err)
	}
	// Shares are spaced exactly 2 s apart, so one share lands exactly on the 24 h
	// Share Health boundary. As the clock advances during the test that share can
	// age out between the uncached and cached summaries (43199 vs 43200). Leave a
	// gap around the boundary so the 24 h count stays stable for the whole test.
	if _, err = raw.Exec(`DELETE FROM shares WHERE ts BETWEEN ? AND ?`, now-86400-600, now-86400+600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Coin: "btc", DataDir: dir, WebPort: 4330, Network: "mainnet", BindAddr: "127.0.0.1"}
	eng, err := stratum.NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(cfg, db, eng, nil)

	timed := func(name string, f func()) {
		start := time.Now()
		f()
		t.Logf("%s: %v", name, time.Since(start))
	}
	timed("GetShareHealth", func() { db.GetShareHealth("all") })
	timed("GetBestShareWindows", func() { db.GetBestShareWindows("all", 0) })
	timed("ListBlocks", func() { db.ListBlocks(0, 0) })
	var expected SiblingSummary
	timed("uncached buildSiblingSummary", func() { expected = s.buildSiblingSummary() })

	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.stopSiblingSummaryRefresher(ctx)
	}()
	get := func() (time.Duration, SiblingSummary) {
		start := time.Now()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/sibling/summary", nil)
		req.RemoteAddr = "10.21.0.8:40000"
		req.Host = "hashchaser-btc-solo-pool_web_1:4330"
		s.srv.Handler.ServeHTTP(rec, req)
		elapsed := time.Since(start)
		var out SiblingSummary
		if rec.Code != http.StatusOK {
			t.Errorf("status=%d", rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Errorf("decode: %v", err)
		}
		if elapsed >= 500*time.Millisecond {
			t.Errorf("summary request too slow: %v", elapsed)
		}
		return elapsed, out
	}
	waitRefresh := func() {
		s.siblingSummaryCache.mu.Lock()
		done := s.siblingSummaryCache.inflight
		s.siblingSummaryCache.mu.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("refresh did not finish")
			}
		}
	}

	d, _ := get()
	t.Logf("first summary request: %v", d)
	waitRefresh()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, out := get()
			if i == 0 {
				t.Logf("cached summary request: %v", d)
			}
			if out.Coin != "btc" || !out.Available || out.KPIs != expected.KPIs {
				t.Errorf("unexpected summary: available=%v coin=%s kpis=%+v expected=%+v", out.Available, out.Coin, out.KPIs, expected.KPIs)
			}
		}()
	}
	wg.Wait()

	// A refresh in progress must not delay a cached response, and a cold cache
	// must still answer quickly so discovery works during startup.
	block := make(chan struct{})
	s.siblingSummaryCache.mu.Lock()
	s.siblingSummaryCache.inflight = block
	s.siblingSummaryCache.updated = time.Time{}
	saved := s.siblingSummaryCache.data
	s.siblingSummaryCache.mu.Unlock()
	d, cached := get()
	t.Logf("cached request while refresh blocked: %v", d)
	if cached.KPIs != expected.KPIs {
		t.Errorf("cached data lost during refresh")
	}
	s.siblingSummaryCache.mu.Lock()
	s.siblingSummaryCache.data = nil
	s.siblingSummaryCache.mu.Unlock()
	d, cold := get()
	t.Logf("cold request while refresh blocked: %v", d)
	if !cold.Available || cold.Coin != "btc" {
		t.Errorf("cold response should remain discoverable")
	}
	s.siblingSummaryCache.mu.Lock()
	s.siblingSummaryCache.data = saved
	s.siblingSummaryCache.updated = time.Now()
	s.siblingSummaryCache.inflight = nil
	close(block)
	s.siblingSummaryCache.mu.Unlock()

	rec := httptest.NewRecorder()
	s.handlePrivacy(rec, httptest.NewRequest(http.MethodPost, "/api/privacy", strings.NewReader(`{"action":"set","password":"test-password","verify_password":"test-password"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("privacy status=%d", rec.Code)
	}
	waitRefresh()
	_, locked := get()
	if !locked.PrivacyLock {
		t.Fatal("privacy change did not refresh cached summary")
	}
}

func TestSiblingTelemetryCoalescesConcurrentPolls(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	sib := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		_ = json.NewEncoder(w).Encode(SiblingSummary{Available: true, Coin: "btc", Ticker: "BTC"})
	}))
	defer sib.Close()
	dgb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(SiblingSummary{Available: true, Coin: "dgb", Ticker: "DGB"})
	}))
	defer dgb.Close()
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{Coin: "bch", DataDir: dir, SiblingURLs: "btc=" + sib.URL + ",dgb=" + dgb.URL}
	eng, err := stratum.NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(cfg, db, eng, nil)

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			s.handleSiblingTelemetry(rec, httptest.NewRequest(http.MethodGet, "/api/sibling/telemetry", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("status=%d", rec.Code)
			}
		}()
	}
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected one shared BTC fetch, got %d", got)
	}
}

func TestSiblingSummaryBackgroundRefresh(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{Coin: "btc", DataDir: dir}
	eng, err := stratum.NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(cfg, db, eng, nil)
	s.startSiblingSummaryRefresher()
	defer s.stopSiblingSummaryRefresher(context.Background())

	read := func() (SiblingSummary, bool) {
		s.siblingSummaryCache.mu.Lock()
		defer s.siblingSummaryCache.mu.Unlock()
		var out SiblingSummary
		if s.siblingSummaryCache.data == nil {
			return out, false
		}
		_ = json.Unmarshal(s.siblingSummaryCache.data, &out)
		return out, true
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, ok := read(); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background refresher did not warm cache")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := db.RecordShare(storage.ShareInput{Time: time.Now().UTC(), Worker: "Castor", Address: "test-address", PortName: "Orbit", AssignedDiff: 1, ShareDiff: 10, Accepted: true}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if out, ok := read(); ok && out.KPIs.AcceptedShares == 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("background refresher did not update summary")
}
