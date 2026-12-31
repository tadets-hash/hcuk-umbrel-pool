package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

// SiblingSummary is the compact live telemetry payload exposed at /api/sibling/summary
// so sibling native hcukPOOL instances (BTC, BCH, DGB) can discover and focus-swap in Cosmos.
type SiblingSummary struct {
	Available   bool                  `json:"available"`
	Coin        string                `json:"coin"`
	Ticker      string                `json:"ticker"`
	Name        string                `json:"name"`
	AppName     string                `json:"app_name"`
	AccentHex   string                `json:"accent_hex"`
	Version     string                `json:"version"`
	WebPort     int                   `json:"web_port"`
	UptimeSec   int64                 `json:"uptime_sec"`
	PrivacyLock bool                  `json:"privacy_lock"`
	Node        SiblingNodeSummary    `json:"node"`
	KPIs        SiblingKPISummary     `json:"kpis"`
	Ports       map[string]bool       `json:"ports"`
	PortSpecs   any                   `json:"port_specs"`
	PortRoles   any                   `json:"port_roles"`
	Miners      []SiblingMinerSummary `json:"miners"`
	FetchedAt   int64                 `json:"fetched_at"`
}

type SiblingNodeSummary struct {
	Online        bool    `json:"online"`
	Height        int64   `json:"height"`
	Difficulty    float64 `json:"difficulty"`
	RewardSats    int64   `json:"reward_sats"`
	SubsidySats   int64   `json:"subsidy_sats"`
	FeesSats      int64   `json:"fees_sats"`
	DAA           string  `json:"daa"`
	MaxBlockBytes int64   `json:"max_block_bytes"`
}

type SiblingKPISummary struct {
	TotalHashrateHPS float64 `json:"total_hashrate_hps"`
	ActiveMiners     int     `json:"active_miners"`
	AcceptedShares   int64   `json:"accepted_shares"`
	RejectedShares   int64   `json:"rejected_shares"`
	StaleShares      int64   `json:"stale_shares"`
	SessionAccepted  int64   `json:"session_accepted"`
	SessionRejected  int64   `json:"session_rejected"`
	SessionStale     int64   `json:"session_stale"`
	LifetimeAccepted int64   `json:"lifetime_accepted"`
	LifetimeRejected int64   `json:"lifetime_rejected"`
	LifetimeStale    int64   `json:"lifetime_stale"`
	PoolBestShare    float64 `json:"pool_best_share"`
	PoolBestWorker   string  `json:"pool_best_worker"`
	BlocksFound      int     `json:"blocks_found"`
}

type SiblingMinerSummary struct {
	Worker       string  `json:"worker"`
	ShortAddress string  `json:"short_address"`
	AddressType  string  `json:"address_type"`
	PortName     string  `json:"port_name"`
	UserAgent    string  `json:"user_agent"`
	RemoteIP     string  `json:"remote_ip,omitempty"`
	HashrateHPS  float64 `json:"hashrate_hps"`
	CurrentDiff  float64 `json:"current_diff"`
	BestShare    float64 `json:"best_share"`
	Accepted     int64   `json:"accepted"`
	Rejected     int64   `json:"rejected"`
	Stale        int64   `json:"stale"`
	ConnectedAt  int64   `json:"connected_at"`
	LastShareAt  int64   `json:"last_share_at"`
}

type siblingCache struct {
	mu        sync.Mutex
	key       string
	fetchedAt time.Time
	payload   map[string]any
	inflight  chan struct{}
}

var siblingClient = &http.Client{Timeout: 6 * time.Second}

