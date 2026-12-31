package stratum

import (
	"fmt"
	"sort"
	"time"
)

// StratumClient is one live connected Stratum client for the Coinbase tab client list.
type StratumClient struct {
	ID             string  `json:"id"`
	Worker         string  `json:"worker"`
	Address        string  `json:"address"`
	ShortAddress   string  `json:"short_address"`
	RemoteIP       string  `json:"remote_ip"`
	PortName       string  `json:"port_name"`
	Port           int     `json:"port"`
	Protocol       string  `json:"protocol"`
	PortRole       string  `json:"port_role"`
	HashrateHPS    float64 `json:"hashrate_hps"`
	CurrentDiff    float64 `json:"current_diff"`
	LastShareAt    int64   `json:"last_share_at"`
	LastShareAgeS  int64   `json:"last_share_age_s"` // -1 = no share yet
	Accepted       int64   `json:"accepted"`
	Rejected       int64   `json:"rejected"`
	Stale          int64   `json:"stale"`
	RejectPct      float64 `json:"reject_pct"`
	LastReject     string  `json:"last_reject_reason"`
	UserAgent      string  `json:"user_agent"`
	ConnectedAt    int64   `json:"connected_at"`
	Authorized     bool    `json:"authorized"`
	LowHashProfile  bool    `json:"low_hash_profile"`
	LastSwitchLagMs float64 `json:"last_switch_lag_ms,omitempty"`
	AvgSwitchLagMs  float64 `json:"avg_switch_lag_ms,omitempty"`
}

func rejectPct(acc, rej, stale int64) float64 {
	total := acc + rej + stale
	if total == 0 {
		return 0
	}
	return float64(rej+stale) / float64(total) * 100
}

// StratumClients lists every live connected SV1/SV2 client (including not-yet-authorised ones).
func (e *PoolEngine) StratumClients() []StratumClient {
	roles := e.PortRoles()
	now := time.Now().UTC()
	e.mu.RLock()
	sv1 := make([]*sv1Session, 0, len(e.sessions))
	for _, s := range e.sessions {
		sv1 = append(sv1, s)
	}
	sv2 := make([]*sv2Session, 0, len(e.sv2Sess))
	for _, s := range e.sv2Sess {
		sv2 = append(sv2, s)
	}
	e.mu.RUnlock()

	out := make([]StratumClient, 0, len(sv1)+len(sv2))
	for _, s := range sv1 {
		snap := s.snapshot(now)
		s.mu.Lock()
		c := StratumClient{
			ID: snap.ID, Worker: snap.Worker, Address: snap.Address, ShortAddress: snap.ShortAddress,
			RemoteIP: snap.RemoteIP, PortName: s.portSpec.Name, Port: s.portSpec.Port, Protocol: "SV1",
			HashrateHPS: snap.HashrateHPS, CurrentDiff: s.currentDiff,
			Accepted: s.accepted, Rejected: s.rejected, Stale: s.stale,
			LastReject: s.lastReject, UserAgent: s.userAgent, ConnectedAt: snap.ConnectedAt,
			Authorized: s.authorized,
			LastSwitchLagMs: snap.LastSwitchLagMs, AvgSwitchLagMs: snap.AvgSwitchLagMs,
		}
		if s.lastShareAt.IsZero() {
			c.LastShareAgeS = -1
		} else {
			c.LastShareAt = s.lastShareAt.Unix()
			c.LastShareAgeS = int64(now.Sub(s.lastShareAt).Seconds())
		}
		c.LowHashProfile = lowHashProfile(s.userAgent, s.currentDiff)
		s.mu.Unlock()
		c.PortRole = roles[c.PortName]
		c.RejectPct = rejectPct(c.Accepted, c.Rejected, c.Stale)
		out = append(out, c)
	}
	for _, s := range sv2 {
		snap := s.snapshot(now)
		s.mu.Lock()
		c := StratumClient{
			ID: snap.ID, Worker: snap.Worker, Address: snap.Address, ShortAddress: snap.ShortAddress,
			RemoteIP: snap.RemoteIP, PortName: s.portSpec.Name, Port: s.portSpec.Port, Protocol: "SV2",
			HashrateHPS: snap.HashrateHPS, CurrentDiff: s.currentDiff,
			Accepted: s.accepted, Rejected: s.rejected, Stale: s.stale,
			LastReject: s.lastReject, UserAgent: s.userAgent, ConnectedAt: snap.ConnectedAt, Authorized: s.authorized,
		}
		if s.lastShareAt.IsZero() {
			c.LastShareAgeS = -1
		} else {
			c.LastShareAt = s.lastShareAt.Unix()
			c.LastShareAgeS = int64(now.Sub(s.lastShareAt).Seconds())
		}
		s.mu.Unlock()
		c.PortRole = roles[c.PortName]
		c.RejectPct = rejectPct(c.Accepted, c.Rejected, c.Stale)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].ConnectedAt < out[j].ConnectedAt
	})
	return out
}

// SessionLookup describes a connected authorised session for coinbase previews.
type SessionLookup struct {
	ID       string
	Address  string
	Worker   string
	PortName string
	Port     int
}

// FindSession returns a connected authorised session by id.
func (e *PoolEngine) FindSession(id string) (SessionLookup, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if s, ok := e.sessions[id]; ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.authorized {
			return SessionLookup{}, false
		}
		return SessionLookup{ID: s.id, Address: s.address, Worker: s.worker, PortName: s.portSpec.Name, Port: s.portSpec.Port}, true
	}
	if s, ok := e.sv2Sess[id]; ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.authorized {
			return SessionLookup{}, false
		}
		return SessionLookup{ID: s.id, Address: s.address, Worker: s.worker, PortName: s.portSpec.Name, Port: s.portSpec.Port}, true
	}
	return SessionLookup{}, false
}

// KickClient cleanly disconnects a live Stratum client by id. The miner may reconnect on its own.
func (e *PoolEngine) KickClient(id string) (StratumClient, error) {
	if id == "" {
		return StratumClient{}, fmt.Errorf("missing client id")
	}
	var target StratumClient
	found := false
	for _, c := range e.StratumClients() {
		if c.ID == id {
			target = c
			found = true
			break
		}
	}
	if !found {
		return StratumClient{}, fmt.Errorf("client %q is not connected", id)
	}
	e.mu.Lock()
	var conn interface{ Close() error }
	if s, ok := e.sessions[id]; ok {
		s.mu.Lock()
		s.kicked = true
		s.mu.Unlock()
		conn = s.conn
		delete(e.sessions, id)
	} else if s, ok := e.sv2Sess[id]; ok {
		conn = s.conn
		delete(e.sv2Sess, id)
	}
	e.mu.Unlock()
	if conn == nil {
		return StratumClient{}, fmt.Errorf("client %q is not connected", id)
	}
	_ = conn.Close()
	e.emit(LiveEvent{Type: "miner", Payload: map[string]any{"kicked": id}})
	return target, nil
}
