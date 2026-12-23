package stratum

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

const VersionRollingMask uint32 = 0x1fffe000

type PortSpec struct {
	Name        string  `json:"name"`
	Port        int     `json:"port"`
	Protocol    string  `json:"protocol"` // "SV1" or "SV2"
	StartDiff   float64 `json:"start_diff"`
	MinDiff     float64 `json:"min_diff"`
	MaxDiff     float64 `json:"max_diff"`
	IsFamily    bool    `json:"is_family"`
}

type MinerSnapshot struct {
	ID            string  `json:"id"`
	Worker        string  `json:"worker"`
	Address       string  `json:"address"`
	ShortAddress  string  `json:"short_address"`
	AddressType   string  `json:"address_type"`
	PortName      string  `json:"port_name"`
	UserAgent     string  `json:"user_agent"`
	RemoteIP      string  `json:"remote_ip"`
	HashrateHPS   float64 `json:"hashrate_hps"`
	CurrentDiff   float64 `json:"current_diff"`
	BestShare     float64 `json:"best_share"`
	Accepted      int64   `json:"accepted"`
	Rejected      int64   `json:"rejected"`
	Stale         int64   `json:"stale"`
	AvgLatencyMs  float64 `json:"avg_latency_ms"`
	ConnectedAt   int64   `json:"connected_at"`
	LastShareAt   int64   `json:"last_share_at"`
	Online        bool    `json:"online"`
}

type LiveEvent struct {
	Type    string `json:"type"` // "share", "block", "template", "miner"
	Payload any    `json:"payload"`
}

type portListener struct {
	spec     PortSpec
	ln       net.Listener
	cancel   context.CancelFunc
	listening bool
}

type PoolEngine struct {
	cfg       config.Config
	db        *storage.DB
	rpc       *bitcoin.RPCClient
	startedAt time.Time

	mu        sync.RWMutex
	settings  config.PoolSettings
	template  *bitcoin.BlockTemplate
	chainInfo *bitcoin.BlockchainInfo
	nodeOnline bool
	lastErr   string

	listeners map[string]*portListener
	sessions  map[string]*sv1Session
	sv2Sess   map[string]*sv2Session

	en1Seq atomic.Uint32
	jobSeq atomic.Uint64

	eventMu  sync.RWMutex
	eventSub map[chan LiveEvent]struct{}

	ctx    context.Context
	cancel context.CancelFunc
}

