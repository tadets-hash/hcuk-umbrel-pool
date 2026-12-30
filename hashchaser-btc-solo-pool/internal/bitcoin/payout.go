package bitcoin

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

const (
	DustLimitSats     = int64(546)
	DecayGracePeriod  = 12 * time.Hour
	DecayLinearWindow = 48 * time.Hour
)

type MinerShareRecord struct {
	Address   string
	Worker    string
	Shares    float64   // accumulated difficulty-weighted shares
	LastShare time.Time // timestamp of most recent share
}

type PayoutConfig struct {
	Coin string // "btc" (default), "bch", or "dgb"
	Mode           string  // "solo", "prop", "pplns", "bonus"
	FeePct         float64 // 0..100 optional pool fee in every mode
	FeeAddress     string  // required when FeePct > 0
	FinderBonusPct float64 // 0..100, applies ONLY when Mode == "bonus"
	DecayEnabled   bool    // anti-rented-hash 12h idle / 48h linear decay
	Now            time.Time
}

// DecayWeight computes the anti-rented-hash decay multiplier for a miner's shares.
// - idle < 12h  => 1.0 (full weight)
// - 12h..60h    => linear decay from 1.0 down to 0.0 over 48 hours
// - idle >= 60h => 0.0 (fully redistributed to active miners)
func DecayWeight(lastShare time.Time, now time.Time) float64 {
	if lastShare.IsZero() {
		return 0
	}
	idle := now.Sub(lastShare)
	if idle <= DecayGracePeriod {
		return 1.0
	}
	if idle >= DecayGracePeriod+DecayLinearWindow {
		return 0.0
	}
	elapsed := idle - DecayGracePeriod
	return 1.0 - float64(elapsed)/float64(DecayLinearWindow)
}