func (s *Server) buildSiblingSummary() SiblingSummary {
	prof := s.cfg.CoinProfile()
	tpl, info, online, _ := s.engine.TemplateState()
	miners := s.engine.ActiveMiners("all")
	health := s.db.GetShareHealth("all")
	privLocked := s.db.IsPrivacyLocked()

	var totalHPS, bestShare float64
	var bestWorker string
	outMiners := make([]SiblingMinerSummary, 0, len(miners))
	for _, m := range miners {
		totalHPS += m.HashrateHPS
		if m.BestShare > bestShare {
			bestShare = m.BestShare
			bestWorker = m.Worker
		}
		shortAddr := m.ShortAddress
		if shortAddr == "" && m.Address != "" {
			shortAddr = bitcoin.ShortenAddress(m.Address)
		}
		if privLocked {
			shortAddr = "••••••"
		}
		outMiners = append(outMiners, SiblingMinerSummary{
			Worker:       m.Worker,
			ShortAddress: shortAddr,
			AddressType:  m.AddressType,
			PortName:     m.PortName,
			UserAgent:    m.UserAgent,
			RemoteIP:     m.RemoteIP,
			HashrateHPS:  m.HashrateHPS,
			CurrentDiff:  m.CurrentDiff,
			BestShare:    m.BestShare,
			Accepted:     m.Accepted,
			Rejected:     m.Rejected,
			Stale:        m.Stale,
			ConnectedAt:  m.ConnectedAt,
			LastShareAt:  m.LastShareAt,
		})
	}

	var netDiff float64
	var height, rewardSats, subsidySats, feesSats int64
	if info != nil {
		netDiff = info.EffectiveDifficulty(s.engine.Coin())
		height = info.Blocks
	}
	if tpl != nil {
		height = tpl.Height
		rewardSats = tpl.CoinbaseValue
		for _, tx := range tpl.Transactions {
			feesSats += tx.Fee
		}
		if tpl.CoinbaseValue > feesSats {
			subsidySats = tpl.CoinbaseValue - feesSats
		}
	}
	var sessAcc, sessRej, sessStale int64
	for _, m := range miners {
		sessAcc += m.Accepted
		sessRej += m.Rejected
		sessStale += m.Stale
	}
	lifeAcc, lifeRej, lifeStale := s.db.GetLifetimeShareCounts()
	windows := s.db.GetBestShareWindows("all", netDiff)
	if len(windows) > 0 {
		allTime := windows[len(windows)-1]
		if allTime.BestDiff > bestShare {
			bestShare = allTime.BestDiff
			bestWorker = allTime.Worker
		}
	}
	blocks := s.db.ListBlocks(0, 0)

	return SiblingSummary{
		Available:   true,
		Coin:        prof.Coin,
		Ticker:      prof.Ticker,
		Name:        prof.Name,
		AppName:     prof.AppName,
		AccentHex:   prof.AccentHex,
		Version:     s.cfg.AppVersion(),
		WebPort:     s.cfg.WebPort,
		UptimeSec:   int64(time.Since(s.engine.StartedAt()).Seconds()),
		PrivacyLock: privLocked,
		Node: SiblingNodeSummary{
			Online:        online,
			Height:        height,
			Difficulty:    netDiff,
			RewardSats:    rewardSats,
			SubsidySats:   subsidySats,
			FeesSats:      feesSats,
			DAA:           prof.DAA,
			MaxBlockBytes: prof.MaxBlockBytes,
		},
		KPIs: SiblingKPISummary{
			TotalHashrateHPS: totalHPS,
			ActiveMiners:     len(outMiners),
			AcceptedShares:   health.Accepted,
			RejectedShares:   health.Rejected,
			StaleShares:      health.Stale,
			SessionAccepted:  sessAcc,
			SessionRejected:  sessRej,
			SessionStale:     sessStale,
			LifetimeAccepted: lifeAcc,
			LifetimeRejected: lifeRej,
			LifetimeStale:    lifeStale,
			PoolBestShare:    bestShare,
			PoolBestWorker:   bestWorker,
			BlocksFound:      len(blocks),
		},
		Ports:     s.engine.PortStatus(),
		PortSpecs: s.engine.PortSpecs(),
		PortRoles: s.engine.PortRoles(),
		Miners:    outMiners,
		FetchedAt: time.Now().UTC().Unix(),
	}
}

type resolvedSibling struct {
	Target config.SiblingTarget
	URL    string
}

func normalizeSiblingBaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "http://" + raw
	}
	return strings.TrimRight(raw, "/")
}

