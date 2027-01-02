package config

import "strings"

const (
	CoinBTC = "btc"
	CoinBCH = "bch"
	CoinDGB    = "dgb"
	CoinScrypt = "scrypt"

	BTCVersion = "1.0.0-beta.27"
	BCHVersion = "1.0.0-beta.13"
	DGBVersion    = "1.0.0-beta.10"
	ScryptVersion = "1.0.0-beta.1"
)

// SiblingTarget identifies a native hcukPOOL sibling (BTC, BCH, or DGB) for
// multi-coin Cosmos discovery and Focus-Swap.
type SiblingTarget struct {
	Coin              string `json:"coin"`
	Ticker            string `json:"ticker"`
	Name              string `json:"name"`
	AccentHex         string `json:"accent_hex"`
	DefaultPort       int    `json:"default_port"`
	DefaultDockerHost string `json:"default_docker_host,omitempty"`
}

// CoinProfile describes coin-specific branding, consensus rules, and default ports.
type CoinProfile struct {
	Coin               string          `json:"coin"`
	Ticker             string          `json:"ticker"`
	Name               string          `json:"name"`
	AppName            string          `json:"app_name"`
	AccentHex          string          `json:"accent_hex"`
	SegWit             bool            `json:"segwit"`
	MaxBlockBytes      int64           `json:"max_block_bytes"`
	DustLimitSats      int64           `json:"dust_limit_sats"`
	DAA                string          `json:"daa"`
	TargetBlockTimeSec int             `json:"target_block_time_sec,omitempty"`
	CoinbaseMaturity   int             `json:"coinbase_maturity,omitempty"`
	MiningAlgo         string          `json:"mining_algo,omitempty"`
	DefaultWebPort     int             `json:"default_web_port"`
	DefaultSparkPort   int             `json:"default_spark_port"`
	DefaultOrbitPort   int             `json:"default_orbit_port"`
	DefaultSuperPort   int             `json:"default_supernova_port"`
	DefaultSV2Port     int             `json:"default_sv2_port"`
	DefaultFamilyPort  int             `json:"default_family_port"`
	DefaultCydPort     int             `json:"default_cyd_port"`
	SiblingCoin        string          `json:"sibling_coin"`
	SiblingTicker      string          `json:"sibling_ticker"`
	SiblingName        string          `json:"sibling_name"`
	SiblingAccentHex   string          `json:"sibling_accent_hex"`
	SiblingDefaultPort int             `json:"sibling_default_port"`
	Siblings           []SiblingTarget `json:"siblings,omitempty"`
	DefaultPriceGBP    float64         `json:"default_price_gbp"`

	// UI labels: the web UI reads every coin-specific word from here.
	NodeName          string   `json:"node_name,omitempty"`
	NodeShort         string   `json:"node_short,omitempty"`
	AddressFormats    []string `json:"address_formats,omitempty"`
	AddressExample    string   `json:"address_example,omitempty"`
	AddressFormatsTxt string   `json:"address_formats_text,omitempty"`
	ExplorerURL       string   `json:"explorer_url,omitempty"`
	BlockStyleLabel   string   `json:"block_style_label,omitempty"`
	HalvingInterval   int64    `json:"halving_interval,omitempty"`
	StaleNormalMaxPct float64  `json:"stale_normal_max_pct,omitempty"`
	StaleWarnPct      float64  `json:"stale_warn_pct,omitempty"`
}

// NormalizeCoin normalizes a coin identifier to "btc", "bch", or "dgb" (defaults to "btc").
func NormalizeCoin(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "bch", "bitcoincash", "bitcoin-cash":
		return CoinBCH
	case "dgb", "digibyte", "digi-byte":
		return CoinDGB
	case "scrypt", "ltc", "litecoin", "scrypt-merge":
		return CoinScrypt
	default:
		return CoinBTC
	}
}

// VersionForCoin returns the release version string for the given coin.
func VersionForCoin(coin string) string {
	switch NormalizeCoin(coin) {
	case CoinBCH:
		return BCHVersion
	case CoinDGB:
		return DGBVersion
	case CoinScrypt:
		return ScryptVersion
	default:
		return BTCVersion
	}
}