func NewPoolEngine(cfg config.Config, db *storage.DB, rpc *bitcoin.RPCClient) (*PoolEngine, error) {
	settings, err := db.LoadSettings()
	if err != nil {
		settings = config.DefaultSettings()
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &PoolEngine{
		cfg:       cfg,
		db:        db,
		rpc:       rpc,
		startedAt: time.Now().UTC(),
		settings:  settings,
		listeners: make(map[string]*portListener),
		sessions:  make(map[string]*sv1Session),
		sv2Sess:   make(map[string]*sv2Session),
		eventSub:  make(map[chan LiveEvent]struct{}),
		ctx:       ctx,
		cancel:    cancel,
	}
	return e, nil
}

func (e *PoolEngine) PortSpecs() []PortSpec {
	isRegtest := e.cfg.Network == "regtest" || e.cfg.Network == "testnet"
	sparkStart, sparkMin := 0.5, 0.001
	orbitStart, orbitMin := 1024.0, 1.0
	novaStart, novaMin := 65536.0, 1024.0
	sv2Start, sv2Min := 512.0, 0.001
	famStart, famMin := 512.0, 0.001
	if isRegtest {
		sparkStart, sparkMin = 0.0005, 0.0001
		orbitStart, orbitMin = 0.0005, 0.0001
		novaStart, novaMin = 0.001, 0.0001
		sv2Start, sv2Min = 0.0005, 0.0001
		famStart, famMin = 0.0005, 0.0001
	}
	return []PortSpec{
		{Name: "Spark", Port: e.cfg.SparkPort, Protocol: "SV1", StartDiff: sparkStart, MinDiff: sparkMin, MaxDiff: 65536},
		{Name: "Orbit", Port: e.cfg.OrbitPort, Protocol: "SV1", StartDiff: orbitStart, MinDiff: orbitMin, MaxDiff: 1e9},
		{Name: "Supernova", Port: e.cfg.SupernovaPort, Protocol: "SV1", StartDiff: novaStart, MinDiff: novaMin, MaxDiff: 1e12},
		{Name: "SV2", Port: e.cfg.SV2Port, Protocol: "SV2", StartDiff: sv2Start, MinDiff: sv2Min, MaxDiff: 1e12},
		{Name: "Family", Port: e.cfg.FamilyPort, Protocol: "SV1", StartDiff: famStart, MinDiff: famMin, MaxDiff: 1e12, IsFamily: true},
	}
}

func (e *PoolEngine) Start() error {
	// Initial RPC poll (best effort — pool still starts even if bitcoind is warming up)
	e.RefreshTemplate()

	// Start port listeners according to settings
	if err := e.ApplySettings(e.Settings()); err != nil {
		return err
	}

	// Background template poller
	go e.templateLoop()
	return nil
}

func (e *PoolEngine) Stop() {
	e.cancel()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, pl := range e.listeners {
		if pl.cancel != nil {
			pl.cancel()
		}
		if pl.ln != nil {
			_ = pl.ln.Close()
		}
	}
	for _, s := range e.sessions {
		_ = s.conn.Close()
	}
	for _, s := range e.sv2Sess {
		_ = s.conn.Close()
	}
}

func (e *PoolEngine) SubscribeEvents() chan LiveEvent {
	ch := make(chan LiveEvent, 64)
	e.eventMu.Lock()
	e.eventSub[ch] = struct{}{}
	e.eventMu.Unlock()
	return ch
}

func (e *PoolEngine) UnsubscribeEvents(ch chan LiveEvent) {
	e.eventMu.Lock()
	delete(e.eventSub, ch)
	e.eventMu.Unlock()
	close(ch)
}

// EmitEvent broadcasts a LiveEvent to all connected WebSocket clients.
func (e *PoolEngine) EmitEvent(ev LiveEvent) {
	e.emit(ev)
}

func (e *PoolEngine) emit(ev LiveEvent) {
	e.eventMu.RLock()
	defer e.eventMu.RUnlock()
	for ch := range e.eventSub {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (e *PoolEngine) Settings() config.PoolSettings {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.settings
}

func (e *PoolEngine) StartedAt() time.Time {
	return e.startedAt
}

func (e *PoolEngine) Network() string {
	return e.cfg.Network
}

func (e *PoolEngine) TemplateState() (*bitcoin.BlockTemplate, *bitcoin.BlockchainInfo, bool, string) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.template, e.chainInfo, e.nodeOnline, e.lastErr
}

func (e *PoolEngine) IsPortListening(name string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	pl, ok := e.listeners[name]
	return ok && pl.listening
}

func (e *PoolEngine) PortStatus() map[string]bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make(map[string]bool)
	for _, spec := range e.PortSpecs() {
		pl, ok := e.listeners[spec.Name]
		out[spec.Name] = ok && pl.listening
	}
	return out
}

func isValidFamilyMode(m string) bool {
	switch m {
	case "solo", "prop", "pplns", "bonus":
		return true
	default:
		return false
	}
}

// ApplySettings persists settings and opens/closes Stratum port listeners dynamically.
func (e *PoolEngine) ApplySettings(s config.PoolSettings) error {
	s.LockedTag = bitcoin.LockedCoinbaseTag
	s.PortModes = config.NormalizePortModes(s.PortModes)
	prev := e.Settings()
	// Validate coinbase tag length against 100-byte limit (assume 4-byte height worst-case)
	if _, _, _, err := bitcoin.CoinbaseTagBytes(999999, s.CustomTag); err != nil {
		return err
	}
	if err := e.db.SaveSettings(s); err != nil {
		return err
	}

	e.mu.Lock()
	e.settings = s
	e.mu.Unlock()
	specs := e.PortSpecs()

	for _, spec := range specs {
		wantOpen := false
		switch spec.Name {
		case "Spark":
			wantOpen = s.SparkEnabled
		case "Orbit":
			wantOpen = s.OrbitEnabled
		case "Supernova":
			wantOpen = s.SupernovaEnabled
		case "SV2":
			wantOpen = s.SV2Enabled
		case "Family":
			// Port :4337 stays CLOSED until Solo / PROP / PPLNS / Bonus is selected
			wantOpen = isValidFamilyMode(s.FamilyMode)
		}
		if wantOpen {
			if err := e.ensurePortOpen(spec); err != nil {
				log.Printf("[stratum] failed to open %s (:%d): %v", spec.Name, spec.Port, err)
			}
		} else {
			e.ensurePortClosed(spec.Name)
		}
	}
	prevRoles := config.NormalizePortModes(prev.PortModes)
	rolesChanged := false
	for _, n := range config.PortNames {
		if prevRoles[n] != s.PortModes[n] {
			rolesChanged = true
		}
	}
	if rolesChanged || prev.FamilyMode != s.FamilyMode || prev.FamilyFeePct != s.FamilyFeePct ||
		prev.FamilyFeeAddress != s.FamilyFeeAddress || prev.FamilyFinderBonus != s.FamilyFinderBonus ||
		prev.FamilyPPLNSWindow != s.FamilyPPLNSWindow || prev.CustomTag != s.CustomTag {
		e.pushJobsToAll()
	}
	return nil
}

// pushJobsToAll sends a fresh (non-clean) job to every authorised session so payout/tag changes apply live.
func (e *PoolEngine) pushJobsToAll() {
	tpl, _, _, _ := e.TemplateState()
	if tpl == nil {
		return
	}
	e.mu.RLock()
	sv1List := make([]*sv1Session, 0, len(e.sessions))
	for _, s := range e.sessions {
		sv1List = append(sv1List, s)
	}
	sv2List := make([]*sv2Session, 0, len(e.sv2Sess))
	for _, s := range e.sv2Sess {
		sv2List = append(sv2List, s)
	}
	e.mu.RUnlock()
	for _, s := range sv1List {
		s.pushJob(tpl, false)
	}
	for _, s := range sv2List {
		s.pushJob(tpl, false)
	}
}

func (e *PoolEngine) ensurePortOpen(spec PortSpec) error {
	e.mu.Lock()
	if pl, ok := e.listeners[spec.Name]; ok && pl.listening {
		e.mu.Unlock()
		return nil
	}
	bind := e.cfg.BindAddr
	if bind == "" {
		bind = "0.0.0.0"
	}
	addr := fmt.Sprintf("%s:%d", bind, spec.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	pctx, pcancel := context.WithCancel(e.ctx)
	pl := &portListener{
		spec:      spec,
		ln:        ln,
		cancel:    pcancel,
		listening: true,
	}
	e.listeners[spec.Name] = pl
	e.mu.Unlock()

	log.Printf("[stratum] %s (%s) listening on %s", spec.Name, spec.Protocol, addr)
	go e.acceptLoop(pctx, pl)
	return nil
}

func (e *PoolEngine) ensurePortClosed(name string) {
	e.mu.Lock()
	pl, ok := e.listeners[name]
	if !ok || !pl.listening {
		e.mu.Unlock()
		return
	}
	pl.listening = false
	if pl.cancel != nil {
		pl.cancel()
	}
	if pl.ln != nil {
		_ = pl.ln.Close()
	}
	// Close any active sessions on this port
	for id, s := range e.sessions {
		if s.portSpec.Name == name {
			_ = s.conn.Close()
			delete(e.sessions, id)
		}
	}
	for id, s := range e.sv2Sess {
		if s.portSpec.Name == name {
			_ = s.conn.Close()
			delete(e.sv2Sess, id)
		}
	}
	delete(e.listeners, name)
	e.mu.Unlock()
	log.Printf("[stratum] %s port closed", name)
}

func (e *PoolEngine) acceptLoop(ctx context.Context, pl *portListener) {
	for {
		conn, err := pl.ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				return
			}
		}
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
			_ = tc.SetKeepAlive(true)
			_ = tc.SetKeepAlivePeriod(30 * time.Second)
		}

		// Trusted Family & Friends LAN-only gating
		if e.PortIsFamily(pl.spec.Name) {
			s := e.Settings()
			if !s.FamilyExternalOpen {
				host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
				if !IsPrivateLANIP(host) {
					log.Printf("[stratum] Family port rejected external IP %s (LAN-only mode active)", host)
					_ = conn.Close()
					continue
				}
			}
		}

		if pl.spec.Protocol == "SV2" {
			go e.handleSV2Conn(ctx, conn, pl.spec)
		} else {
			go e.handleSV1Conn(ctx, conn, pl.spec)
		}
	}
}

