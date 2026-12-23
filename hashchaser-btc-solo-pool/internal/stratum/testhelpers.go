package stratum

import (
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

// SetTemplateForTest injects a block template and chain info (used by unit tests only).
func (e *PoolEngine) SetTemplateForTest(tpl *bitcoin.BlockTemplate, info *bitcoin.BlockchainInfo) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.template = tpl
	e.chainInfo = info
	e.nodeOnline = info != nil
}

// SetSettingsForTest replaces in-memory settings without touching listeners (used by unit tests only).
func (e *PoolEngine) SetSettingsForTest(s config.PoolSettings) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settings = s
}
