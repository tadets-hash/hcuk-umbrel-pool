package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

type DB struct {
	lifeLoaded  bool
	lifeAcc     int64
	lifeRej     int64
	lifeStale   int64
	sql       *sql.DB
	readDB    *sql.DB
	mu        sync.Mutex
	startedAt time.Time
	coinMu     sync.Mutex
	coinTicker string
}

func Open(dataDir string) (*DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "hcuk-pool.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", dbPath)
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(1) // SQLite single-writer safety

	d := &DB{sql: sqldb, startedAt: time.Now().UTC()}
	if err := d.migrate(); err != nil {
		sqldb.Close()
		return nil, err
	}
	// WAL snapshots let dashboard/history reads proceed without occupying the
	// single writer connection used to record miner shares and templates.
	readers, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err == nil {
		readers.SetMaxOpenConns(3)
		readers.SetMaxIdleConns(3)
		if err = readers.Ping(); err == nil {
			d.readDB = readers
		} else {
			readers.Close()
			log.Printf("[storage] read-only connections unavailable; using the main connection: %v", err)
		}
	} else {
		log.Printf("[storage] read-only connections unavailable; using the main connection: %v", err)
	}
	return d, nil
}

func (d *DB) reader() *sql.DB {
	if d.readDB != nil {
		return d.readDB
	}
	return d.sql
}

func (d *DB) Close() error {
	var err error
	if d.readDB != nil {
		err = d.readDB.Close()
	}
	if werr := d.sql.Close(); werr != nil {
		return werr
	}
	return err
}

func (d *DB) StartedAt() time.Time {
	return d.startedAt
}