// resolveSiblingTargets returns all configured or auto-discovered sibling pool URLs
// (BTC, BCH, DGB — excluding the current pool's coin).
// Returns (nil, true) when explicitly disabled via "off" / "none" / "disabled".
func (s *Server) resolveSiblingTargets() ([]resolvedSibling, bool) {
	prof := s.cfg.CoinProfile()
	settings := s.engine.Settings()
	rawSetting := strings.TrimSpace(settings.SiblingPoolURL)
	if strings.EqualFold(rawSetting, "off") || strings.EqualFold(rawSetting, "none") || strings.EqualFold(rawSetting, "disabled") {
		return nil, true
	}
	if rawSetting == "" {
		rawEnv := strings.TrimSpace(s.cfg.SiblingURL)
		if strings.EqualFold(rawEnv, "off") || strings.EqualFold(rawEnv, "none") || strings.EqualFold(rawEnv, "disabled") {
			return nil, true
		}
	}

	// Build default target map from profile.Siblings
	byCoin := make(map[string]resolvedSibling, len(prof.Siblings))
	order := make([]string, 0, len(prof.Siblings))
	for _, t := range prof.Siblings {
		byCoin[t.Coin] = resolvedSibling{
			Target: t,
			URL:    fmt.Sprintf("http://127.0.0.1:%d", t.DefaultPort),
		}
		order = append(order, t.Coin)
	}

	// Layer 1: HCUK_SIBLING_URLS env (e.g. "bch=http://...,dgb=http://...")
	if multi := strings.TrimSpace(s.cfg.SiblingURLs); multi != "" {
		for _, part := range strings.Split(multi, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if eq := strings.IndexByte(part, '='); eq > 0 && !strings.Contains(part[:eq], "://") {
				c := config.NormalizeCoin(part[:eq])
				u := normalizeSiblingBaseURL(part[eq+1:])
				if u != "" && c != prof.Coin {
					if existing, ok := byCoin[c]; ok {
						existing.URL = u
						byCoin[c] = existing
					}
				}
			}
		}
	}

	// Layer 2: legacy single HCUK_SIBLING_URL env overrides first sibling if set
	if single := strings.TrimSpace(s.cfg.SiblingURL); single != "" && len(order) > 0 {
		u := normalizeSiblingBaseURL(single)
		if u != "" {
			first := byCoin[order[0]]
			first.URL = u
			byCoin[order[0]] = first
		}
	}

	// Layer 3: user Settings.SiblingPoolURL (supports single URL or comma-separated coin=url list)
	if rawSetting != "" {
		if strings.Contains(rawSetting, ",") || strings.Contains(rawSetting, "=") {
			for _, part := range strings.Split(rawSetting, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if eq := strings.IndexByte(part, '='); eq > 0 && !strings.Contains(part[:eq], "://") {
					c := config.NormalizeCoin(part[:eq])
					u := normalizeSiblingBaseURL(part[eq+1:])
					if u != "" && c != prof.Coin {
						if existing, ok := byCoin[c]; ok {
							existing.URL = u
							byCoin[c] = existing
						}
					}
				}
			}
		} else {
			// Single custom URL in Settings: probe it as the primary sibling
			u := normalizeSiblingBaseURL(rawSetting)
			if u != "" && len(order) > 0 {
				first := byCoin[order[0]]
				first.URL = u
				byCoin[order[0]] = first
			}
		}
	}

	out := make([]resolvedSibling, 0, len(order))
	for _, c := range order {
		out = append(out, byCoin[c])
	}
	return out, false
}

// resolveSiblingURL returns the primary configured or auto-discovered sibling pool base URL.
// Retained for compatibility with existing callers and tests.
func (s *Server) resolveSiblingURL() (string, bool) {
	targets, disabled := s.resolveSiblingTargets()
	if disabled || len(targets) == 0 {
		return "", disabled
	}
	return targets[0].URL, false
}

func siblingCandidateURLs(rs resolvedSibling) []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		u = normalizeSiblingBaseURL(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	add(rs.URL)
	host := strings.TrimSpace(rs.Target.DefaultDockerHost)
	if host != "" {
		add("http://" + host)
		add("http://" + strings.ReplaceAll(host, "_", "-"))
	}
	if rs.Target.DefaultPort > 0 {
		add(fmt.Sprintf("http://127.0.0.1:%d", rs.Target.DefaultPort))
	}
	return out
}

