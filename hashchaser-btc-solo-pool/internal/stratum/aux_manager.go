package stratum

import (
	"context"
	"encoding/hex"
	"fmt"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

// AuxCoinStatus represents live status for one Scrypt coin (parent LTC or aux coin).
type AuxCoinStatus struct {
	Spec           bitcoin.ScryptCoinSpec `json:"spec"`
	State          string                 `json:"state"` // "active", "paused", "disabled"
	PayoutAddress  string                 `json:"payout_address"`
	AddressValid   bool                   `json:"address_valid"`
	Connected      bool                   `json:"connected"`
	Synced         bool                   `json:"synced"`
	SyncProgress   float64                `json:"sync_progress"`
	Height         int64                  `json:"height"`
	Difficulty     float64                `json:"difficulty"`
	CurrentAuxHash string                 `json:"current_aux_hash,omitempty"`
	BlocksFound    int64                  `json:"blocks_found"`
	LastError      string                 `json:"last_error,omitempty"`
	LastPollAt     int64                  `json:"last_poll_at,omitempty"`
	DataKept       bool                   `json:"data_kept"`
}

// AuxManager coordinates AuxPoW merged mining across all active Scrypt aux nodes,
// enforces valid per-coin payout addresses before mining, and writes COMPOSE_PROFILES
// for Umbrel opt-in coin container lifecycle management.
type AuxManager struct {
	engine *PoolEngine

	mu       sync.RWMutex
	clients  map[string]*bitcoin.RPCClient
	works    map[string]*bitcoin.AuxBlockTemplate
	tree     *bitcoin.AuxMerkleTree
	statuses map[string]*AuxCoinStatus
	stopCh   chan struct{}
	stopped  bool
}

func NewAuxManager(engine *PoolEngine) *AuxManager {
	m := &AuxManager{
		engine:   engine,
		clients:  make(map[string]*bitcoin.RPCClient),
		works:    make(map[string]*bitcoin.AuxBlockTemplate),
		statuses: make(map[string]*AuxCoinStatus),
		stopCh:   make(chan struct{}),
	}
	settings := engine.Settings()
	for _, spec := range bitcoin.AllScryptCoins() {
		state := "disabled"
		if spec.DefaultEnabled {
			state = "active"
		}
		if settings.ScryptCoinStates != nil {
			if st, ok := settings.ScryptCoinStates[spec.Code]; ok && st != "" {
				state = st
			}
		}
		if spec.Required && settings.ScryptMiningMode != "solo_standalone" {
			state = "active"
		}
		payout := ""
		if settings.ScryptPayoutAddresses != nil {
			payout = strings.TrimSpace(settings.ScryptPayoutAddresses[spec.Code])
		}
		addrValid := false
		if payout != "" {
			if _, err := bitcoin.ValidateScryptCoinAddress(spec.Code, payout); err == nil {
				addrValid = true
			}
		}
		m.statuses[spec.Code] = &AuxCoinStatus{
			Spec:          spec,
			State:         state,
			PayoutAddress: payout,
			AddressValid:  addrValid,
			DataKept:      state == "active" || state == "paused",
		}
		if spec.Role == "aux" {
			if nc, ok := engine.cfg.AuxNodes[spec.Code]; ok && nc.Host != "" && nc.Port > 0 {
				cl := bitcoin.NewRPCClient(nc.Host, nc.Port, nc.User, nc.Pass)
				if spec.Code == "soq" {
					cl.SetCoin("soq")
				}
				m.clients[spec.Code] = cl
			}
		}
	}
	m.writeProfilesLocked()
	return m
}

// RegisterAuxRPC allows tests (regtest & standalone SOQ tests) to inject an aux node RPC client directly.
func (m *AuxManager) RegisterAuxRPC(coin string, client *bitcoin.RPCClient, payoutAddr string) {
	c := strings.ToLower(strings.TrimSpace(coin))
	if c == "soq" && client != nil {
		client.SetCoin("soq")
	}
	m.mu.Lock()
	m.clients[c] = client
	if st, ok := m.statuses[c]; ok {
		st.State = "active"
		st.DataKept = true
		if payoutAddr != "" {
			st.PayoutAddress = strings.TrimSpace(payoutAddr)
			_, err := bitcoin.ValidateScryptCoinAddress(c, st.PayoutAddress)
			st.AddressValid = err == nil
		}
	}
	m.mu.Unlock()
}

// ClientForCoin returns the configured RPCClient for an aux coin (used by standalone SOQ getblocktemplate mode).
func (m *AuxManager) ClientForCoin(code string) *bitcoin.RPCClient {
	if m == nil {
		return nil
	}
	c := strings.ToLower(strings.TrimSpace(code))
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.clients[c]
}

// PayoutAddressForCoin returns the validated payout address for a coin, or "" if missing/invalid.
func (m *AuxManager) PayoutAddressForCoin(code string) string {
	if m == nil {
		return ""
	}
	c := strings.ToLower(strings.TrimSpace(code))
	m.mu.RLock()
	defer m.mu.RUnlock()
	if st, ok := m.statuses[c]; ok && st.AddressValid {
		return st.PayoutAddress
	}
	return ""
}

// ActiveComposeProfiles returns the sorted list of opt-in Docker Compose profiles (soq, pep, bells, jkc)
// that are currently active. LTC and DOGE are default services and not profile-gated.
func (m *AuxManager) ActiveComposeProfiles() []string {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeComposeProfilesLocked()
}

func (m *AuxManager) activeComposeProfilesLocked() []string {
	var profs []string
	for _, code := range []string{"soq", "pep", "bells", "jkc"} {
		if st, ok := m.statuses[code]; ok && st.State == "active" {
			profs = append(profs, code)
		}
	}
	sort.Strings(profs)
	return profs
}

func (m *AuxManager) writeProfilesLocked() {
	if m.engine == nil || m.engine.cfg.DataDir == "" {
		return
	}
	profs := m.activeComposeProfilesLocked()
	content := "# Auto-generated by hcukPOOL Scrypt; sourced by exports.sh on Umbrel app start\nCOMPOSE_PROFILES=" + strings.Join(profs, ",") + "\n"
	p := filepath.Join(m.engine.cfg.DataDir, "scrypt-profiles.env")
	_ = os.MkdirAll(m.engine.cfg.DataDir, 0755)
	_ = os.WriteFile(p, []byte(content), 0644)
}

func (m *AuxManager) recordPendingDeleteLocked(code string) {
	if m.engine == nil || m.engine.cfg.DataDir == "" {
		return
	}
	// Only allow known opt-in / aux coin codes
	allowed := map[string]bool{"doge": true, "soq": true, "pep": true, "bells": true, "jkc": true}
	if !allowed[code] {
		return
	}
	p := filepath.Join(m.engine.cfg.DataDir, "scrypt-pending-delete.list")
	existing, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSpace(string(existing)), "\n")
	seen := map[string]bool{}
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	if !seen[code] {
		out = append(out, code)
	}
	_ = os.WriteFile(p, []byte(strings.Join(out, "\n")+"\n"), 0644)
}

