package stratum

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

const VersionRollingMask uint32 = 0x1fffe000

type PortSpec struct {
	Name      string  `json:"name"`
	Port      int     `json:"port"`
	Protocol  string  `json:"protocol"` // "SV1" or "SV2"
	StartDiff float64 `json:"start_diff"`
	MinDiff   float64 `json:"min_diff"`
	MaxDiff   float64 `json:"max_diff"`
	IsFamily  bool    `json:"is_family"`
}

type MinerSnapshot struct {
	ID           string  `json:"id"`
	Worker       string  `json:"worker"`
	Address      string  `json:"address"`
	ShortAddress string  `json:"short_address"`
	AddressType  string  `json:"address_type"`
	PortName     string  `json:"port_name"`
	UserAgent    string  `json:"user_agent"`
	RemoteIP     string  `json:"remote_ip"`
	HashrateHPS  float64 `json:"hashrate_hps"`
	CurrentDiff  float64 `json:"current_diff"`
	BestShare    float64 `json:"best_share"`
	Accepted     int64   `json:"accepted"`
	Rejected     int64   `json:"rejected"`
	Stale        int64   `json:"stale"`
	AvgLatencyMs    float64 `json:"avg_latency_ms"`
	LastSwitchLagMs float64 `json:"last_switch_lag_ms,omitempty"`
	AvgSwitchLagMs  float64 `json:"avg_switch_lag_ms,omitempty"`
	ConnectedAt  int64   `json:"connected_at"`
	LastShareAt  int64   `json:"last_share_at"`
	Online       bool    `json:"online"`
}

type LiveEvent struct {
	Type    string `json:"type"` // "share", "block", "template", "miner"
	Payload any    `json:"payload"`
}

type portListener struct {
	spec      PortSpec
	ln        net.Listener
	cancel    context.CancelFunc
	listening bool
}

type PoolEngine struct {
	cfg       config.Config
	db        *storage.DB
	rpc       *bitcoin.RPCClient
	startedAt time.Time
	aux       *AuxManager

	mu         sync.RWMutex
	settings   config.PoolSettings
	template   *bitcoin.BlockTemplate
	prepared   *PreparedTemplate
	chainInfo  *bitcoin.BlockchainInfo
	netStats   *bitcoin.NetworkStats
	nodeOnline bool
	lastErr    string

	refreshMu       sync.Mutex
	lastBroadcastAt time.Time
	lastIBDLogAt    time.Time

	// connections accepted before the first block template (guarded by heldMu)
	heldMu                      sync.Mutex
	heldConns                   map[net.Conn]heldConn
	heldWatchRunning            bool
	firstTemplateWaitOverride   time.Duration

	// last-good template cache (see template_cache.go)
	tplCacheMu           sync.Mutex
	tplCacheHeight       int64
	tplCachePrev         string
	tplCacheSavedAt      time.Time
	tplCachePending      *pendingTemplateCache
	tplCacheWriting      bool
	tplCacheDone         chan struct{}
	cachedTemplateActive bool // guarded by mu
	lastTplValue    int64
	lastTplTxCount  int

	// beta.7 fast-switch empty preview state (guarded by refreshMu)
	previewActive   bool
	previewPrevHash string

	zmqMu          sync.Mutex
	zmqSub         *bitcoin.ZMQSubscriber
	zmqCancel      context.CancelFunc
	longPollActive atomic.Bool

	teleMu    sync.RWMutex
	telemetry SwitchTelemetry

	sv2AuthorityPriv   *btcec.PrivateKey
	sv2AuthorityPubKey string

	listeners map[string]*portListener
	sessions  map[string]*sv1Session
	sv2Sess   map[string]*sv2Session

	en1Seq atomic.Uint32
	jobSeq atomic.Uint64

	// beta.15 stale-burst hardening diagnostics
	diagJobNotFound      atomic.Int64
	diagStalePrevBlock   atomic.Int64
	diagNotifyWriteFails atomic.Int64
	diagMu               sync.RWMutex
	diagLastTplBuildMs   float64
	diagMaxTplBuildMs    float64
	slowBuilds           []SlowTemplateBuild
	roamMu               sync.Mutex
	recentDisconnects    []DisconnectRecord
	switchBlockMu        sync.RWMutex
	lastNewBlockAt       time.Time
	lastNewBlockHeight   int64
	sessionHashesMu      sync.Mutex
	sessionHashes        float64

	recent   recentPoolEvents
	eventMu  sync.RWMutex
	eventSub map[chan LiveEvent]struct{}

	ctx    context.Context
	cancel context.CancelFunc
}

