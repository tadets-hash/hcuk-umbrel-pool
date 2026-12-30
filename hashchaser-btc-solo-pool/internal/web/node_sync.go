package web

import (
	"math"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// nodeSyncSummary reports node sync progress for the dashboard (BCH beta.2).
// ETA is estimated from the change in verification progress since the first sample of this sync.
func (s *Server) nodeSyncSummary(info *bitcoin.BlockchainInfo) map[string]any {
	if info == nil {
		return map[string]any{"available": false}
	}
	syncing := info.InitialBlockDownload || (info.Headers > 0 && info.Blocks < info.Headers-1) || info.VerificationProgress < 0.9999
	out := map[string]any{
		"available":    true,
		"syncing":      syncing,
		"progress_pct": math.Round(info.VerificationProgress*10000) / 100,
		"blocks":       info.Blocks,
		"headers":      info.Headers,
	}
	if s.engine.Coin() != "bch" {
		return out
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	now := time.Now()
	if !syncing {
		s.syncStartAt = time.Time{}
		return out
	}
	if s.syncStartAt.IsZero() || info.VerificationProgress < s.syncStartProg {
		s.syncStartAt = now
		s.syncStartProg = info.VerificationProgress
	}
	elapsed := now.Sub(s.syncStartAt).Seconds()
	gained := info.VerificationProgress - s.syncStartProg
	if elapsed > 20 && gained > 0 && info.VerificationProgress < 1 {
		rate := gained / elapsed
		eta := (1 - info.VerificationProgress) / rate
		if eta > 0 && eta < 60*60*24*60 {
			out["eta_seconds"] = int64(math.Round(eta))
		}
	}
	return out
}
