package storage

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBeta23FrozenPctMigrationAndBackfill(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC)
	// historic shares (no find-time diff stored, as before beta.23)
	for i, sd := range []float64{117091278.38782758, 139567451.19906023, 5e6} {
		if err := db.RecordShare(ShareInput{Time: t0.Add(time.Duration(i) * time.Hour), Worker: []string{"Elnath", "Trapezium  D", "Procyon"}[i], PortName: "Orbit", ShareDiff: sd, AssignedDiff: 1000, Accepted: true}); err != nil {
			t.Fatal(err)
		}
	}
	// new share with find-time difficulty stored
	if err := db.RecordShare(ShareInput{Time: t0.Add(5 * time.Hour), Worker: "Saiph", PortName: "Orbit", ShareDiff: 2e7, AssignedDiff: 1000, Accepted: true, NetDiffAtFind: 1e9}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordNearMiss(t0.Unix(), "Elnath", "Orbit", 117091278.38782758, 471930508.7376766, 24.81112710873985, 1); err != nil {
		t.Fatal(err)
	}
	before := db.GetLifetimeShareCounts
	_ = before
	n, err := db.BackfillFrozenFromNearMisses()
	if err != nil || n != 1 {
		t.Fatalf("near-miss backfill n=%d err=%v", n, err)
	}
	pts := []ChainDiffPoint{{TS: t0.Add(-time.Hour).Unix(), Diff: 9.55e8}, {TS: t0.Add(90 * time.Minute).Unix(), Diff: 2.0e9}}
	n, err = db.BackfillFrozenFromChain(pts)
	if err != nil || n != 2 {
		t.Fatalf("chain backfill n=%d err=%v", n, err)
	}
	db.Close()

	// reopen: migration must be idempotent and keep all rows
	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var cnt int
	_ = db.sql.QueryRow(`SELECT COUNT(*) FROM shares`).Scan(&cnt)
	if cnt != 4 {
		t.Fatalf("share rows = %d, want 4", cnt)
	}
	top := db.GetTopShares("all", 5e9 /* live diff changed */, 10)
	want := map[string]float64{
		"Elnath":       24.81112710873985,
		"Trapezium  D": 139567451.19906023 / 9.55e8 * 100,
		"Procyon":      5e6 / 2.0e9 * 100,
		"Saiph":        2.0,
	}
	for _, e := range top {
		if d := e.PctOfDiff - want[e.Worker]; d > 1e-6 || d < -1e-6 {
			t.Errorf("%s pct=%v want %v", e.Worker, e.PctOfDiff, want[e.Worker])
		}
	}
	for _, w := range db.GetBestShareWindows("all", 5e9) {
		if w.Label == "ALL-TIME BEST" && (w.PctOfDiff < 14.61 || w.PctOfDiff > 14.62) {
			t.Errorf("all-time pct=%v want ~14.6149 (frozen at 955M)", w.PctOfDiff)
		}
	}
	hm := db.GetHeatmapDays("all", "2026-12-31", "2026-12-31", 5e9)
	if len(hm) != 1 || !hm[0].PoolBest {
		t.Fatalf("heatmap = %+v", hm)
	}
	_ = filepath.Separator
}

func TestBeta23FrozenPctFallback(t *testing.T) {
	if got := FrozenPct(0, 50, 100); got != 50 {
		t.Errorf("fallback got %v", got)
	}
	if got := FrozenPct(12.5, 50, 100); got != 12.5 {
		t.Errorf("frozen got %v", got)
	}
}
