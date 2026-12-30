package web

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

// FormatBTC8 formats satoshis as an exact 8-decimal BTC string (no float rounding).
func FormatBTC8(sats int64) string {
	neg := ""
	if sats < 0 {
		neg = "-"
		sats = -sats
	}
	return fmt.Sprintf("%s%d.%08d", neg, sats/100000000, sats%100000000)
}

type proofOutput struct {
	Index        int     `json:"index"`
	Address      string  `json:"address"`
	ShortAddress string  `json:"short_address"`
	Worker       string  `json:"worker"`
	Label        string  `json:"label"`
	Sats         int64   `json:"sats"`
	BTC          string  `json:"btc"`
	SharePct     float64 `json:"share_pct"`
	ScriptHex    string  `json:"script_pubkey_hex"`
	IsFee        bool    `json:"is_fee"`
}

// buildProof assembles the decoded coinbase template that the given miner would mine right now.
// forceRole: "" = use the live port role, "solo" or "family" = preview that payout mode.
func (s *Server) buildProof(address, worker, portName string, forceRole string) (map[string]any, error) {
	tpl, info, online, _ := s.engine.TemplateState()
	settings := s.engine.Settings()

	var spec stratum.PortSpec
	found := false
	for _, ps := range s.engine.PortSpecs() {
		if ps.Name == portName {
			spec = ps
			found = true
			break
		}
	}
	if !found {
		spec = stratum.PortSpec{Name: portName}
	}

	height := int64(0)
	reward := int64(0)
	witness := ""
	fees := int64(0)
	if tpl != nil {
		height = tpl.Height
		reward = tpl.CoinbaseValue
		if s.engine.Coin() != "bch" {
			witness = tpl.DefaultWitnessCommitment
		}
		for _, tx := range tpl.Transactions {
			fees += tx.Fee
		}
	} else if info != nil {
		height = info.Blocks + 1
	}
	subsidy := reward - fees
	if subsidy < 0 {
		subsidy = reward
		fees = 0
	}
	var netDiff float64
	if info != nil {
		netDiff = info.EffectiveDifficulty(s.engine.Coin())
	}

	liveRole := "solo"
	if s.engine.PortIsFamily(spec.Name) {
		liveRole = "family"
	}
	role := liveRole
	if forceRole == "solo" || forceRole == "family" {
		role = forceRole
	}

	var outputs []bitcoin.TxOutput
	mode := "solo"
	var buildErr string
	if tpl != nil && address != "" {
		if role == "solo" {
			if dec, err := bitcoin.DecodeAddressForCoin(address, s.engine.Coin()); err == nil {
				outputs = []bitcoin.TxOutput{{ValueSats: tpl.CoinbaseValue, ScriptPubKey: dec.ScriptPubKey, Address: address}}
			} else {
				buildErr = err.Error()
			}
		} else {
			famMode := settings.FamilyMode
			if famMode != "solo" && famMode != "prop" && famMode != "pplns" && famMode != "bonus" {
				famMode = "solo"
			}
			var miners []bitcoin.MinerShareRecord
			switch famMode {
			case "prop":
				miners, _ = s.db.GetFamilySharesPROP()
			case "pplns", "bonus": // beta.5: BONUS uses the same PPLNS window as PPLNS mode
				miners, _ = s.db.GetFamilySharesPPLNS(settings.FamilyPPLNSWindow)
			}
			outs, err := bitcoin.ComputePayouts(tpl.CoinbaseValue, address, miners, bitcoin.PayoutConfig{
				Coin:           s.engine.Coin(),
				Mode:           famMode,
				FeePct:         settings.FamilyFeePct,
				FeeAddress:     settings.FamilyFeeAddress,
				FinderBonusPct: settings.FamilyFinderBonus,
				DecayEnabled:   settings.FamilyDecayEnabled,
				Now:            time.Now().UTC(),
			})
			if err != nil {
				buildErr = err.Error()
			} else {
				outputs = outs
				mode = famMode
			}
		}
	}

	// Map payout addresses to known worker names (connected clients first, then family share history).
	workerByAddr := map[string][]string{}
	addWorker := func(addr, w string) {
		if addr == "" || w == "" {
			return
		}
		for _, x := range workerByAddr[addr] {
			if x == w {
				return
			}
		}
		workerByAddr[addr] = append(workerByAddr[addr], w)
	}
	for _, c := range s.engine.StratumClients() {
		addWorker(c.Address, c.Worker)
	}
	if fam, err := s.db.GetFamilySharesPROP(); err == nil {
		for _, m := range fam {
			addWorker(m.Address, m.Worker)
		}
	}

	var totalOut int64
	for _, o := range outputs {
		totalOut += o.ValueSats
	}
	list := make([]proofOutput, 0, len(outputs))
	for i, o := range outputs {
		pct := 0.0
		if totalOut > 0 {
			pct = float64(o.ValueSats) / float64(totalOut) * 100
		}
		isFee := settings.FamilyFeeAddress != "" && o.Address == settings.FamilyFeeAddress && len(outputs) > 1
		w := strings.Join(workerByAddr[o.Address], ", ")
		if o.Address == address && worker != "" {
			w = worker
			if extra := workerByAddr[o.Address]; len(extra) > 1 {
				w = strings.Join(extra, ", ")
			}
		}
		label := "Trusted Pool share"
		if len(outputs) == 1 && role == "solo" {
			label = "Preview: Solo finder (100%)"
		} else if isFee {
			label = "Pool fee"
			w = ""
		} else if o.Address == address {
			if mode == "bonus" && settings.FamilyFinderBonus > 0 {
				label = fmt.Sprintf("Preview: Block finder (%.0f%% bonus + share)", settings.FamilyFinderBonus)
			} else {
				label = "Preview: Block finder"
			}
		}
		if role == "family" && mode == "solo" && !isFee {
			label = "Preview: Trusted Pool · Solo mode finder"
		}
		shortAddr := o.Address
		if len(shortAddr) > 15 {
			shortAddr = shortAddr[:8] + "…" + shortAddr[len(shortAddr)-5:]
		}
		list = append(list, proofOutput{
			Index: i, Address: o.Address, ShortAddress: shortAddr,
			Worker: w, Label: label, Sats: o.ValueSats, BTC: FormatBTC8(o.ValueSats),
			SharePct: math.Round(pct*10000) / 10000, ScriptHex: hex.EncodeToString(o.ScriptPubKey), IsFee: isFee,
		})
	}

	// scriptSig (BIP34 height + locked tag + custom tag + extranonce placeholder)
	en2Sz := s.engine.PortExtranonce2Size(spec.Name)
	bip34 := bitcoin.EncodeBIP34Height(height)
	tagBytes, scriptLen, _, tagErr := bitcoin.CoinbaseTagBytesWithExtranonce(height, settings.CustomTag, en2Sz)
	var ss []byte
	ss = append(ss, bip34...)
	ss = append(ss, tagBytes...)
	ss = append(ss, make([]byte, bitcoin.Extranonce1Size+en2Sz)...)
	ascii := make([]rune, 0, len(ss))
	for _, b := range ss {
		if b >= 32 && b <= 126 {
			ascii = append(ascii, rune(b))
		} else {
			ascii = append(ascii, '.')
		}
	}
	var cb1, cb2, cbHex string
	if len(outputs) > 0 && tagErr == nil {
		if a, b, err := bitcoin.BuildCoinbasePartsWithExtranonce(height, settings.CustomTag, outputs, witness, en2Sz); err == nil {
			cb1, cb2 = hex.EncodeToString(a), hex.EncodeToString(b)
			assembled := bitcoin.AssembleCoinbaseForBlock(a, make([]byte, bitcoin.Extranonce1Size), make([]byte, en2Sz), b, witness != "")
			cbHex = hex.EncodeToString(assembled)
		}
	}
	fullTag := settings.LockedTag
	if strings.TrimSpace(settings.CustomTag) != "" {
		fullTag += " " + strings.TrimSpace(settings.CustomTag)
	}
	wcShort := witness
	if idx := strings.Index(witness, "aa21a9ed"); idx >= 0 {
		wcShort = witness[idx:]
		if len(wcShort) > 16 {
			wcShort = wcShort[:8] + "…" + wcShort[len(wcShort)-8:]
		}
	}

	return map[string]any{
		"node_online":            online,
		"template_available":     tpl != nil,
		"height":                 height,
		"network_difficulty":     netDiff,
		"port_name":              spec.Name,
		"port":                   spec.Port,
		"live_port_role":         liveRole,
		"preview_role":           role,
		"pool_mode":              mode,
		"family_mode_setting":    settings.FamilyMode,
		"family_fee_pct":         settings.FamilyFeePct,
		"family_finder_bonus":    settings.FamilyFinderBonus,
		"finder_address":         address,
		"finder_short_address":   bitcoin.ShortenAddress(address),
		"finder_worker":          worker,
		"signature_text":         fullTag,
		"script_sig_ascii":       string(ascii),
		"script_sig_hex":         hex.EncodeToString(ss),
		"script_sig_bytes":       scriptLen,
		"reward_sats":            reward,
		"reward_btc":             FormatBTC8(reward),
		"subsidy_sats":           subsidy,
		"subsidy_btc":            FormatBTC8(subsidy),
		"fees_sats":              fees,
		"fees_btc":               FormatBTC8(fees),
		"outputs":                list,
		"output_count":           len(list),
		"total_output_sats":      totalOut,
		"total_output_btc":       FormatBTC8(totalOut),
		"outputs_match_reward":   tpl != nil && len(outputs) > 0 && totalOut == reward,
		"has_witness_commitment": witness != "",
		"witness_commitment":     witness,
		"witness_commitment_tag": wcShort,
		"coinb1_hex":             cb1,
		"coinb2_hex":             cb2,
		"coinbase_hex":           cbHex,
		"build_error":            buildErr,
		"generated_at":           time.Now().UTC().Unix(),
	}, nil
}

