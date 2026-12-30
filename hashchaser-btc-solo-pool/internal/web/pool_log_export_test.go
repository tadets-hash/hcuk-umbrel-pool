package web

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/poollog"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func poolExportRequest(t *testing.T, s *Server, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func poolExportJSON(t *testing.T, s *Server) (map[string]any, string) {
	t.Helper()
	rec := poolExportRequest(t, s, http.MethodGet, "/api/export/pool-log.json")
	if rec.Code != http.StatusOK {
		t.Fatalf("export status %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, rec.Body.String()
}

func TestPoolLogExportContentsAndMasking(t *testing.T) {
	s, db, eng := newBeta4Web(t)
	const segwit = "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	const legacy = "1BvBMSEYstWetqTFn5Au4m4GFg7xJaNVN2"
	const nested = "3J98t1WpEZ73CNmQviecrnyiWrnqRhWNLy"
	const taproot = "bc1p0xlxvlhemja6c4dqv22uapctqupfhlxm9h8z3k2e72q4k9hcz7vqzk5jj0"

	if got := maskExportWallet("bc1qjrgpabcdefghijklmnopw6p84", false); got != "bc1qjrgp…w6p84" {
		t.Fatalf("unexpected mask %q", got)
	}
	if got := maskExportWallet(segwit, false); got != segwit[:8]+"…"+segwit[len(segwit)-5:] {
		t.Fatalf("mask = %q", got)
	}

	for i := 0; i < 250; i++ {
		reason := "client-closed"
		ev := "disconnected"
		if i == 0 {
			ev, reason = "connected", ""
		}
		db.RecordConnectionEvent(storage.ConnectionEvent{
			Worker: "OldMiner", Address: segwit, PortName: "Orbit", Event: ev,
			UserAgent: "hcukOS test", RemoteIP: "192.0.2.44", Reason: reason,
		})
	}
	shares := []storage.ShareInput{
		{Worker: "Alnitak", Address: segwit, PortName: "Orbit", Accepted: true},
		{Worker: "Alnitak", Address: segwit, PortName: "Orbit", RejectReason: "duplicate-share"},
		{Worker: "Alnitak", Address: segwit, PortName: "Orbit", RejectReason: "duplicate-share"},
		{Worker: "Procyon", Address: legacy, PortName: "SV2", Stale: true, RejectReason: "stale-previous-block"},
		{Worker: "Old", Address: nested, PortName: "Spark", Accepted: true, Time: time.Now().Add(-48 * time.Hour)},
	}
	for _, sh := range shares {
		if err := db.RecordShare(sh); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 12; i++ {
		if err := db.RecordShare(storage.ShareInput{Worker: "Many", Address: taproot, PortName: "Spark", RejectReason: fmt.Sprintf("reason-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	s.cfg.BitcoinRPCPass = "rpc-secret-for-export-test"
	poollog.Capture([]byte("[test] log wallet=" + segwit + " other=" + legacy + " secret=rpc-secret-for-export-test"))
	eng.EmitEvent(stratum.LiveEvent{Type: "template", Payload: map[string]any{"height": 123, "note": strings.ToUpper(segwit)}})

	rec := poolExportRequest(t, s, http.MethodGet, "/api/export/pool-log.json")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment;") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), ".json") ||
		rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unexpected headers: %v", rec.Header())
	}

	d, raw := poolExportJSON(t, s)
	pool := d["pool"].(map[string]any)
	if pool["version"] != config.Version {
		t.Fatalf("version: %v", pool)
	}
	if _, ok := pool["uptime_seconds"]; !ok {
		t.Fatal("missing uptime")
	}
	if got := len(d["ports"].([]any)); got != 5 {
		t.Fatalf("ports = %d", got)
	}
	conn := d["connection_events"].(map[string]any)
	events := conn["events"].([]any)
	if len(events) != 250 || conn["total_stored"].(float64) != 250 || conn["truncated"] != false {
		t.Fatalf("connection events: total=%v included=%d", conn["total_stored"], len(events))
	}
	oldest := events[len(events)-1].(map[string]any)
	if oldest["reason"] != "authorized" || events[0].(map[string]any)["reason"] != "client-closed" {
		t.Fatalf("unexpected reasons: %v / %v", oldest, events[0])
	}
	if oldest["address"] != segwit[:8]+"…"+segwit[len(segwit)-5:] {
		t.Fatalf("address not masked: %v", oldest["address"])
	}

	health := d["share_health"].(map[string]any)
	day := health["last_24h"].(map[string]any)
	total := day["total"].(map[string]any)
	if total["accepted"].(float64) != 1 || total["rejected"].(float64) != 14 || total["stale"].(float64) != 1 {
		t.Fatalf("24h totals: %v", total)
	}
	if len(total["reject_reasons"].(map[string]any)) != 13 {
		t.Fatalf("reject reasons incomplete: %v", total["reject_reasons"])
	}
	for _, group := range []string{"per_port", "per_worker", "per_worker_port"} {
		list := day[group].([]any)
		foundReject, foundStale := false, false
		for _, x := range list {
			m := x.(map[string]any)
			if m["reject_reasons"].(map[string]any)["duplicate-share"] == float64(2) {
				foundReject = true
			}
			if m["stale_reasons"].(map[string]any)["stale-previous-block"] == float64(1) {
				foundStale = true
			}
		}
		if !foundReject || !foundStale {
			t.Fatalf("%s missing breakdown: %v", group, list)
		}
	}
	if all := health["all_retained"].(map[string]any)["total"].(map[string]any); all["accepted"].(float64) != 2 {
		t.Fatalf("all retained: %v", all)
	}
	diag := d["diagnostics"].(map[string]any)
	for _, k := range []string{"job_not_found", "stale_previous_block", "notify_write_failures", "last_template_build_ms", "max_template_build_ms"} {
		if _, ok := diag[k]; !ok {
			t.Fatalf("missing diagnostic %s", k)
		}
	}
	if len(d["recent_pool_events"].([]any)) != 1 || !strings.Contains(raw, "[test] log wallet=") {
		t.Fatal("missing recent events or log lines")
	}

	csvRec := poolExportRequest(t, s, http.MethodGet, "/api/export/connection-events.csv")
	if csvRec.Code != 200 {
		t.Fatalf("csv status %d: %s", csvRec.Code, csvRec.Body.String())
	}
	rows, err := csv.NewReader(strings.NewReader(csvRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 251 || rows[1][6] != "client-closed" {
		t.Fatalf("unexpected csv rows: %d", len(rows))
	}
	privKey, _ := db.GetMeta("sv2_authority_privkey")
	for _, secret := range []string{segwit, strings.ToUpper(segwit), legacy, nested, taproot, "rpc-secret-for-export-test", privKey} {
		if secret != "" && (strings.Contains(raw, secret) || strings.Contains(csvRec.Body.String(), secret)) {
			t.Fatalf("export leaked sensitive value %q", secret)
		}
	}

}

func TestPoolLogExportPrivacyLock(t *testing.T) {
	s, db, eng := newBeta4Web(t)
	const wallet = "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	const ip = "192.0.2.77"
	db.RecordConnectionEvent(storage.ConnectionEvent{Worker: "Miner", Address: wallet, PortName: "Orbit", Event: "disconnected", RemoteIP: ip, Reason: "write-error " + wallet})
	if err := db.RecordShare(storage.ShareInput{Worker: wallet, Address: wallet, PortName: "Orbit", Stale: true, RejectReason: "stale-job"}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordBlock(storage.BlockRecord{FoundAt: time.Now().Unix(), Height: 123, PayoutWallet: wallet, FiatValueGBP: 98765.43}); err != nil {
		t.Fatal(err)
	}
	eng.EmitEvent(stratum.LiveEvent{Type: "block_found", Payload: map[string]any{"height": 123, "total_btc": 3.125, "marker": "private-block-marker"}})
	poollog.Capture([]byte("[sv1] *** BLOCK FOUND & ACCEPTED! private-block-log-marker ***"))
	poollog.Capture([]byte("[test] disconnected from " + ip + " and [2001:db8::1]:1234"))

	if err := db.SetPrivacyPassword("privacy-test-password"); err != nil {
		t.Fatal(err)
	}
	d, raw := poolExportJSON(t, s)
	priv := d["privacy"].(map[string]any)
	if priv["privacy_lock_enabled"] != true || priv["wallets"] != "hidden" {
		t.Fatalf("privacy metadata: %v", priv)
	}
	csvRaw := poolExportRequest(t, s, http.MethodGet, "/api/export/connection-events.csv").Body.String()
	for _, secret := range []string{wallet, wallet[:8], wallet[len(wallet)-5:], ip, "2001:db8::1", "private-block-marker", "private-block-log-marker", "98765.43", "privacy-test-password"} {
		if strings.Contains(raw, secret) || strings.Contains(csvRaw, secret) {
			t.Fatalf("locked export leaked %q", secret)
		}
	}
	ev := d["connection_events"].(map[string]any)["events"].([]any)[0].(map[string]any)
	if ev["address"] != hiddenExportValue || ev["remote_ip"] != hiddenExportValue || ev["worker"] != "Miner" {
		t.Fatalf("locked event: %v", ev)
	}

	if err := db.SetPrivacyPassword(""); err != nil {
		t.Fatal(err)
	}
	d, raw = poolExportJSON(t, s)
	if d["privacy"].(map[string]any)["privacy_lock_enabled"] != false || !strings.Contains(raw, maskExportWallet(wallet, false)) {
		t.Fatal("unlocked export should contain masked wallet")
	}
	if strings.Contains(raw, wallet) {
		t.Fatal("unlocked export leaked full wallet")
	}
}

func TestPoolLogExportLimitsMethodsAndCSVSafety(t *testing.T) {
	s, db, _ := newBeta4Web(t)
	d, _ := poolExportJSON(t, s)
	if got := d["connection_events"].(map[string]any)["events"].([]any); len(got) != 0 {
		t.Fatalf("empty export events: %v", got)
	}
	db.RecordConnectionEvent(storage.ConnectionEvent{Worker: "=SUM(1,2)", PortName: "Orbit", Event: "connected", UserAgent: "@formula"})
	csvRaw := poolExportRequest(t, s, http.MethodGet, "/api/export/connection-events.csv").Body.String()
	rows, err := csv.NewReader(strings.NewReader(csvRaw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if rows[1][2] != "'=SUM(1,2)" || rows[1][7] != "'@formula" {
		t.Fatalf("unsafe csv: %v", rows[1])
	}
	for _, path := range []string{"/api/export/pool-log.json", "/api/export/connection-events.csv"} {
		if rec := poolExportRequest(t, s, http.MethodPost, path); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s POST = %d", path, rec.Code)
		}
		if rec := poolExportRequest(t, s, http.MethodHead, path); rec.Code != 200 || rec.Body.Len() != 0 {
			t.Fatalf("%s HEAD = %d, %d bytes", path, rec.Code, rec.Body.Len())
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		s.srv.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s cross-site = %d", path, rec.Code)
		}
	}
	_ = db.Close()
	for _, path := range []string{"/api/export/pool-log.json", "/api/export/connection-events.csv"} {
		rec := poolExportRequest(t, s, http.MethodGet, path)
		if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Disposition") != "" {
			t.Fatalf("%s with closed db = %d %v", path, rec.Code, rec.Header())
		}
	}
}

func TestPoolLogExportIncludesConnectedMiner(t *testing.T) {
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cfg := config.Config{Network: "mainnet", BindAddr: "127.0.0.1", SparkPort: port}
	eng, err := stratum.NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Stop()
	st := eng.Settings()
	st.SparkEnabled, st.OrbitEnabled, st.SupernovaEnabled, st.SV2Enabled = true, false, false, false
	st.FamilyMode = ""
	st.ZMQEnabled = false
	if err := eng.ApplySettings(st); err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()
	const wallet = "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	enc := json.NewEncoder(c)
	_ = enc.Encode(map[string]any{"id": 1, "method": "mining.subscribe", "params": []any{"hcukOS/test"}})
	_ = enc.Encode(map[string]any{"id": 2, "method": "mining.authorize", "params": []any{wallet + ".LiveMiner", "x"}})
	deadline := time.Now().Add(3 * time.Second)
	for len(eng.ActiveMiners("all")) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s := NewServer(cfg, db, eng, nil)
	d, raw := poolExportJSON(t, s)
	miners := d["miners"].([]any)
	if len(miners) != 1 {
		t.Fatalf("miners = %v", miners)
	}
	m := miners[0].(map[string]any)
	if m["worker"] != "LiveMiner" || m["user_agent"] != "hcukOS/test" || m["address"] != maskExportWallet(wallet, false) {
		t.Fatalf("miner = %v", m)
	}
	for _, key := range []string{"hashrate_hps", "current_diff"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("miner missing %s", key)
		}
	}
	if d["port_status"].(map[string]any)["Spark"] != true {
		t.Fatal("Spark should be listening")
	}
	if strings.Contains(raw, wallet) {
		t.Fatal("live miner wallet leaked")
	}
}
