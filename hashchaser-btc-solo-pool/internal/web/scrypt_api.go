package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

func (s *Server) scryptPrivacyUnlocked(r *http.Request) bool {
	if !s.db.IsPrivacyLocked() {
		return true
	}
	pw := r.Header.Get("X-Privacy-Password")
	if pw == "" {
		pw = r.URL.Query().Get("password")
	}
	return s.db.VerifyPrivacyPassword(pw)
}

func validScryptTheme(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "focused_coin", "silver_graphite", "midnight_gold", "parent_chain":
		return strings.ToLower(strings.TrimSpace(t))
	default:
		return "parent_chain"
	}
}

func validScryptMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "merged", "solo_ltc", "solo_standalone":
		return strings.ToLower(strings.TrimSpace(m))
	default:
		return "merged"
	}
}

func (s *Server) handleScryptCoins(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		set := s.engine.Settings()
		var statuses any = []any{}
		var profiles []string
		if aux := s.engine.Aux(); aux != nil {
			statuses = aux.CoinStatuses()
			profiles = aux.ActiveComposeProfiles()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"coins":            statuses,
			"mining_mode":      validScryptMode(set.ScryptMiningMode),
			"standalone_coin":  set.ScryptStandaloneCoin,
			"setup_complete":   set.ScryptSetupComplete,
			"theme":            validScryptTheme(set.ScryptTheme),
			"focus_coin":       set.ScryptFocusCoin,
			"compose_profiles": profiles,
		})
		return
	}

	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		MiningMode      string            `json:"mining_mode"`
		StandaloneCoin  string            `json:"standalone_coin"`
		SetupComplete   *bool             `json:"setup_complete"`
		CoinStates      map[string]string `json:"coin_states"`
		PayoutAddresses map[string]string `json:"payout_addresses"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	set := s.engine.Settings()
	if set.ScryptCoinStates == nil {
		set.ScryptCoinStates = map[string]string{}
	}
	if set.ScryptPayoutAddresses == nil {
		set.ScryptPayoutAddresses = map[string]string{}
	}

	prevProfiles := ""
	if aux := s.engine.Aux(); aux != nil {
		prevProfiles = strings.Join(aux.ActiveComposeProfiles(), ",")
	}

	if req.MiningMode != "" {
		mode := validScryptMode(req.MiningMode)
		if mode == "solo_standalone" {
			target := strings.ToLower(strings.TrimSpace(req.StandaloneCoin))
			if target == "" {
				target = "ltc"
			}
			spec, ok := bitcoin.ScryptCoinByCode(target)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("unknown standalone coin %q", target)})
				return
			}
			if !spec.AllowStandalone {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": fmt.Sprintf("%s (%s) requires AuxPoW on mainnet and cannot be mined standalone; use Merged mode with LTC instead", spec.Name, spec.Ticker),
				})
				return
			}
			set.ScryptStandaloneCoin = target
		}
		set.ScryptMiningMode = mode
	}

	// Validate every non-empty payout address per chain
	for code, rawAddr := range req.PayoutAddresses {
		c := strings.ToLower(strings.TrimSpace(code))
		if _, ok := bitcoin.ScryptCoinByCode(c); !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("unknown coin %q", code)})
			return
		}
		addr := strings.TrimSpace(rawAddr)
		if addr != "" {
			if _, err := bitcoin.ValidateScryptCoinAddress(c, addr); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": fmt.Sprintf("invalid %s payout address: %v", strings.ToUpper(c), err),
					"coin":  c,
				})
				return
			}
		}
		set.ScryptPayoutAddresses[c] = addr
	}

	for code, st := range req.CoinStates {
		c := strings.ToLower(strings.TrimSpace(code))
		spec, ok := bitcoin.ScryptCoinByCode(c)
		if !ok {
			continue
		}
		st = strings.ToLower(strings.TrimSpace(st))
		if st != "active" && st != "paused" && st != "disabled" {
			continue
		}
		if spec.Required && set.ScryptMiningMode != "solo_standalone" {
			st = "active"
		}
		set.ScryptCoinStates[c] = st
	}

	// Stage 2 rule: Every active/ticked coin MUST have a valid payout address before it can mine!
	var missing []string
	for _, spec := range bitcoin.AllScryptCoins() {
		st := set.ScryptCoinStates[spec.Code]
		if st == "active" {
			addr := strings.TrimSpace(set.ScryptPayoutAddresses[spec.Code])
			if addr == "" {
				missing = append(missing, spec.Ticker)
			} else if _, err := bitcoin.ValidateScryptCoinAddress(spec.Code, addr); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": fmt.Sprintf("invalid %s payout address: %v", spec.Ticker, err),
					"coin":  spec.Code,
				})
				return
			}
		}
	}
	if len(missing) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":         fmt.Sprintf("payout address required for active coin(s): %s", strings.Join(missing, ", ")),
			"missing_coins": missing,
		})
		return
	}

	if req.SetupComplete != nil {
		set.ScryptSetupComplete = *req.SetupComplete
	}

	if err := s.engine.ApplySettings(set); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	var statuses any = []any{}
	var newProfiles []string
	if aux := s.engine.Aux(); aux != nil {
		statuses = aux.CoinStatuses()
		newProfiles = aux.ActiveComposeProfiles()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"coins":            statuses,
		"mining_mode":      set.ScryptMiningMode,
		"standalone_coin":  set.ScryptStandaloneCoin,
		"setup_complete":   set.ScryptSetupComplete,
		"compose_profiles": newProfiles,
		"restart_required": strings.Join(newProfiles, ",") != prevProfiles,
	})
}

func (s *Server) handleScryptCoinAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Coin          string `json:"coin"`
		Action        string `json:"action"` // "enable" | "pause" | "delete"
		PayoutAddress string `json:"payout_address,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	aux := s.engine.Aux()
	if aux == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Scrypt AuxManager is not active on this pool"})
		return
	}
	prevProfiles := strings.Join(aux.ActiveComposeProfiles(), ",")
	if err := aux.ApplyCoinAction(req.Coin, req.Action, req.PayoutAddress); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	newProfiles := aux.ActiveComposeProfiles()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"coins":            aux.CoinStatuses(),
		"compose_profiles": newProfiles,
		"restart_required": strings.Join(newProfiles, ",") != prevProfiles || strings.ToLower(req.Action) == "delete",
	})
}