// IsPrivateLANIP returns true for loopback, RFC1918 private LANs, and Tailscale CGNAT (100.64.0.0/10).
func IsPrivateLANIP(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return true
	}
	// Allow Tailscale CGNAT 100.64.0.0/10 for home tailnet miners
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return false
}

func (e *PoolEngine) nextExtranonce1() []byte {
	v := e.en1Seq.Add(1)
	b := make([]byte, bitcoin.Extranonce1Size)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func (e *PoolEngine) nextJobID() string {
	return fmt.Sprintf("%x", e.jobSeq.Add(1))
}

func (e *PoolEngine) templateLoop() {
	interval := 2 * time.Second
	if e.cfg.Network == "regtest" {
		interval = 500 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
			e.RefreshTemplate()
		}
	}
}

func (e *PoolEngine) RefreshTemplate() {
	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()

	info, err := e.rpc.GetBlockchainInfo(ctx)
	if err != nil {
		e.mu.Lock()
		e.nodeOnline = false
		e.lastErr = err.Error()
		e.mu.Unlock()
		return
	}
	tpl, err := e.rpc.GetBlockTemplate(ctx)
	if err != nil {
		e.mu.Lock()
		e.chainInfo = info
		e.nodeOnline = true
		e.lastErr = err.Error()
		e.mu.Unlock()
		return
	}

	e.mu.Lock()
	prevHashChanged := e.template == nil || e.template.PreviousBlockHash != tpl.PreviousBlockHash || e.template.Height != tpl.Height
	e.chainInfo = info
	e.template = tpl
	e.nodeOnline = true
	e.lastErr = ""
	sv1List := make([]*sv1Session, 0, len(e.sessions))
	for _, s := range e.sessions {
		sv1List = append(sv1List, s)
	}
	sv2List := make([]*sv2Session, 0, len(e.sv2Sess))
	for _, s := range e.sv2Sess {
		sv2List = append(sv2List, s)
	}
	e.mu.Unlock()

	if prevHashChanged {
		for _, s := range sv1List {
			s.pushJob(tpl, true)
		}
		for _, s := range sv2List {
			s.pushJob(tpl, true)
		}
		e.emit(LiveEvent{
			Type: "template",
			Payload: map[string]any{
				"height":         tpl.Height,
				"coinbase_value": tpl.CoinbaseValue,
				"difficulty":     info.Difficulty,
			},
		})
	}
}

