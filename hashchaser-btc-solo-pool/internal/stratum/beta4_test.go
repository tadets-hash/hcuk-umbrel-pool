package stratum

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

const beta4TestAddr = "bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q"

func newBeta4Engine(t *testing.T) (*PoolEngine, *storage.DB) {
	t.Helper()
	db, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open temp db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	engine, err := NewPoolEngine(config.Config{Network: "mainnet"}, db, nil)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	return engine, db
}

func templateForBeta4() *bitcoin.BlockTemplate {
	return &bitcoin.BlockTemplate{
		Version: 0x20000000, PreviousBlockHash: "000000000000000000024bead8df69990852c202db0e0097c1a12ea637d7e96d",
		Height: 981256, Bits: "17034219", CurTime: 1766450000, CoinbaseValue: 312500000,
	}
}

func beta4Session(t *testing.T, e *PoolEngine, spec PortSpec, id string) (*sv1Session, *bufio.Scanner) {
	t.Helper()
	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = srv.Close(); _ = cli.Close() })
	s := &sv1Session{
		engine: e, conn: srv, portSpec: spec, id: id, extranonce1: []byte{0, 0, 0, 1},
		remoteIP: "192.168.50.77", writer: bufio.NewWriter(srv), currentDiff: spec.StartDiff,
		jobs: make(map[string]*sv1Job), seenShares: make(map[string]struct{}),
		connectedAt: time.Now().UTC(), lastVarDiffAt: time.Now().UTC(),
	}
	return s, bufio.NewScanner(cli)
}

func famSpec() PortSpec {
	return PortSpec{Name: "Family", Port: 4337, Protocol: "SV1", StartDiff: 512, MinDiff: 0.001, MaxDiff: 1e12, IsFamily: true}
}

func TestPortRolesDefaultAndPersist(t *testing.T) {
	e, db := newBeta4Engine(t)
	for _, n := range []string{"Spark", "Orbit", "Supernova", "SV2"} {
		if e.PortIsFamily(n) {
			t.Errorf("%s should default to Solo", n)
		}
	}
	if !e.PortIsFamily("Family") {
		t.Errorf("Family :4337 should default to Family")
	}

	s := e.Settings()
	s.PortModes = map[string]string{"Spark": "family", "Family": "solo", "Orbit": "bogus"}
	s.SparkEnabled, s.OrbitEnabled, s.SV2Enabled = false, false, false
	if err := e.ApplySettings(s); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !e.PortIsFamily("Spark") || e.PortIsFamily("Family") || e.PortIsFamily("Orbit") {
		t.Fatalf("roles not applied: %+v", e.PortRoles())
	}
	loaded, err := db.LoadSettings()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.PortModes["Spark"] != "family" || loaded.PortModes["Family"] != "solo" || loaded.PortModes["Orbit"] != "solo" {
		t.Fatalf("roles not persisted/normalised: %+v", loaded.PortModes)
	}

}

func TestPortRoleChangesPayoutOutputs(t *testing.T) {
	e, _ := newBeta4Engine(t)
	st := e.Settings()
	st.FamilyMode = "prop"
	e.mu.Lock()
	e.settings = st
	e.mu.Unlock()
	tpl := templateForBeta4()
	spark := PortSpec{Name: "Spark", Port: 4331, StartDiff: 0.5, MinDiff: 0.001, MaxDiff: 65536}

	outs, mode, err := e.BuildPayoutOutputsForSession(spark, beta4TestAddr, tpl)
	if err != nil || mode != "solo" || len(outs) != 1 || outs[0].ValueSats != tpl.CoinbaseValue {
		t.Fatalf("spark solo payout wrong: mode=%s outs=%+v err=%v", mode, outs, err)
	}
	fam := famSpec()
	_, mode, err = e.BuildPayoutOutputsForSession(fam, beta4TestAddr, tpl)
	if err != nil || mode != "prop" {
		t.Fatalf("family port should use family mode prop, got %s err=%v", mode, err)
	}

	s := e.Settings()
	s.PortModes = map[string]string{"Spark": "family", "Family": "solo"}
	s.SparkEnabled, s.OrbitEnabled, s.SV2Enabled = false, false, false
	if err := e.ApplySettings(s); err != nil {
		t.Fatalf("apply: %v", err)
	}
	_, mode, _ = e.BuildPayoutOutputsForSession(spark, beta4TestAddr, tpl)
	if mode != "prop" {
		t.Fatalf("spark switched to Family should pay Family mode, got %s", mode)
	}
	outs, mode, _ = e.BuildPayoutOutputsForSession(fam, beta4TestAddr, tpl)
	if mode != "solo" || len(outs) != 1 {
		t.Fatalf("family port switched to Solo should pay solo, got %s %+v", mode, outs)
	}
	// Family ports get the full VarDiff range.
	if mn, mx := e.diffLimits(spark); mn != 0.001 || mx != 1e12 {
		t.Fatalf("family spark limits = %f..%f", mn, mx)
	}
}