// handleCoinbaseProof powers the Coinbase tab: live payout proof + inspector selection.
// Query: session=<client id> | port=<PortName>&address=<addr> ; preview=solo|family|live
func (s *Server) handleCoinbaseProof(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	preview := strings.ToLower(q.Get("preview"))
	if preview == "live" {
		preview = ""
	}
	clients := s.engine.StratumClients()

	address, worker, portName, sessionID := "", "", "", q.Get("session")
	if sessionID != "" {
		if sl, ok := s.engine.FindSession(sessionID); ok {
			address, worker, portName = sl.Address, sl.Worker, sl.PortName
		} else {
			sessionID = ""
		}
	}
	if address == "" {
		portName = q.Get("port")
		address = strings.TrimSpace(q.Get("address"))
		if address != "" {
			if _, err := bitcoin.DecodeAddressForCoin(address, s.engine.Coin()); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid preview address"})
				return
			}
		}
	}
	// Default selection: first authorised client matching the requested preview role, else first client.
	if address == "" {
		pick := func(role string) bool {
			for _, c := range clients {
				if !c.Authorized || c.Address == "" {
					continue
				}
				if role == "" || c.PortRole == role {
					address, worker, portName, sessionID = c.Address, c.Worker, c.PortName, c.ID
					return true
				}
			}
			return false
		}
		if preview == "family" {
			_ = pick("family")
		}
		if address == "" && preview == "solo" {
			_ = pick("solo")
		}
		if address == "" {
			_ = pick("")
		}
	}
	if address == "" {
		st := s.engine.Settings()
		address = st.DonationAddress
		if address == "" {
			address = s.previewFallbackAddress()
		}
		worker = "preview"
	}
	if portName == "" {
		if preview == "family" {
			portName = "Family"
		} else {
			portName = "Orbit"
		}
	}

	proof, err := s.buildProof(address, worker, portName, preview)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	proof["session_id"] = sessionID

	// Side-by-side Solo vs Family previews for the same finder.
	soloPrev, _ := s.buildProof(address, worker, portName, "solo")
	famPrev, _ := s.buildProof(address, worker, portName, "family")

	proof["solo_preview"] = map[string]any{"outputs": soloPrev["outputs"], "pool_mode": soloPrev["pool_mode"], "total_output_btc": soloPrev["total_output_btc"]}
	proof["family_preview"] = map[string]any{"outputs": famPrev["outputs"], "pool_mode": famPrev["pool_mode"], "total_output_btc": famPrev["total_output_btc"]}
	proof["clients"] = clients
	proof["port_roles"] = s.engine.PortRoleList()
	proof["privacy_locked"] = s.db.IsPrivacyLocked()
	proof["switch_telemetry"] = s.engine.SwitchTelemetry()
	proof["reject_reasons"] = s.db.GetRejectBreakdown("all")
	writeJSON(w, http.StatusOK, proof)
}

func (s *Server) handleClients(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"clients":        s.engine.StratumClients(),
		"port_roles":     s.engine.PortRoleList(),
		"privacy_locked": s.db.IsPrivacyLocked(),
		"server_time":    time.Now().UTC().Unix(),
	})
}

func (s *Server) handleClientKick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID       string `json:"id"`
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ID == "" {
		req.ID = r.URL.Query().Get("id")
	}
	if s.db.IsPrivacyLocked() {
		pw := r.Header.Get("X-Privacy-Password")
		if pw == "" {
			pw = req.Password
		}
		if pw == "" || !s.db.VerifyPrivacyPassword(pw) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "locked": true, "error": "password lock is enabled: enter the pool password to kick a client"})
			return
		}
	}
	c, err := s.engine.KickClient(req.ID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "kicked": c})
}