func NewPoolEngine(cfg config.Config, db *storage.DB, rpc *bitcoin.RPCClient) (*PoolEngine, error) {
	settings, err := db.LoadSettingsForCoin(cfg.EffectiveCoin())
	if err != nil {
		settings = config.DefaultSettingsForCoin(cfg.EffectiveCoin())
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
	e.initSV2AuthorityKey()
	if cfg.EffectiveCoin() == config.CoinScrypt {
		e.aux = NewAuxManager(e)
	}
	return e, nil
}

func (e *PoolEngine) initSV2AuthorityKey() {
	const metaKey = "sv2_authority_privkey"
	var priv *btcec.PrivateKey
	if e.db != nil {
		if hexStr, ok := e.db.GetMeta(metaKey); ok {
			if raw, err := hex.DecodeString(strings.TrimSpace(hexStr)); err == nil && len(raw) == 32 {
				priv, _ = btcec.PrivKeyFromBytes(raw)
			}
		}
	}
	if priv == nil {
		var err error
		priv, err = btcec.NewPrivateKey()
		if err != nil {
			log.Printf("[sv2] authority keygen error: %v", err)
			return
		}
		if e.db != nil {
			if err := e.db.SetMeta(metaKey, hex.EncodeToString(priv.Serialize())); err != nil {
				log.Printf("[sv2] authority key persist error: %v", err)
			}
		}
	}
	var xOnly [32]byte
	copy(xOnly[:], schnorr.SerializePubKey(priv.PubKey()))
	e.sv2AuthorityPriv = priv
	e.sv2AuthorityPubKey = EncodeSV2AuthorityPubKey(xOnly)
	log.Printf("[sv2] Noise NX authority public key ready (%s)", e.sv2AuthorityPubKey)
}

// HardeningDiagnostics exposes beta.15 stale-burst & notify-delivery counters.
type HardeningDiagnostics struct {
	JobNotFound         int64   `json:"job_not_found"`
	StalePreviousBlock  int64   `json:"stale_previous_block"`
	NotifyWriteFailures int64   `json:"notify_write_failures"`
	LastTemplateBuildMs float64 `json:"last_template_build_ms"`
	MaxTemplateBuildMs  float64 `json:"max_template_build_ms"`
}

func (e *PoolEngine) recordTemplateBuildMs(ms float64) {
	if ms < 0 {
		ms = 0
	}
	e.diagMu.Lock()
	e.diagLastTplBuildMs = ms
	if ms > e.diagMaxTplBuildMs {
		e.diagMaxTplBuildMs = ms
	}
	e.diagMu.Unlock()
}

func (e *PoolEngine) Diagnostics() HardeningDiagnostics {
	e.diagMu.RLock()
	lastMs := e.diagLastTplBuildMs
	maxMs := e.diagMaxTplBuildMs
	e.diagMu.RUnlock()
	return HardeningDiagnostics{
		JobNotFound:         e.diagJobNotFound.Load(),
		StalePreviousBlock:  e.diagStalePrevBlock.Load(),
		NotifyWriteFailures: e.diagNotifyWriteFails.Load(),
		LastTemplateBuildMs: lastMs,
		MaxTemplateBuildMs:  maxMs,
	}
}

// SV2AuthorityPublicKey returns the SRI Base58Check-encoded Stratum V2 Authority Public Key.
// Never exposes the private key.
func (e *PoolEngine) SV2AuthorityPublicKey() string {
	return e.sv2AuthorityPubKey
}

func (e *PoolEngine) PortSpecs() []PortSpec {
	isRegtest := e.cfg.Network == "regtest" || e.cfg.Network == "testnet"
	sparkStart, sparkMin := 0.5, 0.001
	orbitStart, orbitMin := 1024.0, 1.0
	novaStart, novaMin := 65536.0, 1024.0
	sv2Start, sv2Min := 512.0, 0.001
	famStart, famMin := 512.0, 0.001
	if e.cfg.EffectiveCoin() == config.CoinScrypt {
		// Scrypt diff-1 = 2^16 hashes. Tuned for 0.12 - 2.2 GH/s Scrypt fleet
		// (LuckyMiner LG07 Pro, Goldshell Mini Doge 3, Fluminer L2, VolcMiner D1 Mini).
		sparkStart, sparkMin = 8192.0, 128.0
		orbitStart, orbitMin = 65536.0, 1024.0
		novaStart, novaMin = 262144.0, 16384.0
		sv2Start, sv2Min = 65536.0, 1024.0
		famStart, famMin = 65536.0, 128.0
	}
	if isRegtest {
		sparkStart, sparkMin = 0.0005, 0.0001
		orbitStart, orbitMin = 0.0005, 0.0001
		novaStart, novaMin = 0.001, 0.0001
		sv2Start, sv2Min = 0.0005, 0.0001
		famStart, famMin = 0.0005, 0.0001
	}
	return []PortSpec{
		{Name: "Spark", Port: e.cfg.SparkPort, Protocol: "SV1+SV2", StartDiff: sparkStart, MinDiff: sparkMin, MaxDiff: 65536},
		{Name: "Orbit", Port: e.cfg.OrbitPort, Protocol: "SV1+SV2", StartDiff: orbitStart, MinDiff: orbitMin, MaxDiff: 1e9},
		{Name: "Supernova", Port: e.cfg.SupernovaPort, Protocol: "SV1+SV2", StartDiff: novaStart, MinDiff: novaMin, MaxDiff: 1e12},
		{Name: "SV2", Port: e.cfg.SV2Port, Protocol: "SV2", StartDiff: sv2Start, MinDiff: sv2Min, MaxDiff: 1e12},
		{Name: "Family", Port: e.cfg.FamilyPort, Protocol: "SV1+SV2", StartDiff: famStart, MinDiff: famMin, MaxDiff: 1e12, IsFamily: true},
	}
}

func (e *PoolEngine) Start() error {
	// Initial RPC poll (best effort — pool still starts even if bitcoind is warming up)
	e.refreshChainInfo(true)
	e.RefreshTemplateWithSource("poll", time.Now())
	// If the node is still warming up (for example reloading its block index after an
	// update), serve the last saved template so miners get work instead of waiting
	// without a job and failing over to their backup pool.
	e.restoreCachedTemplate()

	// Start port listeners and ZMQ subscriber according to settings
	if err := e.ApplySettings(e.Settings()); err != nil {
		return err
	}

	// Background template safety poller, chain-info/network-stats loop, and getblocktemplate longpoll watcher
	go e.templateLoop()
	go e.chainInfoLoop()
	if e.aux != nil {
		e.aux.Start()
	}
	go e.longPollLoop()
	go e.idleVarDiffLoop()
	go e.frozenBackfillLoop()
	return nil
}

func (e *PoolEngine) Stop() {
	if e.aux != nil {
		e.aux.Stop()
	}
	e.cancel()
	if !e.waitTemplateCache(5 * time.Second) {
		log.Printf("[stratum] timed out waiting to save the last block template during shutdown")
	}
	e.stopZMQ()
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
	e.rememberEvent(ev)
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
	s := e.settings
	s.PortExtranonce2 = config.NormalizePortExtranonce2(s.PortExtranonce2)
	return s
}

// PortExtranonce2Size returns the configured extranonce2 byte size (4 or 8) for a port.
func (e *PoolEngine) PortExtranonce2Size(portName string) int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.settings.PortExtranonce2 != nil && e.settings.PortExtranonce2[portName] == 8 {
		return 8
	}
	return bitcoin.Extranonce2Size
}

func (e *PoolEngine) StartedAt() time.Time {
	return e.startedAt
}

func (e *PoolEngine) Network() string {
	return e.cfg.Network
}

// IsStratumReady reports whether the pool can serve Stratum work.
// While the node is in IBD, stratum connections are refused so miners fail over
// cleanly to their backup pool. Before the first template arrives on a synced node
// (pool restart/update), connections are accepted and held instead (see acceptLoop).
// When e.rpc == nil (unit tests with injected templates), stratum is always ready.
func (e *PoolEngine) IsStratumReady() (bool, string) {
	if e.rpc == nil {
		return true, ""
	}
	e.mu.RLock()
	tpl := e.template
	info := e.chainInfo
	e.mu.RUnlock()
	if info != nil && info.InitialBlockDownload {
		return false, "node is in initial block download (IBD)"
	}
	if tpl == nil {
		return false, "waiting for initial block template"
	}
	return true, ""
}