// BuildPayoutOutputsForSession computes exact coinbase outputs for a worker on a given port.
func (e *PoolEngine) BuildPayoutOutputsForSession(portSpec PortSpec, workerAddr string, tpl *bitcoin.BlockTemplate) ([]bitcoin.TxOutput, string, error) {
	if !e.PortIsFamily(portSpec.Name) {
		dec, err := bitcoin.DecodeAddress(workerAddr)
		if err != nil {
			return nil, "solo", err
		}
		return []bitcoin.TxOutput{{
			ValueSats:    tpl.CoinbaseValue,
			ScriptPubKey: dec.ScriptPubKey,
			Address:      workerAddr,
		}}, "solo", nil
	}

	s := e.Settings()
	mode := s.FamilyMode
	if !isValidFamilyMode(mode) {
		mode = "solo"
	}

	var miners []bitcoin.MinerShareRecord
	switch mode {
	case "prop":
		miners, _ = e.db.GetFamilySharesPROP()
	case "pplns", "bonus": // beta.5: Trusted Pool BONUS splits the post-bonus pot by PPLNS shares
		miners, _ = e.db.GetFamilySharesPPLNS(s.FamilyPPLNSWindow)
	}

	outs, err := bitcoin.ComputePayouts(tpl.CoinbaseValue, workerAddr, miners, bitcoin.PayoutConfig{
		Mode:           mode,
		FeePct:         s.FamilyFeePct,
		FeeAddress:     s.FamilyFeeAddress,
		FinderBonusPct: s.FamilyFinderBonus,
		DecayEnabled:   s.FamilyDecayEnabled,
		Now:            time.Now().UTC(),
	})
	return outs, mode, err
}

