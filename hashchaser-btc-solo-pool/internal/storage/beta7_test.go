package storage

import (
	"testing"
	"time"
)

func TestBeta7SteppedMilestoneHighlight(t *testing.T) {
	longer := []int{7, 30, 60, 90, 120, 150, 180, 210, 240, 270, 300, 330, 365}
	prev := map[int]int{7: 1, 30: 7, 60: 30, 90: 60, 120: 90, 150: 120, 180: 150, 210: 180, 240: 210, 270: 240, 300: 270, 330: 300, 365: 330}

	// Day 1: only ALL-TIME and 24H (with a share) are highlighted.
	if !SteppedMilestoneHighlight(0, 0.2, true) {
		t.Fatalf("ALL-TIME must always be highlighted")
	}
	if !SteppedMilestoneHighlight(0, 0.2, false) {
		t.Fatalf("ALL-TIME must always be highlighted even before shares")
	}
	if !SteppedMilestoneHighlight(1, 0.2, true) {
		t.Fatalf("24H must be highlighted from Day 1 once a share exists")
	}
	if SteppedMilestoneHighlight(1, 0.2, false) {
		t.Fatalf("24H must stay dimmed before any share exists")
	}
	for _, d := range longer {
		if SteppedMilestoneHighlight(d, 0.9, true) {
			t.Fatalf("%dD must be dimmed on Day 1", d)
		}
	}

	for _, d := range longer {
		p := float64(prev[d])
		if SteppedMilestoneHighlight(d, p, true) {
			t.Fatalf("%dD must stay dimmed at exactly %v days", d, p)
		}
		if !SteppedMilestoneHighlight(d, p+0.01, true) {
			t.Fatalf("%dD must highlight once history exceeds %v days", d, p)
		}
	}
	// Explicit boundaries from the locked rule.
	if !SteppedMilestoneHighlight(7, 1.5, true) || SteppedMilestoneHighlight(7, 1.0, true) {
		t.Fatalf("7D highlights on Day 2 (>1d)")
	}
	if SteppedMilestoneHighlight(30, 7.0, true) {
		t.Fatalf("30D must stay dimmed until history exceeds 7 days")
	}
	if !SteppedMilestoneHighlight(30, 8, true) {
		t.Fatalf("30D highlights on Day 8")
	}
	if SteppedMilestoneHighlight(365, 330, true) || !SteppedMilestoneHighlight(365, 331, true) {
		t.Fatalf("365D highlights on Day 331 (>330d)")
	}
}

func TestBeta7BestShareWindowsExposeHighlightAndHistory(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	wins := db.GetBestShareWindows("all", 1e14)
	if len(wins) != 15 {
		t.Fatalf("expected 15 windows, got %d", len(wins))
	}
	for _, w := range wins {
		if w.Days == 0 && !w.Highlight {
			t.Fatalf("ALL-TIME window must be highlighted")
		}
		if w.Days > 1 && w.Highlight {
			t.Fatalf("%s must be dimmed on a fresh pool", w.Label)
		}
		if w.Days == 1 && w.Highlight {
			t.Fatalf("24H must be dimmed before any share")
		}
	}
	if db.HistoryDays(time.Now().UTC()) < 0 {
		t.Fatalf("history days negative")
	}
	if db.FirstShareTS() != 0 {
		t.Fatalf("fresh db should have no shares")
	}

	// Backdate pool history to 8 days: 7D and 30D become highlighted, 60D stays dimmed.
	old := time.Now().UTC().Add(-8 * 24 * time.Hour).Unix()
	if _, err := db.sql.Exec("UPDATE kv_meta SET v = ? WHERE k = 'first_boot_ts'", old); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	wins = db.GetBestShareWindows("all", 1e14)
	got := map[int]bool{}
	for _, w := range wins {
		got[w.Days] = w.Highlight
	}
	if !got[7] || !got[30] {
		t.Fatalf("after 8 days 7D and 30D must be highlighted: %v", got)
	}
	if got[60] {
		t.Fatalf("after 8 days 60D must still be dimmed")
	}
}