// nodeInIBD reports whether the node has told us it is in initial block download.
func (e *PoolEngine) nodeInIBD() bool {
	if e.rpc == nil {
		return false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.chainInfo != nil && e.chainInfo.InitialBlockDownload
}

func (e *PoolEngine) logIBDReject(portName, remoteAddr, reason string) {
	e.mu.Lock()
	shouldLog := time.Since(e.lastIBDLogAt) >= 15*time.Second
	if shouldLog {
		e.lastIBDLogAt = time.Now()
	}
	e.mu.Unlock()
	if shouldLog {
		log.Printf("[stratum] %s refused %s (%s) so miner can fail over", portName, remoteAddr, reason)
	}
}


// firstTemplateWait bounds how long a stratum connection accepted before the first
// block template is held without work. After this, it is closed so the miner fails
// over to its backup pool instead of sitting idle forever.
const firstTemplateWait = 10 * time.Minute

type heldConn struct {
	conn net.Conn
	port string
	at   time.Time
}

// holdUntilTemplate records a connection accepted before the first template and starts
// the bounded-wait watcher once.
func (e *PoolEngine) holdUntilTemplate(conn net.Conn, portName, reason string) {
	e.heldMu.Lock()
	if e.heldConns == nil {
		e.heldConns = make(map[net.Conn]heldConn)
	}
	e.heldConns[conn] = heldConn{conn: conn, port: portName, at: time.Now()}
	start := !e.heldWatchRunning
	if start {
		e.heldWatchRunning = true
	}
	e.heldMu.Unlock()
	log.Printf("[stratum] %s accepted %s before the first block template (%s); holding it (up to %s) until work is ready", portName, conn.RemoteAddr().String(), reason, e.templateWait())
	if start {
		go e.heldConnWatcher()
	}
}

func (e *PoolEngine) templateWait() time.Duration {
	if e.firstTemplateWaitOverride > 0 {
		return e.firstTemplateWaitOverride
	}
	return firstTemplateWait
}

func (e *PoolEngine) heldConnWatcher() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-tick.C:
		}
		e.mu.RLock()
		hasTpl := e.template != nil
		ibd := e.rpc != nil && e.chainInfo != nil && e.chainInfo.InitialBlockDownload
		e.mu.RUnlock()

		e.heldMu.Lock()
		if len(e.heldConns) == 0 {
			e.heldWatchRunning = false
			e.heldMu.Unlock()
			return
		}
		if hasTpl && !ibd {
			// The first template broadcast reaches every authorized session, including
			// those that authorized while waiting. Nothing to close.
			held := len(e.heldConns)
			e.heldConns = make(map[net.Conn]heldConn)
			e.heldWatchRunning = false
			e.heldMu.Unlock()
			log.Printf("[stratum] first block template ready; %d held connection(s) released to receive work", held)
			return
		}
		wait := e.templateWait()
		var expired []heldConn
		for c, h := range e.heldConns {
			if ibd || time.Since(h.at) >= wait {
				expired = append(expired, h)
				delete(e.heldConns, c)
			}
		}
		e.heldMu.Unlock()
		for _, h := range expired {
			why := "no block template within " + wait.String()
			if ibd {
				why = "node is in initial block download (IBD)"
			}
			log.Printf("[stratum] %s closing held connection %s (%s) so miner can fail over", h.port, h.conn.RemoteAddr().String(), why)
			_ = h.conn.Close()
		}
	}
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
	if cleaned, err := config.NormalizePoolLinkOverrides(s.PoolLinkOverrides); err != nil {
		return err
	} else {
		s.PoolLinkOverrides = cleaned
	}
	if s.HeatmapScale != "absolute" {
		s.HeatmapScale = "percent"
	}
	switch s.CosmosImpactStyle {
	case "crater", "dust":
	default:
		s.CosmosImpactStyle = "tear"
	}
	prev := e.Settings()
	// Validate coinbase tag length against 100-byte limit (assume 4-byte height worst-case)
	if _, _, _, err := bitcoin.CoinbaseTagBytes(999999, s.CustomTag); err != nil {
		return err
	}
	if e.aux != nil {
		e.aux.RefreshFromSettings(s)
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
	e.syncZMQ(s.ZMQEnabled)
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
	prep, err := e.PrepareTemplate(tpl)
	if err != nil || prep == nil {
		return
	}
	e.mu.Lock()
	e.prepared = prep
	sv1List, sv2List := e.snapshotSessionsLocked()
	e.mu.Unlock()
	e.broadcastPrepared(prep, false, sv1List, sv2List)
}

func (e *PoolEngine) snapshotSessionsLocked() ([]*sv1Session, []*sv2Session) {
	sv1List := make([]*sv1Session, 0, len(e.sessions))
	for _, s := range e.sessions {
		sv1List = append(sv1List, s)
	}
	sv2List := make([]*sv2Session, 0, len(e.sv2Sess))
	for _, s := range e.sv2Sess {
		sv2List = append(sv2List, s)
	}
	return sv1List, sv2List
}

func (e *PoolEngine) broadcastPrepared(prep *PreparedTemplate, clean bool, sv1List []*sv1Session, sv2List []*sv2Session) int {
	total := len(sv1List) + len(sv2List)
	if total == 0 || prep == nil {
		return 0
	}
	var wg sync.WaitGroup
	wg.Add(total)
	for _, s := range sv1List {
		go func(sess *sv1Session) {
			defer wg.Done()
			sess.pushPreparedJob(prep, clean)
		}(s)
	}
	for _, s := range sv2List {
		go func(sess *sv2Session) {
			defer wg.Done()
			sess.pushPreparedJob(prep, clean)
		}(s)
	}
	wg.Wait()
	return total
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

		// During node IBD, refuse/close connections so miners immediately fail over
		// to their backup pool.
		if e.nodeInIBD() {
			e.logIBDReject(pl.spec.Name, conn.RemoteAddr().String(), "node is in initial block download (IBD)")
			_ = conn.Close()
			continue
		}

		// Before the first block template arrives (pool restart/update while the node
		// is synced), accept and hold the connection: subscribe/authorize succeed and
		// the first job is pushed as soon as the first template arrives. If no template
		// arrives within the bounded wait, the connection is closed so the miner can
		// fail over to its backup pool.
		if ready, reason := e.IsStratumReady(); !ready {
			e.holdUntilTemplate(conn, pl.spec.Name, reason)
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

		go e.dispatchConn(ctx, conn, pl.spec)
	}
}

