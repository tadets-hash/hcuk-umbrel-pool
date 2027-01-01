package web

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"
)

// cydHistoryTracker maintains a lightweight in-memory ring of pool hashrate
// samples (24 hourly buckets and 28 six-hour buckets = 7 days) so CYD displays
// can render 24h/7d Hashrate Clock & sparkline views without querying SQLite.
type cydHistoryTracker struct {
	mu      sync.RWMutex
	hourly  [24]float64
	hourIdx int
	hourCnt int
	lastHr  int64

	sixHr   [28]float64
	sixIdx  int
	sixCnt  int
	lastSix int64

	stopCh chan struct{}
	once   sync.Once
}

func newCydHistoryTracker() *cydHistoryTracker {
	return &cydHistoryTracker{stopCh: make(chan struct{})}
}

func (h *cydHistoryTracker) Record(now time.Time, hps float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	hrSlot := now.Unix() / 3600
	if h.hourCnt == 0 || hrSlot != h.lastHr {
		h.hourly[h.hourIdx] = hps
		h.hourIdx = (h.hourIdx + 1) % len(h.hourly)
		if h.hourCnt < len(h.hourly) {
			h.hourCnt++
		}
		h.lastHr = hrSlot
	} else {
		prev := (h.hourIdx + len(h.hourly) - 1) % len(h.hourly)
		h.hourly[prev] = hps
	}

	sixSlot := now.Unix() / (6 * 3600)
	if h.sixCnt == 0 || sixSlot != h.lastSix {
		h.sixHr[h.sixIdx] = hps
		h.sixIdx = (h.sixIdx + 1) % len(h.sixHr)
		if h.sixCnt < len(h.sixHr) {
			h.sixCnt++
		}
		h.lastSix = sixSlot
	} else {
		prev := (h.sixIdx + len(h.sixHr) - 1) % len(h.sixHr)
		h.sixHr[prev] = hps
	}
}

func (h *cydHistoryTracker) Snapshot(currentHPS float64) (h24 []float64, h7d []float64) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.hourCnt == 0 {
		return []float64{currentHPS}, []float64{currentHPS}
	}
	h24 = make([]float64, 0, h.hourCnt)
	start24 := (h.hourIdx - h.hourCnt + len(h.hourly)) % len(h.hourly)
	for i := 0; i < h.hourCnt; i++ {
		h24 = append(h24, h.hourly[(start24+i)%len(h.hourly)])
	}
	h7d = make([]float64, 0, h.sixCnt)
	start7 := (h.sixIdx - h.sixCnt + len(h.sixHr)) % len(h.sixHr)
	for i := 0; i < h.sixCnt; i++ {
		h7d = append(h7d, h.sixHr[(start7+i)%len(h.sixHr)])
	}
	return h24, h7d
}

func (s *Server) startCydHistorySampler() {
	if s.cydHist == nil || s.engine == nil {
		return
	}
	sample := func() {
		miners := s.engine.ActiveMiners("all")
		var hps float64
		for _, m := range miners {
			hps += m.HashrateHPS
		}
		s.cydHist.Record(time.Now(), hps)
	}
	sample()
	go func() {
		tk := time.NewTicker(60 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-tk.C:
				sample()
			case <-s.cydHist.stopCh:
				return
			}
		}
	}()
}

func (s *Server) stopCydHistorySampler() {
	if s.cydHist != nil {
		s.cydHist.once.Do(func() { close(s.cydHist.stopCh) })
	}
}

// cydMempoolInfo reads node mempool stats (cached 30s) across BTC, BCH and DGB.
func (s *Server) cydMempoolInfo() (txs int64, mb float64, minFee float64) {
	if s.engine == nil || s.engine.RPC() == nil {
		return 0, 0, 0
	}
	s.mempoolMu.Lock()
	defer s.mempoolMu.Unlock()
	if s.mempoolV == nil || time.Since(s.mempoolAt) >= 30*time.Second {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		m, err := s.engine.RPC().GetMempoolInfo(ctx)
		cancel()
		if err != nil || m == nil {
			s.mempoolV = map[string]any{"available": false}
		} else {
			s.mempoolV = map[string]any{
				"available":       true,
				"tx_count":        m.Size,
				"bytes":           m.Bytes,
				"usage":           m.Usage,
				"max_bytes":       m.MaxMempool,
				"min_fee_bch_kb":  m.MempoolMinFee,
				"min_fee_coin_kb": m.MempoolMinFee,
			}
		}
		s.mempoolAt = time.Now()
	}
	if v, ok := s.mempoolV["tx_count"].(int); ok {
		txs = int64(v)
	} else if v, ok := s.mempoolV["tx_count"].(int64); ok {
		txs = v
	}
	if v, ok := s.mempoolV["bytes"].(int64); ok {
		mb = float64(v) / 1e6
	} else if v, ok := s.mempoolV["bytes"].(int); ok {
		mb = float64(v) / 1e6
	}
	if v, ok := s.mempoolV["min_fee_coin_kb"].(float64); ok {
		minFee = v
	}
	return txs, mb, minFee
}

// newCydMux builds the minimal read-only HTTP mux served on the direct LAN
// CYD telemetry port (BTC :4338, BCH :4348, DGB :4358). It intentionally
// exposes ONLY /api/cyd-summary and /api/health — no settings, no admin,
// no payout addresses, and no secrets.
func (s *Server) newCydMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/cyd-summary", s.handleCydSummary)
	mux.HandleFunc("/api/health", s.handleHealth)
	return mux
}

type cydMinerSummary struct {
	Worker      string  `json:"worker"`
	PortName    string  `json:"port_name"`
	HashrateHPS float64 `json:"hashrate_hps"`
	BestShare   float64 `json:"best_share"`
	Accepted    int64   `json:"accepted"`
	Rejected    int64   `json:"rejected"`
	LastShareAt int64   `json:"last_share_at"`
}

