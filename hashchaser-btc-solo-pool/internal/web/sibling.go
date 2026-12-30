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
// so a sibling native hcukPOOL (BTC <-> BCH) can render and focus-swap this pool in Cosmos.
type SiblingSummary struct {
	Available   bool                    `json:"available"`
	Coin        string                  `json:"coin"`
	Ticker      string                  `json:"ticker"`
	Name        string                  `json:"name"`
	AppName     string                  `json:"app_name"`
	AccentHex   string                  `json:"accent_hex"`
	Version     string                  `json:"version"`
	WebPort     int                     `json:"web_port"`
	UptimeSec   int64                   `json:"uptime_sec"`
	PrivacyLock bool                    `json:"privacy_lock"`
	Node        SiblingNodeSummary      `json:"node"`
	KPIs        SiblingKPISummary       `json:"kpis"`
	Ports       map[string]bool         `json:"ports"`
	PortSpecs   any                     `json:"port_specs"`
	PortRoles   any                     `json:"port_roles"`
	Miners      []SiblingMinerSummary   `json:"miners"`
	FetchedAt   int64                   `json:"fetched_at"`
}

type SiblingNodeSummary struct {
	Online        bool    `json:"online"`
	Height        int64   `json:"height"`
	Difficulty    float64 `json:"difficulty"`
	RewardSats    int64   `json:"reward_sats"`
	DAA           string  `json:"daa"`
	MaxBlockBytes int64   `json:"max_block_bytes"`
}

type SiblingKPISummary struct {
	TotalHashrateHPS float64 `json:"total_hashrate_hps"`
	ActiveMiners     int     `json:"active_miners"`
	AcceptedShares   int64   `json:"accepted_shares"`
	RejectedShares   int64   `json:"rejected_shares"`
	StaleShares      int64   `json:"stale_shares"`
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
	url       string
	fetchedAt time.Time
	payload   map[string]any
}

var siblingClient = &http.Client{Timeout: 2 * time.Second}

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
	var height, rewardSats int64
	if info != nil {
		netDiff = info.Difficulty
		height = info.Blocks
	}
	if tpl != nil {
		height = tpl.Height
		rewardSats = tpl.CoinbaseValue
	}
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
			DAA:           prof.DAA,
			MaxBlockBytes: prof.MaxBlockBytes,
		},
		KPIs: SiblingKPISummary{
			TotalHashrateHPS: totalHPS,
			ActiveMiners:     len(outMiners),
			AcceptedShares:   health.Accepted,
			RejectedShares:   health.Rejected,
			StaleShares:      health.Stale,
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

func (s *Server) handleSiblingSummary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.buildSiblingSummary())
}

// resolveSiblingURL returns the configured or auto-discovered sibling pool base URL.
// Returns ("", true) when explicitly disabled via "off".
func (s *Server) resolveSiblingURL() (string, bool) {
	settings := s.engine.Settings()
	raw := strings.TrimSpace(settings.SiblingPoolURL)
	if raw == "" {
		raw = strings.TrimSpace(s.cfg.SiblingURL)
	}
	if strings.EqualFold(raw, "off") || strings.EqualFold(raw, "none") || strings.EqualFold(raw, "disabled") {
		return "", true
	}
	if raw != "" {
		if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
			raw = "http://" + raw
		}
		return strings.TrimRight(raw, "/"), false
	}
	prof := s.cfg.CoinProfile()
	// Default: same host on sibling default port
	return fmt.Sprintf("http://127.0.0.1:%d", prof.SiblingDefaultPort), false
}

func (s *Server) handleSiblingTelemetry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	prof := s.cfg.CoinProfile()
	baseURL, disabled := s.resolveSiblingURL()
	if disabled {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"disabled":  true,
			"coin":      prof.SiblingCoin,
			"ticker":    prof.SiblingTicker,
			"accent":    prof.SiblingAccentHex,
			"reason":    "disabled in settings",
		})
		return
	}

	s.siblingCache.mu.Lock()
	if s.siblingCache.url == baseURL && s.siblingCache.payload != nil && time.Since(s.siblingCache.fetchedAt) < 3*time.Second {
		cached := s.siblingCache.payload
		s.siblingCache.mu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.siblingCache.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/sibling/summary", nil)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"coin":      prof.SiblingCoin,
			"ticker":    prof.SiblingTicker,
			"reason":    err.Error(),
		})
		return
	}
	resp, err := siblingClient.Do(req)
	if err != nil {
		res := map[string]any{
			"available":      false,
			"coin":           prof.SiblingCoin,
			"ticker":         prof.SiblingTicker,
			"accent_hex":     prof.SiblingAccentHex,
			"configured_url": baseURL,
			"reason":         "sibling pool not reachable",
		}
		s.siblingCache.mu.Lock()
		s.siblingCache.url = baseURL
		s.siblingCache.fetchedAt = time.Now()
		s.siblingCache.payload = res
		s.siblingCache.mu.Unlock()
		writeJSON(w, http.StatusOK, res)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusOK, map[string]any{
			"available":      false,
			"coin":           prof.SiblingCoin,
			"ticker":         prof.SiblingTicker,
			"configured_url": baseURL,
			"reason":         fmt.Sprintf("HTTP %d", resp.StatusCode),
		})
		return
	}

	var summary SiblingSummary
	if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"coin":      prof.SiblingCoin,
			"ticker":    prof.SiblingTicker,
			"reason":    "invalid sibling payload",
		})
		return
	}
	summary.Available = true
	// Normalize into a map with configured_url included for UI link convenience
	rawBytes, _ := json.Marshal(summary)
	var out map[string]any
	_ = json.Unmarshal(rawBytes, &out)
	out["configured_url"] = baseURL

	s.siblingCache.mu.Lock()
	s.siblingCache.url = baseURL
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