// peekConn wraps a net.Conn with a buffered reader so initial protocol-detection
// peek bytes are transparently replayed to the chosen SV1 or SV2 handler.
type peekConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *peekConn) Read(p []byte) (int, error) {
	return c.br.Read(p)
}

// isLikelySV1Prefix returns true when the leading bytes of a connection look like
// plaintext JSON-RPC (starts with '{' followed by printable ASCII / whitespace),
// distinguishing SV1 from binary SV2 Noise NX handshakes and plaintext SV2 frames.
func isLikelySV1Prefix(b []byte) bool {
	if len(b) == 0 || b[0] != '{' {
		return false
	}
	for _, c := range b[1:] {
		if (c < 0x20 || c > 0x7e) && c != '\t' && c != '\r' && c != '\n' {
			return false
		}
	}
	return true
}

// dispatchConn auto-detects Stratum V1 (plaintext JSON-RPC) vs Stratum V2
// (Noise NX or plaintext SV2) on any listening port, inheriting that port's
// exact PortSpec (difficulty tier and Solo/Trusted Family coinbase role).
func (e *PoolEngine) dispatchConn(ctx context.Context, conn net.Conn, spec PortSpec) {
	br := bufio.NewReaderSize(conn, 4096)
	pc := &peekConn{Conn: conn, br: br}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	peeked, err := br.Peek(6)
	if err != nil && len(peeked) == 0 {
		// Fallback to a 1-byte peek for minimal/slow first writes
		peeked, err = br.Peek(1)
	}
	_ = conn.SetReadDeadline(time.Time{})
	if len(peeked) == 0 && err != nil {
		_ = conn.Close()
		return
	}
	if isLikelySV1Prefix(peeked) {
		e.handleSV1Conn(ctx, pc, spec)
		return
	}
	e.handleSV2Conn(ctx, pc, spec)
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

func (e *PoolEngine) syncZMQ(enabled bool) {
	e.zmqMu.Lock()
	defer e.zmqMu.Unlock()
	if !enabled || e.cfg.BitcoinRPCHost == "" || e.cfg.BitcoinZMQPort <= 0 {
		if e.zmqCancel != nil {
			e.zmqCancel()
			e.zmqCancel = nil
			e.zmqSub = nil
		}
		return
	}
	if e.zmqSub != nil {
		return
	}
	zctx, zcancel := context.WithCancel(e.ctx)
	sub := bitcoin.NewZMQSubscriber(e.cfg.BitcoinRPCHost, e.cfg.BitcoinZMQPort, "hashblock", func(blockHashHex string, recvAt time.Time) {
		go e.onZMQHashBlock(blockHashHex, recvAt)
	})
	e.zmqSub = sub
	e.zmqCancel = zcancel
	go sub.Run(zctx)
}

func (e *PoolEngine) stopZMQ() {
	e.zmqMu.Lock()
	defer e.zmqMu.Unlock()
	if e.zmqCancel != nil {
		e.zmqCancel()
		e.zmqCancel = nil
		e.zmqSub = nil
	}
}

func (e *PoolEngine) SwitchTelemetry() SwitchTelemetry {
	e.teleMu.RLock()
	tele := e.telemetry
	if len(e.telemetry.RecentSwitches) > 0 {
		tele.RecentSwitches = append([]SwitchSample(nil), e.telemetry.RecentSwitches...)
	} else {
		tele.RecentSwitches = []SwitchSample{}
	}
	e.teleMu.RUnlock()

	tele.ZMQEnabled = e.Settings().ZMQEnabled
	tele.LongPollActive = e.longPollActive.Load()
	e.zmqMu.Lock()
	sub := e.zmqSub
	e.zmqMu.Unlock()
	if sub != nil {
		st := sub.Status()
		tele.ZMQConnected = st.Connected
		tele.ZMQEndpoint = st.Endpoint
		tele.ZMQError = st.LastError
	} else if e.cfg.BitcoinRPCHost != "" && e.cfg.BitcoinZMQPort > 0 {
		tele.ZMQEndpoint = fmt.Sprintf("tcp://%s:%d", e.cfg.BitcoinRPCHost, e.cfg.BitcoinZMQPort)
	}
	return tele
}

func (e *PoolEngine) NetworkStats() *bitcoin.NetworkStats {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.netStats
}

func (e *PoolEngine) PreparedTemplateState() *PreparedTemplate {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.prepared
}

func (e *PoolEngine) zmqConnected() bool {
	e.zmqMu.Lock()
	defer e.zmqMu.Unlock()
	return e.zmqSub != nil && e.zmqSub.Status().Connected
}

// templateLoop keeps templates fresh without stealing the hot path from ZMQ (beta.7).
//
//   - While ZMQ is connected and a template exists, the 2 s safety tick only calls the
//     sub-millisecond getbestblockhash RPC (no refreshMu, no template build) and runs a full
//     getblocktemplate ONLY if the tip differs from the current template's previousblockhash.
//   - Mid-block fee refreshes run on their own 45 s timer (full getblocktemplate).
//   - If ZMQ is disconnected or no template exists yet, a 15 s full-template fallback runs
//     (longpollid remains the instant-wake path while ZMQ is down).
func (e *PoolEngine) templateLoop() {
	safetyEvery := 2 * time.Second
	if e.cfg.Network == "regtest" {
		safetyEvery = 500 * time.Millisecond
	}
	safety := time.NewTicker(safetyEvery)
	fees := time.NewTicker(45 * time.Second)
	fallback := time.NewTicker(15 * time.Second)
	defer safety.Stop()
	defer fees.Stop()
	defer fallback.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-safety.C:
			e.safetyTipCheck()
		case <-fees.C:
			if e.zmqConnected() {
				e.RefreshTemplateWithSource("poll", time.Now())
			}
		case <-fallback.C:
			e.mu.RLock()
			noTpl := e.template == nil
			e.mu.RUnlock()
			if !e.zmqConnected() || noTpl {
				e.RefreshTemplateWithSource("poll", time.Now())
			}
		}
	}
}

// safetyTipCheck is the lightweight 2 s safety net used while ZMQ is live.
func (e *PoolEngine) safetyTipCheck() {
	if e.rpc == nil || !e.zmqConnected() {
		return
	}
	e.mu.RLock()
	var curPrev string
	hasTpl := e.template != nil
	if hasTpl {
		curPrev = e.template.PreviousBlockHash
	}
	e.mu.RUnlock()
	if !hasTpl {
		return // handled by the 15 s fallback
	}
	ctx, cancel := context.WithTimeout(e.ctx, 3*time.Second)
	tip, err := e.ActiveRPC().GetBestBlockHash(ctx)
	cancel()
	if err != nil || tip == "" {
		return
	}
	if !strings.EqualFold(tip, curPrev) {
		e.RefreshTemplateWithSource("poll", time.Now())
	}
}