func (m *AuxManager) clearPendingDeleteLocked(code string) {
	if m.engine == nil || m.engine.cfg.DataDir == "" {
		return
	}
	p := filepath.Join(m.engine.cfg.DataDir, "scrypt-pending-delete.list")
	existing, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var out []string
	for _, l := range strings.Split(string(existing), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && l != code {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		_ = os.Remove(p)
		return
	}
	_ = os.WriteFile(p, []byte(strings.Join(out, "\n")+"\n"), 0644)
}

func (m *AuxManager) Start() {
	m.PollOnce(context.Background())
	go func() {
		ticker := time.NewTicker(8 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-m.stopCh:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				m.PollOnce(ctx)
				cancel()
			}
		}
	}()
}

func (m *AuxManager) Stop() {
	m.mu.Lock()
	if !m.stopped {
		m.stopped = true
		close(m.stopCh)
	}
	m.mu.Unlock()
}

// RefreshFromSettings syncs coin states and payout addresses after Settings update.
func (m *AuxManager) RefreshFromSettings(s config.PoolSettings) {
	m.mu.Lock()
	for code, st := range m.statuses {
		if s.ScryptCoinStates != nil {
			if v, ok := s.ScryptCoinStates[code]; ok && v != "" {
				st.State = v
				if v == "active" || v == "paused" {
					st.DataKept = true
				}
			}
		}
		if st.Spec.Required && s.ScryptMiningMode != "solo_standalone" {
			st.State = "active"
		}
		if s.ScryptPayoutAddresses != nil {
			if addr, ok := s.ScryptPayoutAddresses[code]; ok {
				st.PayoutAddress = strings.TrimSpace(addr)
			}
		}
		if st.PayoutAddress != "" {
			_, err := bitcoin.ValidateScryptCoinAddress(code, st.PayoutAddress)
			st.AddressValid = err == nil
		} else {
			st.AddressValid = false
		}
		if st.State != "active" || !st.AddressValid {
			delete(m.works, code)
		}
	}
	m.writeProfilesLocked()
	m.rebuildTreeLocked()
	m.mu.Unlock()
}

