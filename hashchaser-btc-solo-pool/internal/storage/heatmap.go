package storage

import "time"

// HeatmapDay is one UTC day of the year best-share heatmap (beta.23).
type HeatmapDay struct {
	DayUTC     string  `json:"day_utc"`
	BestDiff   float64 `json:"best_diff"`
	Worker     string  `json:"worker"`
	ShareCount int64   `json:"share_count"`
	PctOfDiff  float64 `json:"pct_of_diff"` // frozen %-of-network-difficulty of the day's best share
	PoolBest   bool    `json:"pool_best"`   // this day set a new all-time pool best (within the port filter)
	BlockFound bool    `json:"block_found"` // a (non-test) block was found on this day
}

// GetHeatmapDays returns per-day best shares for [startDay, endDay] with the frozen
// %-of-difficulty of that day's best share, plus pool-best and block-found markers.
func (d *DB) GetHeatmapDays(portFilter, startDay, endDay string, netDiff float64) []HeatmapDay {
	base := d.GetDailyBestShares(portFilter, startDay, endDay)
	out := make([]HeatmapDay, 0, len(base))
	idx := map[string]int{}
	for _, p := range base {
		idx[p.DayUTC] = len(out)
		out = append(out, HeatmapDay{DayUTC: p.DayUTC, BestDiff: p.BestDiff, Worker: p.Worker, ShareCount: p.ShareCount})
	}
	if len(out) == 0 {
		return out
	}
	startTS, _ := time.Parse("2006-01-02", startDay)
	endTS, _ := time.Parse("2006-01-02", endDay)
	endUnix := endTS.Add(24 * time.Hour).Unix()

	// Frozen pct of each day's best share (highest share_diff that day).
	q := `SELECT ts, share_diff, COALESCE(pct_of_diff_at_find, 0) FROM shares WHERE accepted = 1 AND ts >= ? AND ts < ?`
	args := []any{startTS.Unix(), endUnix}
	q, args = appendPortWhere(q, args, portFilter)
	q += " ORDER BY ts ASC"
	rows, err := d.reader().Query(q, args...)
	if err == nil {
		bestByDay := map[string]float64{}
		for rows.Next() {
			var ts int64
			var sd, frozen float64
			if err := rows.Scan(&ts, &sd, &frozen); err != nil {
				continue
			}
			day := time.Unix(ts, 0).UTC().Format("2006-01-02")
			i, ok := idx[day]
			if !ok {
				continue
			}
			if sd >= bestByDay[day] {
				bestByDay[day] = sd
				out[i].PctOfDiff = FrozenPct(frozen, sd, netDiff)
			}
		}
		rows.Close()
	}

	// Pool-best days: walk all accepted shares chronologically (within the filter) and mark
	// days on which the running all-time best was beaten. The very first share counts as a pool best.
	q2 := `SELECT ts, share_diff FROM shares WHERE accepted = 1`
	var args2 []any
	q2, args2 = appendPortWhere(q2, args2, portFilter)
	q2 += " ORDER BY ts ASC, id ASC"
	if rows2, err := d.reader().Query(q2, args2...); err == nil {
		running := 0.0
		for rows2.Next() {
			var ts int64
			var sd float64
			if err := rows2.Scan(&ts, &sd); err != nil {
				continue
			}
			if sd > running {
				running = sd
				day := time.Unix(ts, 0).UTC().Format("2006-01-02")
				if i, ok := idx[day]; ok {
					out[i].PoolBest = true
				}
			}
		}
		rows2.Close()
	}

	// Block-found days (test blocks excluded).
	if rows3, err := d.reader().Query(`SELECT found_at FROM blocks_found WHERE COALESCE(is_test, 0) = 0`); err == nil {
		for rows3.Next() {
			var ts int64
			if err := rows3.Scan(&ts); err != nil {
				continue
			}
			day := time.Unix(ts, 0).UTC().Format("2006-01-02")
			if i, ok := idx[day]; ok {
				out[i].BlockFound = true
			}
		}
		rows3.Close()
	}
	return out
}
