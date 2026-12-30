package lan

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

// ActivePool describes one active pool connection on a single/multi-pool miner.
type ActivePool struct {
	URL         string  `json:"url"`
	Host        string  `json:"host"`
	Port        int     `json:"port,omitempty"`
	User        string  `json:"user,omitempty"`
	Wallet      string  `json:"wallet,omitempty"`
	PoolLabel   string  `json:"pool_label"`
	Percent     float64 `json:"percent,omitempty"`
	IsLocalPool bool    `json:"is_local_pool,omitempty"`
}

// Peer represents a live miner discovered on the local LAN pointing at an external pool.
type Peer struct {
	IP        string       `json:"ip"`
	Name      string       `json:"name"`
	Model     string       `json:"model"`
	PoolURL   string       `json:"pool_url"`
	Wallet    string       `json:"wallet,omitempty"` // stratum user with the .worker suffix stripped (beta.7 quick links)
	PoolLabel string       `json:"pool_label"`
	Ticker    string       `json:"ticker"`
	Source    string       `json:"source"` // "axeos", "cgminer", "cyd", "harlolabs", "thor", etc.
	AllPools  []ActivePool `json:"all_pools,omitempty"`
}

// Status reports the current state of the background LAN scanner.
type Status struct {
	Enabled    bool   `json:"enabled"`
	Subnet     string `json:"subnet"`
	Scanning   bool   `json:"scanning"`
	LastScanTS int64  `json:"last_scan_ts"`
	PeerCount  int    `json:"peer_count"`
	Error      string `json:"error,omitempty"`
}

// Scanner performs polite, read-only RFC1918 LAN discovery for distant pool visualisation.
type Scanner struct {
	cfg         config.Config
	observedLAN string
	mu          sync.RWMutex
	peers       []Peer
	status      Status
	localPorts  map[int]bool
	localHosts  map[string]bool
	getSettings func() config.PoolSettings
	getMinerIPs func() []string
	triggerCh   chan struct{}
	cancel      context.CancelFunc
	httpClient  *http.Client
}

func NewScanner(cfg config.Config, getSettings func() config.PoolSettings, getMinerIPs func() []string) *Scanner {
	localPorts := map[int]bool{
		cfg.SparkPort:     true,
		cfg.OrbitPort:     true,
		cfg.SupernovaPort: true,
		cfg.SV2Port:       true,
		cfg.FamilyPort:    true,
	}
	localHosts := map[string]bool{
		"127.0.0.1":    true,
		"localhost":    true,
		"umbrel.local": true,
		"umbrel":       true,
	}
	for _, ip := range localRFC1918IPs() {
		localHosts[ip.String()] = true
	}

	return &Scanner{
		cfg:         cfg,
		peers:       []Peer{},
		localPorts:  localPorts,
		localHosts:  localHosts,
		getSettings: getSettings,
		getMinerIPs: getMinerIPs,
		triggerCh:   make(chan struct{}, 1),
		httpClient: &http.Client{
			Timeout: 1200 * time.Millisecond,
		},
	}
}

func (s *Scanner) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	go s.runLoop(ctx)
}

func (s *Scanner) Stop() {
	s.mu.Lock()
	c := s.cancel
	s.mu.Unlock()
	if c != nil {
		c()
	}
}

// ScanNow requests an immediate background scan (coalesced if already queued).
func (s *Scanner) ScanNow() {
	select {
	case s.triggerCh <- struct{}{}:
	default:
	}
}

func (s *Scanner) Snapshot() ([]Peer, Status) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Peer, len(s.peers))
	copy(out, s.peers)
	st := s.status
	if s.getSettings != nil {
		st.Enabled = s.getSettings().LanScanEnabled
	}
	return out, st
}

