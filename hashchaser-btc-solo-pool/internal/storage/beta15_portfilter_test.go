package storage

import (
	"path/filepath"
	"testing"
)

func TestBeta15MultiPortFilterQueries(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	// Seed shares across 3 ports
	for _, s := range []ShareInput{
		{Worker: "W1", Address: "bc1q1", PortName: "Orbit", AssignedDiff: 100, ShareDiff: 500, Accepted: true},
		{Worker: "W1", Address: "bc1q1", PortName: "Orbit", AssignedDiff: 100, ShareDiff: 200, Accepted: false, RejectReason: "duplicate-share"},
		{Worker: "W2", Address: "bc1q2", PortName: "SV2", AssignedDiff: 100, ShareDiff: 1500, Accepted: true},
		{Worker: "W3", Address: "bc1q3", PortName: "Spark", AssignedDiff: 1, ShareDiff: 50, Accepted: true},
	} {
		if err := db.RecordShare(s); err != nil {
			t.Fatalf("record share: %v", err)
		}
	}

	hOrbit := db.GetShareHealth("Orbit")
	hSV2 := db.GetShareHealth("SV2")
	hCombo := db.GetShareHealth("Orbit,SV2")
	if hCombo.Accepted != hOrbit.Accepted+hSV2.Accepted || hCombo.Rejected != hOrbit.Rejected+hSV2.Rejected {
		t.Fatalf("Orbit+SV2 mismatch: combo=%+v orbit=%+v sv2=%+v", hCombo, hOrbit, hSV2)
	}

	topCombo := db.GetTopShares("Orbit,SV2", 1e12, 10)
	if len(topCombo) != 2 || topCombo[0].ShareDiff != 1500 || topCombo[1].ShareDiff != 500 {
		t.Fatalf("unexpected combined top shares: %+v", topCombo)
	}

	winCombo := db.GetBestShareWindows("Orbit,SV2", 1e12)
	if winCombo[len(winCombo)-1].BestDiff != 1500 {
		t.Fatalf("expected all-time best 1500 for Orbit,SV2, got %v", winCombo[len(winCombo)-1].BestDiff)
	}
}
