package storage

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func occupy(t *testing.T, which string, d *DB) func() {
	t.Helper()
	pool := d.sql
	n := 1
	if which == "read" {
		pool = d.readDB
		n = 3
	}
	var closeAll []func()
	release := func() {
		for _, f := range closeAll {
			f()
		}
		closeAll = nil
	}
	t.Cleanup(release)
	for i := 0; i < n; i++ {
		c, err := pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		closeAll = append(closeAll, func() { c.Close() })
	}
	return release
}

func finishes(t *testing.T, name string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("%s blocked", name)
	}
}

func TestDashboardReadsAndMiningWritesDoNotBlockEachOther(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if d.readDB == nil {
		t.Fatal("separate read connections were not opened")
	}
	now := time.Now().UTC()
	if err := d.RecordShare(ShareInput{Time: now, Worker: "A", PortName: "Orbit", ShareDiff: 100, AssignedDiff: 10, Accepted: true}); err != nil {
		t.Fatal(err)
	}

	releaseWriter := occupy(t, "write", d)
	finishes(t, "dashboard reads while writer is busy", func() {
		if got := d.GetTopShares("all", 1000, 10); len(got) != 1 {
			t.Errorf("top shares: %+v", got)
		}
		d.GetBestShareWindows("all", 1000)
		d.GetNearMisses(5)
		d.GetRecentNearMisses24h()
		d.IsPrivacyLocked()
		d.ListBlocks(0, 0)
		if _, err := d.DiagnosticSnapshot(false); err != nil {
			t.Errorf("diagnostics: %v", err)
		}
		if got := d.GetBestSharesLeaderboard("all", 1000, 20); len(got) != 1 {
			t.Errorf("leaderboard: %+v", got)
		}
	})
	releaseWriter()

	releaseReaders := occupy(t, "read", d)
	finishes(t, "share write while all readers are busy", func() {
		if err := d.RecordShare(ShareInput{Time: now, Worker: "B", PortName: "Family", ShareDiff: 200, AssignedDiff: 10, Accepted: true}); err != nil {
			t.Errorf("record share: %v", err)
		}
	})
	releaseReaders()

	if got := d.GetTopShares("all", 1000, 10); len(got) != 2 {
		t.Fatalf("committed write not visible to readers: %+v", got)
	}
	if _, err := d.readDB.Exec("DELETE FROM shares"); err == nil {
		t.Fatal("read connection allowed a write")
	}
}

func TestLeaderboardMatchesOriginalQuery(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { d.Close() }()

	t0 := time.Now().UTC().Add(-time.Hour)
	ports := []string{"Orbit", "Family", "Spark"}
	const total = 120
	for i := 0; i < total; i++ {
		s := ShareInput{
			Time:      t0.Add(time.Duration((i*7)%31) * time.Second),
			Worker:    fmt.Sprintf("worker-%d", i%5),
			Address:   fmt.Sprintf("address-%d", i%3),
			PortName:  ports[i%3],
			ShareDiff: float64(10 + i%17),
			Accepted:  i%11 != 0,
		}
		if err := d.RecordShare(s); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate upgrading an existing database that does not have the new index.
	if _, err := d.sql.Exec("DROP INDEX idx_shares_worker_best"); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	for _, filter := range []string{"all", "Orbit", "Family,Spark", "missing"} {
		q := `SELECT worker, address, port_name, share_diff as bd, ts, COALESCE(pct_of_diff_at_find, 0)
		FROM shares WHERE accepted = 1 AND id IN (
			SELECT id FROM shares s2 WHERE s2.accepted = 1 AND s2.worker = shares.worker AND s2.port_name = shares.port_name
			ORDER BY s2.share_diff DESC, s2.ts ASC LIMIT 1)`
		var args []any
		q, args = appendPortWhere(q, args, filter)
		q += " GROUP BY worker, port_name ORDER BY bd DESC LIMIT 100"
		rows, err := d.sql.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{}
		for rows.Next() {
			var e LeaderboardEntry
			var frozen float64
			if err := rows.Scan(&e.Worker, &e.Address, &e.PortName, &e.BestDiff, &e.Timestamp, &frozen); err != nil {
				t.Fatal(err)
			}
			e.PctOfDiff = FrozenPct(frozen, e.BestDiff, 1000)
			want[fmt.Sprintf("%+v", e)]++
		}
		rows.Close()
		got := d.GetBestSharesLeaderboard(filter, 1000, 100)
		have := map[string]int{}
		for i, e := range got {
			have[fmt.Sprintf("%+v", e)]++
			if i > 0 && got[i-1].BestDiff < e.BestDiff {
				t.Errorf("%s: leaderboard not sorted: %+v", filter, got)
			}
		}
		if !reflect.DeepEqual(want, have) {
			t.Errorf("%s:\nwant %v\ngot  %v", filter, want, have)
		}
	}
	var count int
	if err := d.sql.QueryRow("SELECT COUNT(*) FROM shares").Scan(&count); err != nil || count != total {
		t.Fatalf("share count after upgrade = %d, err %v", count, err)
	}
}