// onZMQHashBlock handles a ZMQ hashblock notification. When the optional Fast-Switch Empty
// Preview is enabled, a 0-tx coinbase-only job is pushed immediately (clean=true), then the
// full fee-bearing template follows with clean=false so preview shares stay valid.
func (e *PoolEngine) onZMQHashBlock(blockHashHex string, recvAt time.Time) {
	if e.Settings().FastSwitchEmptyPreview {
		e.pushEmptyPreview(blockHashHex, recvAt)
	}
	e.RefreshTemplateWithSource("zmq", recvAt)
}

func (e *PoolEngine) pushEmptyPreview(blockHashHex string, detectedAt time.Time) {
	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()

	e.mu.RLock()
	prev := e.template
	curInfo := e.chainInfo
	e.mu.RUnlock()

	tpl, ok := BuildEmptyPreviewTemplate(prev, blockHashHex, time.Now())
	if !ok {
		return
	}
	prep, err := e.PrepareTemplate(tpl)
	if err != nil || prep == nil {
		return
	}
	readyAt := time.Now()

	e.mu.Lock()
	e.template = tpl
	e.prepared = prep
	e.lastBroadcastAt = readyAt
	e.lastTplValue = tpl.CoinbaseValue
	e.lastTplTxCount = 0
	sv1List, sv2List := e.snapshotSessionsLocked()
	e.mu.Unlock()
	e.previewActive = true
	e.previewPrevHash = tpl.PreviousBlockHash

	broadcastStart := time.Now()
	notified := e.broadcastPrepared(prep, true, sv1List, sv2List)
	broadcastDone := time.Now()
	e.recordNewBlockBroadcast(tpl.Height, broadcastDone)

	previewMs := roundMs(broadcastDone.Sub(detectedAt))
	if previewMs < 0 {
		previewMs = 0
	}
	bcastMs := roundMs(broadcastDone.Sub(broadcastStart))
	e.recordSwitchSample(SwitchSample{
		Height:             tpl.Height,
		WakeSource:         "zmq",
		Timestamp:          broadcastDone.UTC().Unix(),
		DetectToTemplateMs: previewMs,
		BroadcastMs:        bcastMs,
		TotalSwitchMs:      previewMs,
		ClientsNotified:    notified,
		EmptyPreview:       true,
		EmptyPreviewMs:     previewMs,
	}, previewMs)

	var diff float64
	if curInfo != nil {
		diff = curInfo.EffectiveDifficulty(e.Coin())
	}
	e.emit(LiveEvent{
		Type: "template",
		Payload: map[string]any{
			"height":           tpl.Height,
			"coinbase_value":   tpl.CoinbaseValue,
			"difficulty":       diff,
			"wake_source":      "zmq",
			"total_switch_ms":  previewMs,
			"empty_preview":    true,
			"empty_preview_ms": previewMs,
			"clients_notified": notified,
		},
	})
}

func (e *PoolEngine) chainInfoLoop() {
	infoTick := time.NewTicker(15 * time.Second)
	statsTick := time.NewTicker(60 * time.Second)
	defer infoTick.Stop()
	defer statsTick.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-infoTick.C:
			e.refreshChainInfo(false)
		case <-statsTick.C:
			e.refreshChainInfo(true)
		}
	}
}

func (e *PoolEngine) refreshChainInfo(withStats bool) {
	if e.rpc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(e.ctx, 8*time.Second)
	defer cancel()
	info, err := e.ActiveRPC().GetBlockchainInfo(ctx)
	if err != nil {
		return
	}
	e.mu.Lock()
	prevBlocks := int64(-1)
	if e.chainInfo != nil {
		prevBlocks = e.chainInfo.Blocks
	}
	e.chainInfo = info
	e.nodeOnline = true
	needStats := withStats || e.netStats == nil || info.Blocks != prevBlocks
	e.mu.Unlock()

	if needStats {
		if st, serr := bitcoin.FetchNetworkStatsForCoin(ctx, e.ActiveRPC(), info, e.Coin()); serr == nil && st != nil {
			e.mu.Lock()
			e.netStats = st
			e.mu.Unlock()
		}
	}
}

// longPollLoop watches Bitcoin Core's getblocktemplate longpollid as an instant-wake mechanism
// whenever ZMQ is disabled or temporarily unreachable.
func (e *PoolEngine) longPollLoop() {
	for {
		select {
		case <-e.ctx.Done():
			return
		default:
		}

		// Wait until we have a template with a longpollid
		e.mu.RLock()
		lpid := ""
		if e.template != nil {
			lpid = e.template.LongPollID
		}
		e.mu.RUnlock()

		// If ZMQ is connected, back off quietly and let ZMQ own instant wake
		zmqUp := false
		e.zmqMu.Lock()
		if e.zmqSub != nil {
			zmqUp = e.zmqSub.Status().Connected
		}
		e.zmqMu.Unlock()

		if lpid == "" || zmqUp {
			e.longPollActive.Store(false)
			timer := time.NewTimer(3 * time.Second)
			select {
			case <-e.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				continue
			}
		}

		e.longPollActive.Store(true)
		ctx, cancel := context.WithTimeout(e.ctx, 180*time.Second)
		tpl, err := e.ActiveRPC().GetBlockTemplateLongPoll(ctx, lpid)
		cancel()
		if e.ctx.Err() != nil {
			e.longPollActive.Store(false)
			return
		}
		if err != nil || tpl == nil {
			e.longPollActive.Store(false)
			timer := time.NewTimer(3 * time.Second)
			select {
			case <-e.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				continue
			}
		}
		e.applyFetchedTemplate(tpl, "longpoll", time.Now())
	}
}

func (e *PoolEngine) RefreshTemplate() {
	e.RefreshTemplateWithSource("poll", time.Now())
}

func (e *PoolEngine) RefreshTemplateWithSource(source string, detectedAt time.Time) {
	if e.rpc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()

	// Hot path: call ONLY getblocktemplate (getblockchaininfo runs on chainInfoLoop)
	gbtStart := time.Now()
	tpl, err := e.ActiveRPC().GetBlockTemplate(ctx)
	gbtMs := roundMs(time.Since(gbtStart))
	e.recordTemplateBuildMs(gbtMs)
	if gbtMs >= 1000 {
		h := int64(0)
		if tpl != nil {
			h = tpl.Height
		}
		e.recordSlowTemplateBuild("getblocktemplate", gbtMs, h, source, err)
	}
	if err != nil {
		e.mu.Lock()
		if e.template == nil {
			e.nodeOnline = false
		}
		e.lastErr = err.Error()
		e.mu.Unlock()
		return
	}
	e.applyFetchedTemplate(tpl, source, detectedAt)
}