func TestSmartUserAgentStartDiffOnFamilyPort(t *testing.T) {
	cases := map[string]float64{
		"NerdMinerV2/1.6.2": 0.002,
		"NMMiner":           0.002,
		"ESP32":             0.002,
		"BitMaker":          0.002,
		"bitaxe/BM1370":     1024,
		"NerdQAxe++":        1024,
		"NerdQX":            1024,
		"Antminer S19j Pro": 16384,
		"cgminer/Avalon":    16384,
		"WhatsMiner":        16384,
	}
	for ua, want := range cases {
		got, ok := SmartFamilyStartDiff(ua)
		if !ok || got != want {
			t.Errorf("SmartFamilyStartDiff(%q) = %f,%v want %f", ua, got, ok, want)
		}
	}
	if _, ok := SmartFamilyStartDiff("something-unknown"); ok {
		t.Errorf("unknown UA should not be classified")
	}

	e, _ := newBeta4Engine(t)
	st := e.Settings()
	st.FamilyMode = "prop"
	st.SparkEnabled, st.OrbitEnabled, st.SV2Enabled = false, false, false
	_ = e.ApplySettings(st)

	for ua, want := range map[string]float64{"NerdMinerV2/1.6.2": 0.002, "bitaxe/BM1370": 1024, "Antminer S21": 16384} {
		s, sc := beta4Session(t, e, famSpec(), "id-"+ua)
		go func() {
			for sc.Scan() {
			}
		}()
		sub, _ := json.Marshal([]string{ua})
		s.handleRequest(sv1Request{ID: 1, Method: "mining.subscribe", Params: sub})
		if s.currentDiff != want {
			t.Errorf("family start diff for %q = %f want %f", ua, s.currentDiff, want)
		}
	}

	// Solo ports keep their port start diff for Bitaxe-class devices.
	orbit := PortSpec{Name: "Orbit", Port: 4333, StartDiff: 1024, MinDiff: 1, MaxDiff: 1e9}
	s, sc := beta4Session(t, e, orbit, "orbit1")
	go func() {
		for sc.Scan() {
		}
	}()
	s.currentDiff = 1024
	sub, _ := json.Marshal([]string{"Antminer S19"})
	s.handleRequest(sv1Request{ID: 1, Method: "mining.subscribe", Params: sub})
	if s.currentDiff != 1024 {
		t.Errorf("solo Orbit start diff changed to %f", s.currentDiff)
	}
}

