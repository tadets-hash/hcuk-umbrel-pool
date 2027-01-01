package storage

import (
	"sort"
	"time"
)

// ShareTimeRange returns the earliest and latest timestamps of accepted shares that
// have no frozen find-time difficulty yet (ok=false when there are none).
func (d *DB) PendingFrozenRange() (minTS, maxTS int64, count int64, ok bool) {
	var mn, mx *int64
	err := d.reader().QueryRow(`SELECT MIN(ts), MAX(ts), COUNT(*) FROM shares WHERE accepted = 1 AND COALESCE(pct_of_diff_at_find, 0) = 0`).Scan(&mn, &mx, &count)
	if err != nil || mn == nil || mx == nil || count == 0 {
		return 0, 0, 0, false
	}
	return *mn, *mx, count, true
}

// BackfillFrozenFromNearMisses copies the stored find-time difficulty from the
// near_misses table (recorded at find time since beta.21) into matching shares.
func (d *DB) BackfillFrozenFromNearMisses() (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	res, err := d.sql.Exec(`
		UPDATE shares SET
			net_diff_at_find = (SELECT nm.net_diff FROM near_misses nm WHERE nm.ts = shares.ts AND nm.worker = shares.worker AND ABS(nm.share_diff - shares.share_diff) <= 1e-6 * MAX(1, shares.share_diff) AND nm.net_diff > 0 ORDER BY nm.id LIMIT 1),
			pct_of_diff_at_find = (SELECT nm.pct_of_diff FROM near_misses nm WHERE nm.ts = shares.ts AND nm.worker = shares.worker AND ABS(nm.share_diff - shares.share_diff) <= 1e-6 * MAX(1, shares.share_diff) AND nm.net_diff > 0 ORDER BY nm.id LIMIT 1)
		WHERE accepted = 1 AND COALESCE(pct_of_diff_at_find, 0) = 0
		  AND EXISTS (SELECT 1 FROM near_misses nm WHERE nm.ts = shares.ts AND nm.worker = shares.worker AND ABS(nm.share_diff - shares.share_diff) <= 1e-6 * MAX(1, shares.share_diff) AND nm.net_diff > 0 AND nm.pct_of_diff > 0)`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ChainDiffPoint is the network difficulty in force from time TS until the next point.
type ChainDiffPoint struct {
	TS   int64
	Diff float64
}

// BackfillFrozenFromChain fills frozen %-of-difficulty for historic accepted shares using
// the chain's difficulty history (points sorted by TS). A share gets the difficulty of the
// latest point at or before its timestamp; shares older than the first point use the first.
// Existing rows are only updated, never deleted.
func (d *DB) BackfillFrozenFromChain(points []ChainDiffPoint) (int64, error) {
	if len(points) == 0 {
		return 0, nil
	}
	sort.Slice(points, func(i, j int) bool { return points[i].TS < points[j].TS })
	type row struct {
		id   int64
		ts   int64
		diff float64
	}
	rows, err := d.reader().Query(`SELECT id, ts, share_diff FROM shares WHERE accepted = 1 AND COALESCE(pct_of_diff_at_find, 0) = 0`)
	if err != nil {
		return 0, err
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.ts, &r.diff); err == nil {
			todo = append(todo, r)
		}
	}
	rows.Close()
	var updated int64
	const batch = 5000
	for start := 0; start < len(todo); start += batch {
		end := start + batch
		if end > len(todo) {
			end = len(todo)
		}
		d.mu.Lock()
		tx, err := d.sql.Begin()
		if err != nil {
			d.mu.Unlock()
			return updated, err
		}
		stmt, err := tx.Prepare(`UPDATE shares SET net_diff_at_find = ?, pct_of_diff_at_find = ? WHERE id = ? AND COALESCE(pct_of_diff_at_find, 0) = 0`)
		if err != nil {
			_ = tx.Rollback()
			d.mu.Unlock()
			return updated, err
		}
		for _, r := range todo[start:end] {
			i := sort.Search(len(points), func(i int) bool { return points[i].TS > r.ts }) - 1
			if i < 0 {
				i = 0
			}
			nd := points[i].Diff
			if nd <= 0 || r.diff <= 0 {
				continue
			}
			if _, err := stmt.Exec(nd, (r.diff/nd)*100.0, r.id); err == nil {
				updated++
			}
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			d.mu.Unlock()
			return updated, err
		}
		d.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	return updated, nil
}
