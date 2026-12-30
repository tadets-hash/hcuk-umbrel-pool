package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestBeta15UpgradeFromBeta14Schema creates a real beta.14 SQLite database (no connection_events.reason
// column, beta.14 settings JSON without hcukos_theme or port_extranonce2), opens it with beta.15,
// and proves zero data loss + clean migration + default values.
func TestBeta15UpgradeFromBeta14Schema(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "hcuk-pool.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
		CREATE TABLE settings (id INTEGER PRIMARY KEY CHECK(id=1), json TEXT NOT NULL);
		INSERT INTO settings(id, json) VALUES(1, '{"spark_enabled":true,"orbit_enabled":true,"custom_tag":"/HashChaserUK/","electricity_rate":0.225}');
		CREATE TABLE connection_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts INTEGER NOT NULL,
			worker TEXT NOT NULL,
			address TEXT NOT NULL,
			port_name TEXT NOT NULL,
			event TEXT NOT NULL,
			user_agent TEXT NOT NULL DEFAULT '',
			remote_ip TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO connection_events(ts, worker, address, port_name, event, user_agent, remote_ip)
		VALUES(1766900000, 'Tabit', 'bc1qtest', 'Orbit', 'connected', 'NerdQX', '192.168.50.154');
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	// Open with beta.15 storage.Open -> must migrate cleanly without losing rows or settings
	db, err := Open(dataDir)
	if err != nil {
		t.Fatalf("beta.15 Open failed on beta.14 DB: %v", err)
	}
	defer db.Close()

	s, err := db.LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if s.CustomTag != "/HashChaserUK/" || !s.OrbitEnabled {
		t.Fatalf("beta.14 settings lost during upgrade: %+v", s)
	}
	if s.HcukOSTheme != "subtle" {
		t.Fatalf("expected default HcukOSTheme=subtle on upgrade, got %q", s.HcukOSTheme)
	}

	evs := db.ListConnectionEvents(200)
	if len(evs) != 1 || evs[0].Worker != "Tabit" || evs[0].Reason != "" {
		t.Fatalf("beta.14 connection_events lost or corrupt after migration: %+v", evs)
	}

	// Recording a new beta.15 event with reason must succeed
	db.RecordConnectionEvent(ConnectionEvent{
		Worker: "Procyon", Address: "bc1qtest", PortName: "Supernova",
		Event: "disconnected", RemoteIP: "192.168.50.99", Reason: "write-error: i/o timeout",
	})
	evs2 := db.ListConnectionEvents(200)
	if len(evs2) != 2 || evs2[0].Reason != "write-error: i/o timeout" {
		t.Fatalf("unexpected events after beta.15 write: %+v", evs2)
	}
}
