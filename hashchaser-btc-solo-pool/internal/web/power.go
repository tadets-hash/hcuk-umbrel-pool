package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

const (
	defaultDeviceWatts = 120.0
	powerCacheTTL      = 30 * time.Second
	powerProbeTimeout  = 2500 * time.Millisecond
)

// DevicePower describes the resolved power draw for one physical miner device (grouped by remote_ip).
type DevicePower struct {
	DeviceKey string   `json:"device_key"`
	RemoteIP  string   `json:"remote_ip"`
	Workers   []string `json:"workers"`
	Watts     float64  `json:"watts"`
	Source    string   `json:"source"` // "manual", "measured", "estimated"
	Model     string   `json:"model,omitempty"`
	UpdatedAt int64    `json:"updated_at,omitempty"`
}

// FleetPowerSummary holds deduplicated fleet power totals across physical devices.
type FleetPowerSummary struct {
	TotalWatts     float64       `json:"total_watts"`
	DeviceCount    int           `json:"device_count"`
	MeasuredCount  int           `json:"measured_count"`
	ManualCount    int           `json:"manual_count"`
	EstimatedCount int           `json:"estimated_count"`
	Devices        []DevicePower `json:"devices"`
}

type cachedPower struct {
	watts     float64
	model     string
	ok        bool
	fetchedAt time.Time
	inflight  bool
}

type powerTracker struct {
	mu     sync.Mutex
	client *http.Client
	cache  map[string]*cachedPower
	probe  func(ctx context.Context, ip string) (float64, string, bool)
}

func newPowerTracker() *powerTracker {
	pt := &powerTracker{
		client: &http.Client{Timeout: powerProbeTimeout},
		cache:  make(map[string]*cachedPower),
	}
	pt.probe = pt.probeDevicePower
	return pt
}

func normalizeDeviceIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.TrimPrefix(s, "::ffff:")
	return strings.TrimSpace(s)
}

// ComputeFleetPower groups active miners by remote_ip so multi-worker/split devices
// (e.g. Tabit 6-way split) are counted ONCE per physical device.
// Priority per device: manual wattage override (by IP or any worker on that IP) ->
// live measured power from miner API (/api/system/info or Thor /v2/miner/status) -> 120 W estimate.
func (pt *powerTracker) ComputeFleetPower(miners []stratum.MinerSnapshot, manualWattages map[string]float64) FleetPowerSummary {
	type devGroup struct {
		key     string
		ip      string
		workers []string
		seenW   map[string]bool
	}
	groups := make(map[string]*devGroup)
	order := make([]string, 0, len(miners))

	for _, m := range miners {
		ip := normalizeDeviceIP(m.RemoteIP)
		key := ip
		if key == "" {
			key = "worker:" + m.Worker
		}
		g, ok := groups[key]
		if !ok {
			g = &devGroup{key: key, ip: ip, seenW: make(map[string]bool)}
			groups[key] = g
			order = append(order, key)
		}
		if m.Worker != "" && !g.seenW[m.Worker] {
			g.seenW[m.Worker] = true
			g.workers = append(g.workers, m.Worker)
		}
	}
	sort.Strings(order)

	summary := FleetPowerSummary{
		Devices: make([]DevicePower, 0, len(order)),
	}

	for _, key := range order {
		g := groups[key]
		sort.Strings(g.workers)
		dp := DevicePower{
			DeviceKey: g.key,
			RemoteIP:  g.ip,
			Workers:   g.workers,
		}

		// 1. Manual override check (by IP first, then any worker name on this IP)
		manualFound := false
		if g.ip != "" {
			if w, ok := manualWattages[g.ip]; ok && w > 0 {
				dp.Watts = w
				dp.Source = "manual"
				manualFound = true
			}
		}
		if !manualFound {
			for _, wname := range g.workers {
				if w, ok := manualWattages[wname]; ok && w > 0 {
					dp.Watts = w
					dp.Source = "manual"
					manualFound = true
					break
				}
			}
		}

		// 2. Live measured power from device API (cached, refreshed asynchronously)
		if !manualFound && g.ip != "" {
			if w, model, ts, ok := pt.getOrTriggerProbe(g.ip); ok && w > 0 {
				dp.Watts = w
				dp.Source = "measured"
				dp.Model = model
				dp.UpdatedAt = ts
			}
		}

		// 3. Fallback 120 W estimate
		if dp.Source == "" {
			dp.Watts = defaultDeviceWatts
			dp.Source = "estimated"
		}

		summary.TotalWatts += dp.Watts
		summary.DeviceCount++
		switch dp.Source {
		case "manual":
			summary.ManualCount++
		case "measured":
			summary.MeasuredCount++
		default:
			summary.EstimatedCount++
		}
		summary.Devices = append(summary.Devices, dp)
	}

	return summary
}