type cydBlockSummary struct {
	Height       int64  `json:"height"`
	Timestamp    int64  `json:"timestamp"`
	FinderWorker string `json:"finder_worker"`
	IsTest       bool   `json:"is_test"`
}

// handleCydSummary returns a compact, read-only JSON summary designed for
// ESP32 CYD Node Heartbeat displays. Contains zero secrets, zero payout
// addresses, and zero client IPs.
func (s *Server) handleCydSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	prof := s.cfg.CoinProfile()
	tpl, info, online, lastErr := s.engine.TemplateState()
	miners := s.engine.ActiveMiners("all")

	var totalHPS float64
	var sessionBest float64
	var sessionBestWorker string
	var sessionAccepted int64
	var sessionRejected int64
	var lastShareTS int64

	cydMiners := make([]cydMinerSummary, 0, len(miners))
	for _, m := range miners {
		if !m.Online {
			continue
		}
		totalHPS += m.HashrateHPS
		sessionAccepted += m.Accepted
		sessionRejected += m.Rejected
		if m.BestShare > sessionBest {
			sessionBest = m.BestShare
			sessionBestWorker = m.Worker
		}
		if m.LastShareAt > lastShareTS {
			lastShareTS = m.LastShareAt
		}
		cydMiners = append(cydMiners, cydMinerSummary{
			Worker:      m.Worker,
			PortName:    m.PortName,
			HashrateHPS: m.HashrateHPS,
			BestShare:   m.BestShare,
			Accepted:    m.Accepted,
			Rejected:    m.Rejected,
			LastShareAt: m.LastShareAt,
		})
	}
	sort.Slice(cydMiners, func(i, j int) bool {
		if cydMiners[i].HashrateHPS != cydMiners[j].HashrateHPS {
			return cydMiners[i].HashrateHPS > cydMiners[j].HashrateHPS
		}
		return cydMiners[i].Worker < cydMiners[j].Worker
	})

	var netDiff float64
	var blockHeight int64
	var rewardSats int64
	var feesSats int64
	var syncPct float64
	var ibd bool
	if info != nil {
		netDiff = info.EffectiveDifficulty(s.engine.Coin())
		blockHeight = info.Blocks
		syncPct = info.VerificationProgress * 100.0
		if syncPct > 100.0 {
			syncPct = 100.0
		}
		ibd = info.InitialBlockDownload
	}
	if tpl != nil {
		blockHeight = tpl.Height
		rewardSats = tpl.CoinbaseValue
		for _, tx := range tpl.Transactions {
			feesSats += tx.Fee
		}
	}
	subsidySats := rewardSats - feesSats
	if subsidySats < 0 {
		subsidySats = rewardSats
		feesSats = 0
	}

	bestShare := sessionBest
	bestWorker := sessionBestWorker
	var best24h float64
	var best24hWorker string
	var lifetimeAccepted int64
	var blocksFound int
	var lastBlock *cydBlockSummary

	if s.db != nil {
		windows := s.db.GetBestShareWindows("all", netDiff)
		if len(windows) > 0 {
			for _, win := range windows {
				if win.Days == 1 {
					best24h = win.BestDiff
					best24hWorker = win.Worker
					break
				}
			}
			allTime := windows[len(windows)-1]
			if allTime.BestDiff > bestShare {
				bestShare = allTime.BestDiff
				bestWorker = allTime.Worker
			}
		}
		lifetimeAccepted, _, _ = s.db.GetLifetimeShareCounts()
		blocks := s.db.ListBlocks(0, 0)
		for _, b := range blocks {
			if b.IsTest {
				continue
			}
			blocksFound++
			if lastBlock == nil || b.FoundAt > lastBlock.Timestamp {
				lastBlock = &cydBlockSummary{
					Height:       b.Height,
					Timestamp:    b.FoundAt,
					FinderWorker: b.FinderWorker,
					IsTest:       b.IsTest,
				}
			}
		}
	}

	mpTxs, mpMB, mpMinFee := s.cydMempoolInfo()

	var h24, h7d []float64
	if s.cydHist != nil {
		h24, h7d = s.cydHist.Snapshot(totalHPS)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"schema":      "hcuk-cyd-summary-v1",
		"coin":        prof.Coin,
		"ticker":      prof.Ticker,
		"accent_hex":  prof.AccentHex,
		"version":     s.cfg.AppVersion(),
		"uptime_sec":  int64(time.Since(s.engine.StartedAt()).Seconds()),
		"server_time": time.Now().Unix(),
		"node": map[string]any{
			"online":          online,
			"height":          blockHeight,
			"difficulty":      netDiff,
			"sync_pct":        syncPct,
			"ibd":             ibd,
			"fees_sats":       feesSats,
			"subsidy_sats":    subsidySats,
			"mempool_txs":     mpTxs,
			"mempool_mb":      mpMB,
			"mempool_min_fee": mpMinFee,
			"last_error":      lastErr,
		},
		"pool": map[string]any{
			"hashrate_hps":    totalHPS,
			"online_miners":   len(cydMiners),
			"session_shares":  sessionAccepted,
			"session_rejects": sessionRejected,
			"lifetime_shares": lifetimeAccepted,
			"best_share":      bestShare,
			"best_worker":     bestWorker,
			"best_24h_share":  best24h,
			"best_24h_worker": best24hWorker,
			"last_share_ts":   lastShareTS,
			"blocks_found":    blocksFound,
			"last_block":      lastBlock,
		},
		"hashrate_24h": h24,
		"hashrate_7d":  h7d,
		"miners":       cydMiners,
	})
}