var (
	sibBTC = SiblingTarget{
		Coin:              CoinBTC,
		Ticker:            "BTC",
		Name:              "Bitcoin",
		AccentHex:         "#F7931A",
		DefaultPort:       4330,
		DefaultDockerHost: "hashchaser-btc-solo-pool_web_1:4330",
	}
	sibBCH = SiblingTarget{
		Coin:              CoinBCH,
		Ticker:            "BCH",
		Name:              "Bitcoin Cash",
		AccentHex:         "#0AC18E",
		DefaultPort:       4340,
		DefaultDockerHost: "hashchaser-bch-solo-pool_web_1:4340",
	}
	sibScrypt = SiblingTarget{
		Coin:              CoinScrypt,
		Ticker:            "LTC",
		Name:              "Scrypt Merge",
		AccentHex:         "#345D9D",
		DefaultPort:       4360,
		DefaultDockerHost: "hashchaser-scrypt-solo-pool_web_1:4360",
	}
	sibDGB = SiblingTarget{
		Coin:              CoinDGB,
		Ticker:            "DGB",
		Name:              "DigiByte",
		AccentHex:         "#0088FF",
		DefaultPort:       4350,
		DefaultDockerHost: "hashchaser-dgb-solo-pool_web_1:4350",
	}
)

// ProfileForCoin returns the immutable CoinProfile for "btc", "bch", or "dgb".
func ProfileForCoin(coin string) CoinProfile {
	switch NormalizeCoin(coin) {
	case CoinBCH:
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
			TargetBlockTimeSec: 600,
			CoinbaseMaturity:   100,
			MiningAlgo:         "sha256d",
			DefaultWebPort:     4340,
			DefaultSparkPort:   4341,
			DefaultOrbitPort:   4343,
			DefaultSuperPort:   4345,
			DefaultSV2Port:     4346,
			DefaultFamilyPort:  4347,
			DefaultCydPort:     4348,
			SiblingCoin:        CoinBTC,
			SiblingTicker:      "BTC",
			SiblingName:        "Bitcoin",
			SiblingAccentHex:   "#F7931A",
			SiblingDefaultPort: 4330,
			Siblings:           []SiblingTarget{sibBTC, sibDGB},
			DefaultPriceGBP:    340.0,
			NodeName:           "Bitcoin Cash Node",
			NodeShort:          "BCHN",
			AddressFormats:     []string{"CashAddr bitcoincash:q…", "CashAddr P2SH bitcoincash:p…", "Legacy 1…", "Legacy 3…"},
			AddressExample:     "bitcoincash:qYourBitcoinCashAddress",
			AddressFormatsTxt:  "CashAddr (bitcoincash:q… / bitcoincash:p…) and Legacy (1… / 3…) addresses supported",
			ExplorerURL:        "https://blockchair.com/bitcoin-cash",
			BlockStyleLabel:    "Bitcoin Cash Green (Default)",
			HalvingInterval:    210000,
			StaleNormalMaxPct:  0.1,
			StaleWarnPct:       0.5,
		}
	case CoinDGB:
		return CoinProfile{
			Coin:               CoinDGB,
			Ticker:             "DGB",
			Name:               "DigiByte",
			AppName:            "HashChaserUK DGB Pool",
			AccentHex:          "#0088FF",
			SegWit:             true,
			MaxBlockBytes:      4_000_000,
			DustLimitSats:      10_000,
			DAA:                "MultiShield (per-algo)",
			TargetBlockTimeSec: 15,
			CoinbaseMaturity:   100,
			MiningAlgo:         "sha256d",
			DefaultWebPort:     4350,
			DefaultSparkPort:   4351,
			DefaultOrbitPort:   4353,
			DefaultSuperPort:   4355,
			DefaultSV2Port:     4356,
			DefaultFamilyPort:  4357,
			DefaultCydPort:     4358,
			SiblingCoin:        CoinBTC,
			SiblingTicker:      "BTC",
			SiblingName:        "Bitcoin",
			SiblingAccentHex:   "#F7931A",
			SiblingDefaultPort: 4330,
			Siblings:           []SiblingTarget{sibBTC, sibBCH},
			DefaultPriceGBP:    0.008,
			NodeName:           "DigiByte Core",
			NodeShort:          "DGB Core",
			AddressFormats:     []string{"Native SegWit dgb1q…", "Taproot dgb1p…", "Legacy D…", "Script S…"},
			AddressExample:     "dgb1qYourDigiByteAddress",
			AddressFormatsTxt:  "Native SegWit (dgb1q…), Taproot (dgb1p…), Legacy (D…), and Script (S…) addresses supported",
			ExplorerURL:        "https://digiexplorer.info",
			BlockStyleLabel:    "DigiByte Blue (Default)",
			HalvingInterval:    172800,
			StaleNormalMaxPct:  3.0,
			StaleWarnPct:       4.5,
		}
	case CoinScrypt:
		return CoinProfile{
			Coin:               CoinScrypt,
			Ticker:             "LTC",
			Name:               "Scrypt Merge (LTC)",
			AppName:            "HashChaserUK Scrypt Merge Pool",
			AccentHex:          "#345D9D",
			SegWit:             true,
			MaxBlockBytes:      4_000_000,
			DustLimitSats:      5460,
			DAA:                "2016-block retarget (LTC) + DigiShield (Aux)",
			TargetBlockTimeSec: 150,
			CoinbaseMaturity:   100,
			MiningAlgo:         "scrypt",
			DefaultWebPort:     4360,
			DefaultSparkPort:   4361,
			DefaultOrbitPort:   4363,
			DefaultSuperPort:   4365,
			DefaultSV2Port:     4366,
			DefaultFamilyPort:  4367,
			DefaultCydPort:     4368,
			SiblingCoin:        CoinBTC,
			SiblingTicker:      "BTC",
			SiblingName:        "Bitcoin",
			SiblingAccentHex:   "#F7931A",
			SiblingDefaultPort: 4330,
			Siblings:           []SiblingTarget{sibBTC, sibBCH, sibDGB},
			DefaultPriceGBP:    68.0,
			NodeName:           "Litecoin Core",
			NodeShort:          "LTC Core",
			AddressFormats:     []string{"Native SegWit ltc1q…", "Taproot ltc1p…", "Legacy L…", "Script M…"},
			AddressExample:     "ltc1qYourLitecoinAddress",
			AddressFormatsTxt:  "Native SegWit (ltc1q…), Taproot (ltc1p…), Legacy (L…), and Script (M…) addresses supported",
			ExplorerURL:        "https://explorer.scryptwallet.io",
			BlockStyleLabel:    "Parent Chain · LTC Blue (Default)",
			HalvingInterval:    840000,
			StaleNormalMaxPct:  0.8,
			StaleWarnPct:       2.0,
		}
	default:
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
			TargetBlockTimeSec: 600,
			CoinbaseMaturity:   100,
			MiningAlgo:         "sha256d",
			DefaultWebPort:     4330,
			DefaultSparkPort:   4331,
			DefaultOrbitPort:   4333,
			DefaultSuperPort:   4335,
			DefaultSV2Port:     4336,
			DefaultFamilyPort:  4337,
			DefaultCydPort:     4338,
			SiblingCoin:        CoinBCH,
			SiblingTicker:      "BCH",
			SiblingName:        "Bitcoin Cash",
			SiblingAccentHex:   "#0AC18E",
			SiblingDefaultPort: 4340,
			Siblings:           []SiblingTarget{sibBCH, sibDGB},
			DefaultPriceGBP:    68420.0,
			NodeName:           "Bitcoin Core",
			NodeShort:          "Bitcoin Core",
			AddressFormats:     []string{"Legacy 1…", "Nested SegWit 3…", "Native SegWit bc1q…", "Taproot bc1p…"},
			AddressExample:     "bc1qYourBitcoinAddress",
			AddressFormatsTxt:  "All 4 Bitcoin address formats supported (1…, 3…, bc1q…, bc1p…)",
			ExplorerURL:        "https://mempool.space",
			BlockStyleLabel:    "Bitcoin Gold (Default)",
			HalvingInterval:    210000,
			StaleNormalMaxPct:  0.1,
			StaleWarnPct:       0.5,
		}
	}
}
