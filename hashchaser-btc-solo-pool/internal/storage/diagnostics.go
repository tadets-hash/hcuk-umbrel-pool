package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const DiagnosticConnectionLimit = 10000
const diagnosticWorkerLimit = 1000

type DiagnosticShareStats struct {
	PortName      string           `json:"port_name,omitempty"`
	Worker        string           `json:"worker,omitempty"`
	Address       string           `json:"address,omitempty"`
	Accepted      int64            `json:"accepted"`
	Rejected      int64            `json:"rejected"`
	Stale         int64            `json:"stale"`
	AcceptedPct   float64          `json:"accepted_pct"`
	StalePct      float64          `json:"stale_pct"`
	AvgLatencyMs  float64          `json:"avg_latency_ms"`
	RejectReasons map[string]int64 `json:"reject_reasons"`
	StaleReasons  map[string]int64 `json:"stale_reasons"`
	latencySum    float64
}

type DiagnosticShareWindow struct {
	Since            string                  `json:"since,omitempty"`
	Total            *DiagnosticShareStats   `json:"total"`
	PerPort          []*DiagnosticShareStats `json:"per_port"`
	PerWorker        []*DiagnosticShareStats `json:"per_worker"`
	PerWorkerPort    []*DiagnosticShareStats `json:"per_worker_port"`
	WorkersTruncated bool                    `json:"workers_truncated"`
}

type DiagnosticConnections struct {
	TotalStored int64             `json:"total_stored"`
	Included    int               `json:"included"`
	Limit       int               `json:"limit"`
	Truncated   bool              `json:"truncated"`
	Events      []ConnectionEvent `json:"events"`
}

type DiagnosticData struct {
	PrivacyLocked bool
	Connections   DiagnosticConnections
	Last24h       *DiagnosticShareWindow
	Retained      *DiagnosticShareWindow
	ResetTS       int64
	Wallets       []string
	RemoteIPs     []string
}

func newDiagStats(port, worker, address string) *DiagnosticShareStats {
	return &DiagnosticShareStats{PortName: port, Worker: worker, Address: address, RejectReasons: map[string]int64{}, StaleReasons: map[string]int64{}}
}

func finishDiagGroups(m map[string]*DiagnosticShareStats) ([]*DiagnosticShareStats, bool) {
	out := make([]*DiagnosticShareStats, 0, len(m))
	for _, s := range m {
		finishDiagStats(s)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.PortName != b.PortName {
			return a.PortName < b.PortName
		}
		if a.Worker != b.Worker {
			return a.Worker < b.Worker
		}
		return a.Address < b.Address
	})
	if len(out) > diagnosticWorkerLimit {
		return out[:diagnosticWorkerLimit], true
	}
	return out, false
}

func finishDiagStats(s *DiagnosticShareStats) {
	total := s.Accepted + s.Rejected + s.Stale
	if total > 0 {
		s.AcceptedPct = float64(s.Accepted) / float64(total) * 100
		s.StalePct = float64(s.Stale) / float64(total) * 100
		s.AvgLatencyMs = s.latencySum / float64(total)
	} else {
		s.AcceptedPct = 100
	}
}

func addDiagShare(s *DiagnosticShareStats, accepted, stale bool, reason string, count int64, latency float64) {
	switch {
	case accepted:
		s.Accepted += count
	case stale:
		s.Stale += count
		s.StaleReasons[reason] += count
	default:
		s.Rejected += count
		s.RejectReasons[reason] += count
	}
	s.latencySum += latency
}