func fetchOneSibling(ctx context.Context, rs resolvedSibling) map[string]any {
	var last map[string]any
	for _, base := range siblingCandidateURLs(rs) {
		got := fetchSiblingAt(ctx, rs, base)
		if avail, _ := got["available"].(bool); avail {
			if coin, _ := got["coin"].(string); coin == "" || coin == rs.Target.Coin {
				return got
			}
			got["available"] = false
			got["reason"] = "sibling coin mismatch"
		}
		last = got
		if ctx.Err() != nil {
			break
		}
	}
	if last == nil {
		last = map[string]any{
			"available":      false,
			"coin":           rs.Target.Coin,
			"ticker":         rs.Target.Ticker,
			"configured_url": rs.URL,
			"reason":         "sibling pool not reachable",
		}
	}
	return last
}

func fetchSiblingAt(ctx context.Context, rs resolvedSibling, baseURL string) map[string]any {
	rs.URL = baseURL
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rs.URL+"/api/sibling/summary", nil)
	if err != nil {
		return map[string]any{
			"available":      false,
			"coin":           rs.Target.Coin,
			"ticker":         rs.Target.Ticker,
			"name":           rs.Target.Name,
			"accent_hex":     rs.Target.AccentHex,
			"configured_url": rs.URL,
			"reason":         err.Error(),
		}
	}
	resp, err := siblingClient.Do(req)
	if err != nil {
		return map[string]any{
			"available":      false,
			"coin":           rs.Target.Coin,
			"ticker":         rs.Target.Ticker,
			"name":           rs.Target.Name,
			"accent_hex":     rs.Target.AccentHex,
			"configured_url": rs.URL,
			"reason":         "sibling pool not reachable",
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return map[string]any{
			"available":      false,
			"coin":           rs.Target.Coin,
			"ticker":         rs.Target.Ticker,
			"name":           rs.Target.Name,
			"accent_hex":     rs.Target.AccentHex,
			"configured_url": rs.URL,
			"reason":         fmt.Sprintf("HTTP %d", resp.StatusCode),
		}
	}

	var summary SiblingSummary
	if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
		return map[string]any{
			"available":      false,
			"coin":           rs.Target.Coin,
			"ticker":         rs.Target.Ticker,
			"name":           rs.Target.Name,
			"accent_hex":     rs.Target.AccentHex,
			"configured_url": rs.URL,
			"reason":         "invalid sibling payload",
		}
	}
	summary.Available = true
	rawBytes, _ := json.Marshal(summary)
	var out map[string]any
	_ = json.Unmarshal(rawBytes, &out)
	out["configured_url"] = rs.URL
	return out
}

func (s *Server) handleSiblingTelemetry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	prof := s.cfg.CoinProfile()
	targets, disabled := s.resolveSiblingTargets()
	if disabled {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"disabled":  true,
			"coin":      prof.SiblingCoin,
			"ticker":    prof.SiblingTicker,
			"accent":    prof.SiblingAccentHex,
			"siblings":  []any{},
			"reason":    "disabled in settings",
		})
		return
	}

	keyParts := make([]string, 0, len(targets))
	for _, t := range targets {
		keyParts = append(keyParts, t.Target.Coin+"="+t.URL)
	}
	cacheKey := strings.Join(keyParts, ",")

	var done chan struct{}
	for {
		s.siblingCache.mu.Lock()
		if s.siblingCache.key == cacheKey && s.siblingCache.payload != nil && time.Since(s.siblingCache.fetchedAt) < 3*time.Second {
			cached := s.siblingCache.payload
			s.siblingCache.mu.Unlock()
			writeJSON(w, http.StatusOK, cached)
			return
		}
		if pending := s.siblingCache.inflight; pending != nil {
			s.siblingCache.mu.Unlock()
			select {
			case <-pending:
				continue
			case <-r.Context().Done():
				return
			}
		}
		done = make(chan struct{})
		s.siblingCache.inflight = done
		s.siblingCache.mu.Unlock()
		break
	}
	defer func() {
		s.siblingCache.mu.Lock()
		s.siblingCache.inflight = nil
		close(done)
		s.siblingCache.mu.Unlock()
	}()

	// Shared refreshes finish even if the browser that started one disconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 7*time.Second)
	defer cancel()

	results := make([]map[string]any, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(idx int, rs resolvedSibling) {
			defer wg.Done()
			results[idx] = fetchOneSibling(ctx, rs)
		}(i, t)
	}
	wg.Wait()

	// Pick the first available sibling as the top-level primary (for backward compat),
	// while exposing all siblings in the "siblings" array for three-way BTC/BCH/DGB swap.
	var primary map[string]any
	for _, res := range results {
		if avail, _ := res["available"].(bool); avail {
			primary = res
			break
		}
	}
	if primary == nil && len(results) > 0 {
		primary = results[0]
	}

	out := make(map[string]any, len(primary)+2)
	for k, v := range primary {
		out[k] = v
	}
	out["siblings"] = results

	s.siblingCache.mu.Lock()
	s.siblingCache.key = cacheKey
	s.siblingCache.fetchedAt = time.Now()
	s.siblingCache.payload = out
	s.siblingCache.mu.Unlock()

	writeJSON(w, http.StatusOK, out)
}