// PollOnce queries every active aux node WITH a valid payout address for fresh AuxPoW work
// and rebuilds the aux merkle tree. Coins without a valid payout address NEVER mine.
func (m *AuxManager) PollOnce(ctx context.Context) {
	settings := m.engine.Settings()
	mode := settings.ScryptMiningMode
	if mode == "" {
		mode = "merged"
	}

	m.mu.RLock()
	type task struct {
		code      string
		client    *bitcoin.RPCClient
		payout    string
		addrValid bool
	}
	var tasks []task
	for code, st := range m.statuses {
		if st.Spec.Role != "aux" || st.State != "active" {
			continue
		}
		cl := m.clients[code]
		if cl == nil {
			continue
		}
		tasks = append(tasks, task{code: code, client: cl, payout: st.PayoutAddress, addrValid: st.AddressValid})
	}
	m.mu.RUnlock()

	if mode == "solo_ltc" || mode == "solo_standalone" {
		m.mu.Lock()
		m.tree = nil
		m.mu.Unlock()
		return
	}

	changed := false
	for _, t := range tasks {
		// Rule: A coin MUST NOT mine until it has a valid per-coin payout address!
		if !t.addrValid || strings.TrimSpace(t.payout) == "" {
			m.mu.Lock()
			st := m.statuses[t.code]
			st.LastError = "payout address required before mining"
			if _, had := m.works[t.code]; had {
				delete(m.works, t.code)
				changed = true
			}
			m.mu.Unlock()
			continue
		}

		info, ierr := t.client.GetBlockchainInfo(ctx)
		var work *bitcoin.AuxBlockTemplate
		var werr error
		if ierr == nil {
			work, werr = t.client.CreateAuxBlock(ctx, t.code, t.payout)
			if werr != nil {
				// Fallback to getauxblock only if node wallet is configured and payout address was already validated
				work, werr = t.client.GetAuxBlock(ctx, t.code)
			}
		}

		m.mu.Lock()
		st := m.statuses[t.code]
		st.LastPollAt = time.Now().UTC().Unix()
		if ierr != nil {
			st.Connected = false
			st.Synced = false
			st.LastError = ierr.Error()
			delete(m.works, t.code)
		} else {
			st.Connected = true
			st.Height = info.Blocks
			st.Difficulty = info.Difficulty
			st.SyncProgress = info.VerificationProgress
			st.Synced = !info.InitialBlockDownload && info.VerificationProgress >= 0.999
			if werr != nil {
				st.LastError = werr.Error()
				delete(m.works, t.code)
			} else {
				st.LastError = ""
				if prev := m.works[t.code]; prev == nil || prev.HashHex != work.HashHex {
					changed = true
				}
				m.works[t.code] = work
				st.CurrentAuxHash = work.HashHex
			}
		}
		m.mu.Unlock()
	}

	m.mu.Lock()
	m.rebuildTreeLocked()
	m.mu.Unlock()
	if changed {
		go m.engine.RefreshTemplateWithSource("aux_work", time.Now())
	}
}