func (s *Scanner) runLoop(ctx context.Context) {
	// Give miners ~10s after startup to connect so we can auto-detect the home /24 subnet.
	initial := time.NewTimer(10 * time.Second)
	defer initial.Stop()

	ticker := time.NewTicker(3 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-initial.C:
			s.runOnce(ctx)
		case <-s.triggerCh:
			s.runOnce(ctx)
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Scanner) runOnce(ctx context.Context) {
	settings := config.DefaultSettings()
	if s.getSettings != nil {
		settings = s.getSettings()
	}
	if !settings.LanScanEnabled {
		s.mu.Lock()
		s.peers = []Peer{}
		s.status.Enabled = false
		s.status.Scanning = false
		s.status.PeerCount = 0
		s.status.Error = ""
		s.mu.Unlock()
		return
	}

	var minerIPs []string
	if s.getMinerIPs != nil {
		minerIPs = s.getMinerIPs()
	}
	subnet, ips, err := DetectSubnet(settings.LanScanCIDR, minerIPs)
	if strings.TrimSpace(settings.LanScanCIDR) == "" && (s.cfg.EffectiveCoin() == config.CoinBCH || s.cfg.EffectiveCoin() == config.CoinDGB) {
		// BCH beta.2: ignore Docker-internal addresses (Umbrel app network 10.21.0.0/16,
		// bridge 172.16.0.0/12) and prefer the host LAN learned from miners or the sibling pool.
		subnet, ips, err = detectHostLANSubnet(minerIPs, s.siblingSubnet(), s.observedHostLAN())
	}
	if err != nil {
		s.mu.Lock()
		s.status.Enabled = true
		s.status.Scanning = false
		s.status.Subnet = settings.LanScanCIDR
		s.status.Error = err.Error()
		s.mu.Unlock()
		return
	}

	s.mu.Lock()
	if s.status.Scanning {
		s.mu.Unlock()
		return
	}
	s.status.Enabled = true
	s.status.Scanning = true
	s.status.Subnet = subnet
	s.status.Error = ""
	s.mu.Unlock()

	const workers = 24
	jobs := make(chan string, len(ips))
	for _, ip := range ips {
		jobs <- ip.String()
	}
	close(jobs)

	var wg sync.WaitGroup
	var resMu sync.Mutex
	var found []Peer

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ipStr := range jobs {
				if ctx.Err() != nil {
					return
				}
				peers := s.probeIP(ctx, ipStr)
				if len(peers) > 0 {
					resMu.Lock()
					found = append(found, peers...)
					resMu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	sort.Slice(found, func(i, j int) bool {
		if found[i].PoolLabel != found[j].PoolLabel {
			return found[i].PoolLabel < found[j].PoolLabel
		}
		if found[i].Name != found[j].Name {
			return found[i].Name < found[j].Name
		}
		return found[i].IP < found[j].IP
	})

	s.mu.Lock()
	s.peers = found
	s.status.Scanning = false
	s.status.LastScanTS = time.Now().UTC().Unix()
	s.status.PeerCount = len(found)
	s.mu.Unlock()

	if len(found) > 0 {
		log.Printf("[lan] scanned %s: found %d external miner peer(s)", subnet, len(found))
	}
}

func (s *Scanner) httpGet(ctx context.Context, url string) ([]byte, int, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, false
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, 0, false
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, resp.StatusCode, false
	}
	return body, resp.StatusCode, true
}

// cgminerPools queries TCP :4028 with the given payload and returns the raw reply.
func (s *Scanner) cgminerPools(ctx context.Context, ipStr, payload string) []byte {
	dialer := net.Dialer{Timeout: 400 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ipStr, "4028"))
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(600 * time.Millisecond))
	if _, err := conn.Write([]byte(payload)); err != nil {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(conn, 64*1024))
	return raw
}

