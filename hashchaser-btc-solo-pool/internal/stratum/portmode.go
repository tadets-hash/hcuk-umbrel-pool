package stratum

import (
	"strings"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

// PortRoles returns the normalised per-port Solo/Family roles.
func (e *PoolEngine) PortRoles() map[string]string {
	return config.NormalizePortModes(e.Settings().PortModes)
}

// PortIsFamily reports whether the named port currently pays out as Trusted Family & Friends.
// The role is read live from settings so a Solo | Family change applies without reconnecting miners.
func (e *PoolEngine) PortIsFamily(name string) bool {
	roles := e.PortRoles()
	if v, ok := roles[name]; ok {
		return v == "family"
	}
	return config.DefaultPortMode(name) == "family"
}

// PortRoleList returns roles in UI order with port numbers, for dashboards.
func (e *PoolEngine) PortRoleList() []map[string]any {
	roles := e.PortRoles()
	status := e.PortStatus()
	out := make([]map[string]any, 0, len(config.PortNames))
	for _, spec := range e.PortSpecs() {
		out = append(out, map[string]any{
			"name":      spec.Name,
			"port":      spec.Port,
			"protocol":  spec.Protocol,
			"role":      roles[spec.Name],
			"listening": status[spec.Name],
		})
	}
	return out
}

// diffLimits returns the VarDiff floor/ceiling for a session, using the full range on Family ports
// so tiny ESP32/CYD miners and multi-TH ASICs can share one Family port.
func (e *PoolEngine) diffLimits(spec PortSpec) (float64, float64) {
	if e.PortIsFamily(spec.Name) {
		minD := 0.001
		if e.cfg.Network == "regtest" || e.cfg.Network == "testnet" {
			minD = 0.0001
		}
		return minD, 1e12
	}
	return spec.MinDiff, spec.MaxDiff
}

// IsLowHashUA reports whether a Stratum user agent belongs to a tiny ESP32 / NerdMiner class device.
func IsLowHashUA(ua string) bool {
	u := strings.ToLower(ua)
	for _, k := range []string{"nerdminer", "nmminer", "esp32", "bitmaker", "cyd", "lilygo", "lottery"} {
		if strings.Contains(u, k) {
			return true
		}
	}
	return false
}

// SmartFamilyStartDiff picks a starting difficulty from the Stratum user agent on Family ports.
// ok is false when the user agent is unknown.
func SmartFamilyStartDiff(ua string) (float64, bool) {
	u := strings.ToLower(strings.TrimSpace(ua))
	if u == "" {
		return 0, false
	}
	if IsLowHashUA(u) {
		return 0.002, true
	}
	for _, k := range []string{"volcminer", "fluminer", "luckyminer", "minidoge", "l7", "l9"} {
		if strings.Contains(u, k) {
			return 65536, true
		}
	}
	for _, k := range []string{"antminer", "whatsminer", "avalon", "canaan", "innosilicon", "s19", "s21", "s17", "m30", "m50", "m60", "goldshell"} {
		if strings.Contains(u, k) {
			return 16384, true
		}
	}
	for _, k := range []string{"bitaxe", "nerdq", "nerdqaxe", "nerdqx", "nerdaxe", "qaxe", "nmaxe", "supra", "gamma", "axe", "bm1366", "bm1368", "bm1370", "luxos", "braiins", "vnish"} {
		if strings.Contains(u, k) {
			return 1024, true
		}
	}
	return 0, false
}