func diagnosticWindow(tx *sql.Tx, cutoff int64) (*DiagnosticShareWindow, error) {
	w := &DiagnosticShareWindow{Total: newDiagStats("", "", "")}
	if cutoff > 0 {
		w.Since = time.Unix(cutoff, 0).UTC().Format(time.RFC3339)
	}
	rows, err := tx.Query(`SELECT port_name, worker, address, accepted = 1, stale = 1,
		CASE WHEN accepted = 1 THEN '' ELSE COALESCE(NULLIF(TRIM(reject_reason), ''), CASE WHEN stale = 1 THEN 'stale-job' ELSE 'unknown' END) END AS reason,
		COUNT(*), COALESCE(SUM(latency_ms), 0)
		FROM shares WHERE ts >= ?
		GROUP BY 1, 2, 3, 4, 5, 6`, cutoff)
	if err != nil {
		return nil, err
	}
	ports := map[string]*DiagnosticShareStats{}
	workers := map[string]*DiagnosticShareStats{}
	workerPorts := map[string]*DiagnosticShareStats{}
	get := func(m map[string]*DiagnosticShareStats, port, worker, addr string) *DiagnosticShareStats {
		k := fmt.Sprintf("%d:%s%d:%s%d:%s", len(port), port, len(worker), worker, len(addr), addr)
		if m[k] == nil {
			m[k] = newDiagStats(port, worker, addr)
		}
		return m[k]
	}
	for rows.Next() {
		var port, worker, addr, reason string
		var accepted, stale bool
		var count int64
		var latency float64
		if err := rows.Scan(&port, &worker, &addr, &accepted, &stale, &reason, &count, &latency); err != nil {
			rows.Close()
			return nil, err
		}
		// Match dashboard counting: stale takes precedence in the stale total.
		// Normal share records are never both accepted and stale.
		if stale && accepted {
			accepted = false
		}
		addDiagShare(w.Total, accepted, stale, reason, count, latency)
		addDiagShare(get(ports, port, "", ""), accepted, stale, reason, count, latency)
		addDiagShare(get(workers, "", worker, addr), accepted, stale, reason, count, latency)
		addDiagShare(get(workerPorts, port, worker, addr), accepted, stale, reason, count, latency)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	finishDiagStats(w.Total)
	var t1, t2, t3 bool
	w.PerPort, t1 = finishDiagGroups(ports)
	w.PerWorker, t2 = finishDiagGroups(workers)
	w.PerWorkerPort, t3 = finishDiagGroups(workerPorts)
	w.WorkersTruncated = t1 || t2 || t3
	return w, nil
}

func diagnosticConnections(tx *sql.Tx) (DiagnosticConnections, error) {
	c := DiagnosticConnections{Limit: DiagnosticConnectionLimit, Events: []ConnectionEvent{}}
	if err := tx.QueryRow("SELECT COUNT(*) FROM connection_events").Scan(&c.TotalStored); err != nil {
		return c, err
	}
	rows, err := tx.Query(`SELECT id, ts, worker, address, port_name, event, user_agent, remote_ip, COALESCE(reason, '')
		FROM connection_events ORDER BY id DESC LIMIT ?`, DiagnosticConnectionLimit)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var e ConnectionEvent
		if err := rows.Scan(&e.ID, &e.Timestamp, &e.Worker, &e.Address, &e.PortName, &e.Event, &e.UserAgent, &e.RemoteIP, &e.Reason); err != nil {
			return c, err
		}
		if e.Reason == "" {
			if e.Event == "connected" {
				e.Reason = "authorized"
			} else {
				e.Reason = "not recorded"
			}
		}
		c.Events = append(c.Events, e)
	}
	c.Included = len(c.Events)
	c.Truncated = c.TotalStored > int64(c.Included)
	return c, rows.Err()
}

func diagnosticMeta(tx *sql.Tx, key string) (string, error) {
	var v string
	err := tx.QueryRow("SELECT v FROM kv_meta WHERE k = ?", key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// DiagnosticSnapshot reads a consistent, read-only snapshot. It never changes the schema.
func (d *DB) DiagnosticSnapshot(connectionsOnly bool) (*DiagnosticData, error) {
	var tx *sql.Tx
	var err error
	if d.readDB != nil {
		tx, err = d.readDB.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	} else {
		tx, err = d.sql.Begin()
	}
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := &DiagnosticData{}
	lock, err := diagnosticMeta(tx, "privacy_lock_hash")
	if err != nil {
		// Fail closed: never export if the lock state cannot be read.
		return nil, err
	}
	out.PrivacyLocked = lock != ""
	out.Connections, err = diagnosticConnections(tx)
	if err != nil {
		return nil, err
	}
	wallets := map[string]bool{}
	ips := map[string]bool{}
	readSet := func(query string, set map[string]bool) error {
		rows, err := tx.Query(query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v sql.NullString
			if err := rows.Scan(&v); err != nil {
				return err
			}
			if v.Valid && v.String != "" {
				set[v.String] = true
			}
		}
		return rows.Err()
	}
	if err := readSet(`SELECT address FROM connection_events
		UNION SELECT address FROM shares
		UNION SELECT address FROM daily_best_shares
		UNION SELECT payout_wallet FROM blocks_found`, wallets); err != nil {
		return nil, err
	}
	outputs := map[string]bool{}
	if err := readSet("SELECT DISTINCT outputs_json FROM blocks_found", outputs); err != nil {
		return nil, err
	}
	for raw := range outputs {
		var entries []struct {
			Address string `json:"address"`
		}
		if json.Unmarshal([]byte(raw), &entries) == nil {
			for _, e := range entries {
				if e.Address != "" {
					wallets[e.Address] = true
				}
			}
		}
	}
	if out.PrivacyLocked {
		if err := readSet("SELECT DISTINCT remote_ip FROM connection_events", ips); err != nil {
			return nil, err
		}
	}
	for v := range wallets {
		out.Wallets = append(out.Wallets, v)
	}
	for v := range ips {
		out.RemoteIPs = append(out.RemoteIPs, v)
	}
	sort.Strings(out.Wallets)
	sort.Strings(out.RemoteIPs)
	if !connectionsOnly {
		rawReset, err := diagnosticMeta(tx, "share_health_reset_ts")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(rawReset) != "" {
			_, _ = fmt.Sscanf(rawReset, "%d", &out.ResetTS)
		}
		cutoff := time.Now().UTC().Add(-24 * time.Hour).Unix()
		if out.ResetTS > cutoff {
			cutoff = out.ResetTS
		}
		if out.Last24h, err = diagnosticWindow(tx, cutoff); err != nil {
			return nil, err
		}
		// Use a cutoff below any stored timestamp for all retained shares.
		rows, err := tx.Query("SELECT COALESCE(MIN(ts), 0) FROM shares")
		if err != nil {
			return nil, err
		}
		var minTS int64
		if rows.Next() {
			err = rows.Scan(&minTS)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return nil, err
		}
		out.Retained, err = diagnosticWindow(tx, minTS)
		if err != nil {
			return nil, err
		}
		out.Retained.Since = ""
	}
	return out, tx.Commit()
}
