package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

const siblingSummaryInterval = 5 * time.Second

type siblingSummaryCache struct {
	mu         sync.Mutex
	data       []byte
	updated    time.Time
	inflight   chan struct{}
	generation uint64
	running    bool
	stopped    bool
	stop       chan struct{}
	loopDone   chan struct{}
}

// refreshSiblingSummaryLocked starts at most one refresh. The caller holds c.mu.
func (s *Server) refreshSiblingSummaryLocked() chan struct{} {
	c := &s.siblingSummaryCache
	if c.inflight != nil {
		return c.inflight
	}
	if c.stopped {
		return nil
	}
	done := make(chan struct{})
	c.inflight = done
	go func() {
		for {
			c.mu.Lock()
			gen := c.generation
			c.mu.Unlock()

			data, err := json.Marshal(s.buildSiblingSummary())

			c.mu.Lock()
			if gen != c.generation && !c.stopped {
				c.mu.Unlock()
				continue
			}
			if err == nil && gen == c.generation {
				c.data = append(data, byte(10))
				c.updated = time.Now()
			}
			c.inflight = nil
			close(done)
			c.mu.Unlock()
			return
		}
	}()
	return done
}

func (s *Server) startSiblingSummaryRefresher() {
	c := &s.siblingSummaryCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running || c.stopped {
		return
	}
	c.running = true
	c.stop = make(chan struct{})
	c.loopDone = make(chan struct{})
	s.refreshSiblingSummaryLocked()
	go func() {
		defer close(c.loopDone)
		ticker := time.NewTicker(siblingSummaryInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c.mu.Lock()
				s.refreshSiblingSummaryLocked()
				c.mu.Unlock()
			case <-c.stop:
				return
			}
		}
	}()
}

func (s *Server) stopSiblingSummaryRefresher(ctx context.Context) {
	c := &s.siblingSummaryCache
	c.mu.Lock()
	if !c.stopped {
		c.stopped = true
		if c.running {
			close(c.stop)
		}
	}
	inflight := c.inflight
	loopDone := c.loopDone
	c.mu.Unlock()
	for _, done := range []chan struct{}{loopDone, inflight} {
		if done == nil {
			continue
		}
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) invalidateSiblingSummary() {
	c := &s.siblingSummaryCache
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	c.data = nil
	s.refreshSiblingSummaryLocked()
}

// initialSiblingSummary keeps discovery available if the first database refresh
// is still running. It deliberately does not query SQLite.
func (s *Server) initialSiblingSummary() SiblingSummary {
	prof := s.cfg.CoinProfile()
	tpl, info, online, _ := s.engine.TemplateState()
	miners := s.engine.ActiveMiners("all")
	out := SiblingSummary{
		Available: true, Coin: prof.Coin, Ticker: prof.Ticker, Name: prof.Name,
		AppName: prof.AppName, AccentHex: prof.AccentHex, Version: s.cfg.AppVersion(),
		WebPort: s.cfg.WebPort, UptimeSec: int64(time.Since(s.engine.StartedAt()).Seconds()),
		Node:  SiblingNodeSummary{Online: online, DAA: prof.DAA, MaxBlockBytes: prof.MaxBlockBytes},
		Ports: s.engine.PortStatus(), PortSpecs: s.engine.PortSpecs(), PortRoles: s.engine.PortRoles(),
		Miners: make([]SiblingMinerSummary, 0, len(miners)), FetchedAt: time.Now().UTC().Unix(),
	}
	if info != nil {
		out.Node.Height = info.Blocks
		out.Node.Difficulty = info.EffectiveDifficulty(s.engine.Coin())
	}
	if tpl != nil {
		out.Node.Height = tpl.Height
		out.Node.RewardSats = tpl.CoinbaseValue
	}
	for _, m := range miners {
		out.KPIs.TotalHashrateHPS += m.HashrateHPS
		if m.BestShare > out.KPIs.PoolBestShare {
			out.KPIs.PoolBestShare = m.BestShare
			out.KPIs.PoolBestWorker = m.Worker
		}
		short := ""
		if m.ShortAddress != "" || m.Address != "" {
			short = "••••••"
		}
		out.Miners = append(out.Miners, SiblingMinerSummary{
			Worker: m.Worker, ShortAddress: short, AddressType: m.AddressType,
			PortName: m.PortName, UserAgent: m.UserAgent, HashrateHPS: m.HashrateHPS,
			CurrentDiff: m.CurrentDiff, BestShare: m.BestShare, Accepted: m.Accepted,
			Rejected: m.Rejected, Stale: m.Stale, ConnectedAt: m.ConnectedAt, LastShareAt: m.LastShareAt,
		})
	}
	out.KPIs.ActiveMiners = len(out.Miners)
	return out
}

func (s *Server) handleSiblingSummary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	c := &s.siblingSummaryCache
	c.mu.Lock()
	data := c.data
	if data == nil || (!c.running && time.Since(c.updated) >= siblingSummaryInterval) {
		done := s.refreshSiblingSummaryLocked()
		if data == nil && done != nil {
			c.mu.Unlock()
			timer := time.NewTimer(200 * time.Millisecond)
			select {
			case <-done:
			case <-timer.C:
			case <-r.Context().Done():
			}
			timer.Stop()
			c.mu.Lock()
			data = c.data
		}
	}
	c.mu.Unlock()
	if data == nil {
		writeJSON(w, http.StatusOK, s.initialSiblingSummary())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