func (d *DB) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS kv_meta (
	k TEXT PRIMARY KEY,
	v TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS shares (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	worker TEXT NOT NULL,
	address TEXT NOT NULL,
	port_name TEXT NOT NULL,
	assigned_diff REAL NOT NULL,
	share_diff REAL NOT NULL,
	accepted INTEGER NOT NULL,
	stale INTEGER NOT NULL DEFAULT 0,
	reject_reason TEXT NOT NULL DEFAULT '',
	latency_ms REAL NOT NULL DEFAULT 0,
	family_pool INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_shares_ts ON shares(ts);
CREATE INDEX IF NOT EXISTS idx_shares_family ON shares(family_pool, id);
CREATE INDEX IF NOT EXISTS idx_shares_worker ON shares(worker, ts);

CREATE TABLE IF NOT EXISTS daily_best_shares (
	day_utc TEXT NOT NULL,
	port_name TEXT NOT NULL,
	best_diff REAL NOT NULL,
	worker TEXT NOT NULL,
	address TEXT NOT NULL,
	share_count INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (day_utc, port_name)
);

CREATE TABLE IF NOT EXISTS blocks_found (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	found_at INTEGER NOT NULL,
	coin TEXT NOT NULL DEFAULT 'BTC',
	height INTEGER NOT NULL,
	block_hash TEXT NOT NULL,
	coinbase_txid TEXT NOT NULL,
	payout_wallet TEXT NOT NULL,
	finder_worker TEXT NOT NULL,
	port_name TEXT NOT NULL,
	pool_mode TEXT NOT NULL DEFAULT 'solo',
	subsidy_sats INTEGER NOT NULL,
	fees_sats INTEGER NOT NULL,
	btc_price_gbp REAL NOT NULL,
	fiat_value_gbp REAL NOT NULL,
	outputs_json TEXT NOT NULL DEFAULT '[]',
	is_test INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS connection_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	worker TEXT NOT NULL,
	address TEXT NOT NULL,
	port_name TEXT NOT NULL,
	event TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	remote_ip TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_conn_ts ON connection_events(ts);

CREATE TABLE IF NOT EXISTS near_misses (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	ts           INTEGER NOT NULL,
	worker       TEXT NOT NULL,
	port_name    TEXT NOT NULL,
	share_diff   REAL NOT NULL,
	net_diff     REAL NOT NULL,
	pct_of_diff  REAL NOT NULL,
	height       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_near_misses_ts ON near_misses(ts DESC);
CREATE INDEX IF NOT EXISTS idx_near_misses_pct ON near_misses(pct_of_diff DESC);

CREATE TABLE IF NOT EXISTS miner_wattage (
	worker TEXT PRIMARY KEY,
	watts REAL NOT NULL
);
`
	_, err := d.sql.Exec(schema)
	if err != nil {
		return err
	}
	// Safe upgrade migrations (ignore error if columns already exist)
	_, _ = d.sql.Exec("ALTER TABLE blocks_found ADD COLUMN is_test INTEGER NOT NULL DEFAULT 0")
	_, _ = d.sql.Exec("ALTER TABLE shares ADD COLUMN worker_uptime_sec INTEGER NOT NULL DEFAULT 0")
	_, _ = d.sql.Exec("ALTER TABLE connection_events ADD COLUMN reason TEXT NOT NULL DEFAULT ''")
	// beta.23: frozen %-of-network-difficulty at find time (never drops rows)
	_, _ = d.sql.Exec("ALTER TABLE shares ADD COLUMN net_diff_at_find REAL NOT NULL DEFAULT 0")
	_, _ = d.sql.Exec("ALTER TABLE shares ADD COLUMN pct_of_diff_at_find REAL NOT NULL DEFAULT 0")
	_, _ = d.sql.Exec("CREATE INDEX IF NOT EXISTS idx_shares_accepted_diff ON shares(accepted, share_diff DESC)")
	for _, idx := range []string{
		"CREATE INDEX IF NOT EXISTS idx_shares_health_cover ON shares(ts, accepted, stale, latency_ms)",
		"CREATE INDEX IF NOT EXISTS idx_shares_best_cover ON shares(accepted, share_diff DESC, ts, worker, port_name)",
		"CREATE INDEX IF NOT EXISTS idx_shares_accepted_ts ON shares(accepted, ts)",
		"CREATE INDEX IF NOT EXISTS idx_shares_worker_best ON shares(worker, port_name, share_diff DESC, ts) WHERE accepted = 1",
	} {
		if _, err := d.sql.Exec(idx); err != nil {
			return err
		}
	}

	// Record first_boot_ts if not already set (for 15-window "filling" state)
	var existing string
	err = d.sql.QueryRow("SELECT v FROM kv_meta WHERE k = 'first_boot_ts'").Scan(&existing)
	if err == sql.ErrNoRows {
		_, _ = d.sql.Exec("INSERT INTO kv_meta(k, v) VALUES ('first_boot_ts', ?)", fmt.Sprintf("%d", time.Now().UTC().Unix()))
	}
	return nil
}

func (d *DB) FirstBootTime() time.Time {
	var raw string
	if err := d.reader().QueryRow("SELECT v FROM kv_meta WHERE k = 'first_boot_ts'").Scan(&raw); err == nil {
		var sec int64
		if _, err := fmt.Sscanf(raw, "%d", &sec); err == nil && sec > 0 {
			return time.Unix(sec, 0).UTC()
		}
	}
	return d.startedAt
}

// GetMeta reads a string value from kv_meta.
func (d *DB) GetMeta(key string) (string, bool) {
	var raw string
	if err := d.reader().QueryRow("SELECT v FROM kv_meta WHERE k = ?", key).Scan(&raw); err != nil {
		return "", false
	}
	return raw, true
}

// SetMeta writes or updates a key in kv_meta.
func (d *DB) SetMeta(key, val string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`INSERT INTO kv_meta(k, v) VALUES (?, ?)
		ON CONFLICT(k) DO UPDATE SET v = excluded.v`, key, val)
	return err
}

// --- Settings ---

func (d *DB) LoadSettings() (config.PoolSettings, error) {
	return d.LoadSettingsForCoin(config.CoinBTC)
}

// LoadSettingsForCoin loads saved settings on top of the coin's defaults (BCH beta.2).
func (d *DB) LoadSettingsForCoin(coin string) (config.PoolSettings, error) {
	def := config.DefaultSettingsForCoin(coin)
	var raw string
	err := d.reader().QueryRow("SELECT v FROM kv_meta WHERE k = 'pool_settings'").Scan(&raw)
	if err == sql.ErrNoRows {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		return config.DefaultSettingsForCoin(coin), err
	}
	if c := config.NormalizeCoin(coin); c == config.CoinBCH || c == config.CoinDGB {
		// BCH beta.1 saved BTC defaults on first run: migrate untouched BTC values to BCH defaults.
		btcDef := config.DefaultSettings()
		if def.MempoolURL == btcDef.MempoolURL || def.MempoolURL == "https://mempool.space" {
			def.MempoolURL = ""
		}
		if def.BTCPriceGBP == btcDef.BTCPriceGBP {
			def.BTCPriceGBP = config.ProfileForCoin(coin).DefaultPriceGBP
		}
	}
	// Always enforce locked tag
	def.LockedTag = bitcoin.LockedCoinbaseTag
	baseDef := config.DefaultSettings()
	if def.DonationLightning == "" {
		// Settings saved before the Lightning address existed: fill in the hcukOS default.
		def.DonationLightning = baseDef.DonationLightning
	}
	if def.CosmosObjectStyle == "" {
		def.CosmosObjectStyle = baseDef.CosmosObjectStyle
	}
	if def.CosmosWorkerLabels == "" {
		def.CosmosWorkerLabels = baseDef.CosmosWorkerLabels
	}
	if def.CosmosOrbitSpeed == "" {
		def.CosmosOrbitSpeed = baseDef.CosmosOrbitSpeed
	}
	if def.CosmosBlockStyle == "" {
		def.CosmosBlockStyle = baseDef.CosmosBlockStyle
	}
	if def.CosmosCubeMotion == "" {
		def.CosmosCubeMotion = baseDef.CosmosCubeMotion
	}
	if def.CosmosFocusBannerStyle != "bar" {
		def.CosmosFocusBannerStyle = "pill"
	}
	if def.CosmosDistantGroup == "" {
		def.CosmosDistantGroup = baseDef.CosmosDistantGroup
	}
	if def.CosmosMinerPBDuration == "" {
		def.CosmosMinerPBDuration = baseDef.CosmosMinerPBDuration
	}
	if def.CosmosPoolPBDuration == "" {
		def.CosmosPoolPBDuration = baseDef.CosmosPoolPBDuration
	}
	def.PortModes = config.NormalizePortModes(def.PortModes)
	return def, nil
}

func (d *DB) SaveSettings(s config.PoolSettings) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	s.LockedTag = bitcoin.LockedCoinbaseTag
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT INTO kv_meta(k, v) VALUES ('pool_settings', ?)
		ON CONFLICT(k) DO UPDATE SET v = excluded.v`, string(raw))
	return err
}

// --- Privacy Lock (Blocks & Earnings optional password lock) ---

func (d *DB) IsPrivacyLocked() bool {
	var v string
	err := d.reader().QueryRow("SELECT v FROM kv_meta WHERE k = 'privacy_lock_hash'").Scan(&v)
	return err == nil && v != ""
}

func (d *DB) SetPrivacyPassword(password string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if password == "" {
		_, err := d.sql.Exec("DELETE FROM kv_meta WHERE k = 'privacy_lock_hash'")
		return err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	h := sha256.Sum256(append(salt, []byte(password)...))
	val := hex.EncodeToString(salt) + ":" + hex.EncodeToString(h[:])
	_, err := d.sql.Exec(`INSERT INTO kv_meta(k, v) VALUES ('privacy_lock_hash', ?)
		ON CONFLICT(k) DO UPDATE SET v = excluded.v`, val)
	return err
}

func (d *DB) VerifyPrivacyPassword(password string) bool {
	var val string
	if err := d.reader().QueryRow("SELECT v FROM kv_meta WHERE k = 'privacy_lock_hash'").Scan(&val); err != nil {
		return true // unlocked
	}
	parts := strings.SplitN(val, ":", 2)
	if len(parts) != 2 {
		return false
	}
	salt, err := hex.DecodeString(parts[0])
	if err != nil {
		return false
	}
	h := sha256.Sum256(append(salt, []byte(password)...))
	return hex.EncodeToString(h[:]) == parts[1]
}

// --- Shares ---

type ShareInput struct {
	Time         time.Time
	Worker       string
	Address      string
	PortName     string
	AssignedDiff float64
	ShareDiff    float64
	Accepted     bool
	Stale        bool
	RejectReason string
	LatencyMs       float64
	FamilyPool      bool
	WorkerUptimeSec int64
	// NetDiffAtFind (beta.23): network difficulty when the share was found; freezes pct_of_diff.
	NetDiffAtFind float64
}

func (d *DB) RecordShare(in ShareInput) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lifeLoaded {
		if in.Accepted {
			d.lifeAcc++
		} else if in.Stale {
			d.lifeStale++
		} else {
			d.lifeRej++
		}
	}
	ts := in.Time
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	accInt := 0
	if in.Accepted {
		accInt = 1
	}
	staleInt := 0
	if in.Stale {
		staleInt = 1
	}
	famInt := 0
	if in.FamilyPool {
		famInt = 1
	}
	uptimeSec := in.WorkerUptimeSec
	if uptimeSec < 0 {
		uptimeSec = 0
	}
	netAtFind := 0.0
	pctAtFind := 0.0
	if in.Accepted && in.NetDiffAtFind > 0 && in.ShareDiff > 0 {
		netAtFind = in.NetDiffAtFind
		pctAtFind = (in.ShareDiff / in.NetDiffAtFind) * 100.0
	}
	_, err := d.sql.Exec(`
		INSERT INTO shares(ts, worker, address, port_name, assigned_diff, share_diff, accepted, stale, reject_reason, latency_ms, family_pool, worker_uptime_sec, net_diff_at_find, pct_of_diff_at_find)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ts.Unix(), in.Worker, in.Address, in.PortName, in.AssignedDiff, in.ShareDiff, accInt, staleInt, in.RejectReason, in.LatencyMs, famInt, uptimeSec, netAtFind, pctAtFind,
	)
	if err != nil {
		return err
	}
	if in.Accepted {
		day := ts.UTC().Format("2006-01-02")
		_, _ = d.sql.Exec(`
			INSERT INTO daily_best_shares(day_utc, port_name, best_diff, worker, address, share_count)
			VALUES (?, ?, ?, ?, ?, 1)
			ON CONFLICT(day_utc, port_name) DO UPDATE SET
				share_count = daily_best_shares.share_count + 1,
				worker = CASE WHEN excluded.best_diff > daily_best_shares.best_diff THEN excluded.worker ELSE daily_best_shares.worker END,
				address = CASE WHEN excluded.best_diff > daily_best_shares.best_diff THEN excluded.address ELSE daily_best_shares.address END,
				best_diff = CASE WHEN excluded.best_diff > daily_best_shares.best_diff THEN excluded.best_diff ELSE daily_best_shares.best_diff END`,
			day, in.PortName, in.ShareDiff, in.Worker, in.Address,
		)
	}
	return nil
}

// GetFamilySharesPROP returns accepted shares on the Trusted Family & Friends pool since the last block found on it.
func (d *DB) GetFamilySharesPROP() ([]bitcoin.MinerShareRecord, error) {
	var lastBlockTS int64
	_ = d.reader().QueryRow("SELECT COALESCE(MAX(found_at), 0) FROM blocks_found WHERE port_name = 'Family' OR pool_mode IN ('prop', 'pplns', 'bonus')").Scan(&lastBlockTS)
	rows, err := d.reader().Query(`
		SELECT address, worker, SUM(assigned_diff), MAX(ts)
		FROM shares
		WHERE family_pool = 1 AND accepted = 1 AND ts > ?
		GROUP BY address, worker`, lastBlockTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bitcoin.MinerShareRecord
	for rows.Next() {
		var r bitcoin.MinerShareRecord
		var maxTS int64
		if err := rows.Scan(&r.Address, &r.Worker, &r.Shares, &maxTS); err == nil {
			r.LastShare = time.Unix(maxTS, 0).UTC()
			out = append(out, r)
		}
	}
	return out, nil
}

// GetFamilySharesPPLNS returns accepted shares from the most recent N shares on the Trusted Family & Friends pool.
func (d *DB) GetFamilySharesPPLNS(windowN int) ([]bitcoin.MinerShareRecord, error) {
	if windowN <= 0 {
		windowN = 1000
	}
	rows, err := d.reader().Query(`
		SELECT address, worker, SUM(assigned_diff), MAX(ts)
		FROM (
			SELECT address, worker, assigned_diff, ts
			FROM shares
			WHERE family_pool = 1 AND accepted = 1
			ORDER BY id DESC
			LIMIT ?
		)
		GROUP BY address, worker`, windowN)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bitcoin.MinerShareRecord
	for rows.Next() {
		var r bitcoin.MinerShareRecord
		var maxTS int64
		if err := rows.Scan(&r.Address, &r.Worker, &r.Shares, &maxTS); err == nil {
			r.LastShare = time.Unix(maxTS, 0).UTC()
			out = append(out, r)
		}
	}
	return out, nil
}

// --- Share Health & Stats ---

type ShareHealth struct {
	Accepted     int64   `json:"accepted"`
	Rejected     int64   `json:"rejected"`
	Stale        int64   `json:"stale"`
	AcceptedPct  float64 `json:"accepted_pct"`
	StalePct     float64 `json:"stale_pct"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	SharesPerMin float64 `json:"shares_per_min"`
	Window       string  `json:"window"`
}

func (d *DB) GetShareHealthResetTS() int64 {
	var raw string
	if err := d.reader().QueryRow("SELECT v FROM kv_meta WHERE k = 'share_health_reset_ts'").Scan(&raw); err == nil {
		var sec int64
		if _, err := fmt.Sscanf(raw, "%d", &sec); err == nil && sec > 0 {
			return sec
		}
	}
	return 0
}

// ResetShareHealth sets a watermark timestamp in kv_meta so Share Health counters
// start fresh without deleting historical Best Shares or Blocks Found.
func (d *DB) ResetShareHealth() (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	nowTS := time.Now().UTC().Unix()
	_, err := d.sql.Exec(`INSERT INTO kv_meta(k, v) VALUES ('share_health_reset_ts', ?)
		ON CONFLICT(k) DO UPDATE SET v = excluded.v`, fmt.Sprintf("%d", nowTS))
	return nowTS, err
}

// parsePortFilter splits a single or comma-separated port filter (e.g. "Orbit,SV2").
// Returns nil when all ports should be included.
func parsePortFilter(portFilter string) []string {
	pf := strings.TrimSpace(portFilter)
	if pf == "" || strings.EqualFold(pf, "all") {
		return nil
	}
	parts := strings.Split(pf, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || strings.EqualFold(p, "all") {
			return nil
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func appendPortWhere(clause string, args []any, portFilter string) (string, []any) {
	ports := parsePortFilter(portFilter)
	if len(ports) == 0 {
		return clause, args
	}
	if len(ports) == 1 {
		return clause + " AND port_name = ?", append(args, ports[0])
	}
	ph := strings.Repeat("?,", len(ports))
	ph = ph[:len(ph)-1]
	for _, p := range ports {
		args = append(args, p)
	}
	return clause + " AND port_name IN (" + ph + ")", args
}

func (d *DB) GetShareHealth(portFilter string) ShareHealth {
	var h ShareHealth
	h.Window = "24h"
	now := time.Now().UTC()
	cutoff := now.Add(-24 * time.Hour).Unix()
	if resetTS := d.GetShareHealthResetTS(); resetTS > cutoff {
		cutoff = resetTS
	}
	where := "ts >= ?"
	args := []any{cutoff}
	portWhere := "1=1"
	portArgs := []any{}
	where, args = appendPortWhere(where, args, portFilter)
	portWhere, portArgs = appendPortWhere(portWhere, portArgs, portFilter)
	_ = d.reader().QueryRow(`
		SELECT
			COALESCE(SUM(CASE WHEN accepted = 1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN accepted = 0 AND stale = 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN stale = 1 THEN 1 ELSE 0 END), 0),
			COALESCE(AVG(latency_ms), 0)
		FROM shares WHERE `+where, args...).Scan(&h.Accepted, &h.Rejected, &h.Stale, &h.AvgLatencyMs)
	total := h.Accepted + h.Rejected + h.Stale
	if total > 0 {
		h.AcceptedPct = float64(h.Accepted) / float64(total) * 100.0
		h.StalePct = float64(h.Stale) / float64(total) * 100.0
	} else {
		h.AcceptedPct = 100.0
	}
	since10m := now.Add(-10 * time.Minute).Unix()
	if resetTS := d.GetShareHealthResetTS(); resetTS > since10m {
		since10m = resetTS
	}
	var recent int64
	args10 := append([]any{since10m}, portArgs...)
	_ = d.reader().QueryRow("SELECT COUNT(*) FROM shares WHERE ts >= ? AND "+portWhere, args10...).Scan(&recent)
	h.SharesPerMin = float64(recent) / 10.0
	return h
}

type RejectReasonCount struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// GetRejectBreakdown returns live 24h (or post-reset) rejected/stale share counts grouped by reject_reason.
func (d *DB) GetRejectBreakdown(portFilter string) []RejectReasonCount {
	now := time.Now().UTC()
	cutoff := now.Add(-24 * time.Hour).Unix()
	if resetTS := d.GetShareHealthResetTS(); resetTS > cutoff {
		cutoff = resetTS
	}
	where := "accepted = 0 AND ts >= ?"
	args := []any{cutoff}
	where, args = appendPortWhere(where, args, portFilter)
	rows, err := d.reader().Query(`
		SELECT COALESCE(NULLIF(TRIM(reject_reason), ''), CASE WHEN stale = 1 THEN 'stale-job' ELSE 'unknown' END) AS reason,
		       COUNT(*) AS cnt
		FROM shares
		WHERE `+where+`
		GROUP BY reason
		ORDER BY cnt DESC, reason ASC
		LIMIT 10
	`, args...)
	if err != nil {
		return []RejectReasonCount{}
	}
	defer rows.Close()
	out := make([]RejectReasonCount, 0)
	for rows.Next() {
		var r RejectReasonCount
		if err := rows.Scan(&r.Reason, &r.Count); err == nil {
			out = append(out, r)
		}
	}
	return out
}

// --- 15 hcukOS-Style Best Shares Milestone Windows ---

type MilestoneWindow struct {
	Label      string  `json:"label"`
	Days       int     `json:"days"` // 0 = All-Time
	BestDiff   float64 `json:"best_diff"`
	Worker     string  `json:"worker"`
	PortName   string  `json:"port_name"`
	Timestamp  int64   `json:"timestamp"`
	Filling    bool    `json:"filling"`
	PctOfDiff  float64 `json:"pct_of_diff"`
	Highlight  bool    `json:"highlight"` // beta.7 locked stepped rolling-window highlight rule
}

var MilestoneSpec = []struct {
	Label string
	Days  int
}{
	{"24H BEST", 1},
	{"7D BEST", 7},
	{"30D BEST", 30},
	{"60D BEST", 60},
	{"90D BEST", 90},
	{"120D BEST", 120},
	{"150D BEST", 150},
	{"180D BEST", 180},
	{"210D BEST", 210},
	{"240D BEST", 240},
	{"270D BEST", 270},
	{"300D BEST", 300},
	{"330D BEST", 330},
	{"365D BEST", 365},
	{"ALL-TIME BEST", 0},
}

func (d *DB) GetBestShareWindows(portFilter string, netDiff float64) []MilestoneWindow {
	now := time.Now().UTC()
	poolAgeDays := now.Sub(d.FirstBootTime()).Hours() / 24.0
	historyDays := d.HistoryDays(now)
	hasShare := d.HasAcceptedShares()
	out := make([]MilestoneWindow, 0, len(MilestoneSpec))
	for _, spec := range MilestoneSpec {
		w := MilestoneWindow{
			Label: spec.Label,
			Days:  spec.Days,
		}
		if spec.Days > 1 && poolAgeDays < float64(spec.Days) {
			w.Filling = true
		}
		query := "SELECT share_diff, worker, port_name, ts, COALESCE(pct_of_diff_at_find, 0) FROM shares WHERE accepted = 1"
		var args []any
		if spec.Days > 0 {
			cutoff := now.Add(-time.Duration(spec.Days) * 24 * time.Hour).Unix()
			query += " AND ts >= ?"
			args = append(args, cutoff)
		}
		query, args = appendPortWhere(query, args, portFilter)
		query += " ORDER BY share_diff DESC LIMIT 1"
		var frozen float64
		_ = d.reader().QueryRow(query, args...).Scan(&w.BestDiff, &w.Worker, &w.PortName, &w.Timestamp, &frozen)
		w.PctOfDiff = FrozenPct(frozen, w.BestDiff, netDiff)
		w.Highlight = SteppedMilestoneHighlight(spec.Days, historyDays, hasShare)
		out = append(out, w)
	}
	return out
}

type TopShareEntry struct {
	Rank      int     `json:"rank"`
	ShareDiff float64 `json:"share_diff"`
	PctOfDiff float64 `json:"pct_of_diff"`
	Timestamp int64   `json:"ts"`
	Worker    string  `json:"worker"`
	PortName  string  `json:"port"`
	UptimeSec int64   `json:"uptime_sec"`
}

func (d *DB) GetTopShares(portFilter string, netDiff float64, limit int) []TopShareEntry {
	if limit <= 0 {
		limit = 100
	}
	q := `
		SELECT share_diff, ts, worker, port_name, COALESCE(worker_uptime_sec, 0), COALESCE(pct_of_diff_at_find, 0)
		FROM shares
		WHERE accepted = 1`
	var args []any
	q, args = appendPortWhere(q, args, portFilter)
	q += " ORDER BY share_diff DESC LIMIT ?"
	args = append(args, limit)
	rows, err := d.reader().Query(q, args...)
	if err != nil {
		return []TopShareEntry{}
	}
	defer rows.Close()
	out := make([]TopShareEntry, 0)
	rank := 1
	for rows.Next() {
		var e TopShareEntry
		var frozen float64
		if err := rows.Scan(&e.ShareDiff, &e.Timestamp, &e.Worker, &e.PortName, &e.UptimeSec, &frozen); err == nil {
			e.Rank = rank
			rank++
			e.PctOfDiff = FrozenPct(frozen, e.ShareDiff, netDiff)
			out = append(out, e)
		}
	}
	return out
}

type LeaderboardEntry struct {
	Worker    string  `json:"worker"`
	Address   string  `json:"address"`
	PortName  string  `json:"port_name"`
	BestDiff  float64 `json:"best_diff"`
	PctOfDiff float64 `json:"pct_of_diff"`
	Timestamp int64   `json:"timestamp"`
}

func (d *DB) GetBestSharesLeaderboard(portFilter string, netDiff float64, limit int) []LeaderboardEntry {
	if limit <= 0 {
		limit = 20
	}
	// Find each worker/port group in one covering-index pass, then look up only
	// that group's best share (earliest share wins a tie, as before).
	where, args := appendPortWhere("accepted = 1", nil, portFilter)
	q := `
	SELECT s.worker, s.address, s.port_name, s.share_diff AS bd, s.ts, COALESCE(s.pct_of_diff_at_find, 0)
	FROM (
		SELECT worker, port_name
		FROM shares INDEXED BY idx_shares_worker_best
		WHERE ` + where + `
		GROUP BY worker, port_name
	) g
	JOIN shares s ON s.id = (
		SELECT s2.id FROM shares s2 INDEXED BY idx_shares_worker_best
		WHERE s2.accepted = 1 AND s2.worker = g.worker AND s2.port_name = g.port_name
		ORDER BY s2.share_diff DESC, s2.ts ASC LIMIT 1)
	ORDER BY bd DESC LIMIT ?`
	args = append(args, limit)
	rows, err := d.reader().Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []LeaderboardEntry
	for rows.Next() {
		var e LeaderboardEntry
		var frozen float64
		if err := rows.Scan(&e.Worker, &e.Address, &e.PortName, &e.BestDiff, &e.Timestamp, &frozen); err == nil {
			e.PctOfDiff = FrozenPct(frozen, e.BestDiff, netDiff)
			out = append(out, e)
		}
	}
	return out
}

type DailyBestPoint struct {
	DayUTC     string  `json:"day_utc"`
	BestDiff   float64 `json:"best_diff"`
	Worker     string  `json:"worker"`
	ShareCount int64   `json:"share_count"`
}

func (d *DB) GetDailyBestShares(portFilter string, startDay, endDay string) []DailyBestPoint {
	q := `
		SELECT day_utc, MAX(best_diff), worker, SUM(share_count)
		FROM daily_best_shares
		WHERE day_utc >= ? AND day_utc <= ?`
	args := []any{startDay, endDay}
	q, args = appendPortWhere(q, args, portFilter)
	q += " GROUP BY day_utc ORDER BY day_utc ASC"
	rows, err := d.reader().Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []DailyBestPoint
	for rows.Next() {
		var p DailyBestPoint
		if err := rows.Scan(&p.DayUTC, &p.BestDiff, &p.Worker, &p.ShareCount); err == nil {
			out = append(out, p)
		}
	}
	return out
}

type MonthlyArchive struct {
	Month      string  `json:"month"` // YYYY-MM
	ShareCount int64   `json:"share_count"`
	BestDiff   float64 `json:"best_diff"`
}

func (d *DB) GetRolling13MonthArchive() []MonthlyArchive {
	cutoff := time.Now().UTC().AddDate(0, -13, 0).Format("2006-01-02")
	rows, err := d.reader().Query(`
		SELECT substr(day_utc, 1, 7) as ym, SUM(share_count), MAX(best_diff)
		FROM daily_best_shares
		WHERE day_utc >= ?
		GROUP BY ym
		ORDER BY ym DESC
		LIMIT 13`, cutoff)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []MonthlyArchive
	for rows.Next() {
		var m MonthlyArchive
		if err := rows.Scan(&m.Month, &m.ShareCount, &m.BestDiff); err == nil {
			out = append(out, m)
		}
	}
	return out
}

// --- Blocks Found & Earnings ---

type BlockRecord struct {
	ID           int64              `json:"id"`
	FoundAt      int64              `json:"found_at"`
	Coin         string             `json:"coin"`
	Height       int64              `json:"height"`
	BlockHash    string             `json:"block_hash"`
	CoinbaseTxID string             `json:"coinbase_txid"`
	PayoutWallet string             `json:"payout_wallet"`
	FinderWorker string             `json:"finder_worker"`
	PortName     string             `json:"port_name"`
	PoolMode     string             `json:"pool_mode"`
	SubsidySats  int64              `json:"subsidy_sats"`
	FeesSats     int64              `json:"fees_sats"`
	BTCPriceGBP  float64            `json:"btc_price_gbp"`
	FiatValueGBP float64            `json:"fiat_value_gbp"`
	OutputsJSON  string             `json:"outputs_json"`
	IsTest       bool               `json:"is_test"`
}

// SetCoinTicker sets the ticker stored for newly found blocks (BCH beta.2).
func (d *DB) SetCoinTicker(t string) {
	d.coinMu.Lock()
	d.coinTicker = t
	d.coinMu.Unlock()
	if t == "BCH" {
		// beta.1 recorded found blocks with the BTC default ticker.
		_, _ = d.sql.Exec("UPDATE blocks_found SET coin = 'BCH' WHERE coin = 'BTC' OR coin = ''")
	}
}

func (d *DB) defaultCoinTicker() string {
	d.coinMu.Lock()
	defer d.coinMu.Unlock()
	if d.coinTicker != "" {
		return d.coinTicker
	}
	return "BTC"
}

func (d *DB) RecordBlock(b BlockRecord) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if b.FoundAt == 0 {
		b.FoundAt = time.Now().UTC().Unix()
	}
	if b.Coin == "" {
		b.Coin = d.defaultCoinTicker()
	}
	if b.OutputsJSON == "" {
		b.OutputsJSON = "[]"
	}
	isTestInt := 0
	if b.IsTest {
		isTestInt = 1
	}
	_, err := d.sql.Exec(`
		INSERT INTO blocks_found(found_at, coin, height, block_hash, coinbase_txid, payout_wallet, finder_worker, port_name, pool_mode, subsidy_sats, fees_sats, btc_price_gbp, fiat_value_gbp, outputs_json, is_test)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.FoundAt, b.Coin, b.Height, b.BlockHash, b.CoinbaseTxID, b.PayoutWallet, b.FinderWorker, b.PortName, b.PoolMode, b.SubsidySats, b.FeesSats, b.BTCPriceGBP, b.FiatValueGBP, b.OutputsJSON, isTestInt,
	)
	return err
}

func (d *DB) ListBlocks(startTS, endTS int64) []BlockRecord {
	q := "SELECT id, found_at, coin, height, block_hash, coinbase_txid, payout_wallet, finder_worker, port_name, pool_mode, subsidy_sats, fees_sats, btc_price_gbp, fiat_value_gbp, outputs_json, COALESCE(is_test, 0) FROM blocks_found WHERE 1=1"
	var args []any
	if startTS > 0 {
		q += " AND found_at >= ?"
		args = append(args, startTS)
	}
	if endTS > 0 {
		q += " AND found_at <= ?"
		args = append(args, endTS)
	}
	q += " ORDER BY found_at DESC"
	rows, err := d.reader().Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []BlockRecord
	for rows.Next() {
		var b BlockRecord
		var isTestInt int
		if err := rows.Scan(&b.ID, &b.FoundAt, &b.Coin, &b.Height, &b.BlockHash, &b.CoinbaseTxID, &b.PayoutWallet, &b.FinderWorker, &b.PortName, &b.PoolMode, &b.SubsidySats, &b.FeesSats, &b.BTCPriceGBP, &b.FiatValueGBP, &b.OutputsJSON, &isTestInt); err == nil {
			b.IsTest = isTestInt != 0
			out = append(out, b)
		}
	}
	return out
}

// DeleteTestBlocks removes only simulated beta test blocks (is_test = 1). Real blocks are never touched.
func (d *DB) DeleteTestBlocks() (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	res, err := d.sql.Exec("DELETE FROM blocks_found WHERE is_test = 1")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Connection Events ---

type ConnectionEvent struct {
	ID        int64  `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Worker    string `json:"worker"`
	Address   string `json:"address"`
	PortName  string `json:"port_name"`
	Event     string `json:"event"`
	UserAgent string `json:"user_agent"`
	RemoteIP  string `json:"remote_ip"`
	Reason    string `json:"reason"`
}

func (d *DB) RecordConnectionEvent(ev ConnectionEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ev.Timestamp == 0 {
		ev.Timestamp = time.Now().UTC().Unix()
	}
	_, _ = d.sql.Exec(`
		INSERT INTO connection_events(ts, worker, address, port_name, event, user_agent, remote_ip, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.Timestamp, ev.Worker, ev.Address, ev.PortName, ev.Event, ev.UserAgent, ev.RemoteIP, ev.Reason,
	)
}

func (d *DB) ListConnectionEvents(limit int) []ConnectionEvent {
	if limit <= 0 {
		limit = 200
	}
	rows, err := d.reader().Query("SELECT id, ts, worker, address, port_name, event, user_agent, remote_ip, COALESCE(reason, '') FROM connection_events ORDER BY ts DESC LIMIT ?", limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []ConnectionEvent
	for rows.Next() {
		var e ConnectionEvent
		if err := rows.Scan(&e.ID, &e.Timestamp, &e.Worker, &e.Address, &e.PortName, &e.Event, &e.UserAgent, &e.RemoteIP, &e.Reason); err == nil {
			out = append(out, e)
		}
	}
	return out
}

// --- Miner Wattage ---

func (d *DB) SetMinerWattage(worker string, watts float64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`INSERT INTO miner_wattage(worker, watts) VALUES (?, ?)
		ON CONFLICT(worker) DO UPDATE SET watts = excluded.watts`, worker, watts)
	return err
}

func (d *DB) GetAllMinerWattages() map[string]float64 {
	out := make(map[string]float64)
	rows, err := d.reader().Query("SELECT worker, watts FROM miner_wattage")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var w string
		var watts float64
		if err := rows.Scan(&w, &watts); err == nil {
			out[w] = watts
		}
	}
	return out
}

// --- CSV Exports (Per Month / Per Quarter Q1-Q4 / Full Calendar Year 01/01-31/12) ---

func (d *DB) ExportBestSharesCSV(startDay, endDay string) (string, error) {
	pts := d.GetDailyBestShares("all", startDay, endDay)
	var sb strings.Builder
	w := csv.NewWriter(&sb)
	_ = w.Write([]string{"Date (UTC)", "Best Share Difficulty", "Worker", "Accepted Shares"})
	for _, p := range pts {
		_ = w.Write([]string{p.DayUTC, fmt.Sprintf("%.4f", p.BestDiff), p.Worker, fmt.Sprintf("%d", p.ShareCount)})
	}
	w.Flush()
	return sb.String(), w.Error()
}

func (d *DB) ExportBlocksCSV(startTS, endTS int64) (string, error) {
	return d.ExportBlocksCSVForCoin(startTS, endTS, "BTC")
}

func (d *DB) ExportBlocksCSVForCoin(startTS, endTS int64, ticker string) (string, error) {
	blocks := d.ListBlocks(startTS, endTS)
	var sb strings.Builder
	w := csv.NewWriter(&sb)
	_ = w.Write([]string{"Coin", "Date & Time (GMT)", "Payout Wallet", "Port", "Mode", "Block Height", "Subsidy ("+ticker+")", "Fees ("+ticker+")", "GBP at Find Time (Frozen)", "Finder Worker", "Block Hash", "Coinbase TxID"})
	for _, b := range blocks {
		tStr := time.Unix(b.FoundAt, 0).UTC().Format("2006-01-02 15:04:05 GMT")
		_ = w.Write([]string{
			b.Coin,
			tStr,
			b.PayoutWallet,
			b.PortName,
			b.PoolMode,
			fmt.Sprintf("%d", b.Height),
			fmt.Sprintf("%.8f", float64(b.SubsidySats)/1e8),
			fmt.Sprintf("%.8f", float64(b.FeesSats)/1e8),
			fmt.Sprintf("%.2f", b.FiatValueGBP),
			b.FinderWorker,
			b.BlockHash,
			b.CoinbaseTxID,
		})
	}
	w.Flush()
	return sb.String(), w.Error()
}

// HistoryStart returns the pool history origin: the earlier of the persisted first-boot
// timestamp and the earliest accepted share timestamp.
func (d *DB) HistoryStart() time.Time {
	start := d.FirstBootTime()
	var minTS sql.NullInt64
	if err := d.reader().QueryRow("SELECT MIN(ts) FROM shares WHERE accepted = 1").Scan(&minTS); err == nil && minTS.Valid && minTS.Int64 > 0 {
		if t := time.Unix(minTS.Int64, 0).UTC(); t.Before(start) {
			start = t
		}
	}
	return start
}

// HistoryDays returns the pool history age in days.
func (d *DB) HistoryDays(now time.Time) float64 {
	days := now.Sub(d.HistoryStart()).Hours() / 24.0
	if days < 0 {
		return 0
	}
	return days
}

// FirstShareTS returns the earliest accepted share timestamp (0 if none).
func (d *DB) FirstShareTS() int64 {
	var minTS sql.NullInt64
	if err := d.reader().QueryRow("SELECT MIN(ts) FROM shares WHERE accepted = 1").Scan(&minTS); err == nil && minTS.Valid {
		return minTS.Int64
	}
	return 0
}

// HasAcceptedShares reports whether any accepted share has ever been recorded.
func (d *DB) HasAcceptedShares() bool {
	return d.FirstShareTS() > 0
}

// SteppedMilestoneHighlight implements HashChaserUK's locked Best Shares rolling-window rule:
// ALL-TIME is always highlighted; 24H (1D) is highlighted from Day 1 once any share exists;
// every longer window stays dimmed until history age exceeds the PREVIOUS window boundary
// (7D on Day 2 / >1d, 30D on Day 8 / >7d, 60D on Day 31 / >30d, ..., 365D on Day 331 / >330d).
func SteppedMilestoneHighlight(days int, historyDays float64, hasShare bool) bool {
	if days == 0 {
		return true
	}
	if days == 1 {
		return hasShare
	}
	prev := 1
	for _, spec := range MilestoneSpec {
		if spec.Days == days {
			break
		}
		if spec.Days > 0 {
			prev = spec.Days
		}
	}
	return historyDays > float64(prev)
}

// NearMiss represents an accepted share exceeding 1% of network difficulty.
type NearMiss struct {
	ID        int64   `json:"id"`
	Timestamp int64   `json:"ts"`
	Worker    string  `json:"worker"`
	PortName  string  `json:"port_name"`
	ShareDiff float64 `json:"share_diff"`
	NetDiff   float64 `json:"net_diff"`
	PctOfDiff float64 `json:"pct_of_diff"`
	Height    int64   `json:"height"`
}

// RecordNearMiss persists a share above 1% of network difficulty for the Near-Miss Hall of Fame.
func (d *DB) RecordNearMiss(ts int64, worker, portName string, shareDiff, netDiff, pctOfDiff float64, height int64) error {
	if pctOfDiff < 1.0 || shareDiff <= 0 || netDiff <= 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(
		`INSERT INTO near_misses (ts, worker, port_name, share_diff, net_diff, pct_of_diff, height) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ts, worker, portName, shareDiff, netDiff, pctOfDiff, height,
	)
	return err
}

// GetNearMisses returns top near-misses (by % of network diff) for the Hall of Fame.
func (d *DB) GetNearMisses(limit int) []NearMiss {
	if limit <= 0 {
		limit = 20
	}
	rows, err := d.reader().Query(
		`SELECT id, ts, worker, port_name, share_diff, net_diff, pct_of_diff, height FROM near_misses ORDER BY pct_of_diff DESC, ts DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return []NearMiss{}
	}
	defer rows.Close()
	out := make([]NearMiss, 0, limit)
	for rows.Next() {
		var nm NearMiss
		if err := rows.Scan(&nm.ID, &nm.Timestamp, &nm.Worker, &nm.PortName, &nm.ShareDiff, &nm.NetDiff, &nm.PctOfDiff, &nm.Height); err == nil {
			out = append(out, nm)
		}
	}
	return out
}

// GetRecentNearMisses24h returns near-misses from the last 24h for fading Cosmos scorch rings.
func (d *DB) GetRecentNearMisses24h() []NearMiss {
	cutoff := time.Now().UTC().Add(-24 * time.Hour).Unix()
	rows, err := d.reader().Query(
		`SELECT id, ts, worker, port_name, share_diff, net_diff, pct_of_diff, height FROM near_misses WHERE ts >= ? ORDER BY ts DESC LIMIT 24`,
		cutoff,
	)
	if err != nil {
		return []NearMiss{}
	}
	defer rows.Close()
	out := make([]NearMiss, 0, 12)
	for rows.Next() {
		var nm NearMiss
		if err := rows.Scan(&nm.ID, &nm.Timestamp, &nm.Worker, &nm.PortName, &nm.ShareDiff, &nm.NetDiff, &nm.PctOfDiff, &nm.Height); err == nil {
			out = append(out, nm)
		}
	}
	return out
}

// GetLifetimeShareCounts returns total accepted, rejected, and stale shares stored in SQLite (lifetime), cached in memory.
func (d *DB) GetLifetimeShareCounts() (accepted, rejected, stale int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.lifeLoaded {
		_ = d.reader().QueryRow(`SELECT COALESCE(SUM(CASE WHEN accepted=1 THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN accepted=0 AND stale=0 THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN stale=1 THEN 1 ELSE 0 END),0) FROM shares`).Scan(&d.lifeAcc, &d.lifeRej, &d.lifeStale)
		d.lifeLoaded = true
	}
	return d.lifeAcc, d.lifeRej, d.lifeStale
}

// GetLastBlockTimestamp returns the unix timestamp of the most recent non-test block found, or 0.
func (d *DB) GetLastBlockTimestamp() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	var ts int64
	_ = d.reader().QueryRow(`SELECT COALESCE(MAX(ts), 0) FROM blocks_found WHERE is_test = 0`).Scan(&ts)
	return ts
}

// FrozenPct (beta.23) returns the %-of-network-difficulty stored when the share was found.
// Only shares whose find-time difficulty is unknown (frozen == 0, e.g. recorded before the
// upgrade and not yet backfilled) fall back to the live network difficulty.
func FrozenPct(frozen, shareDiff, netDiff float64) float64 {
	if frozen > 0 {
		return frozen
	}
	if netDiff > 0 && shareDiff > 0 {
		return (shareDiff / netDiff) * 100.0
	}
	return 0
}

// FrozenPctForShare returns the stored find-time %-of-difficulty for the accepted share with
// this difficulty (optionally restricted to a worker). Falls back to the live difficulty only
// when no frozen value is stored.
func (d *DB) FrozenPctForShare(shareDiff float64, worker string, netDiff float64) float64 {
	if shareDiff <= 0 {
		return 0
	}
	var frozen float64
	q := `SELECT COALESCE(pct_of_diff_at_find, 0) FROM shares WHERE accepted = 1 AND share_diff = ?`
	args := []any{shareDiff}
	if worker != "" {
		q += " AND worker = ?"
		args = append(args, worker)
	}
	q += " ORDER BY ts DESC LIMIT 1"
	if err := d.reader().QueryRow(q, args...).Scan(&frozen); err != nil && worker != "" {
		_ = d.reader().QueryRow(`SELECT COALESCE(pct_of_diff_at_find, 0) FROM shares WHERE accepted = 1 AND share_diff = ? ORDER BY ts DESC LIMIT 1`, shareDiff).Scan(&frozen)
	}
	return FrozenPct(frozen, shareDiff, netDiff)
}
