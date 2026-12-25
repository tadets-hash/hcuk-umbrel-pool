package lan

import (
	"encoding/json"
	"strconv"
	"strings"
)

// poolCandidate is a normalised pool entry extracted from any supported miner API.
type poolCandidate struct {
	URL    string
	User   string
	Active bool
	Alive  bool
}

func pickCandidate(c []poolCandidate) (poolCandidate, bool) {
	for _, p := range c {
		if p.URL != "" && p.Active && p.Alive {
			return p, true
		}
	}
	for _, p := range c {
		if p.URL != "" && p.Active {
			return p, true
		}
	}
	for _, p := range c {
		if p.URL != "" && p.Alive {
			return p, true
		}
	}
	for _, p := range c {
		if p.URL != "" {
			return p, true
		}
	}
	return poolCandidate{}, false
}

func peerFromCandidate(ip, name, model, source string, p poolCandidate, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	host, port := extractHostPort(p.URL, 0)
	if host == "" || isOurPool(host, port, localHosts, localPorts) {
		return nil
	}
	if name == "" {
		name = workerFromUser(p.User, ip)
	}
	w := walletFromUser(p.User)
	lbl := CleanPoolLabel(host)
	return []Peer{{
		IP:        ip,
		Name:      name,
		Model:     model,
		PoolURL:   p.URL,
		Wallet:    w,
		PoolLabel: lbl,
		Ticker:    ClassifyTicker(p.URL, p.User, model),
		Source:    source,
		AllPools: []ActivePool{{
			URL:       p.URL,
			Host:      host,
			Port:      port,
			User:      p.User,
			Wallet:    w,
			PoolLabel: lbl,
		}},
	}}
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		l := strings.ToLower(strings.TrimSpace(t))
		return l == "true" || l == "alive" || l == "active" || l == "1" || l == "yes" || l == "connected"
	case float64:
		return t != 0
	}
	return false
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) {
				switch t := v.(type) {
				case string:
					return t
				case float64:
					return strconv.FormatFloat(t, 'f', -1, 64)
				}
			}
		}
	}
	return ""
}

func flagAny(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) && truthy(v) {
				return true
			}
		}
	}
	return false
}

// collectPoolObjects walks generic JSON and collects objects that carry a pool URL.
func collectPoolObjects(v any, out *[]poolCandidate) {
	switch t := v.(type) {
	case []any:
		for _, it := range t {
			collectPoolObjects(it, out)
		}
	case map[string]any:
		url := str(t, "url", "pool_url", "poolurl", "stratum_url", "address", "host")
		if url != "" && !strings.HasPrefix(url, "{") {
			port := str(t, "port", "pool_port", "stratum_port")
			if port != "" && !strings.Contains(url[strings.Index(url, "://")+3:], ":") {
				url = url + ":" + port
			}
			status := strings.ToLower(str(t, "status", "state"))
			alive := status == "" || status == "alive" || status == "active" || status == "connected" || status == "ok"
			if status == "dead" || status == "disabled" || status == "offline" {
				alive = false
			}
			*out = append(*out, poolCandidate{
				URL:    url,
				User:   str(t, "user", "username", "worker", "stratum_user", "login"),
				Active: flagAny(t, "active", "stratum active", "stratum_active", "in_use", "inuse", "current", "is_active", "connected"),
				Alive:  alive,
			})
			return
		}
		for _, child := range t {
			collectPoolObjects(child, out)
		}
	}
}

// ParseGenericPoolsJSON parses JSON pool lists from Goldshell (/mcb/pools), Braiins OS+ / VNish / LuxOS
// (/api/v1/pools), Antminer HTTP (/cgi-bin/pools.cgi) and CGMiner JSON.
func ParseGenericPoolsJSON(ip string, body []byte, source, model string, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	var v any
	trimmed := strings.TrimSpace(strings.TrimRight(string(body), "\x00\r\n "))
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return nil
	}
	var c []poolCandidate
	collectPoolObjects(v, &c)
	best, ok := pickCandidate(c)
	if !ok {
		return nil
	}
	return peerFromCandidate(ip, "", model, source, best, localHosts, localPorts)
}

