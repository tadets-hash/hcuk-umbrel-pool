package web

import (
	"context"
	"time"
)

// mempoolSummary reads mempool stats from the local node RPC (BCH beta.2), cached 30s.
func (s *Server) mempoolSummary() map[string]any {
	if (s.engine.Coin() != "bch" && s.engine.Coin() != "dgb") || s.engine.RPC() == nil {
		return nil
	}
	s.mempoolMu.Lock()
	defer s.mempoolMu.Unlock()
	if s.mempoolV != nil && time.Since(s.mempoolAt) < 30*time.Second {
		return s.mempoolV
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	m, err := s.engine.RPC().GetMempoolInfo(ctx)
	if err != nil || m == nil {
		s.mempoolV = map[string]any{"available": false}
	} else {
		s.mempoolV = map[string]any{"available": true, "tx_count": m.Size, "bytes": m.Bytes, "usage": m.Usage, "max_bytes": m.MaxMempool, "min_fee_bch_kb": m.MempoolMinFee, "min_fee_coin_kb": m.MempoolMinFee}
	}
	s.mempoolAt = time.Now()
	return s.mempoolV
}