// NormalizeCosmosFocusTimeout validates focus-swap timeout ("15m", "30m", "1h", "manual").
func NormalizeCosmosFocusTimeout(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "15m", "30m", "1h", "manual":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return "30m"
	}
}

// NormalizeCosmosFocusScope validates focus-swap scope ("native" or "all").
func NormalizeCosmosFocusScope(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), "all") {
		return "all"
	}
	return "native"
}

var _ = config.CoinBTC

// RoamingEvent records a miner moving between sibling hcukPOOL instances (e.g. BTC -> DGB).
type RoamingEvent struct {
	Timestamp int64  `json:"ts"`
	Worker    string `json:"worker"`
	RemoteIP  string `json:"remote_ip,omitempty"`
	FromCoin  string `json:"from_coin"`
	ToCoin    string `json:"to_coin"`
	Failover  bool   `json:"failover"`
	Summary   string `json:"summary"`
}

type roamingTracker struct {
	mu     sync.Mutex
	seen   map[string]int64
	events []RoamingEvent
}

func (s *Server) detectRoamingFromSiblings(siblings []SiblingSummary) {
	now := time.Now().UTC().Unix()
	homeTicker := s.cfg.CoinProfile().Ticker
	discs := s.engine.RecentDisconnects(now - 90)
	if len(discs) == 0 || len(siblings) == 0 {
		return
	}
	s.roaming.mu.Lock()
	defer s.roaming.mu.Unlock()
	if s.roaming.seen == nil {
		s.roaming.seen = make(map[string]int64)
	}
	for _, d := range discs {
		dIP := normalizeDeviceIP(d.RemoteIP)
		for _, sib := range siblings {
			if !sib.Available || strings.EqualFold(sib.Ticker, homeTicker) {
				continue
			}
			for _, sm := range sib.Miners {
				sIP := normalizeDeviceIP(sm.RemoteIP)
				matchIP := dIP != "" && sIP != "" && dIP == sIP
				matchWorker := d.Worker != "" && strings.EqualFold(d.Worker, sm.Worker)
				if !matchIP && !matchWorker {
					continue
				}
				// Connected on sibling around or shortly after our disconnect
				if sm.ConnectedAt >= d.Timestamp-15 && sm.ConnectedAt <= d.Timestamp+90 {
					dedupKey := fmt.Sprintf("%s|%s|%s|%d", d.Worker, homeTicker, sib.Ticker, d.Timestamp/60)
					if _, exists := s.roaming.seen[dedupKey]; exists {
						continue
					}
					s.roaming.seen[dedupKey] = now
					wName := d.Worker
					if wName == "" {
						wName = sm.Worker
					}
					tmStr := time.Unix(d.Timestamp, 0).UTC().Format("15:04 UTC")
					ev := RoamingEvent{
						Timestamp: d.Timestamp,
						Worker:    wName,
						RemoteIP:  dIP,
						FromCoin:  homeTicker,
						ToCoin:    sib.Ticker,
						Failover:  true,
						Summary:   fmt.Sprintf("%s moved %s → %s %s", wName, homeTicker, sib.Ticker, tmStr),
					}
					s.roaming.events = append(s.roaming.events, ev)
					if len(s.roaming.events) > 30 {
						s.roaming.events = s.roaming.events[len(s.roaming.events)-30:]
					}
				}
			}
		}
	}
}

func (s *Server) RoamingEvents() []RoamingEvent {
	s.roaming.mu.Lock()
	defer s.roaming.mu.Unlock()
	n := len(s.roaming.events)
	out := make([]RoamingEvent, n)
	for i := 0; i < n; i++ {
		out[i] = s.roaming.events[n-1-i]
	}
	return out
}