func (s *Scanner) probeIP(ctx context.Context, ipStr string) []Peer {
	// 1. AxeOS / NerdOS / hcukOS / ForgeOS / Lucky Miner HTTP :80 /api/system/info
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/api/system/info"); ok {
		if code == http.StatusOK && len(body) > 2 {
			if peers := ParseAxeOSInfo(ipStr, body, s.localHosts, s.localPorts); len(peers) > 0 {
				return peers
			}
			// If it answered valid AxeOS JSON (even if pointing only at us), no need to probe further.
			if strings.Contains(string(body), "stratumURL") || strings.Contains(string(body), "ASICModel") {
				return nil
			}
		}
	}

	// 2. CGMiner / BMMiner API on TCP :4028 (Avalon, Antminer, WhatsMiner, VolcMiner, Scrypt rigs).
	//    JSON request first, then plain-text "pools" fallback for firmware that only speaks text mode.
	if raw := s.cgminerPools(ctx, ipStr, `{"command":"pools"}`); len(raw) > 2 {
		if peers := ParseCGMinerPoolsAny(ipStr, raw, s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
		trimmed := strings.TrimSpace(strings.TrimLeft(string(raw), "\x00"))
		if strings.Contains(trimmed, "POOLS") || strings.Contains(trimmed, "POOL=") {
			// It is a CGMiner-compatible device on our own pool (or idle): don't hammer its HTTP UI.
			return nil
		}
	}
	if raw := s.cgminerPools(ctx, ipStr, "pools"); len(raw) > 2 {
		if peers := ParseCGMinerPoolsAny(ipStr, raw, s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
		if strings.Contains(string(raw), "POOL=") {
			return nil
		}
	}

	// 3. Braiins OS+ / VNish / LuxOS: GET /api/v1/pools
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/api/v1/pools"); ok && code == http.StatusOK && len(body) > 2 {
		if peers := ParseGenericPoolsJSON(ipStr, body, "braiins", "Braiins/VNish/LuxOS", s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
	}

	// 4. Goldshell: GET /mcb/pools
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/mcb/pools"); ok && code == http.StatusOK && len(body) > 2 {
		if peers := ParseGenericPoolsJSON(ipStr, body, "goldshell", "Goldshell", s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
	}

	// 5. HarloLabs (BS-1, BC04) & hcukOS Nano 3S: GET /api/pools
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/api/pools"); ok && code == http.StatusOK && len(body) > 2 {
		if peers := ParseHarloPools(ipStr, body, s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
	}

	// 6. Thor OS (BSB B30): GET /v2/miner/pools
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/v2/miner/pools"); ok && code == http.StatusOK && len(body) > 2 {
		if peers := ParseThorPools(ipStr, body, s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
	}

	// 7. CYD (hcukOS CYD): GET /api/status
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/api/status"); ok && code == http.StatusOK && len(body) > 2 {
		if peers := ParseCYDStatus(ipStr, body, s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
	}

	// 8. Antminer HTTP: GET /cgi-bin/pools.cgi (only when it answers without auth)
	if body, code, ok := s.httpGet(ctx, "http://"+ipStr+"/cgi-bin/pools.cgi"); ok && code == http.StatusOK && len(body) > 2 {
		if peers := ParseGenericPoolsJSON(ipStr, body, "antminer-http", "Antminer", s.localHosts, s.localPorts); len(peers) > 0 {
			return peers
		}
	}
	return nil
}

// IsRFC1918IPv4 returns true strictly for private RFC1918 IPv4 addresses.
func IsRFC1918IPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4[0] == 10 {
		return true
	}
	if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
		return true
	}
	if ip4[0] == 192 && ip4[1] == 168 {
		return true
	}
	return false
}

func localRFC1918IPs() []net.IP {
	var out []net.IP
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP != nil {
			if ip4 := ipnet.IP.To4(); ip4 != nil && IsRFC1918IPv4(ip4) {
				out = append(out, ip4)
			}
		}
	}
	return out
}

// DetectSubnet determines the RFC1918 /24 (or user-specified CIDR up to /24) to scan.
func DetectSubnet(overrideCIDR string, minerIPs []string) (string, []net.IP, error) {
	cidr := strings.TrimSpace(overrideCIDR)
	if cidr != "" {
		if !strings.Contains(cidr, "/") {
			if ip := net.ParseIP(cidr); ip != nil && ip.To4() != nil {
				ip4 := ip.To4()
				cidr = fmt.Sprintf("%d.%d.%d.0/24", ip4[0], ip4[1], ip4[2])
			}
		}
		_, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			return "", nil, fmt.Errorf("invalid CIDR %q", overrideCIDR)
		}
		ones, bits := ipnet.Mask.Size()
		if bits != 32 || ones < 24 {
			return "", nil, fmt.Errorf("CIDR must be an IPv4 /24 or smaller subnet (got %s)", cidr)
		}
		if !IsRFC1918IPv4(ipnet.IP) {
			return "", nil, fmt.Errorf("only private RFC1918 subnets are allowed (got %s)", cidr)
		}
		return ipnet.String(), enumerateSubnetIPs(ipnet), nil
	}

	// Priority 1: auto-detect /24 from connected Stratum miners (real home LAN even inside Docker!)
	for _, raw := range minerIPs {
		host := raw
		if h, _, err := net.SplitHostPort(raw); err == nil {
			host = h
		}
		if ip := net.ParseIP(strings.TrimSpace(host)); ip != nil && IsRFC1918IPv4(ip) {
			ip4 := ip.To4()
			sub := fmt.Sprintf("%d.%d.%d.0/24", ip4[0], ip4[1], ip4[2])
			_, ipnet, _ := net.ParseCIDR(sub)
			return sub, enumerateSubnetIPs(ipnet), nil
		}
	}

	// Priority 2: local non-loopback RFC1918 interface
	for _, ip4 := range localRFC1918IPs() {
		sub := fmt.Sprintf("%d.%d.%d.0/24", ip4[0], ip4[1], ip4[2])
		_, ipnet, _ := net.ParseCIDR(sub)
		return sub, enumerateSubnetIPs(ipnet), nil
	}

	return "", nil, fmt.Errorf("no RFC1918 subnet detected yet (waiting for first miner or manual CIDR)")
}