func (e *PoolEngine) applyFetchedTemplate(tpl *bitcoin.BlockTemplate, source string, detectedAt time.Time) {
	if tpl == nil {
		return
	}
	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()

	e.mu.RLock()
	prevHashChanged := e.template == nil || e.template.PreviousBlockHash != tpl.PreviousBlockHash || e.template.Height != tpl.Height
	// beta.7: the full fee-bearing template that follows an empty preview shares the preview's
	// previousblockhash, so treat it as the follow-up and broadcast it with clean=false.
	previewFollowUp := e.previewActive && strings.EqualFold(e.previewPrevHash, tpl.PreviousBlockHash) &&
		e.template != nil && e.template.Height == tpl.Height
	if previewFollowUp {
		prevHashChanged = true
	}
	midBlockRefresh := !prevHashChanged && !e.lastBroadcastAt.IsZero() &&
		time.Since(e.lastBroadcastAt) >= 45*time.Second &&
		(tpl.CoinbaseValue != e.lastTplValue || len(tpl.Transactions) != e.lastTplTxCount)
	curInfo := e.chainInfo
	e.mu.RUnlock()

	if !prevHashChanged && !midBlockRefresh {
		e.mu.Lock()
		wasCached := e.cachedTemplateActive
		e.cachedTemplateActive = false
		e.template = tpl
		e.nodeOnline = true
		e.lastErr = ""
		sv1List, sv2List := e.snapshotSessionsLocked()
		e.mu.Unlock()
		if wasCached {
			// The fresh template is on the same tip as the cached one served at startup,
			// but it carries the node's current transactions: give every session the
			// fresh job (clean=false, the cached job stays valid for the same prevhash).
			if prep, err := e.PrepareTemplate(tpl); err == nil && prep != nil {
				e.mu.Lock()
				e.prepared = prep
				e.lastTplValue = tpl.CoinbaseValue
				e.lastTplTxCount = len(tpl.Transactions)
				e.mu.Unlock()
				e.broadcastPrepared(prep, false, sv1List, sv2List)
			}
		}
		e.saveLastTemplate(tpl)
		return
	}

	prep, err := e.PrepareTemplate(tpl)
	if err != nil || prep == nil {
		return
	}
	tplReadyAt := time.Now()

	e.mu.Lock()
	e.template = tpl
	e.prepared = prep
	e.nodeOnline = true
	e.lastErr = ""
	e.lastBroadcastAt = tplReadyAt
	e.lastTplValue = tpl.CoinbaseValue
	e.lastTplTxCount = len(tpl.Transactions)
	e.cachedTemplateActive = false
	sv1List, sv2List := e.snapshotSessionsLocked()
	e.mu.Unlock()
	// Persist the restart cache only after miners have received the new job.
	defer e.saveLastTemplate(tpl)

	broadcastStart := time.Now()
	cleanJobs := prevHashChanged && !previewFollowUp
	notified := e.broadcastPrepared(prep, cleanJobs, sv1List, sv2List)
	broadcastDone := time.Now()
	if cleanJobs {
		e.recordNewBlockBroadcast(tpl.Height, broadcastDone)
	}
	if e.previewActive {
		// Any newly applied full template supersedes the preview.
		e.previewActive = false
		e.previewPrevHash = ""
	}

	if previewFollowUp {
		fullMs := roundMs(broadcastDone.Sub(detectedAt))
		if fullMs < 0 {
			fullMs = 0
		}
		e.teleMu.Lock()
		e.telemetry.LastFullTemplateMs = fullMs
		if n := len(e.telemetry.RecentSwitches); n > 0 && e.telemetry.RecentSwitches[n-1].EmptyPreview &&
			e.telemetry.RecentSwitches[n-1].Height == tpl.Height {
			e.telemetry.RecentSwitches[n-1].FullTemplateMs = fullMs
		}
		e.teleMu.Unlock()
		go e.refreshChainInfo(true)
	} else if prevHashChanged {
		detectToTpl := roundMs(tplReadyAt.Sub(detectedAt))
		if detectToTpl < 0 {
			detectToTpl = 0
		}
		bcastMs := roundMs(broadcastDone.Sub(broadcastStart))
		totalMs := roundMs(broadcastDone.Sub(detectedAt))
		if totalMs < bcastMs {
			totalMs = bcastMs
		}
		sample := SwitchSample{
			Height:             tpl.Height,
			WakeSource:         source,
			Timestamp:          broadcastDone.UTC().Unix(),
			DetectToTemplateMs: detectToTpl,
			BroadcastMs:        bcastMs,
			TotalSwitchMs:      totalMs,
			ClientsNotified:    notified,
		}
		e.recordSwitchSample(sample, 0)

		var diff float64
		if curInfo != nil {
			diff = curInfo.EffectiveDifficulty(e.Coin())
		}
		e.emit(LiveEvent{
			Type: "template",
			Payload: map[string]any{
				"height":          tpl.Height,
				"coinbase_value":  tpl.CoinbaseValue,
				"difficulty":      diff,
				"wake_source":      source,
				"total_switch_ms":  totalMs,
				"clients_notified": notified,
			},
		})
		// Refresh chain info & difficulty/halving stats asynchronously off the hot path
		go e.refreshChainInfo(true)
	} else if midBlockRefresh {
		e.teleMu.Lock()
		e.telemetry.MidBlockRefreshes++
		e.teleMu.Unlock()
	}
}