func (pt *powerTracker) getOrTriggerProbe(ip string) (float64, string, int64, bool) {
	now := time.Now()
	pt.mu.Lock()
	entry, exists := pt.cache[ip]
	if !exists {
		entry = &cachedPower{}
		pt.cache[ip] = entry
	}
	needRefresh := !entry.inflight && (entry.fetchedAt.IsZero() || now.Sub(entry.fetchedAt) >= powerCacheTTL)
	if needRefresh {
		entry.inflight = true
		go pt.refreshIP(ip)
	}
	w, model, ok, ts := entry.watts, entry.model, entry.ok, entry.fetchedAt.Unix()
	pt.mu.Unlock()
	if !ok {
		return 0, "", 0, false
	}
	return w, model, ts, true
}

func (pt *powerTracker) refreshIP(ip string) {
	ctx, cancel := context.WithTimeout(context.Background(), powerProbeTimeout*2)
	defer cancel()
	w, model, ok := pt.probe(ctx, ip)
	pt.mu.Lock()
	entry := pt.cache[ip]
	if entry == nil {
		entry = &cachedPower{}
		pt.cache[ip] = entry
	}
	entry.inflight = false
	entry.fetchedAt = time.Now()
	if ok && w > 0 {
		entry.watts = w
		entry.model = model
		entry.ok = true
	} else if !entry.ok {
		entry.ok = false
	}
	pt.mu.Unlock()
}

func (pt *powerTracker) probeDevicePower(ctx context.Context, ip string) (float64, string, bool) {
	// Skip non-routable/loopback in production unless explicitly tested via custom probe
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.IsUnspecified() {
		return 0, "", false
	}
	// 1. Try AxeOS / hcukOS / NerdQX / Bitaxe / BitForge / Nano 3S hcukOS: GET /api/system/info
	if body, ok := pt.httpGetJSON(ctx, fmt.Sprintf("http://%s/api/system/info", ip)); ok {
		if w, model, parsedOK := ParseAxeOSPower(body); parsedOK {
			return w, model, true
		}
	}
	// 2. Try Thor OS (Hammer B30 / Procyon): GET /v2/miner/status
	if body, ok := pt.httpGetJSON(ctx, fmt.Sprintf("http://%s/v2/miner/status", ip)); ok {
		if w, model, parsedOK := ParseThorOSPower(body); parsedOK {
			return w, model, true
		}
	}
	return 0, "", false
}

func (pt *powerTracker) httpGetJSON(ctx context.Context, url string) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false
	}
	resp, err := pt.client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil || len(body) == 0 {
		return nil, false
	}
	trimmed := strings.TrimSpace(string(body))
	if !strings.HasPrefix(trimmed, "{") {
		return nil, false
	}
	return body, true
}

// ParseAxeOSPower parses /api/system/info from hcukOS, AxeOS, NerdQX, Bitaxe, BitForge, and hcukOS Nano 3S.
func ParseAxeOSPower(body []byte) (float64, string, bool) {
	var payload struct {
		Power       float64 `json:"power"`
		DeviceModel string  `json:"deviceModel"`
		ASICModel   string  `json:"ASICModel"`
		Hostname    string  `json:"hostname"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, "", false
	}
	if payload.Power <= 0 || payload.Power > 20000 {
		return 0, "", false
	}
	model := strings.TrimSpace(payload.DeviceModel)
	if model == "" {
		model = strings.TrimSpace(payload.ASICModel)
	}
	return payload.Power, model, true
}

// ParseThorOSPower parses /v2/miner/status from Thor OS (Hammer B30 / Procyon).
// Reads data.power_consumption first, falling back to summing data.chains[].power_w
// or power_chain_0_w + power_chain_1_w.
func ParseThorOSPower(body []byte) (float64, string, bool) {
	var payload struct {
		OK   bool `json:"ok"`
		Data struct {
			PowerConsumption float64 `json:"power_consumption"`
			PowerChain0W     float64 `json:"power_chain_0_w"`
			PowerChain1W     float64 `json:"power_chain_1_w"`
			Chains           []struct {
				PowerW float64 `json:"power_w"`
			} `json:"chains"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, "", false
	}
	w := payload.Data.PowerConsumption
	if w <= 0 && len(payload.Data.Chains) > 0 {
		for _, ch := range payload.Data.Chains {
			if ch.PowerW > 0 {
				w += ch.PowerW
			}
		}
	}
	if w <= 0 {
		w = payload.Data.PowerChain0W + payload.Data.PowerChain1W
	}
	if w <= 0 || w > 20000 {
		return 0, "", false
	}
	return w, "Thor OS", true
}