// ActiveMiners returns live snapshots of currently connected miners.
func (e *PoolEngine) ActiveMiners(portFilter string) []MinerSnapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	now := time.Now().UTC()
	out := make([]MinerSnapshot, 0, len(e.sessions)+len(e.sv2Sess))
	for _, s := range e.sessions {
		snap := s.snapshot(now)
		if !snap.Online {
			continue
		}
		if portFilter != "" && portFilter != "all" && snap.PortName != portFilter {
			continue
		}
		out = append(out, snap)
	}
	for _, s := range e.sv2Sess {
		snap := s.snapshot(now)
		if !snap.Online {
			continue
		}
		if portFilter != "" && portFilter != "all" && snap.PortName != portFilter {
			continue
		}
		out = append(out, snap)
	}
	return out
}

// ResetSessionShareCounters zeros live in-memory accepted/rejected/stale counters
// across connected sessions without touching bestShare or SQLite best-share history.
func (e *PoolEngine) ResetSessionShareCounters() {
	e.mu.RLock()
	sv1List := make([]*sv1Session, 0, len(e.sessions))
	for _, s := range e.sessions {
		sv1List = append(sv1List, s)
	}
	sv2List := make([]*sv2Session, 0, len(e.sv2Sess))
	for _, s := range e.sv2Sess {
		sv2List = append(sv2List, s)
	}
	e.mu.RUnlock()

	for _, s := range sv1List {
		s.mu.Lock()
		s.accepted = 0
		s.rejected = 0
		s.stale = 0
		s.mu.Unlock()
	}
	for _, s := range sv2List {
		s.mu.Lock()
		s.accepted = 0
		s.rejected = 0
		s.mu.Unlock()
	}
}

// ActiveMinerIPs returns the remote IP addresses of all currently connected miners.
func (e *PoolEngine) ActiveMinerIPs() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	seen := make(map[string]struct{})
	out := make([]string, 0, len(e.sessions)+len(e.sv2Sess))
	for _, s := range e.sessions {
		if s.remoteIP != "" {
			if _, ok := seen[s.remoteIP]; !ok {
				seen[s.remoteIP] = struct{}{}
				out = append(out, s.remoteIP)
			}
		}
	}
	for _, s := range e.sv2Sess {
		if s.remoteIP != "" {
			if _, ok := seen[s.remoteIP]; !ok {
				seen[s.remoteIP] = struct{}{}
				out = append(out, s.remoteIP)
			}
		}
	}
	return out
}

func (e *PoolEngine) recordFoundBlock(tpl *bitcoin.BlockTemplate, blockHashHex, coinbaseTxidHex, finderAddr, finderWorker, portName, poolMode string, outputs []bitcoin.TxOutput) {
	// Calculate fees from template transactions
	var fees int64
	for _, tx := range tpl.Transactions {
		fees += tx.Fee
	}
	subsidy := tpl.CoinbaseValue - fees
	if subsidy < 0 {
		subsidy = tpl.CoinbaseValue
		fees = 0
	}
	s := e.Settings()
	btcPrice := s.BTCPriceGBP
	if btcPrice <= 0 {
		btcPrice = 68420.0
	}
	totalBTC := float64(tpl.CoinbaseValue) / 1e8
	fiatVal := math.Round(totalBTC*btcPrice*100) / 100

	type outSummary struct {
		Address   string `json:"address"`
		ValueSats int64  `json:"value_sats"`
	}
	var sum []outSummary
	for _, o := range outputs {
		sum = append(sum, outSummary{Address: o.Address, ValueSats: o.ValueSats})
	}
	outJSON, _ := json.Marshal(sum)

	rec := storage.BlockRecord{
		FoundAt:      time.Now().UTC().Unix(),
		Coin:         "BTC",
		Height:       tpl.Height,
		BlockHash:    blockHashHex,
		CoinbaseTxID: coinbaseTxidHex,
		PayoutWallet: finderAddr,
		FinderWorker: finderWorker,
		PortName:     portName,
		PoolMode:     poolMode,
		SubsidySats:  subsidy,
		FeesSats:     fees,
		BTCPriceGBP:  btcPrice,
		FiatValueGBP: fiatVal,
		OutputsJSON:  string(outJSON),
	}
	_ = e.db.RecordBlock(rec)
	e.emit(LiveEvent{Type: "block", Payload: rec})
}

func decodeTxidInternal(rpcTxidHex string) ([32]byte, error) {
	var h [32]byte
	b, err := hex.DecodeString(rpcTxidHex)
	if err != nil || len(b) != 32 {
		return h, fmt.Errorf("invalid txid hex")
	}
	rev := bitcoin.ReverseBytes(b)
	copy(h[:], rev)
	return h, nil
}