// ParseCGMinerPoolsText parses the plain-text pipe-delimited CGMiner API "pools" response,
// keeping every Alive + Stratum Active external pool and populating AllPools for multi-pool miners.
func ParseCGMinerPoolsText(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	txt := strings.TrimRight(string(body), "\x00\r\n ")
	if !strings.Contains(txt, "POOL=") || !strings.Contains(txt, "|") {
		return nil
	}
	var c []poolCandidate
	for _, seg := range strings.Split(txt, "|") {
		seg = strings.TrimSpace(seg)
		if !strings.HasPrefix(seg, "POOL=") {
			continue
		}
		kv := map[string]string{}
		for _, f := range strings.Split(seg, ",") {
			if i := strings.Index(f, "="); i > 0 {
				kv[strings.ToLower(strings.TrimSpace(f[:i]))] = strings.TrimSpace(f[i+1:])
			}
		}
		u := kv["url"]
		if u == "" {
			continue
		}
		status := strings.ToLower(kv["status"])
		c = append(c, poolCandidate{
			URL:    u,
			User:   kv["user"],
			Active: truthy(kv["stratum active"]),
			Alive:  status == "" || status == "alive",
		})
	}
	if len(c) == 0 {
		return nil
	}
	var active []ActivePool
	seen := make(map[string]struct{})
	add := func(pc poolCandidate) {
		host, port := extractHostPort(pc.URL, 0)
		if host == "" {
			return
		}
		key := strings.ToLower(host) + ":" + strconv.Itoa(port)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		active = append(active, ActivePool{
			URL:         pc.URL,
			Host:        host,
			Port:        port,
			User:        pc.User,
			Wallet:      walletFromUser(pc.User),
			PoolLabel:   CleanPoolLabel(host),
			IsLocalPool: isOurPool(host, port, localHosts, localPorts),
		})
	}
	for _, pc := range c {
		if pc.Active && pc.Alive {
			add(pc)
		}
	}
	if len(active) == 0 {
		if best, ok := pickCandidate(c); ok {
			add(best)
		}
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
			Source:    "cgminer-text",
			AllPools:  active,
		})
	}
	return out
}

// ParseCGMinerPoolsAny accepts either CGMiner JSON or plain-text pipe-delimited pools output.
func ParseCGMinerPoolsAny(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	trimmed := strings.TrimSpace(strings.TrimLeft(strings.TrimRight(string(body), "\x00\r\n "), "\x00"))
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if p := ParseCGMinerPools(ip, []byte(trimmed), localHosts, localPorts); len(p) > 0 {
			return p
		}
		return ParseGenericPoolsJSON(ip, []byte(trimmed), "cgminer", "CGMiner", localHosts, localPorts)
	}
	return ParseCGMinerPoolsText(ip, []byte(trimmed), localHosts, localPorts)
}

// ParseCYDStatus parses hcukOS CYD GET /api/status payloads.
func ParseCYDStatus(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	var payload struct {
		Hostname string `json:"hostname"`
		Name     string `json:"name"`
		Board    string `json:"board"`
		BoardID  string `json:"board_id"`
		HcukOS   string `json:"hcukos"`
		State    string `json:"state"`
		Pool     *struct {
			Address string `json:"address"`
			Port    int    `json:"port"`
			User    string `json:"user"`
		} `json:"pool"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Pool == nil {
		return nil
	}
	addr := strings.TrimSpace(payload.Pool.Address)
	if addr == "" {
		return nil
	}
	host, port := extractHostPort(addr, payload.Pool.Port)
	if host == "" {
		return nil
	}
	fullURL := host
	if port > 0 {
		fullURL = host + ":" + strconv.Itoa(port)
	}
	ap := ActivePool{
		URL:         fullURL,
		Host:        host,
		Port:        port,
		User:        strings.TrimSpace(payload.Pool.User),
		Wallet:      walletFromUser(payload.Pool.User),
		PoolLabel:   CleanPoolLabel(host),
		IsLocalPool: isOurPool(host, port, localHosts, localPorts),
	}
	if ap.IsLocalPool {
		return nil
	}
	model := strings.TrimSpace(payload.Board)
	if model == "" {
		model = strings.TrimSpace(payload.BoardID)
	}
	if model == "" {
		model = "CYD"
	}
	name := strings.TrimSpace(payload.Hostname)
	if name == "" {
		name = strings.TrimSpace(payload.Name)
	}
	if name == "" && ap.User != "" {
		name = workerFromUser(ap.User, "")
	}
	if name == "" {
		name = model
	}
	return []Peer{{
		IP:        ip,
		Name:      name,
		Model:     model,
		PoolURL:   fullURL,
		Wallet:    ap.Wallet,
		PoolLabel: ap.PoolLabel,
		Ticker:    ClassifyTicker(fullURL, ap.User, model),
		Source:    "cyd",
		AllPools:  []ActivePool{ap},
	}}
}

// ParseHarloPools parses HarloLabs (BS-1, BC04) and hcukOS Nano 3S GET /api/pools payloads.
// Respects active_endpoint == "backup" by selecting backup.host/port/user when active.
func ParseHarloPools(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	var payload struct {
		Pools []struct {
			URL              string  `json:"url"`
			Host             string  `json:"host"`
			Port             int     `json:"port"`
			User             string  `json:"user"`
			Connected        bool    `json:"connected"`
			Configured       bool    `json:"configured"`
			ActiveEndpoint   string  `json:"active_endpoint"`
			Percent          float64 `json:"percent"`
			EffectivePercent float64 `json:"effective_percent"`
			Weight           float64 `json:"weight"`
			State            string  `json:"state"`
			Backup           *struct {
				Configured bool   `json:"configured"`
				Host       string `json:"host"`
				Port       int    `json:"port"`
				User       string `json:"user"`
			} `json:"backup"`
		} `json:"pools"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Pools) == 0 {
		return nil
	}

	var active []ActivePool
	seen := make(map[string]struct{})
	for _, pl := range payload.Pools {
		isConn := pl.Connected || strings.EqualFold(pl.State, "connected")
		if !isConn {
			continue
		}
		rawURL := strings.TrimSpace(pl.URL)
		host := strings.TrimSpace(pl.Host)
		port := pl.Port
		user := strings.TrimSpace(pl.User)

		if strings.EqualFold(strings.TrimSpace(pl.ActiveEndpoint), "backup") && pl.Backup != nil && strings.TrimSpace(pl.Backup.Host) != "" {
			host = strings.TrimSpace(pl.Backup.Host)
			port = pl.Backup.Port
			user = strings.TrimSpace(pl.Backup.User)
			rawURL = ""
		}

		if rawURL != "" {
			h, p := extractHostPort(rawURL, port)
			host = h
			port = p
		} else if host != "" {
			h, p := extractHostPort(host, port)
			host = h
			port = p
			if port > 0 {
				rawURL = host + ":" + strconv.Itoa(port)
			} else {
				rawURL = host
			}
		}
		if host == "" {
			continue
		}
		key := strings.ToLower(host) + ":" + strconv.Itoa(port)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		pct := pl.EffectivePercent
		if pct <= 0 {
			pct = pl.Percent
		}
		if pct <= 0 {
			pct = pl.Weight
		}
		active = append(active, ActivePool{
			URL:         rawURL,
			Host:        host,
			Port:        port,
			User:        user,
			Wallet:      walletFromUser(user),
			PoolLabel:   CleanPoolLabel(host),
			Percent:     pct,
			IsLocalPool: isOurPool(host, port, localHosts, localPorts),
		})
	}
	if len(active) == 0 {
		return nil
	}

	var out []Peer
	for _, ap := range active {
		if ap.IsLocalPool {
			continue
		}
		out = append(out, Peer{
			IP:        ip,
			Name:      workerFromUser(ap.User, ip),
			Model:     "HarloLabs",
			PoolURL:   ap.URL,
			Wallet:    ap.Wallet,
			PoolLabel: ap.PoolLabel,
			Ticker:    ClassifyTicker(ap.URL, ap.User, "HarloLabs"),
			Source:    "harlolabs",
			AllPools:  active,
		})
	}
	return out
}