func enumerateSubnetIPs(ipnet *net.IPNet) []net.IP {
	base := ipnet.IP.To4()
	if base == nil {
		return nil
	}
	ones, _ := ipnet.Mask.Size()
	hostCount := 1 << (32 - ones)
	if hostCount > 256 {
		hostCount = 256
	}
	baseU32 := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	ips := make([]net.IP, 0, hostCount)
	for i := 0; i < hostCount; i++ {
		if hostCount >= 4 && (i == 0 || i == hostCount-1) {
			continue // skip network & broadcast
		}
		v := baseU32 + uint32(i)
		ip := net.IPv4(byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
		if IsRFC1918IPv4(ip) {
			ips = append(ips, ip)
		}
	}
	return ips
}

type axeOSPayload struct {
	Hostname    string `json:"hostname"`
	ASICModel   string `json:"ASICModel"`
	DeviceModel string `json:"deviceModel"`
	StratumURL  string `json:"stratumURL"`
	StratumPort int    `json:"stratumPort"`
	StratumUser string `json:"stratumUser"`
	Stratum     *struct {
		Pools []struct {
			URL  string `json:"url"`
			Port int    `json:"port"`
			User string `json:"user"`
		} `json:"pools"`
	} `json:"stratum"`
}

// ParseAxeOSInfo extracts external pool peer(s) from an AxeOS / NerdOS / hcukOS / ForgeOS JSON payload.
func ParseAxeOSInfo(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	var p axeOSPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil
	}
	name := strings.TrimSpace(p.Hostname)
	model := strings.TrimSpace(p.DeviceModel)
	if model == "" {
		model = strings.TrimSpace(p.ASICModel)
	}
	if name == "" {
		name = model
	}
	if name == "" {
		name = ip
	}

	var allPools []ActivePool
	seenPool := make(map[string]struct{})

	addPool := func(rawURL string, port int, user string) {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			return
		}
		host, parsedPort := extractHostPort(rawURL, port)
		if host == "" {
			return
		}
		fullURL := rawURL
		if !strings.Contains(fullURL, ":") && parsedPort > 0 {
			fullURL = fmt.Sprintf("%s:%d", host, parsedPort)
		}
		key := strings.ToLower(host) + ":" + strconv.Itoa(parsedPort)
		if _, dup := seenPool[key]; dup {
			return
		}
		seenPool[key] = struct{}{}
		allPools = append(allPools, ActivePool{
			URL:         fullURL,
			Host:        host,
			Port:        parsedPort,
			User:        user,
			Wallet:      walletFromUser(user),
			PoolLabel:   CleanPoolLabel(host),
			IsLocalPool: isOurPool(host, parsedPort, localHosts, localPorts),
		})
	}

	if p.Stratum != nil && len(p.Stratum.Pools) > 0 {
		for _, pl := range p.Stratum.Pools {
			addPool(pl.URL, pl.Port, pl.User)
		}
	}
	if p.StratumURL != "" {
		addPool(p.StratumURL, p.StratumPort, p.StratumUser)
	}

	var out []Peer
	for _, ap := range allPools {
		if ap.IsLocalPool {
			continue
		}
		out = append(out, Peer{
			IP:        ip,
			Name:      name,
			Model:     model,
			PoolURL:   ap.URL,
			Wallet:    ap.Wallet,
			PoolLabel: ap.PoolLabel,
			Ticker:    ClassifyTicker(ap.URL, ap.User, model),
			Source:    "axeos",
			AllPools:  allPools,
		})
	}
	return out
}

type cgminerPoolsResp struct {
	POOLS []struct {
		URL           string  `json:"URL"`
		User          string  `json:"User"`
		Status        string  `json:"Status"`
		StratumActive bool    `json:"Stratum Active"`
		Priority      int     `json:"Priority"`
		Quota         float64 `json:"Quota"`
	} `json:"POOLS"`
}