// recordSwitchSample stores one new-block switch in the rolling telemetry window.
func (e *PoolEngine) recordSwitchSample(sample SwitchSample, previewMs float64) {
	e.teleMu.Lock()
	defer e.teleMu.Unlock()
	e.telemetry.WakeSource = sample.WakeSource
	e.telemetry.LastBlockHeight = sample.Height
	e.telemetry.LastSwitchAt = sample.Timestamp
	e.telemetry.DetectToTemplateMs = sample.DetectToTemplateMs
	e.telemetry.BroadcastMs = sample.BroadcastMs
	e.telemetry.TotalSwitchMs = sample.TotalSwitchMs
	e.telemetry.ClientsNotified = sample.ClientsNotified
	if sample.EmptyPreview {
		e.telemetry.EmptyPreviewMs = previewMs
		e.telemetry.LastSwitchEmptyPreview = true
	} else {
		e.telemetry.LastSwitchEmptyPreview = false
	}
	e.telemetry.RecentSwitches = append(e.telemetry.RecentSwitches, sample)
	if len(e.telemetry.RecentSwitches) > 10 {
		e.telemetry.RecentSwitches = e.telemetry.RecentSwitches[len(e.telemetry.RecentSwitches)-10:]
	}
	var sumD, sumB, sumT float64
	for _, sw := range e.telemetry.RecentSwitches {
		sumD += sw.DetectToTemplateMs
		sumB += sw.BroadcastMs
		sumT += sw.TotalSwitchMs
	}
	n := float64(len(e.telemetry.RecentSwitches))
	e.telemetry.AvgDetectToTemplateMs = math.Round((sumD/n)*100) / 100
	e.telemetry.AvgBroadcastMs = math.Round((sumB/n)*100) / 100
	e.telemetry.AvgTotalSwitchMs = math.Round((sumT/n)*100) / 100
}

// BuildPayoutOutputsForSession computes exact coinbase outputs for a worker on a given port.
func (e *PoolEngine) BuildPayoutOutputsForSession(portSpec PortSpec, workerAddr string, tpl *bitcoin.BlockTemplate) ([]bitcoin.TxOutput, string, error) {
	return e.BuildPayoutOutputsWithSnapshot(portSpec, workerAddr, tpl, nil, false)
}

// BuildPayoutOutputsWithSnapshot computes exact coinbase outputs using an optional pre-queried Trusted Pool snapshot.
func (e *PoolEngine) BuildPayoutOutputsWithSnapshot(portSpec PortSpec, workerAddr string, tpl *bitcoin.BlockTemplate, famShares []bitcoin.MinerShareRecord, hasSnap bool) ([]bitcoin.TxOutput, string, error) {
	if !e.PortIsFamily(portSpec.Name) {
		dec, err := bitcoin.DecodeAddressForCoin(workerAddr, e.ActiveCoinCode())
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

	miners := famShares
	if !hasSnap && e.db != nil {
		switch mode {
		case "prop":
			miners, _ = e.db.GetFamilySharesPROP()
		case "pplns", "bonus": // beta.5: Trusted Pool BONUS splits the post-bonus pot by PPLNS shares
			miners, _ = e.db.GetFamilySharesPPLNS(s.FamilyPPLNSWindow)
		}
	}

	outs, err := bitcoin.ComputePayouts(tpl.CoinbaseValue, workerAddr, miners, bitcoin.PayoutConfig{
		Coin:           e.Coin(),
		Mode:           mode,
		FeePct:         s.FamilyFeePct,
		FeeAddress:     s.FamilyFeeAddress,
		FinderBonusPct: s.FamilyFinderBonus,
		DecayEnabled:   s.FamilyDecayEnabled,
		Now:            time.Now().UTC(),
	})
	return outs, mode, err
}

// PortFilterMatches reports whether portName is included in a single or comma-separated portFilter.
func PortFilterMatches(portFilter, portName string) bool {
	pf := strings.TrimSpace(portFilter)
	if pf == "" || strings.EqualFold(pf, "all") {
		return true
	}
	for _, part := range strings.Split(pf, ",") {
		p := strings.TrimSpace(part)
		if strings.EqualFold(p, "all") || p == portName {
			return true
		}
	}
	return false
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
		if !PortFilterMatches(portFilter, snap.PortName) {
			continue
		}
		out = append(out, snap)
	}
	for _, s := range e.sv2Sess {
		snap := s.snapshot(now)
		if !snap.Online {
			continue
		}
		if !PortFilterMatches(portFilter, snap.PortName) {
			continue
		}
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool {
		wi, wj := strings.ToLower(out[i].Worker), strings.ToLower(out[j].Worker)
		if wi != wj {
			return wi < wj
		}
		if out[i].PortName != out[j].PortName {
			return out[i].PortName < out[j].PortName
		}
		return out[i].ID < out[j].ID
	})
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
		btcPrice = e.cfg.CoinProfile().DefaultPriceGBP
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
		Coin:         e.ActiveCoinTicker(),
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

// idleVarDiffLoop periodically checks authorized SV1 sessions and steps down difficulty
// on miners that have submitted no shares for >= 30s (e.g. Supernova :4335 StartDiff=65536).
func (e *PoolEngine) idleVarDiffLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
			now := time.Now().UTC()
			e.mu.RLock()
			list := make([]*sv1Session, 0, len(e.sessions))
			for _, s := range e.sessions {
				list = append(list, s)
			}
			sv2List := make([]*sv2Session, 0, len(e.sv2Sess))
			for _, s := range e.sv2Sess {
				sv2List = append(sv2List, s)
			}
			e.mu.RUnlock()
			for _, s := range list {
				s.maybeIdleStepDown(now)
			}
			for _, s := range sv2List {
				s.maybeIdleStepDown(now)
			}
		}
	}
}

// Coin returns the active coin identifier ("btc" or "bch").
func (e *PoolEngine) Coin() string { return e.cfg.EffectiveCoin() }

// CoinProfile returns the active CoinProfile for this pool engine.
func (e *PoolEngine) CoinProfile() config.CoinProfile { return e.cfg.CoinProfile() }

// RPC returns the node RPC client (may be nil).
func (e *PoolEngine) RPC() *bitcoin.RPCClient { return e.rpc }

// ActiveRPC returns the active block-template & submitblock RPC client.
// In Scrypt standalone SOQ mode, this routes getblocktemplate/submitblock to Soqucoin Core.
func (e *PoolEngine) ActiveRPC() *bitcoin.RPCClient {
	if e.cfg.EffectiveCoin() == config.CoinScrypt && e.aux != nil {
		s := e.Settings()
		if s.ScryptMiningMode == "solo_standalone" && strings.ToLower(strings.TrimSpace(s.ScryptStandaloneCoin)) == "soq" {
			if cl := e.aux.ClientForCoin("soq"); cl != nil {
				return cl
			}
		}
	}
	return e.rpc
}

// ActiveCoinCode returns "soq" in Scrypt standalone SOQ mode, otherwise e.Coin().
func (e *PoolEngine) ActiveCoinCode() string {
	if e.cfg.EffectiveCoin() == config.CoinScrypt {
		s := e.Settings()
		if s.ScryptMiningMode == "solo_standalone" && strings.ToLower(strings.TrimSpace(s.ScryptStandaloneCoin)) == "soq" {
			return "soq"
		}
	}
	return e.Coin()
}