// ParseThorPools parses Thor OS (BSB B30) GET /v2/miner/pools payloads.
// Selects the enabled pool, or its backup endpoint when using_backup is true.
func ParseThorPools(ip string, body []byte, localHosts map[string]bool, localPorts map[int]bool) []Peer {
	var payload struct {
		Pools []struct {
			Enabled     bool    `json:"enabled"`
			UsingBackup bool    `json:"using_backup"`
			Host        string  `json:"host"`
			Port        int     `json:"port"`
			Worker      string  `json:"worker"`
			Weight      float64 `json:"weight"`
			State       int     `json:"state"`
			Backup      *struct {
				Enabled bool   `json:"enabled"`
				Host    string `json:"host"`
				Port    int    `json:"port"`
				Worker  string `json:"worker"`
			} `json:"backup"`
		} `json:"pools"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Pools) == 0 {
		return nil
	}

	var active []ActivePool
	seen := make(map[string]struct{})
	for _, pl := range payload.Pools {
		if !pl.Enabled {
			continue
		}
		host := strings.TrimSpace(pl.Host)
		port := pl.Port
		worker := strings.TrimSpace(pl.Worker)
		if pl.UsingBackup && pl.Backup != nil && strings.TrimSpace(pl.Backup.Host) != "" {
			host = strings.TrimSpace(pl.Backup.Host)
			port = pl.Backup.Port
			worker = strings.TrimSpace(pl.Backup.Worker)
		}
		h, p := extractHostPort(host, port)
		if h == "" {
			continue
		}
		key := strings.ToLower(h) + ":" + strconv.Itoa(p)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		fullURL := h
		if p > 0 {
			fullURL = h + ":" + strconv.Itoa(p)
		}
		active = append(active, ActivePool{
			URL:         fullURL,
			Host:        h,
			Port:        p,
			User:        worker,
			Wallet:      walletFromUser(worker),
			PoolLabel:   CleanPoolLabel(h),
			Percent:     pl.Weight,
			IsLocalPool: isOurPool(h, p, localHosts, localPorts),
		})
	}
	if len(active) == 0 {
		return nil
	}

	var out []Peer
	for _, ap := range active {
		if ap.IsLocalPool {
			continue
		}
		out = append(out, Peer{
			IP:        ip,
			Name:      workerFromUser(ap.User, ip),
			Model:     "Thor OS",
			PoolURL:   ap.URL,
			Wallet:    ap.Wallet,
			PoolLabel: ap.PoolLabel,
			Ticker:    ClassifyTicker(ap.URL, ap.User, "Thor OS"),
			Source:    "thor",
			AllPools:  active,
		})
	}
	return out
}
