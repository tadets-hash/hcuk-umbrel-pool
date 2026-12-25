package storage

import (
	"testing"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

func TestPoolLinkOverridesPersist(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	s, err := db.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.PoolLinkOverrides) != 0 {
		t.Fatalf("fresh settings should have no overrides: %+v", s.PoolLinkOverrides)
	}
	s.PoolLinkOverrides = []config.PoolLinkOverride{{
		PoolHost:    "pool.example:23336",
		URLTemplate: "https://pool.example/address/#address={address}",
		Label:       "Example",
	}}
	if err := db.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	loaded, err := db.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.PoolLinkOverrides) != 1 || loaded.PoolLinkOverrides[0].PoolHost != "pool.example:23336" || loaded.PoolLinkOverrides[0].URLTemplate != "https://pool.example/address/#address={address}" {
		t.Fatalf("override did not round-trip: %+v", loaded.PoolLinkOverrides)
	}
	if loaded.CustomTag != s.CustomTag || loaded.MempoolURL != s.MempoolURL {
		t.Fatalf("saving overrides changed unrelated settings")
	}
}

func TestNormalizePoolLinkOverrides(t *testing.T) {
	out, err := config.NormalizePoolLinkOverrides([]config.PoolLinkOverride{
		{PoolHost: "  ", URLTemplate: ""},
		{PoolHost: " pool.example ", URLTemplate: " https://dash.example/{address} ", Label: " Dash "},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].PoolHost != "pool.example" || out[0].Label != "Dash" {
		t.Fatalf("unexpected normalize result: %+v", out)
	}
	if _, err := config.NormalizePoolLinkOverrides([]config.PoolLinkOverride{{PoolHost: "pool.example", URLTemplate: "javascript:alert(1)"}}); err == nil {
		t.Fatal("expected non-http template to be rejected")
	}
}