func (s *Server) handleScryptTheme(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		set := s.engine.Settings()
		writeJSON(w, http.StatusOK, map[string]any{
			"theme":      validScryptTheme(set.ScryptTheme),
			"focus_coin": set.ScryptFocusCoin,
		})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Theme     string `json:"theme"`
		FocusCoin string `json:"focus_coin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	set := s.engine.Settings()
	if req.Theme != "" {
		set.ScryptTheme = validScryptTheme(req.Theme)
	}
	if req.FocusCoin != "" {
		if _, ok := bitcoin.ScryptCoinByCode(req.FocusCoin); ok {
			set.ScryptFocusCoin = strings.ToLower(strings.TrimSpace(req.FocusCoin))
		}
	}
	if err := s.engine.ApplySettings(set); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"theme":      set.ScryptTheme,
		"focus_coin": set.ScryptFocusCoin,
	})
}

func (s *Server) handleScryptWallet(w http.ResponseWriter, r *http.Request) {
	if !s.scryptPrivacyUnlocked(r) {
		writeJSON(w, http.StatusOK, map[string]any{
			"locked": true,
			"coins":  []any{},
		})
		return
	}
	set := s.engine.Settings()
	addrs := set.ScryptPayoutAddresses
	if addrs == nil {
		addrs = map[string]string{}
	}
	balances, anyOutage := s.scryptWallet.Snapshot(addrs)
	writeJSON(w, http.StatusOK, map[string]any{
		"locked":           false,
		"coins":            balances,
		"outage":           anyOutage,
		"outage_note":      "Scrypt Explorer is temporarily unreachable (server migration or outage). Showing last cached balances; polling will resume automatically with backoff.",
		"privacy_note":     "Read-only lookup via explorer.scryptwallet.io. Scrypt Explorer sees the payout addresses queried and this node's IP address. This pool never connects to your wallet or holds private keys.",
		"wallet_url":       "https://wallet.scryptwallet.io/",
		"explorer_api_url": s.scryptWallet.baseURL + "/api/address/:symbol/:address",
		"poll_interval":    "~5 min (with jitter & backoff)",
	})
}

func (s *Server) handleScryptWalletRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !s.scryptPrivacyUnlocked(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"locked": true, "error": "privacy lock enabled"})
		return
	}
	s.scryptWallet.mu.Lock()
	if time.Since(s.scryptWallet.lastManualAt) < 30*time.Second {
		s.scryptWallet.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "please wait 30 seconds between manual refreshes"})
		return
	}
	s.scryptWallet.lastManualAt = time.Now().UTC()
	s.scryptWallet.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.scryptWallet.PollAll(ctx, s.engine.Settings().ScryptPayoutAddresses, true)
	s.handleScryptWallet(w, r)
}

func (s *Server) handleScryptBlocks(w http.ResponseWriter, r *http.Request) {
	if !s.scryptPrivacyUnlocked(r) {
		writeJSON(w, http.StatusOK, map[string]any{
			"locked": true,
			"blocks": []any{},
		})
		return
	}
	blocks := s.db.ListBlocks(0, 0)
	byCoin := map[string]int{}
	for _, b := range blocks {
		byCoin[strings.ToUpper(b.Coin)]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"locked":  false,
		"blocks":  blocks,
		"by_coin": byCoin,
		"coin":    config.CoinScrypt,
	})
}