func (m *AuxManager) rebuildTreeLocked() {
	settings := m.engine.Settings()
	if settings.ScryptMiningMode == "solo_ltc" || settings.ScryptMiningMode == "solo_standalone" {
		m.tree = nil
		return
	}
	var list []bitcoin.AuxBlockTemplate
	for _, spec := range bitcoin.AllScryptCoins() {
		if spec.Role != "aux" {
			continue
		}
		st := m.statuses[spec.Code]
		if st == nil || st.State != "active" || !st.AddressValid {
			continue
		}
		if w, ok := m.works[spec.Code]; ok && w != nil {
			list = append(list, *w)
		}
	}
	if len(list) == 0 {
		m.tree = nil
		return
	}
	tree, err := bitcoin.BuildAuxMerkleTree(list)
	if err != nil {
		log.Printf("[aux] build merkle tree error: %v", err)
		m.tree = nil
		return
	}
	m.tree = tree
}

// ActiveAuxTree returns the current collision-free AuxMerkleTree (nil if in solo mode or no active valid aux works).
func (m *AuxManager) ActiveAuxTree() *bitcoin.AuxMerkleTree {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tree
}

// SubmitAuxMatches checks a Scrypt PoW hash against every aux chain in the job's AuxMerkleTree,
// builds the CAuxPow proof, submits via submitauxblock, and logs/persists any accepted aux block.
func (m *AuxManager) SubmitAuxMatches(
	tree *bitcoin.AuxMerkleTree,
	powHashBig *big.Int,
	cbNonWit []byte,
	parentHeader [80]byte,
	parentMerkleBranch [][32]byte,
	worker string,
	portName string,
) []string {
	if m == nil || tree == nil || len(tree.Works) == 0 {
		return nil
	}
	var accepted []string
	for _, w := range tree.Works {
		if w.Target == nil || powHashBig.Cmp(w.Target) > 0 {
			continue
		}
		slot := tree.Slots[w.ChainID]
		branch := tree.Branches[w.ChainID]
		auxHex := bitcoin.BuildAuxPowHex(cbNonWit, parentHeader, parentMerkleBranch, branch, slot)

		m.mu.RLock()
		cl := m.clients[w.Coin]
		st := m.statuses[w.Coin]
		payout := ""
		if st != nil {
			payout = st.PayoutAddress
		}
		m.mu.RUnlock()
		if cl == nil {
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		ok, err := cl.SubmitAuxBlock(ctx, w.HashHex, auxHex)
		cancel()
		if err != nil {
			log.Printf("[aux:%s] submitauxblock error (height %d, hash %s): %v", w.Coin, w.Height, w.HashHex, err)
			continue
		}
		if !ok {
			log.Printf("[aux:%s] submitauxblock REJECTED (height %d, hash %s)", w.Coin, w.Height, w.HashHex)
			continue
		}

		ticker := strings.ToUpper(w.Coin)
		log.Printf("[aux:%s] *** MERGED AUX BLOCK ACCEPTED! Height=%d Hash=%s Worker=%s ***", ticker, w.Height, w.HashHex, worker)
		accepted = append(accepted, ticker)

		m.mu.Lock()
		if st := m.statuses[w.Coin]; st != nil {
			st.BlocksFound++
		}
		m.mu.Unlock()

		if m.engine != nil && m.engine.db != nil {
			cbTxid := bitcoin.DoubleSHA256(cbNonWit)
			_ = m.engine.db.RecordBlock(storage.BlockRecord{
				FoundAt:      time.Now().UTC().Unix(),
				Coin:         ticker,
				Height:       w.Height,
				BlockHash:    w.HashHex,
				CoinbaseTxID: hex.EncodeToString(bitcoin.ReverseBytes(cbTxid[:])),
				PayoutWallet: payout,
				FinderWorker: worker,
				PortName:     portName,
				PoolMode:     "merged-aux",
				SubsidySats:  w.CoinbaseVal,
				OutputsJSON:  "[]",
			})
		}
	}
	if len(accepted) > 0 {
		go m.PollOnce(context.Background())
	}
	return accepted
}

// CoinStatuses returns live status snapshots for all 6 Scrypt coins (including parent LTC).
func (m *AuxManager) CoinStatuses() []AuxCoinStatus {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, chain, online, _ := m.engine.TemplateState()
	if ltcSt, ok := m.statuses["ltc"]; ok {
		ltcSt.Connected = online
		if chain != nil {
			ltcSt.Synced = online && !chain.InitialBlockDownload && chain.VerificationProgress >= 0.999
			ltcSt.SyncProgress = chain.VerificationProgress
			ltcSt.Height = chain.Blocks
			ltcSt.Difficulty = chain.Difficulty
		}
		ltcSt.LastPollAt = time.Now().UTC().Unix()
	}

	out := make([]AuxCoinStatus, 0, len(m.statuses))
	for _, spec := range bitcoin.AllScryptCoins() {
		if st, ok := m.statuses[spec.Code]; ok {
			cp := *st
			out = append(out, cp)
		}
	}
	return out
}

// ApplyCoinAction handles enabling, pausing (keeping data), or deleting (removing data) a coin.
// Enabling a coin REQUIRES a valid payout address (either already saved or provided via payoutAddr).
func (m *AuxManager) ApplyCoinAction(code, action, payoutAddr string) error {
	c := strings.ToLower(strings.TrimSpace(code))
	spec, ok := bitcoin.ScryptCoinByCode(c)
	if !ok {
		return fmt.Errorf("unknown Scrypt coin %q", code)
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if spec.Required && act != "enable" && act != "active" {
		return fmt.Errorf("%s is the required parent chain in merged mode", spec.Ticker)
	}

	s := m.engine.Settings()
	if s.ScryptCoinStates == nil {
		s.ScryptCoinStates = map[string]string{}
	}
	if s.ScryptPayoutAddresses == nil {
		s.ScryptPayoutAddresses = map[string]string{}
	}

	m.mu.Lock()
	st := m.statuses[c]
	switch act {
	case "enable", "active":
		addr := strings.TrimSpace(payoutAddr)
		if addr == "" {
			addr = strings.TrimSpace(st.PayoutAddress)
		}
		if addr == "" {
			m.mu.Unlock()
			return fmt.Errorf("%s (%s) requires a valid payout address before enabling", spec.Name, spec.Ticker)
		}
		if _, err := bitcoin.ValidateScryptCoinAddress(c, addr); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("invalid %s payout address: %w", spec.Ticker, err)
		}
		st.PayoutAddress = addr
		st.AddressValid = true
		st.State = "active"
		st.DataKept = true
		st.LastError = ""
		s.ScryptPayoutAddresses[c] = addr
		s.ScryptCoinStates[c] = "active"
		m.clearPendingDeleteLocked(c)
	case "pause":
		st.State = "paused"
		st.DataKept = true
		s.ScryptCoinStates[c] = "paused"
		delete(m.works, c)
	case "delete", "disable":
		st.State = "disabled"
		st.DataKept = false
		s.ScryptCoinStates[c] = "disabled"
		delete(m.works, c)
		m.recordPendingDeleteLocked(c)
	default:
		m.mu.Unlock()
		return fmt.Errorf("unsupported action %q (use enable, pause, or delete)", action)
	}
	m.writeProfilesLocked()
	m.rebuildTreeLocked()
	m.mu.Unlock()

	return m.engine.ApplySettings(s)
}