// ComputePayouts builds deterministic, consensus-valid coinbase TxOutputs whose sum equals coinbaseValue exactly.
func ComputePayouts(coinbaseValue int64, finderAddress string, miners []MinerShareRecord, cfg PayoutConfig) ([]TxOutput, error) {
	if coinbaseValue <= 0 {
		return nil, errors.New("coinbase value must be positive")
	}
	finderDec, err := DecodeAddressForCoin(finderAddress, cfg.Coin)
	if err != nil {
		return nil, fmt.Errorf("invalid finder address %q: %w", finderAddress, err)
	}
	now := cfg.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	mode := cfg.Mode
	if mode == "" {
		mode = "solo"
	}

	// Accumulate payouts by address
	payoutByAddr := make(map[string]int64)
	scriptByAddr := map[string][]byte{
		finderAddress: finderDec.ScriptPubKey,
	}

	remaining := coinbaseValue

	// 1. Optional pool fee (applies to every mode when FeePct > 0 and FeeAddress is valid)
	if cfg.FeePct > 0 && cfg.FeeAddress != "" {
		feeDec, ferr := DecodeAddressForCoin(cfg.FeeAddress, cfg.Coin)
		if ferr != nil {
			return nil, fmt.Errorf("invalid fee address %q: %w", cfg.FeeAddress, ferr)
		}
		feePct := math.Min(math.Max(cfg.FeePct, 0), 50) // sanity cap
		feeSats := int64(math.Floor(float64(coinbaseValue) * (feePct / 100.0)))
		dustLimit := DustLimitForCoin(cfg.Coin)
		if feeSats >= dustLimit && feeSats <= remaining {
			payoutByAddr[cfg.FeeAddress] += feeSats
			scriptByAddr[cfg.FeeAddress] = feeDec.ScriptPubKey
			remaining -= feeSats
		}
	}

	switch mode {
	case "solo":
		payoutByAddr[finderAddress] += remaining
		remaining = 0

	case "prop", "pplns":
		// Aggregate effective (decayed) shares per valid payout address
		effByAddr := make(map[string]float64)
		totalEff := 0.0
		for _, m := range miners {
			if m.Shares <= 0 {
				continue
			}
			dec, derr := DecodeAddressForCoin(m.Address, cfg.Coin)
			if derr != nil {
				continue
			}
			w := 1.0
			if cfg.DecayEnabled {
				w = DecayWeight(m.LastShare, now)
			}
			eff := m.Shares * w
			if eff <= 0 {
				continue
			}
			effByAddr[m.Address] += eff
			scriptByAddr[m.Address] = dec.ScriptPubKey
			totalEff += eff
		}
		if totalEff <= 0 {
			// Fallback: all remaining to finder
			payoutByAddr[finderAddress] += remaining
			remaining = 0
		} else {
			addrs := sortedKeys(effByAddr)
			distributed := int64(0)
			for _, addr := range addrs {
				share := int64(math.Floor(float64(remaining) * (effByAddr[addr] / totalEff)))
				if share >= DustLimitForCoin(cfg.Coin) {
					payoutByAddr[addr] += share
					distributed += share
				}
			}
			// Any rounding/dust remainder goes to the block finder
			leftover := remaining - distributed
			if leftover > 0 {
				payoutByAddr[finderAddress] += leftover
			}
			remaining = 0
		}

	case "bonus":
		// beta.5 Trusted Pool BONUS:
		// 1. Pool fee already extracted above -> remaining == after_fee.
		// 2. Finder bonus = floor(after_fee * FinderBonusPct / 100), paid to the block finder.
		// 3. The remaining pot (after_fee - bonus) is split proportionally by PPLNS
		//    difficulty-weighted shares across ALL miners in the PPLNS window (finder included),
		//    so the finder receives the bonus PLUS their own PPLNS share.
		// If no PPLNS shares exist yet, 100% of after_fee goes to the finder.
		effByAddr := make(map[string]float64)
		totalEff := 0.0
		for _, m := range miners {
			if m.Shares <= 0 {
				continue
			}
			dec, derr := DecodeAddressForCoin(m.Address, cfg.Coin)
			if derr != nil {
				continue
			}
			w := 1.0
			if cfg.DecayEnabled {
				w = DecayWeight(m.LastShare, now)
			}
			eff := m.Shares * w
			if eff <= 0 {
				continue
			}
			effByAddr[m.Address] += eff
			scriptByAddr[m.Address] = dec.ScriptPubKey
			totalEff += eff
		}
		if totalEff <= 0 {
			// Fallback: no PPLNS shares yet -> all of after_fee to the finder
			payoutByAddr[finderAddress] += remaining
			remaining = 0
			break
		}

		afterFee := remaining
		bonusPct := math.Min(math.Max(cfg.FinderBonusPct, 0), 100)
		bonusSats := int64(math.Floor(float64(afterFee) * (bonusPct / 100.0)))
		if bonusSats > remaining {
			bonusSats = remaining
		}
		if bonusSats > 0 {
			payoutByAddr[finderAddress] += bonusSats
			remaining -= bonusSats
		}

		addrs := sortedKeys(effByAddr)
		distributed := int64(0)
		for _, addr := range addrs {
			share := int64(math.Floor(float64(remaining) * (effByAddr[addr] / totalEff)))
			if share >= DustLimitForCoin(cfg.Coin) {
				payoutByAddr[addr] += share
				distributed += share
			}
		}
		// Any rounding/dust remainder goes to the block finder
		leftover := remaining - distributed
		if leftover > 0 {
			payoutByAddr[finderAddress] += leftover
		}
		remaining = 0

	default:
		return nil, fmt.Errorf("unknown payout mode %q", mode)
	}

	// Build deterministic output slice: finder first, then sorted others
	var out []TxOutput
	if v := payoutByAddr[finderAddress]; v > 0 {
		out = append(out, TxOutput{
			ValueSats:    v,
			ScriptPubKey: scriptByAddr[finderAddress],
			Address:      finderAddress,
		})
	}
	otherAddrs := make([]string, 0, len(payoutByAddr))
	for a, v := range payoutByAddr {
		if a == finderAddress || v <= 0 {
			continue
		}
		otherAddrs = append(otherAddrs, a)
	}
	sort.Strings(otherAddrs)
	for _, a := range otherAddrs {
		out = append(out, TxOutput{
			ValueSats:    payoutByAddr[a],
			ScriptPubKey: scriptByAddr[a],
			Address:      a,
		})
	}

	return out, nil
}

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
