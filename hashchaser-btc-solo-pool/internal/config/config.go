package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const Version = BTCVersion

// AuxNodeConfig configures an optional AuxPoW merged-mining node (DOGE, SOQ, PEP, BELLS, JKC).
type AuxNodeConfig struct {
	Coin    string `json:"coin"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	Pass    string `json:"-"`
	Enabled bool   `json:"enabled"`
}

type Config struct {
	Coin           string // "btc" (default) or "bch"
	SiblingURL     string
	SiblingURLs    string // optional override from HCUK_SIBLING_URL
	DataDir        string
	WebPort        int
	Network        string // mainnet, testnet, regtest
	BitcoinRPCHost string
	BitcoinRPCPort int
	BitcoinRPCUser string
	BitcoinRPCPass string
	BitcoinZMQPort int
	MempoolURL     string
	SparkPort      int
	OrbitPort      int
	SupernovaPort  int
	SV2Port        int
	FamilyPort     int
	CydPort        int
	BindAddr       string // default "0.0.0.0"
	AuxNodes       map[string]AuxNodeConfig
}

type PoolSettings struct {
	// Stratum ports
	SparkEnabled     bool `json:"spark_enabled"`
	OrbitEnabled     bool `json:"orbit_enabled"`
	SupernovaEnabled bool `json:"supernova_enabled"`
	SV2Enabled       bool `json:"sv2_enabled"`

	// Trusted Family & Friends (:4337)
	// Mode: "" (closed/unselected), "solo", "prop", "pplns", "bonus"
	FamilyMode         string  `json:"family_mode"`
	FamilyExternalOpen bool    `json:"family_external_open"` // false = LAN-only (127.0.0.1 / RFC1918), true = external allowed
	FamilyFeePct       float64 `json:"family_fee_pct"`       // optional pool fee % in every mode
	FamilyFeeAddress   string  `json:"family_fee_address"`   // optional payout address for fee
	FamilyFinderBonus  float64 `json:"family_finder_bonus"`  // applies ONLY to bonus mode
	FamilyPPLNSWindow  int     `json:"family_pplns_window"`  // N shares for PPLNS
	FamilyDecayEnabled bool    `json:"family_decay_enabled"` // 12h idle / 48h decay anti-rented-hash

	// Dual coinbase tag
	LockedTag string `json:"locked_tag"` // always "Sortem Venor"
	CustomTag string `json:"custom_tag"` // user-editable, e.g. "/HashChaserUK/"

	// Node & UI preferences
	MempoolURL string `json:"mempool_url"`
	ZMQEnabled bool   `json:"zmq_enabled"`
	// FastSwitchEmptyPreview (beta.7, default false): on ZMQ hashblock, push a 0-tx
	// coinbase-only job immediately while Bitcoin Core builds the full template.
	FastSwitchEmptyPreview bool    `json:"fast_switch_empty_preview"`
	ElectricityRate        float64 `json:"electricity_rate"`   // GBP per kWh
	Currency               string  `json:"currency"`           // GBP
	DashboardView          string  `json:"dashboard_view"`     // "orbit" or "minimalist"
	DefaultOrbitIcon       string  `json:"default_orbit_icon"` // legacy field
	DonationAddress        string  `json:"donation_address"`
	DonationLightning      string  `json:"donation_lightning"` // hcukOS Buy Me a Coffee Lightning address
	BTCPriceGBP            float64 `json:"btc_price_gbp"`

	// Cosmos Visuals (persisted in SQLite)
	CosmosObjectStyle     string `json:"cosmos_object_style"`      // "auto", "satellites", "asteroids", "comets", "dots", "rings"
	CosmosWorkerLabels    string `json:"cosmos_worker_labels"`     // "always", "hover", "off"
	CosmosSharePulses     bool   `json:"cosmos_share_pulses"`      // true / false
	CosmosOrbitSpeed      string `json:"cosmos_orbit_speed"`       // "slow", "normal", "fast", "still"
	CosmosOrbitStyle      string `json:"cosmos_orbit_style"`       // "multi3d" (default) or "flat"
	CosmosBlockStyle      string `json:"cosmos_block_style"`       // "gold", "hcuk", "wireframe"
	CosmosCubeMotion      string `json:"cosmos_cube_motion"`       // "rotating" (default) or "static"
	CosmosBurnInDrift     bool   `json:"cosmos_burn_in_drift"`     // OLED burn-in drift in Fullscreen (default true)
	CosmosMinerPBDuration string `json:"cosmos_miner_pb_duration"` // "15m", "1h" (default), "4h", "12h", "24h", "dismiss"
	CosmosPoolPBDuration  string `json:"cosmos_pool_pb_duration"`  // "15m", "1h", "4h" (default), "12h", "24h", "dismiss"

	// LAN Distant Network Pools Scanner (Cosmos Fullscreen)
	LanScanEnabled     bool   `json:"lan_scan_enabled"`     // default true
	LanScanCIDR        string `json:"lan_scan_cidr"`        // "" = auto-detect /24 from connected miners
	CosmosDistantGroup string `json:"cosmos_distant_group"` // "pool" (default) or "ticker"
	HcukOSTheme        string `json:"hcukos_theme"`         // "subtle" (default) or "outlined"

	// Per-port payout role (beta.4): port name -> "solo" | "family".
	// Defaults: Spark/Orbit/Supernova/SV2 = solo, Family (:4337) = family.
	PortModes map[string]string `json:"port_modes"`

	// Per-port extranonce2 size in bytes (beta.15, POOL-16): 4 (default) or 8 (hashrate rental).
	PortExtranonce2 map[string]int `json:"port_extranonce2"`

	// PoolLinkOverrides (beta.9): optional Cosmos Active Pool link overrides.
	// Checked before the built-in pool URL map. No personal hosts are baked in.
	PoolLinkOverrides []PoolLinkOverride `json:"pool_link_overrides,omitempty"`

	// Cosmos BTC<->BCH Focus-Swap & Sibling Pool Discovery (beta.17 / BCH beta.1)
	SiblingPoolURL     string `json:"sibling_pool_url"`     // "" = auto-discover same host on sibling port; "off" = disabled
	CosmosFocusTimeout string `json:"cosmos_focus_timeout"` // "15m", "30m" (default), "1h", "manual"
	CosmosFocusBannerStyle string `json:"cosmos_focus_banner_style"` // "pill" (default) or "bar"
	CosmosFocusScope   string `json:"cosmos_focus_scope"`   // "native" (default) or "all"
	CosmosAmbientMeteors *bool  `json:"cosmos_ambient_meteors,omitempty"` // default true (shown even in Pure Space)
	CosmosMeteorFreq     string `json:"cosmos_meteor_freq,omitempty"`     // "low", "normal" (default), "high"
	ShowNixieOdometer    *bool  `json:"show_nixie_odometer,omitempty"`    // default true
	ShowSystemHealth     *bool  `json:"show_system_health,omitempty"`     // default true
	// beta.23 (all pools)
	HeatmapScale          string `json:"heatmap_scale,omitempty"`           // "percent" (Option B, default) or "absolute" (Option A fixed ranges)
	CosmosImpactStyle     string `json:"cosmos_impact_style,omitempty"`     // near-miss forcefield mark: "tear" (default), "crater", "dust"
	ShowDigiDollarCard    *bool  `json:"show_digidollar_card,omitempty"`    // DGB only, default true (view-only card)

	// hcukPOOL Scrypt Merge Pool settings (persisted in SQLite)
	ScryptTheme           string            `json:"scrypt_theme,omitempty"`           // "parent_chain" (default), "focused_coin", "silver_graphite", "midnight_gold"
	ScryptFocusCoin       string            `json:"scrypt_focus_coin,omitempty"`      // "ltc", "doge", "soq", "pep", "bells", "jkc"
	ScryptMiningMode      string            `json:"scrypt_mining_mode,omitempty"`     // "merged" (default), "solo_ltc", "solo_standalone"
	ScryptStandaloneCoin  string            `json:"scrypt_standalone_coin,omitempty"` // e.g. "ltc" or "soq"
	ScryptSetupComplete   bool              `json:"scrypt_setup_complete,omitempty"`
	ScryptCoinStates      map[string]string `json:"scrypt_coin_states,omitempty"`     // code -> "active" | "paused" | "disabled"
	ScryptPayoutAddresses map[string]string `json:"scrypt_payout_addresses,omitempty"` // code -> validated payout address
}

// PoolLinkOverride maps a miner-reported pool host (or host:port) to a dashboard URL template.
// URLTemplate may contain {address}, replaced with the wallet after the .worker suffix is stripped.
type PoolLinkOverride struct {
	PoolHost    string `json:"pool_host"`
	URLTemplate string `json:"url_template"`
	Label       string `json:"label,omitempty"`
}

func DefaultSettings() PoolSettings {
	return PoolSettings{
		SparkEnabled:          true,
		OrbitEnabled:          true,
		SupernovaEnabled:      false,
		SV2Enabled:            true,
		FamilyMode:            "", // Port :4337 stays CLOSED until Solo/PROP/PPLNS/Bonus is selected
		FamilyExternalOpen:    false,
		FamilyFeePct:          0,
		FamilyFeeAddress:      "",
		FamilyFinderBonus:     25,
		FamilyPPLNSWindow:     1000,
		FamilyDecayEnabled:    true,
		LockedTag:             "Sortem Venor",
		CustomTag:             "/HashChaserUK/",
		MempoolURL:            "http://umbrel.local:3006",
		ZMQEnabled:            true,
		ElectricityRate:       0.225,
		Currency:              "GBP",
		DashboardView:         "orbit",
		DefaultOrbitIcon:      "satellites",
		DonationAddress:       "bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q",
		DonationLightning:     "chasingtheblocks@mannabitcoin.com",
		BTCPriceGBP:           68420.0,
		CosmosObjectStyle:     "auto",
		CosmosWorkerLabels:    "always",
		CosmosSharePulses:     true,
		CosmosOrbitSpeed:      "normal",
		CosmosOrbitStyle:      "multi3d",
		CosmosBlockStyle:      "gold",
		CosmosCubeMotion:      "rotating",
		CosmosBurnInDrift:     true,
		CosmosMinerPBDuration: "1h",
		CosmosPoolPBDuration:  "4h",
		LanScanEnabled:        true,
		LanScanCIDR:           "",
		CosmosDistantGroup:    "pool",
		HcukOSTheme:           "subtle",
		SiblingPoolURL:        "",
		CosmosFocusTimeout:    "30m",
		CosmosFocusBannerStyle: "pill",
		CosmosFocusScope:      "native",
		CosmosAmbientMeteors:  boolPtr(true),
		CosmosMeteorFreq:      "normal",
		ShowNixieOdometer:     boolPtr(true),
		ShowSystemHealth:      boolPtr(true),
		HeatmapScale:          "percent",
		CosmosImpactStyle:     "tear",
		ShowDigiDollarCard:    boolPtr(true),
	}
}

// DefaultSettingsForCoin returns coin-tailored defaults (BCH keeps Lightning donation, uses BCH price default).
func DefaultSettingsForCoin(coin string) PoolSettings {
	s := DefaultSettings()
	p := ProfileForCoin(coin)
	s.BTCPriceGBP = p.DefaultPriceGBP
	if p.Coin == CoinBCH || p.Coin == CoinDGB || p.Coin == CoinScrypt {
		s.DonationAddress = "" // avoid showing a BTC bc1 address on BCH pool; Lightning still shown
		s.MempoolURL = ""
	}
	if p.Coin == CoinScrypt {
		s.ScryptTheme = "parent_chain"
		s.ScryptFocusCoin = "ltc"
		s.ScryptMiningMode = "merged"
		s.ScryptStandaloneCoin = "ltc"
		s.ScryptCoinStates = map[string]string{
			"ltc":   "active",
			"doge":  "active",
			"soq":   "disabled",
			"pep":   "disabled",
			"bells": "disabled",
			"jkc":   "disabled",
		}
		s.ScryptPayoutAddresses = map[string]string{}
	}
	return s
}

// EffectiveCoin returns the normalized coin ("btc" or "bch") for this config.
func (c Config) EffectiveCoin() string {
	return NormalizeCoin(c.Coin)
}

// CoinProfile returns the CoinProfile for this config.
func (c Config) CoinProfile() CoinProfile {
	return ProfileForCoin(c.Coin)
}

// AppVersion returns the coin-appropriate release version.
func (c Config) AppVersion() string {
	return VersionForCoin(c.Coin)
}

// PortNames lists the Stratum ports in UI order.
var PortNames = []string{"Spark", "Orbit", "Supernova", "SV2", "Family"}

// DefaultPortMode returns the beta.4 default role for a port name.
func DefaultPortMode(name string) string {
	if name == "Family" {
		return "family"
	}
	return "solo"
}

// NormalizePortExtranonce2 fills missing/invalid per-port extranonce2 sizes with 4 (allowed: 4 or 8).
func NormalizePortExtranonce2(in map[string]int) map[string]int {
	out := make(map[string]int, len(PortNames))
	for _, n := range PortNames {
		out[n] = 4
		if in != nil && in[n] == 8 {
			out[n] = 8
		}
	}
	return out
}

// NormalizePortModes fills missing/invalid per-port roles with defaults and drops unknown ports.
func NormalizePortModes(in map[string]string) map[string]string {
	out := make(map[string]string, len(PortNames))
	for _, n := range PortNames {
		out[n] = DefaultPortMode(n)
		if in != nil {
			v := strings.ToLower(strings.TrimSpace(in[n]))
			if v == "solo" || v == "family" {
				out[n] = v
			}
		}
	}
	return out
}

func LoadFromEnv() Config {
	coin := NormalizeCoin(envStr("HCUK_COIN", CoinBTC))
	prof := ProfileForCoin(coin)
	rpcHost := envStr("APP_BITCOIN_NODE_IP", "127.0.0.1")
	rpcPort := envInt("APP_BITCOIN_RPC_PORT", 8332)
	rpcUser := envStr("APP_BITCOIN_RPC_USER", "umbrel")
	rpcPass := envStr("APP_BITCOIN_RPC_PASS", "")
	zmqPort := envInt("APP_BITCOIN_ZMQ_HASHBLOCK_PORT", 28334)
	switch coin {
	case CoinBCH:
		rpcHost = envStr("APP_BCH_NODE_IP", envStr("APP_BITCOIN_NODE_IP", "127.0.0.1"))
		rpcPort = envInt("APP_BCH_RPC_PORT", envInt("APP_BITCOIN_RPC_PORT", 8332))
		rpcUser = envStr("APP_BCH_RPC_USER", envStr("APP_BITCOIN_RPC_USER", "umbrel"))
		rpcPass = envStr("APP_BCH_RPC_PASS", envStr("APP_BITCOIN_RPC_PASS", ""))
		zmqPort = envInt("APP_BCH_ZMQ_HASHBLOCK_PORT", envInt("APP_BITCOIN_ZMQ_HASHBLOCK_PORT", 28344))
	case CoinScrypt:
		rpcHost = envStr("APP_SCRYPT_LTC_NODE_IP", envStr("APP_LTC_NODE_IP", envStr("APP_BITCOIN_NODE_IP", "127.0.0.1")))
		rpcPort = envInt("APP_SCRYPT_LTC_RPC_PORT", envInt("APP_LTC_RPC_PORT", envInt("APP_BITCOIN_RPC_PORT", 9332)))
		rpcUser = envStr("APP_SCRYPT_LTC_RPC_USER", envStr("APP_LTC_RPC_USER", envStr("APP_BITCOIN_RPC_USER", "hcukltc")))
		rpcPass = envStr("APP_SCRYPT_LTC_RPC_PASS", envStr("APP_LTC_RPC_PASS", envStr("APP_BITCOIN_RPC_PASS", "")))
		zmqPort = envInt("APP_SCRYPT_LTC_ZMQ_HASHBLOCK_PORT", envInt("APP_BITCOIN_ZMQ_HASHBLOCK_PORT", 28364))
	case CoinDGB:
		rpcHost = envStr("APP_DGB_NODE_IP", envStr("APP_BITCOIN_NODE_IP", "127.0.0.1"))
		rpcPort = envInt("APP_DGB_RPC_PORT", envInt("APP_BITCOIN_RPC_PORT", 14022))
		rpcUser = envStr("APP_DGB_RPC_USER", envStr("APP_BITCOIN_RPC_USER", "hcukdgb"))
		rpcPass = envStr("APP_DGB_RPC_PASS", envStr("APP_BITCOIN_RPC_PASS", ""))
		zmqPort = envInt("APP_DGB_ZMQ_HASHBLOCK_PORT", envInt("APP_BITCOIN_ZMQ_HASHBLOCK_PORT", 28354))
	}
	return Config{
		Coin:           coin,
		SiblingURL:     envStr("HCUK_SIBLING_URL", ""),
		SiblingURLs:    envStr("HCUK_SIBLING_URLS", ""),
		DataDir:        envStr("APP_DATA_DIR", "./data"),
		WebPort:        envInt("HCUK_WEB_PORT", prof.DefaultWebPort),
		Network:        envStr("HCUK_NETWORK", "mainnet"),
		BitcoinRPCHost: rpcHost,
		BitcoinRPCPort: rpcPort,
		BitcoinRPCUser: rpcUser,
		BitcoinRPCPass: rpcPass,
		BitcoinZMQPort: zmqPort,
		MempoolURL:     envStr("HCUK_MEMPOOL_URL", "http://umbrel.local:3006"),
		SparkPort:      envInt("HCUK_SPARK_PORT", prof.DefaultSparkPort),
		OrbitPort:      envInt("HCUK_ORBIT_PORT", prof.DefaultOrbitPort),
		SupernovaPort:  envInt("HCUK_SUPERNOVA_PORT", prof.DefaultSuperPort),
		SV2Port:        envInt("HCUK_SV2_PORT", prof.DefaultSV2Port),
		FamilyPort:     envInt("HCUK_FAMILY_PORT", prof.DefaultFamilyPort),
		CydPort:        envInt("HCUK_CYD_PORT", prof.DefaultCydPort),
		BindAddr:       envStr("HCUK_BIND_ADDR", "0.0.0.0"),
		AuxNodes:       loadAuxNodesFromEnv(),
	}
}

func envStr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

const maxPoolLinkOverrides = 40

// NormalizePoolLinkOverrides trims rows, drops blanks, and rejects templates that are not http(s).
func NormalizePoolLinkOverrides(in []PoolLinkOverride) ([]PoolLinkOverride, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]PoolLinkOverride, 0, len(in))
	for _, row := range in {
		host := strings.TrimSpace(row.PoolHost)
		tpl := strings.TrimSpace(row.URLTemplate)
		label := strings.TrimSpace(row.Label)
		if host == "" && tpl == "" && label == "" {
			continue
		}
		if host == "" || tpl == "" {
			return nil, fmt.Errorf("each custom pool link needs both a pool host and a URL template")
		}
		low := strings.ToLower(tpl)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
			return nil, fmt.Errorf("custom pool link URL must start with http:// or https://")
		}
		if len(host) > 253 || len(tpl) > 500 || len(label) > 80 {
			return nil, fmt.Errorf("custom pool link is too long")
		}
		out = append(out, PoolLinkOverride{PoolHost: host, URLTemplate: tpl, Label: label})
		if len(out) > maxPoolLinkOverrides {
			return nil, fmt.Errorf("too many custom pool links (max %d)", maxPoolLinkOverrides)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func boolPtr(b bool) *bool { return &b }

func loadAuxNodesFromEnv() map[string]AuxNodeConfig {
	type def struct {
		code    string
		envPref string
		defHost string
		defPort int
		defUser string
		defEn   bool
	}
	defs := []def{
		{"doge", "APP_SCRYPT_DOGE", "dogecoind", 22555, "hcukdoge", true},
		{"soq", "APP_SCRYPT_SOQ", "soqucoind", 18443, "hcuksoq", false},
		{"pep", "APP_SCRYPT_PEP", "pepecoind", 33873, "hcukpep", false},
		{"bells", "APP_SCRYPT_BELLS", "bellscoind", 19918, "hcukbells", false},
		{"jkc", "APP_SCRYPT_JKC", "junkcoind", 9771, "hcukjkc", false},
	}
	out := make(map[string]AuxNodeConfig, len(defs))
	for _, d := range defs {
		host := envStr(d.envPref+"_NODE_IP", d.defHost)
		port := envInt(d.envPref+"_RPC_PORT", d.defPort)
		user := envStr(d.envPref+"_RPC_USER", d.defUser)
		pass := envStr(d.envPref+"_RPC_PASS", "")
		en := d.defEn
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(d.envPref + "_ENABLED"))); v != "" {
			en = v == "1" || v == "true" || v == "yes"
		}
		out[d.code] = AuxNodeConfig{
			Coin:    d.code,
			Host:    host,
			Port:    port,
			User:    user,
			Pass:    pass,
			Enabled: en,
		}
	}
	return out
}
