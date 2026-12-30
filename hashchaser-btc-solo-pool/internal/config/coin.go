package config

import "strings"

const (
	CoinBTC = "btc"
	CoinBCH = "bch"

	BTCVersion = "1.0.0-beta.17"
	BCHVersion = "1.0.0-beta.2"
)

// CoinProfile describes coin-specific branding, consensus rules, and default ports.
type CoinProfile struct {
	Coin               string  `json:"coin"`
	Ticker             string  `json:"ticker"`
	Name               string  `json:"name"`
	AppName            string  `json:"app_name"`
	AccentHex          string  `json:"accent_hex"`
	SegWit             bool    `json:"segwit"`
	MaxBlockBytes      int64   `json:"max_block_bytes"`
	DustLimitSats      int64   `json:"dust_limit_sats"`
	DAA                string  `json:"daa"`
	DefaultWebPort     int     `json:"default_web_port"`
	DefaultSparkPort   int     `json:"default_spark_port"`
	DefaultOrbitPort   int     `json:"default_orbit_port"`
	DefaultSuperPort   int     `json:"default_supernova_port"`
	DefaultSV2Port     int     `json:"default_sv2_port"`
	DefaultFamilyPort  int     `json:"default_family_port"`
	SiblingCoin        string  `json:"sibling_coin"`
	SiblingTicker      string  `json:"sibling_ticker"`
	SiblingName        string  `json:"sibling_name"`
	SiblingAccentHex   string  `json:"sibling_accent_hex"`
	SiblingDefaultPort int     `json:"sibling_default_port"`
	DefaultPriceGBP    float64 `json:"default_price_gbp"`

	// UI labels (BCH beta.2): the web UI reads every coin-specific word from here.
	NodeName          string   `json:"node_name,omitempty"`
	NodeShort         string   `json:"node_short,omitempty"`
	AddressFormats    []string `json:"address_formats,omitempty"`
	AddressExample    string   `json:"address_example,omitempty"`
	AddressFormatsTxt string   `json:"address_formats_text,omitempty"`
	ExplorerURL       string   `json:"explorer_url,omitempty"`
	BlockStyleLabel   string   `json:"block_style_label,omitempty"`
	HalvingInterval   int64    `json:"halving_interval,omitempty"`
}

// NormalizeCoin normalizes a coin identifier to "btc" or "bch" (defaults to "btc").
func NormalizeCoin(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "bch", "bitcoincash", "bitcoin-cash":
		return CoinBCH
	default:
		return CoinBTC
	}
}

// VersionForCoin returns the release version string for the given coin.
func VersionForCoin(coin string) string {
	if NormalizeCoin(coin) == CoinBCH {
		return BCHVersion
	}
	return BTCVersion
}

// ProfileForCoin returns the immutable CoinProfile for "btc" or "bch".
func ProfileForCoin(coin string) CoinProfile {
	if NormalizeCoin(coin) == CoinBCH {
		return CoinProfile{
			Coin:               CoinBCH,
			Ticker:             "BCH",
			Name:               "Bitcoin Cash",
			AppName:            "HashChaserUK BCH Pool",
			AccentHex:          "#0AC18E",
			SegWit:             false,
			MaxBlockBytes:      32_000_000,
			DustLimitSats:      546,
			DAA:                "ASERT (per-block)",
			DefaultWebPort:     4340,
			DefaultSparkPort:   4341,
			DefaultOrbitPort:   4343,
			DefaultSuperPort:   4345,
			DefaultSV2Port:     4346,
			DefaultFamilyPort:  4347,
			SiblingCoin:        CoinBTC,
			SiblingTicker:      "BTC",
			SiblingName:        "Bitcoin",
			SiblingAccentHex:   "#F7931A",
			SiblingDefaultPort: 4330,
			DefaultPriceGBP:    340.0,
			NodeName:           "Bitcoin Cash Node",
			NodeShort:          "BCHN",
			AddressFormats:     []string{"CashAddr bitcoincash:q…", "CashAddr P2SH bitcoincash:p…", "Legacy 1…", "Legacy 3…"},
			AddressExample:     "bitcoincash:qYourBitcoinCashAddress",
			AddressFormatsTxt:  "CashAddr (bitcoincash:q… / bitcoincash:p…) and Legacy (1… / 3…) addresses supported",
			ExplorerURL:        "https://blockchair.com/bitcoin-cash",
			BlockStyleLabel:    "Bitcoin Cash Green (Default)",
			HalvingInterval:    210000,
		}
	}
	return CoinProfile{
		Coin:               CoinBTC,
		Ticker:             "BTC",
		Name:               "Bitcoin",
		AppName:            "HashChaserUK BTC Pool",
		AccentHex:          "#F7931A",
		SegWit:             true,
		MaxBlockBytes:      4_000_000,
		DustLimitSats:      546,
		DAA:                "2016-block retarget",
		DefaultWebPort:     4330,
		DefaultSparkPort:   4331,
		DefaultOrbitPort:   4333,
		DefaultSuperPort:   4335,
		DefaultSV2Port:     4336,
		DefaultFamilyPort:  4337,
		SiblingCoin:        CoinBCH,
		SiblingTicker:      "BCH",
		SiblingName:        "Bitcoin Cash",
		SiblingAccentHex:   "#0AC18E",
		SiblingDefaultPort: 4340,
		DefaultPriceGBP:    68420.0,
	}
}