// ParseCGMinerPools extracts EVERY active external pool from a CGMiner JSON pools response
// (keeping multi-pool / dual-mining devices even when our own pool is in slot 0).
func ParseCGMinerPools(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	var resp cgminerPoolsResp
	if err := json.Unmarshal(body, &resp); err != nil || len(resp.POOLS) == 0 {
		return nil
	}

	var active []ActivePool
	seen := make(map[string]struct{})
	add := func(urlStr, user string, quota float64) {
		host, port := extractHostPort(urlStr, 0)
		if host == "" {
			return
		}
		key := strings.ToLower(host) + ":" + strconv.Itoa(port)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		active = append(active, ActivePool{
			URL:         urlStr,
			Host:        host,
			Port:        port,
			User:        user,
			Wallet:      walletFromUser(user),
			PoolLabel:   CleanPoolLabel(host),
			Percent:     quota,
			IsLocalPool: isOurPool(host, port, localHosts, localPorts),
		})
	}

	// Pass 1: collect every Alive + Stratum Active pool
	for _, pl := range resp.POOLS {
		if pl.URL != "" && pl.StratumActive && strings.EqualFold(pl.Status, "Alive") {
			add(pl.URL, pl.User, pl.Quota)
		}
	}
	// Pass 2: fallback to first Alive pool (or slot 0) if none reported Stratum Active
	if len(active) == 0 {
		for _, pl := range resp.POOLS {
			if pl.URL != "" && strings.EqualFold(pl.Status, "Alive") {
				add(pl.URL, pl.User, pl.Quota)
				break
			}
		}
	}
	if len(active) == 0 && resp.POOLS[0].URL != "" {
		add(resp.POOLS[0].URL, resp.POOLS[0].User, resp.POOLS[0].Quota)
	}

	var out []Peer
	for _, ap := range active {
		if ap.IsLocalPool {
			continue
		}
		out = append(out, Peer{
			IP:        ip,
			Name:      workerFromUser(ap.User, ip),
			Model:     "CGMiner",
			PoolURL:   ap.URL,
			Wallet:    ap.Wallet,
			PoolLabel: ap.PoolLabel,
			Ticker:    ClassifyTicker(ap.URL, ap.User, ""),
			Source:    "cgminer",
			AllPools:  active,
		})
	}
	return out
}

func extractHostPort(rawURL string, fallbackPort int) (string, int) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return "", fallbackPort
	}
	if !strings.Contains(u, "://") {
		u = "stratum+tcp://" + u
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return "", fallbackPort
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	port := fallbackPort
	if ps := parsed.Port(); ps != "" {
		if p, err := strconv.Atoi(ps); err == nil && p > 0 {
			port = p
		}
	}
	return host, port
}

func isOurPool(host string, port int, localHosts map[string]bool, localPorts map[int]bool) bool {
	if !localPorts[port] {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(host))
	if localHosts[h] {
		return true
	}
	// If port matches one of our unique Stratum ports (4331, 4333, 4335, 4336, 4337) on any local LAN host
	// when running inside Docker where the host LAN IP isn't on the container's eth0, treat matching
	// RFC1918 host + our exact port as our pool too!
	if ip := net.ParseIP(h); ip != nil && IsRFC1918IPv4(ip) {
		return true
	}
	return false
}

func CleanPoolLabel(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "stratum.")
	h = strings.TrimPrefix(h, "pool.")
	if h == "" {
		return "unknown"
	}
	return h
}

func workerFromUser(user, fallback string) string {
	u := strings.TrimSpace(user)
	if u == "" {
		return fallback
	}
	if idx := strings.LastIndex(u, "."); idx >= 0 && idx+1 < len(u) {
		return u[idx+1:]
	}
	if len(u) > 16 {
		return u[:16]
	}
	return u
}

// ClassifyTicker infers a coin ticker from pool URL, worker/wallet string, and model hints.
func ClassifyTicker(poolURL, user, model string) string {
	s := strings.ToLower(poolURL + " " + user + " " + model)
	switch {
	case strings.Contains(s, "bch") || strings.Contains(s, "bitcoincash"):
		return "BCH"
	case strings.Contains(s, "dgb") || strings.Contains(s, "digibyte"):
		return "DGB"
	case strings.Contains(s, "xec") || strings.Contains(s, "ecash"):
		return "XEC"
	case strings.Contains(s, "ltc") || strings.Contains(s, "doge") || strings.Contains(s, "scrypt") ||
		strings.Contains(s, "volcminer") || strings.Contains(s, "mini-doge"):
		return "LTC/DOGE"
	case strings.Contains(s, "xbt") || strings.Contains(s, "blake") || strings.Contains(s, "aur"):
		return "XBT"
	case strings.Contains(s, "btc") || strings.Contains(s, "bitcoin") || strings.Contains(s, "ckpool") ||
		strings.Contains(s, "public-pool") || strings.Contains(s, "braiins") || strings.Contains(s, "ocean") ||
		strings.Contains(s, "foundry") || strings.Contains(s, "viabtc") || strings.Contains(s, "f2pool") ||
		strings.Contains(s, "antpool") || strings.Contains(s, "bc1"):
		return "BTC"
	default:
		return "OTHER"
	}
}

