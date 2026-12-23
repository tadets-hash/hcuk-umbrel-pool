package storage

import (
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

func TestBestShareWindowsStrictPerPort(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	shares := []ShareInput{
		{Time: now, Worker: "Tabit", Address: "a", PortName: "Spark", AssignedDiff: 1, ShareDiff: 1200, Accepted: true},
		{Time: now, Worker: "CYD01", Address: "b", PortName: "Family", AssignedDiff: 0.002, ShareDiff: 98000, Accepted: true, FamilyPool: true},
		{Time: now, Worker: "Alnitak", Address: "c", PortName: "Orbit", AssignedDiff: 1024, ShareDiff: 5000, Accepted: true},
	}
	for _, s := range shares {
		if err := db.RecordShare(s); err != nil {
			t.Fatal(err)
		}
	}
	allTime := func(port string) MilestoneWindow {
		w := db.GetBestShareWindows(port, 1e14)
		return w[len(w)-1]
	}
	if w := allTime("Spark"); w.BestDiff != 1200 || w.PortName != "Spark" {
		t.Fatalf("Spark best leaked from another port: %+v", w)
	}
	if w := allTime("Family"); w.BestDiff != 98000 || w.PortName != "Family" {
		t.Fatalf("Family best wrong: %+v", w)
	}
	if w := allTime("Supernova"); w.BestDiff != 0 {
		t.Fatalf("Supernova has no shares but best = %+v", w)
	}
	if w := allTime("all"); w.BestDiff != 98000 {
		t.Fatalf("all-ports best wrong: %+v", w)
	}
	top := db.GetTopShares("Spark", 1e14, 100)
	for _, e := range top {
		if e.PortName != "Spark" {
			t.Fatalf("top shares for Spark include %s", e.PortName)
		}
	}
}

const beta3SettingsJSON = `{"spark_enabled":true,"family_mode":"prop"}`

func TestPortModesPersistAndDefaultOnUpgrade(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Simulate settings saved by beta.3 (no port_modes key).
	if _, err := db.sql.Exec("INSERT INTO kv_meta(k, v) VALUES (?, ?)", "pool_settings", beta3SettingsJSON); err != nil {
		t.Fatal(err)
	}
	s, err := db.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.PortModes["Family"] != "family" || s.PortModes["Spark"] != "solo" || s.PortModes["SV2"] != "solo" || s.FamilyMode != "prop" {
		t.Fatalf("upgrade defaults wrong: %+v mode=%s", s.PortModes, s.FamilyMode)
	}
	s.PortModes["Orbit"] = "family"
	if err := db.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	s2, _ := db.LoadSettings()
	if s2.PortModes["Orbit"] != "family" {
		t.Fatalf("port mode not persisted: %+v", s2.PortModes)
	}
	_ = config.Version
}