// ActiveCoinTicker returns "SOQ" in Scrypt standalone SOQ mode, otherwise CoinProfile().Ticker.
func (e *PoolEngine) ActiveCoinTicker() string {
	if e.ActiveCoinCode() == "soq" {
		return "SOQ"
	}
	return e.CoinProfile().Ticker
}

func (e *PoolEngine) Aux() *AuxManager { return e.aux }

func (e *PoolEngine) DiffHashMultiplier() float64 {
	if e.cfg.EffectiveCoin() == config.CoinScrypt {
		return 65536.0
	}
	return 4294967296.0
}

// SlowTemplateBuild records any getblocktemplate RPC call taking >= 1000 ms (ring buffer of last 20).
type SlowTemplateBuild struct {
	Timestamp  int64   `json:"ts"`
	RPCCall    string  `json:"rpc_call"`
	DurationMs float64 `json:"duration_ms"`
	Height     int64   `json:"height"`
	WakeSource string  `json:"wake_source"`
	Error      string  `json:"error,omitempty"`
}

// DisconnectRecord tracks recent miner disconnects for cross-sibling roaming detection.
type DisconnectRecord struct {
	Timestamp int64  `json:"ts"`
	RemoteIP  string `json:"remote_ip"`
	Worker    string `json:"worker"`
	PortName  string `json:"port_name"`
	Reason    string `json:"reason,omitempty"`
}

func (e *PoolEngine) recordSlowTemplateBuild(rpcCall string, durationMs float64, height int64, source string, err error) {
	rec := SlowTemplateBuild{
		Timestamp:  time.Now().UTC().Unix(),
		RPCCall:    rpcCall,
		DurationMs: durationMs,
		Height:     height,
		WakeSource: source,
	}
	if err != nil {
		rec.Error = err.Error()
	}
	e.diagMu.Lock()
	e.slowBuilds = append(e.slowBuilds, rec)
	if len(e.slowBuilds) > 20 {
		e.slowBuilds = e.slowBuilds[len(e.slowBuilds)-20:]
	}
	e.diagMu.Unlock()
}

// SlowTemplateBuilds returns up to the last 20 template builds taking >= 1000 ms (newest first).
func (e *PoolEngine) SlowTemplateBuilds() []SlowTemplateBuild {
	e.diagMu.RLock()
	defer e.diagMu.RUnlock()
	n := len(e.slowBuilds)
	out := make([]SlowTemplateBuild, n)
	for i := 0; i < n; i++ {
		out[i] = e.slowBuilds[n-1-i]
	}
	return out
}

func (e *PoolEngine) recordNewBlockBroadcast(height int64, at time.Time) {
	e.switchBlockMu.Lock()
	e.lastNewBlockHeight = height
	e.lastNewBlockAt = at
	e.switchBlockMu.Unlock()
}

func (e *PoolEngine) lastNewBlockInfo() (int64, time.Time) {
	e.switchBlockMu.RLock()
	defer e.switchBlockMu.RUnlock()
	return e.lastNewBlockHeight, e.lastNewBlockAt
}

// onAcceptedShare updates session hashes tried and records near-misses (>1% of network diff).
// NetworkDifficultyNow returns the current network difficulty for this pool's coin (0 if unknown).
func (e *PoolEngine) NetworkDifficultyNow() float64 {
	e.mu.RLock()
	info := e.chainInfo
	e.mu.RUnlock()
	if info == nil {
		return 0
	}
	return info.EffectiveDifficulty(e.Coin())
}

// onAcceptedShare updates session hashes tried and records near-misses (>1% of network diff).
// beta.23: hashes tried uses the credited (assigned/job) difficulty of the share, i.e. the
// expected work to produce one accepted share. Using the achieved share difficulty over-counted
// hashes several times over (Pareto tail of lucky shares).
func (e *PoolEngine) onAcceptedShare(worker, portName string, shareDiff, workDiff float64, recvAt time.Time) (pctOfDiff float64, isNearMiss bool) {
	if workDiff <= 0 {
		workDiff = shareDiff
	}
	if workDiff > 0 {
		e.sessionHashesMu.Lock()
		e.sessionHashes += workDiff * e.DiffHashMultiplier()
		e.sessionHashesMu.Unlock()
	}
	e.mu.RLock()
	info := e.chainInfo
	tpl := e.template
	e.mu.RUnlock()
	var netDiff float64
	if info != nil {
		netDiff = info.EffectiveDifficulty(e.Coin())
	}
	var height int64
	if tpl != nil {
		height = tpl.Height
	} else if info != nil {
		height = info.Blocks + 1
	}
	if netDiff > 0 && shareDiff > 0 {
		pctOfDiff = (shareDiff / netDiff) * 100.0
		if pctOfDiff >= 1.0 {
			isNearMiss = true
			if e.db != nil {
				_ = e.db.RecordNearMiss(recvAt.UTC().Unix(), worker, portName, shareDiff, netDiff, pctOfDiff, height)
			}
		}
	}
	return pctOfDiff, isNearMiss
}

// SessionHashes returns total hashes tried in this pool session (sum of credited share difficulty * 2^32).
func (e *PoolEngine) SessionHashes() float64 {
	e.sessionHashesMu.Lock()
	defer e.sessionHashesMu.Unlock()
	return e.sessionHashes
}

// RecordDisconnect notes a miner disconnect for cross-sibling roaming detection.
func (e *PoolEngine) RecordDisconnect(ip, worker, portName, reason string) {
	if ip == "" && worker == "" {
		return
	}
	rec := DisconnectRecord{
		Timestamp: time.Now().UTC().Unix(),
		RemoteIP:  ip,
		Worker:    worker,
		PortName:  portName,
		Reason:    reason,
	}
	e.roamMu.Lock()
	e.recentDisconnects = append(e.recentDisconnects, rec)
	if len(e.recentDisconnects) > 64 {
		e.recentDisconnects = e.recentDisconnects[len(e.recentDisconnects)-64:]
	}
	e.roamMu.Unlock()
}

// RecentDisconnects returns disconnect records newer than sinceTS.
func (e *PoolEngine) RecentDisconnects(sinceTS int64) []DisconnectRecord {
	e.roamMu.Lock()
	defer e.roamMu.Unlock()
	out := make([]DisconnectRecord, 0, len(e.recentDisconnects))
	for _, r := range e.recentDisconnects {
		if r.Timestamp >= sinceTS {
			out = append(out, r)
		}
	}
	return out
}