// walletFromUser strips the ".worker" suffix from a stratum username so pool wallet links
// point straight at the hashing wallet/account.
func walletFromUser(user string) string {
	u := strings.TrimSpace(user)
	if idx := strings.LastIndex(u, "."); idx > 0 {
		return u[:idx]
	}
	return u
}

func isDockerInternalIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4[0] == 10 && ip4[1] == 21 {
		return true
	}
	return ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31
}

func subnetOf(ip net.IP) (string, []net.IP) {
	ip4 := ip.To4()
	sub := fmt.Sprintf("%d.%d.%d.0/24", ip4[0], ip4[1], ip4[2])
	_, ipnet, _ := net.ParseCIDR(sub)
	return sub, enumerateSubnetIPs(ipnet)
}

func hostLANCandidate(raw string) net.IP {
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil || !IsRFC1918IPv4(ip) || isDockerInternalIPv4(ip) {
		return nil
	}
	return ip
}

// NoteObservedHostLAN records the host the browser used to open the dashboard (BCH beta.2).
// A private LAN address such as 192.168.50.124 identifies the host LAN even when the
// container itself only sees the Umbrel Docker network.
func (s *Scanner) NoteObservedHostLAN(host string) {
	if s == nil || (s.cfg.EffectiveCoin() != config.CoinBCH && s.cfg.EffectiveCoin() != config.CoinDGB) {
		return
	}
	if hostLANCandidate(host) == nil {
		return
	}
	s.mu.Lock()
	s.observedLAN = host
	s.mu.Unlock()
}

func (s *Scanner) observedHostLAN() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.observedLAN
}

func detectHostLANSubnet(minerIPs []string, sibling string, observed string) (string, []net.IP, error) {
	if ip := hostLANCandidate(os.Getenv("HCUK_LAN_SUBNET")); ip != nil {
		sub, ips := subnetOf(ip)
		return sub, ips, nil
	}
	if cidr := strings.TrimSpace(os.Getenv("HCUK_LAN_SUBNET")); strings.Contains(cidr, "/") {
		if _, ipnet, err := net.ParseCIDR(cidr); err == nil && IsRFC1918IPv4(ipnet.IP) && !isDockerInternalIPv4(ipnet.IP) {
			sub, ips := subnetOf(ipnet.IP)
			return sub, ips, nil
		}
	}
	for _, raw := range minerIPs {
		if ip := hostLANCandidate(raw); ip != nil {
			sub, ips := subnetOf(ip)
			return sub, ips, nil
		}
	}
	if ip := hostLANCandidate(sibling); ip != nil {
		sub, ips := subnetOf(ip)
		return sub, ips, nil
	}
	if ip := hostLANCandidate(observed); ip != nil {
		sub, ips := subnetOf(ip)
		return sub, ips, nil
	}
	for _, ip4 := range localRFC1918IPs() {
		if !isDockerInternalIPv4(ip4) {
			sub, ips := subnetOf(ip4)
			return sub, ips, nil
		}
	}
	return "", nil, fmt.Errorf("host LAN subnet not detected yet (set LAN Subnet Override, e.g. 192.168.50.0/24)")
}

// siblingSubnet asks the sibling hcukPOOL which LAN subnet it scans (best effort).
func (s *Scanner) siblingSubnet() string {
	base := strings.TrimSpace(os.Getenv("HCUK_SIBLING_URL"))
	if base == "" {
		base = fmt.Sprintf("http://127.0.0.1:%d", s.cfg.CoinProfile().SiblingDefaultPort)
	}
	if strings.EqualFold(base, "off") {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/dashboard", nil)
	if err != nil {
		return ""
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var d struct {
		LanScanStatus struct {
			Subnet string `json:"subnet"`
		} `json:"lan_scan_status"`
	}
	if json.NewDecoder(resp.Body).Decode(&d) != nil {
		return ""
	}
	sub := d.LanScanStatus.Subnet
	if i := strings.IndexByte(sub, '/'); i > 0 {
		sub = sub[:i]
	}
	return sub
}
