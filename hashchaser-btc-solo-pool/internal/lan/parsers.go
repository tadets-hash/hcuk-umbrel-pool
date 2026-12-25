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
	return []Peer{{
		IP:        ip,
		Name:      name,
		Model:     model,
		PoolURL:   p.URL,
		Wallet:    walletFromUser(p.User),
		PoolLabel: CleanPoolLabel(host),
		Ticker:    ClassifyTicker(p.URL, p.User, model),
		Source:    source,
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

// ParseCGMinerPoolsText parses the plain-text pipe-delimited CGMiner API "pools" response, e.g.
// STATUS=S,...|POOL=0,URL=stratum+tcp://x:3333,Status=Alive,Priority=0,...,Stratum Active=true,...,User=acct.rig|POOL=1,...|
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
	best, ok := pickCandidate(c)
	if !ok {
		return nil
	}
	return peerFromCandidate(ip, "", "CGMiner", "cgminer-text", best, localHosts, localPorts)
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
