package web

import "github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"

// previewFallbackAddress is the donation address used when no miner is connected.
// On BCH the on-chain donation address is a BTC address, so it is not used as a
// payout preview; the UI still shows it, labelled as a BTC donation.
func (s *Server) previewFallbackAddress() string {
	if s.engine.Coin() == config.CoinBCH || s.engine.Coin() == config.CoinDGB {
		return ""
	}
	return "bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q"
}