func TestGentleVarDiffProfileForESP32NerdMiner(t *testing.T) {
	if !lowHashProfile("NerdMinerV2/1.6.2", 5) || !lowHashProfile("unknown", 0.05) || lowHashProfile("bitaxe", 1024) {
		t.Fatalf("lowHashProfile classification wrong")
	}
	e, _ := newBeta4Engine(t)
	spark := PortSpec{Name: "Spark", Port: 4331, StartDiff: 0.5, MinDiff: 0.001, MaxDiff: 65536}

	// Subscribe as NerdMiner -> start diff ~0.002
	s, sc := beta4Session(t, e, spark, "cyd01")
	go func() {
		for sc.Scan() {
		}
	}()
	sub, _ := json.Marshal([]string{"NerdMinerV2/1.6.2"})
	s.handleRequest(sv1Request{ID: 1, Method: "mining.subscribe", Params: sub})
	if s.currentDiff != 0.002 {
		t.Fatalf("NerdMiner start diff = %f want 0.002", s.currentDiff)
	}

	// mining.suggest_difficulty >= 0.001 honoured
	s2, sc2 := beta4Session(t, e, spark, "cyd02")
	go func() {
		for sc2.Scan() {
		}
	}()
	s2.handleRequest(sv1Request{ID: 1, Method: "mining.subscribe", Params: sub})
	s2.handleRequest(sv1Request{ID: 2, Method: "mining.suggest_difficulty", Params: json.RawMessage("[0.001]")})
	if s2.currentDiff != 0.001 {
		t.Fatalf("suggested diff 0.001 not honoured, got %f", s2.currentDiff)
	}

	// 60 s elapsed: standard profile would adjust, gentle profile must wait >= 120 s.
	s.mu.Lock()
	s.lastVarDiffAt = time.Now().UTC().Add(-60 * time.Second)
	s.sharesSinceVD = 60 // ~1 share/s
	s.mu.Unlock()
	before := s.currentDiff
	s.maybeAdjustVarDiff()
	if s.currentDiff != before {
		t.Fatalf("gentle profile adjusted after only 60 s: %f -> %f", before, s.currentDiff)
	}

	// 130 s elapsed, average ~2.17 s/share: target 30 s -> ratio ~13.8, well past 50 % deadband -> adjust.
	s.mu.Lock()
	s.lastVarDiffAt = time.Now().UTC().Add(-130 * time.Second)
	s.sharesSinceVD = 60
	s.mu.Unlock()
	s.maybeAdjustVarDiff()
	if s.currentDiff <= before {
		t.Fatalf("gentle profile should raise diff after 130 s of fast shares, got %f", s.currentDiff)
	}

	// Deadband: 130 s, ~40 s/share -> ratio 0.75 (25 % change) stays inside the 50 % deadband.
	s.mu.Lock()
	s.currentDiff = 0.01
	s.lastVarDiffAt = time.Now().UTC().Add(-130 * time.Second)
	s.sharesSinceVD = 4 // avg 32.5 s -> newDiff ~0.00923, change ~7.7%
	s.mu.Unlock()
	s.maybeAdjustVarDiff()
	if s.currentDiff != 0.01 {
		t.Fatalf("small change should stay within deadband, got %f", s.currentDiff)
	}
	s.mu.Lock()
	s.currentDiff = 0.01
	s.lastVarDiffAt = time.Now().UTC().Add(-130 * time.Second)
	s.sharesSinceVD = 6 // avg ~21.7 s -> newDiff ~0.0138, ~38 % change: inside 50 % deadband
	s.mu.Unlock()
	s.maybeAdjustVarDiff()
	if s.currentDiff != 0.01 {
		t.Fatalf("38%% change should stay within 50%% deadband, got %f", s.currentDiff)
	}
}

func TestStratumClientListAndKick(t *testing.T) {
	e, _ := newBeta4Engine(t)
	spark := PortSpec{Name: "Spark", Port: 4331, StartDiff: 0.5, MinDiff: 0.001, MaxDiff: 65536}
	s, sc := beta4Session(t, e, spark, "cli1")
	go func() {
		for sc.Scan() {
		}
	}()
	e.mu.Lock()
	e.sessions[s.id] = s
	e.mu.Unlock()
	s.userAgent = "bitaxe/BM1370"
	s.handleRequest(sv1Request{ID: 1, Method: "mining.authorize", Params: json.RawMessage("[\"" + beta4TestAddr + ".Tabit\",\"x\"]")})
	s.recordReject(s.worker, s.address, 1, false, "low-difficulty-share", 0)

	list := e.StratumClients()
	if len(list) != 1 {
		t.Fatalf("want 1 client, got %d", len(list))
	}
	c := list[0]
	if c.Worker != "Tabit" || c.Port != 4331 || c.PortRole != "solo" || c.UserAgent != "bitaxe/BM1370" ||
		c.RemoteIP != "192.168.50.77" || c.Rejected != 1 || c.LastReject != "low-difficulty-share" || c.LastShareAgeS != -1 {
		t.Fatalf("unexpected client metadata: %+v", c)
	}
	if c.RejectPct != 100 {
		t.Fatalf("reject pct = %f want 100", c.RejectPct)
	}

	if _, err := e.KickClient("missing"); err == nil {
		t.Fatalf("kicking unknown id should fail")
	}
	kicked, err := e.KickClient("cli1")
	if err != nil || kicked.Worker != "Tabit" {
		t.Fatalf("kick failed: %+v %v", kicked, err)
	}
	if len(e.StratumClients()) != 0 {
		t.Fatalf("client still listed after kick")
	}
}
