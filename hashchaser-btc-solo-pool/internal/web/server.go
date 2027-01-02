package web

import (
	"context"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/lan"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

//go:embed static/*
var staticFS embed.FS

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type Server struct {
	mempoolMu sync.Mutex
	syncMu        sync.Mutex
	syncStartAt   time.Time
	syncStartProg float64
	mempoolAt time.Time
	mempoolV  map[string]any

	siblingCache siblingCache
	siblingSummaryCache siblingSummaryCache
	powerTracker        *powerTracker
	sysHealth           *systemHealthCollector
	roaming             roamingTracker
	cfg     config.Config
	db      *storage.DB
	engine  *stratum.PoolEngine
	scanner *lan.Scanner
	srv     *http.Server
	cydSrv  *http.Server
	cydHist      *cydHistoryTracker
	scryptWallet *scryptWalletTracker
}

func NewServer(cfg config.Config, db *storage.DB, engine *stratum.PoolEngine, scanner *lan.Scanner) *Server {
	s := &Server{cfg: cfg, db: db, engine: engine, scanner: scanner, powerTracker: newPowerTracker(), sysHealth: newSystemHealthCollector(cfg.DataDir), cydHist: newCydHistoryTracker(), scryptWallet: newScryptWalletTracker("")}
	mux := http.NewServeMux()

	// REST API
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/cyd-summary", s.handleCydSummary)
	mux.HandleFunc("/api/system-health", s.handleSystemHealth)
	mux.HandleFunc("/api/digidollar", s.handleDigiDollar)
	mux.HandleFunc("/api/scrypt/coins", s.handleScryptCoins)
	mux.HandleFunc("/api/scrypt/coins/action", s.handleScryptCoinAction)
	mux.HandleFunc("/api/scrypt/theme", s.handleScryptTheme)
	mux.HandleFunc("/api/scrypt/wallet", s.handleScryptWallet)
	mux.HandleFunc("/api/scrypt/wallet/refresh", s.handleScryptWalletRefresh)
	mux.HandleFunc("/api/scrypt/blocks", s.handleScryptBlocks)
	mux.HandleFunc("/api/dashboard", s.handleDashboard)
	mux.HandleFunc("/api/best-shares", s.handleBestShares)
	mux.HandleFunc("/api/heatmap", s.handleHeatmap)
	mux.HandleFunc("/api/blocks", s.handleBlocks)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/settings/reset-share-health", s.handleResetShareHealth)
	mux.HandleFunc("/api/lan/scan", s.handleLanScan)
	mux.HandleFunc("/api/sibling/summary", s.handleSiblingSummary)
	mux.HandleFunc("/api/sibling/telemetry", s.handleSiblingTelemetry)
	mux.HandleFunc("/api/privacy", s.handlePrivacy)
	mux.HandleFunc("/api/wattage", s.handleWattage)
	mux.HandleFunc("/api/coinbase", s.handleCoinbase)
	mux.HandleFunc("/api/coinbase/proof", s.handleCoinbaseProof)
	mux.HandleFunc("/api/clients", s.handleClients)
	mux.HandleFunc("/api/clients/kick", s.handleClientKick)
	mux.HandleFunc("/api/test/simulate-block", s.handleTestSimulateBlock)
	mux.HandleFunc("/api/test/clear-blocks", s.handleTestClearBlocks)
	mux.HandleFunc("/api/export/best-shares.csv", s.handleExportBestSharesCSV)
	mux.HandleFunc("/api/export/blocks.csv", s.handleExportBlocksCSV)
	mux.HandleFunc("/api/export/pool-log.json", s.handleExportPoolLog)
	mux.HandleFunc("/api/export/connection-events.csv", s.handleExportConnectionEventsCSV)
	mux.HandleFunc("/api/ws", s.handleWS)

	// Embedded static UI
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatalf("embed static sub: %v", err)
	}
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		if b, err := fs.ReadFile(sub, "logo.png"); err == nil {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			_, _ = w.Write(b)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	fileServer := http.FileServer(http.FS(sub))
	indexHTML, indexErr := fs.ReadFile(sub, "index.html")
	if indexErr != nil {
		log.Fatalf("embed index.html: %v", indexErr)
	}
	mux.Handle("/", fileServer)
	mux.HandleFunc("/{$}", s.serveIndex(indexHTML))
	mux.HandleFunc("/index.html", s.serveIndex(indexHTML))

	var handler http.Handler = mux
	if (cfg.EffectiveCoin() == config.CoinBCH || cfg.EffectiveCoin() == config.CoinDGB) && scanner != nil {
		handler = http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			scanner.NoteObservedHostLAN(req.Host)
			if fwd := req.Header.Get("X-Forwarded-Host"); fwd != "" {
				scanner.NoteObservedHostLAN(fwd)
			}
			mux.ServeHTTP(rw, req)
		})
	}
	handler = watchSlowRequests(handler, 15*time.Second)

	s.srv = &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.WebPort),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if cfg.CydPort > 0 {
		s.cydSrv = &http.Server{
			Addr:              fmt.Sprintf(":%d", cfg.CydPort),
			Handler:           s.newCydMux(),
			ReadHeaderTimeout: 5 * time.Second,
		}
	}
	return s
}

func (s *Server) Start() error {
	if s.cfg.EffectiveCoin() == config.CoinScrypt && s.scryptWallet != nil {
		s.scryptWallet.Start(func() map[string]string { return s.engine.Settings().ScryptPayoutAddresses })
	}
	s.startSiblingSummaryRefresher()
	s.startDigiDollarRefresher() // DGB only; no-op on BTC/BCH
	s.sysHealth.Start()
	s.startCydHistorySampler()
	if s.cydSrv != nil {
		go func() {
			log.Printf("[web] CYD read-only telemetry listening on http://0.0.0.0:%d/api/cyd-summary", s.cfg.CydPort)
			if err := s.cydSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Printf("[web] CYD listener error: %v", err)
			}
		}()
	}
	log.Printf("[web] Cosmos Web UI listening on http://0.0.0.0:%d", s.cfg.WebPort)
	err := s.srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *Server) Stop(ctx context.Context) error {
	if s.scryptWallet != nil {
		s.scryptWallet.Stop()
	}
	err := s.srv.Shutdown(ctx)
	if s.cydSrv != nil {
		_ = s.cydSrv.Shutdown(ctx)
	}
	s.stopCydHistorySampler()
	s.stopSiblingSummaryRefresher(ctx)
	s.sysHealth.Stop()
	return err
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	_, info, online, lastErr := s.engine.TemplateState()
	var height int64
	if info != nil {
		height = info.Blocks
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"version":        s.cfg.AppVersion(),
		"coin":           s.cfg.EffectiveCoin(),
		"coin_profile":   s.cfg.CoinProfile(),
		"network":        s.engine.Network(),
		"bitcoin_online": online,
		"block_height":   height,
		"last_error":     lastErr,
		"ports":          s.engine.PortStatus(),
		"uptime_seconds": int64(time.Since(s.engine.StartedAt()).Seconds()),
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	portFilter := r.URL.Query().Get("port")
	if portFilter == "" {
		portFilter = "all"
	}
	tpl, info, online, lastErr := s.engine.TemplateState()
	settings := s.engine.Settings()
	miners := s.engine.ActiveMiners(portFilter)
	health := s.db.GetShareHealth(portFilter)
	wattages := s.db.GetAllMinerWattages()

	var totalHPS float64
	var bestShare float64
	var bestWorker string
	walletSet := make(map[string]struct{})
	var primaryWallet string
	var totalWatts float64

	for _, m := range miners {
		totalHPS += m.HashrateHPS
		if !stratum.PortFilterMatches(portFilter, m.PortName) {
			continue
		}
		if m.BestShare > bestShare {
			bestShare = m.BestShare
			bestWorker = m.Worker
		}
		if m.Address != "" {
			if primaryWallet == "" {
				primaryWallet = m.Address
			}
			walletSet[m.Address] = struct{}{}
		}
		}
	filteredMiners := make([]stratum.MinerSnapshot, 0, len(miners))
	for _, m := range miners {
		if stratum.PortFilterMatches(portFilter, m.PortName) {
			filteredMiners = append(filteredMiners, m)
		}
	}
	fleetPower := s.powerTracker.ComputeFleetPower(filteredMiners, wattages)
	totalWatts = fleetPower.TotalWatts

	// Include historical all-time best if higher than current session best
	windows := s.db.GetBestShareWindows(portFilter, func() float64 {
		if info != nil {
			return info.EffectiveDifficulty(s.engine.Coin())
		}
		return 0
	}())
	var best24h float64
	var best24hWorker string
	var best24hHighlighted bool
	if len(windows) > 0 {
		for _, w := range windows {
			if w.Days == 1 {
				best24h = w.BestDiff
				best24hWorker = w.Worker
				best24hHighlighted = w.Highlight
				break
			}
		}
		allTime := windows[len(windows)-1]
		if allTime.PortName != "" && !stratum.PortFilterMatches(portFilter, allTime.PortName) {
			allTime.BestDiff = 0
		}
		if allTime.BestDiff > bestShare {
			bestShare = allTime.BestDiff
			bestWorker = allTime.Worker
		}
	}

	var netDiff float64
	var blockHeight int64
	var rewardSats int64
	var feesSats int64
	if info != nil {
		netDiff = info.EffectiveDifficulty(s.engine.Coin())
		blockHeight = info.Blocks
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

	// Live odds of finding a block (1 in X per day, 1 in Y per year)
	oddsPerDay := 0.0
	oddsPerYear := 0.0
	if totalHPS > 0 && netDiff > 0 {
		expectedSecs := (netDiff * math.Pow(2, 32)) / totalHPS
		oddsPerDay = expectedSecs / 86400.0
		oddsPerYear = expectedSecs / (86400.0 * 365.25)
	}

	dailyCostGBP := (totalWatts / 1000.0) * 24.0 * settings.ElectricityRate

	_, tagLen, maxCustom, _ := bitcoin.CoinbaseTagBytes(blockHeight, settings.CustomTag)

	// Live session Share Health: when active miners have submitted shares in this session,
	// reflect their live accepted/rejected/stale ratio directly so old pre-upgrade rejects
	// in SQLite never drag Share Health down while every miner is hashing at 100%.
	var liveAcc, liveRej, liveStale int64
	var latSum float64
	var latCount int
	for _, m := range miners {
		liveAcc += m.Accepted
		liveRej += m.Rejected
		liveStale += m.Stale
		if m.AvgLatencyMs > 0 {
			latSum += m.AvgLatencyMs
			latCount++
		}
	}
	if liveTotal := liveAcc + liveRej + liveStale; liveTotal > 0 {
		health.Accepted = liveAcc
		health.Rejected = liveRej
		health.Stale = liveStale
		health.AcceptedPct = float64(liveAcc) / float64(liveTotal) * 100.0
		health.StalePct = float64(liveStale) / float64(liveTotal) * 100.0
		if latCount > 0 {
			health.AvgLatencyMs = latSum / float64(latCount)
		}
		health.Window = "live_session"
	}

	// Active 100-confirmation maturity window for Cosmos forcefield state
	var tipHeight int64
	if info != nil {
		tipHeight = info.Blocks
	}
	blocks := s.db.ListBlocks(0, 0)
	var luckPct float64
	if len(blocks) > 0 {
		luckPct = 100.0
	}
	var activeMaturity map[string]any
	immatureCount := 0
	for _, b := range blocks {
		confs := int64(0)
		if tipHeight >= b.Height {
			confs = tipHeight - b.Height + 1
		}
		if confs < 100 {
			immatureCount++
			if activeMaturity == nil {
				activeMaturity = map[string]any{
					"active":        true,
					"height":        b.Height,
					"finder_worker": b.FinderWorker,
					"port_name":     b.PortName,
					"confirmations": confs,
					"is_test":       b.IsTest,
				}
			}
		}
	}
	if activeMaturity != nil {
		activeMaturity["count"] = immatureCount
	} else {
		activeMaturity = map[string]any{"active": false, "count": 0}
	}

	var lanPeers []lan.Peer
	var lanStatus lan.Status
	if s.scanner != nil {
		lanPeers, lanStatus = s.scanner.Snapshot()
	} else {
		lanPeers = []lan.Peer{}
	}
	topShares := s.db.GetTopShares(portFilter, netDiff, 100)

	lifeAcc, lifeRej, lifeStale := s.db.GetLifetimeShareCounts()
	effortBaseTS := s.db.GetLastBlockTimestamp()
	if effortBaseTS == 0 {
		effortBaseTS = s.engine.StartedAt().Unix()
	}
	elapsedDays := time.Since(time.Unix(effortBaseTS, 0)).Seconds() / 86400.0
	if elapsedDays < 0 {
		elapsedDays = 0
	}
	effortPct := 0.0
	if oddsPerDay > 0 {
		// beta.23: oddsPerDay is the expected number of DAYS between blocks
		// (expectedSecs / 86400), so it already is the expected days. Inverting it
		// inflated Block Effort to tens of thousands of percent on BTC/BCH.
		expectedDays := oddsPerDay
		if expectedDays > 0 {
			effortPct = (elapsedDays / expectedDays) * 100.0
		}
	}
	nodeMap := map[string]any{
			"online":       online,
			"last_error":   lastErr,
			"height":       blockHeight,
			"difficulty":   netDiff,
			"subsidy_sats": subsidySats,
			"fees_sats":    feesSats,
			"total_sats":   rewardSats,
	}
	nodeMap["sync"] = s.nodeSyncSummary(info)
	dash := map[string]any{
		"version":        s.cfg.AppVersion(),
		"coin":           s.cfg.EffectiveCoin(),
		"coin_profile":   s.cfg.CoinProfile(),
		"network":        s.engine.Network(),
		"uptime_seconds": int64(time.Since(s.engine.StartedAt()).Seconds()),
		"node": nodeMap,
		"kpis": map[string]any{
			"pool_hashrate_hps": totalHPS,
			"online_miners":     len(miners),
			"pool_best_share":     bestShare,
			"pool_best_worker":    bestWorker,
			"best_pct_of_diff":    s.db.FrozenPctForShare(bestShare, bestWorker, netDiff),
			"best_24h_share":      best24h,
			"best_24h_worker":     best24hWorker,
			"best_24h_pct_of_diff": func() float64 {
				for _, w := range windows {
					if w.Days == 1 && w.BestDiff == best24h {
						return w.PctOfDiff
					}
				}
				return storage.FrozenPct(0, best24h, netDiff)
			}(),
			"best_24h_highlighted": best24hHighlighted,
			"locked_tag":        settings.LockedTag,
			"custom_tag":        settings.CustomTag,
			"tag_script_bytes":  tagLen,
			"tag_max_custom":    maxCustom,
			"primary_wallet":    bitcoin.ShortenAddress(primaryWallet),
			"extra_wallets":     func() int { if len(walletSet) > 1 { return len(walletSet) - 1 }; return 0 }(),
			"odds_per_day":      oddsPerDay,
			"odds_per_year":     oddsPerYear,
			"fleet_watts":       totalWatts,
			"fleet_power":       fleetPower,
			"daily_cost_gbp":    dailyCostGBP,
			"electricity_rate":  settings.ElectricityRate,
			"share_health":      health,
			"luck_pct":          luckPct,
			"effort_pct":        effortPct,
			"session_hashes":    s.engine.SessionHashes(),
			"session_shares":    map[string]int64{"accepted": liveAcc, "rejected": liveRej, "stale": liveStale},
			"lifetime_shares":   map[string]int64{"accepted": lifeAcc, "rejected": lifeRej, "stale": lifeStale},
		},
		"ports":             s.engine.PortStatus(),
		"port_specs":        s.engine.PortSpecs(),
		"port_roles":        s.engine.PortRoleList(),
		"miners":            miners,
		"connection_events": s.db.ListConnectionEvents(200),
		"diagnostics":       s.engine.Diagnostics(),
		"settings":          settings,
		"privacy_locked":    s.db.IsPrivacyLocked(),
		"active_maturity":   activeMaturity,
		"lan_peers":         lanPeers,
		"lan_scan_status":   lanStatus,
		"top_shares":        topShares,
		"switch_telemetry":  s.engine.SwitchTelemetry(),
		"reject_reasons":    s.db.GetRejectBreakdown(portFilter),
		"network_stats":        s.engine.NetworkStats(),
		"sv2_authority_pubkey": s.engine.SV2AuthorityPublicKey(),
		"near_misses":          s.db.GetNearMisses(25),
		"near_misses_24h":      s.db.GetRecentNearMisses24h(),
		"slow_template_builds": s.engine.SlowTemplateBuilds(),
		"roaming_events":       s.RoamingEvents(),
		"system_health":        s.sysHealth.Snapshot(),
	}
	if s.engine.Coin() == config.CoinBCH || s.engine.Coin() == config.CoinDGB {
		dash["mempool"] = s.mempoolSummary()
	}
	writeJSON(w, http.StatusOK, dash)
}

func (s *Server) handleBestShares(w http.ResponseWriter, r *http.Request) {
	portFilter := r.URL.Query().Get("port")
	if portFilter == "" {
		portFilter = "all"
	}
	monthParam := r.URL.Query().Get("month") // optional YYYY-MM
	_, info, _, _ := s.engine.TemplateState()
	var netDiff float64
	if info != nil {
		netDiff = info.EffectiveDifficulty(s.engine.Coin())
	}

	now := time.Now().UTC()
	var startDay, endDay string
	if monthParam != "" && len(monthParam) == 7 {
		if t, err := time.Parse("2006-01", monthParam); err == nil {
			startDay = t.Format("2006-01-02")
			endDay = t.AddDate(0, 1, -1).Format("2006-01-02")
		}
	}
	if startDay == "" {
		startDay = now.AddDate(0, 0, -30).Format("2006-01-02")
		endDay = now.Format("2006-01-02")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"windows":        s.db.GetBestShareWindows(portFilter, netDiff),
		"history_days":   math.Round(s.db.HistoryDays(now)*1000) / 1000,
		"pool_started_ts": s.db.HistoryStart().Unix(),
		"first_share_ts": s.db.FirstShareTS(),
		"daily":       s.db.GetDailyBestShares(portFilter, startDay, endDay),
		"leaderboard": s.db.GetBestSharesLeaderboard(portFilter, netDiff, 20),
		"top_shares":  s.db.GetTopShares(portFilter, netDiff, 100),
		"archive":     s.db.GetRolling13MonthArchive(),
		"net_diff":    netDiff,
		"start_day":   startDay,
		"end_day":     endDay,
	})
}

func (s *Server) handleHeatmap(w http.ResponseWriter, r *http.Request) {
	yearStr := r.URL.Query().Get("year")
	year := time.Now().UTC().Year()
	if y, err := strconv.Atoi(yearStr); err == nil && y >= 2020 && y <= 2100 {
		year = y
	}
	portFilter := r.URL.Query().Get("port")
	if portFilter == "" {
		portFilter = "all"
	}
	startDay := fmt.Sprintf("%04d-01-01", year)
	endDay := fmt.Sprintf("%04d-12-31", year)
	_, info, _, _ := s.engine.TemplateState()
	var netDiff float64
	if info != nil {
		netDiff = info.EffectiveDifficulty(s.engine.Coin())
	}
	pts := s.db.GetHeatmapDays(portFilter, startDay, endDay, netDiff)
	writeJSON(w, http.StatusOK, map[string]any{
		"year":   year,
		"points": pts,
	})
}

func (s *Server) handleBlocks(w http.ResponseWriter, r *http.Request) {
	locked := s.db.IsPrivacyLocked()
	if locked {
		pw := r.Header.Get("X-Privacy-Password")
		if pw == "" {
			pw = r.URL.Query().Get("password")
		}
		if !s.db.VerifyPrivacyPassword(pw) {
			writeJSON(w, http.StatusOK, map[string]any{
				"locked": true,
				"blocks": []any{},
			})
			return
		}
	}
	_, info, _, _ := s.engine.TemplateState()
	var tipHeight int64
	if info != nil {
		tipHeight = info.Blocks
	}
	blocks := s.db.ListBlocks(0, 0)
	var totalSats int64
	var totalGBP float64
	enriched := make([]map[string]any, 0, len(blocks))
	for _, b := range blocks {
		totalSats += b.SubsidySats + b.FeesSats
		totalGBP += b.FiatValueGBP
		confs := int64(0)
		if tipHeight >= b.Height {
			confs = tipHeight - b.Height + 1
		}
		if confs > 100 {
			confs = 100
		}
		enriched = append(enriched, map[string]any{
			"id":             b.ID,
			"found_at":       b.FoundAt,
			"coin":           b.Coin,
			"height":         b.Height,
			"block_hash":     b.BlockHash,
			"coinbase_txid":  b.CoinbaseTxID,
			"payout_wallet":  b.PayoutWallet,
			"short_wallet":   bitcoin.ShortenAddress(b.PayoutWallet),
			"finder_worker":  b.FinderWorker,
			"port_name":      b.PortName,
			"pool_mode":      b.PoolMode,
			"subsidy_sats":   b.SubsidySats,
			"fees_sats":      b.FeesSats,
			"btc_price_gbp":  b.BTCPriceGBP,
			"fiat_value_gbp": b.FiatValueGBP,
			"confirmations":  confs,
			"mature":         confs >= 100,
			"outputs_json":   b.OutputsJSON,
			"is_test":        b.IsTest,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"locked":          false,
		"privacy_enabled": locked,
		"tip_height":      tipHeight,
		"count":           len(blocks),
		"total_btc":       float64(totalSats) / 1e8,
		"total_gbp":       totalGBP,
		"mempool_url":     s.engine.Settings().MempoolURL,
		"blocks":          enriched,
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		st := s.engine.Settings()
		_, tagLen, maxCustom, _ := bitcoin.CoinbaseTagBytes(999999, st.CustomTag)
		writeJSON(w, http.StatusOK, map[string]any{
			"settings":         st,
			"ports":            s.engine.PortStatus(),
			"tag_script_bytes": tagLen,
			"tag_max_custom":   maxCustom,
			"privacy_locked":   s.db.IsPrivacyLocked(),
			"wattages":             s.db.GetAllMinerWattages(),
			"sv2_authority_pubkey": s.engine.SV2AuthorityPublicKey(),
		})
	case http.MethodPost, http.MethodPut:
		var incoming config.PoolSettings
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		incoming.SiblingPoolURL = strings.TrimSpace(incoming.SiblingPoolURL)
		incoming.CosmosFocusTimeout = NormalizeCosmosFocusTimeout(incoming.CosmosFocusTimeout)
		incoming.CosmosFocusScope = NormalizeCosmosFocusScope(incoming.CosmosFocusScope)
		if incoming.CosmosFocusBannerStyle != "bar" {
			incoming.CosmosFocusBannerStyle = "pill"
		}
		if err := s.engine.ApplySettings(incoming); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		st := s.engine.Settings()
		if s.scanner != nil {
			s.scanner.ScanNow()
		}
		_, tagLen, maxCustom, _ := bitcoin.CoinbaseTagBytes(999999, st.CustomTag)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"settings":         st,
			"ports":            s.engine.PortStatus(),
			"tag_script_bytes": tagLen,
			"tag_max_custom":   maxCustom,
		})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action         string `json:"action"` // "set", "disable", "verify"
		Password       string `json:"password"`
		VerifyPassword string `json:"verify_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	switch req.Action {
	case "set":
		if req.Password == "" || req.Password != req.VerifyPassword {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "passwords do not match"})
			return
		}
		if err := s.db.SetPrivacyPassword(req.Password); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.invalidateSiblingSummary()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "locked": true})
	case "disable":
		if err := s.db.SetPrivacyPassword(""); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.invalidateSiblingSummary()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "locked": false})
	case "verify":
		ok := s.db.VerifyPrivacyPassword(req.Password)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown action"})
	}
}

func (s *Server) handleWattage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Worker string  `json:"worker"`
		Watts  float64 `json:"watts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Worker == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid wattage payload"})
		return
	}
	_ = s.db.SetMinerWattage(req.Worker, req.Watts)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func parseDateRange(r *http.Request) (startDay, endDay string, startTS, endTS int64, label string) {
	now := time.Now().UTC()
	year := now.Year()
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y >= 2020 && y <= 2100 {
		year = y
	}
	scope := strings.ToLower(r.URL.Query().Get("scope"))
	switch scope {
	case "month":
		m := r.URL.Query().Get("month") // YYYY-MM
		if t, err := time.Parse("2006-01", m); err == nil {
			end := t.AddDate(0, 1, -1)
			return t.Format("2006-01-02"), end.Format("2006-01-02"), t.Unix(), end.Add(24*time.Hour - time.Second).Unix(), m
		}
	case "quarter":
		q := strings.ToUpper(r.URL.Query().Get("quarter"))
		startMonth := time.January
		switch q {
		case "Q1":
			startMonth = time.January
		case "Q2":
			startMonth = time.April
		case "Q3":
			startMonth = time.July
		case "Q4":
			startMonth = time.October
		default:
			q = "Q1"
		}
		t := time.Date(year, startMonth, 1, 0, 0, 0, 0, time.UTC)
		end := t.AddDate(0, 3, -1)
		return t.Format("2006-01-02"), end.Format("2006-01-02"), t.Unix(), end.Add(24*time.Hour - time.Second).Unix(), fmt.Sprintf("%d-%s", year, q)
	}
	// Full Calendar Year 01/01 - 31/12
	t := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(year, time.December, 31, 23, 59, 59, 0, time.UTC)
	return t.Format("2006-01-02"), end.Format("2006-01-02"), t.Unix(), end.Unix(), fmt.Sprintf("%d-full-year", year)
}

func (s *Server) handleExportBestSharesCSV(w http.ResponseWriter, r *http.Request) {
	startDay, endDay, _, _, label := parseDateRange(r)
	csvData, err := s.db.ExportBestSharesCSV(startDay, endDay)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="hcukPOOL-%s-best-shares-%s.csv"`, s.cfg.CoinProfile().Ticker, label))
	_, _ = w.Write([]byte(csvData))
}

func (s *Server) handleExportBlocksCSV(w http.ResponseWriter, r *http.Request) {
	_, _, startTS, endTS, label := parseDateRange(r)
	csvData, err := s.db.ExportBlocksCSVForCoin(startTS, endTS, strings.ToUpper(s.engine.Coin()))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="hcukPOOL-%s-blocks-earnings-%s.csv"`, s.cfg.CoinProfile().Ticker, label))
	_, _ = w.Write([]byte(csvData))
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ch := s.engine.SubscribeEvents()
	defer s.engine.UnsubscribeEvents(ch)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		}
	}
}


func (s *Server) handleCoinbase(w http.ResponseWriter, r *http.Request) {
	tpl, info, online, _ := s.engine.TemplateState()
	settings := s.engine.Settings()
	miners := s.engine.ActiveMiners("all")

	height := int64(0)
	if info != nil {
		height = info.Blocks + 1
	}
	rewardSats := coinFallbackSubsidy(s.engine.Coin())
	witnessCommitment := ""
	if tpl != nil {
		height = tpl.Height
		rewardSats = tpl.CoinbaseValue
		if s.engine.Coin() != config.CoinBCH {
			witnessCommitment = tpl.DefaultWitnessCommitment
		}
	}
	if height <= 0 {
		height = 981256
	}

	// Pick an active miner's address & port for live payout preview, or fallback to donation address
	previewAddr := settings.DonationAddress
	if previewAddr == "" {
		previewAddr = s.previewFallbackAddress()
	}
	previewWorker := "preview"
	previewSpec := s.engine.PortSpecs()[1] // Orbit default
	if len(miners) > 0 {
		previewAddr = miners[0].Address
		previewWorker = miners[0].Worker
		for _, ps := range s.engine.PortSpecs() {
			if ps.Name == miners[0].PortName {
				previewSpec = ps
				break
			}
		}
	}

	var outputs []bitcoin.TxOutput
	poolMode := "solo"
	if tpl != nil {
		if outs, mode, err := s.engine.BuildPayoutOutputsForSession(previewSpec, previewAddr, tpl); err == nil && len(outs) > 0 {
			outputs = outs
			poolMode = mode
		}
	}
	if len(outputs) == 0 {
		if dec, err := bitcoin.DecodeAddressForCoin(previewAddr, s.engine.Coin()); err == nil {
			outputs = []bitcoin.TxOutput{{
				Address:      previewAddr,
				ValueSats:    rewardSats,
				ScriptPubKey: dec.ScriptPubKey,
			}}
		}
	}

	bip34 := bitcoin.EncodeBIP34Height(height)
	tagBytes, scriptLen, maxCustom, tagErr := bitcoin.CoinbaseTagBytes(height, settings.CustomTag)
	var scriptSigBuf []byte
	scriptSigBuf = append(scriptSigBuf, bip34...)
	scriptSigBuf = append(scriptSigBuf, tagBytes...)
	scriptSigBuf = append(scriptSigBuf, make([]byte, bitcoin.Extranonce1Size+bitcoin.Extranonce2Size)...)

	// Printable ASCII representation of scriptSig
	asciiRunes := make([]rune, 0, len(scriptSigBuf))
	for _, b := range scriptSigBuf {
		if b >= 32 && b <= 126 {
			asciiRunes = append(asciiRunes, rune(b))
		} else {
			asciiRunes = append(asciiRunes, '.')
		}
	}

	var coinb1Hex, coinb2Hex, coinbaseHex string
	if len(outputs) > 0 && tagErr == nil {
		if cb1, cb2, err := bitcoin.BuildCoinbaseParts(height, settings.CustomTag, outputs, witnessCommitment); err == nil {
			coinb1Hex = hex.EncodeToString(cb1)
			coinb2Hex = hex.EncodeToString(cb2)
			en1 := make([]byte, bitcoin.Extranonce1Size)
			en2 := make([]byte, bitcoin.Extranonce2Size)
			assembled := bitcoin.AssembleCoinbaseForBlock(cb1, en1, en2, cb2, witnessCommitment != "")
			coinbaseHex = hex.EncodeToString(assembled)
		}
	}

	var totalOutSats int64
	for _, o := range outputs {
		totalOutSats += o.ValueSats
	}
	outList := make([]map[string]any, 0, len(outputs))
	for i, o := range outputs {
		pct := 0.0
		if totalOutSats > 0 {
			pct = (float64(o.ValueSats) / float64(totalOutSats)) * 100.0
		}
		lbl := fmt.Sprintf("Payout #%d", i+1)
		if len(outputs) == 1 {
			lbl = previewWorker + " (Solo 100%)"
		} else if settings.FamilyFeeAddress != "" && o.Address == settings.FamilyFeeAddress {
			lbl = "Pool Fee"
		} else if o.Address == previewAddr {
			lbl = previewWorker + " (" + strings.ToUpper(poolMode) + ")"
		}
		outList = append(outList, map[string]any{
			"address":           o.Address,
			"short_address":     bitcoin.ShortenAddress(o.Address),
			"label":             lbl,
			"percentage":        math.Round(pct*100) / 100,
			"sats":              o.ValueSats,
			"btc":               float64(o.ValueSats) / 1e8,
			"script_pubkey_hex": hex.EncodeToString(o.ScriptPubKey),
		})
	}

	fullTag := settings.LockedTag
	if strings.TrimSpace(settings.CustomTag) != "" {
		fullTag = settings.LockedTag + " " + strings.TrimSpace(settings.CustomTag)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"node_online":            online,
		"height":                 height,
		"pool_mode":              poolMode,
		"preview_worker":         previewWorker,
		"locked_tag":             settings.LockedTag,
		"custom_tag":             settings.CustomTag,
		"full_tag":               fullTag,
		"script_sig_ascii":       string(asciiRunes),
		"script_sig_hex":         hex.EncodeToString(scriptSigBuf),
		"script_sig_bytes":       scriptLen,
		"script_sig_max_bytes":   bitcoin.MaxCoinbaseScriptSize,
		"tag_max_custom_bytes":   maxCustom,
		"has_witness_commitment": witnessCommitment != "",
		"witness_commitment_hex": witnessCommitment,
		"outputs":                outList,
		"total_sats":             totalOutSats,
		"total_btc":              float64(totalOutSats) / 1e8,
		"coinb1_hex":             coinb1Hex,
		"coinb2_hex":             coinb2Hex,
		"coinbase_hex":           coinbaseHex,
	})
}

func (s *Server) handleTestSimulateBlock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// Beta UI simulation ONLY: NEVER calls submitblock or touches Bitcoin Core.
	tpl, info, _, _ := s.engine.TemplateState()
	settings := s.engine.Settings()
	miners := s.engine.ActiveMiners("all")

	height := int64(981256)
	subsidySats := coinFallbackSubsidy(s.engine.Coin())
	feesSats := int64(1490000)
	if info != nil && info.Blocks > 0 {
		height = info.Blocks + 1
	}
	if tpl != nil {
		height = tpl.Height
		var fees int64
		for _, tx := range tpl.Transactions {
			fees += tx.Fee
		}
		feesSats = fees
		if tpl.CoinbaseValue > fees {
			subsidySats = tpl.CoinbaseValue - fees
		}
	}

	worker := "Tabit"
	portName := "Orbit"
	wallet := settings.DonationAddress
	if wallet == "" {
		wallet = s.previewFallbackAddress()
	}
	if len(miners) > 0 {
		worker = miners[0].Worker
		portName = miners[0].PortName
		if miners[0].Address != "" {
			wallet = miners[0].Address
		}
	}

	now := time.Now().UTC()
	testHash := fmt.Sprintf("0000000000000000000test%016x%025d", now.UnixNano(), height)
	if len(testHash) > 64 {
		testHash = testHash[:64]
	}
	testTxid := fmt.Sprintf("testcb%058x", now.UnixNano())
	if len(testTxid) > 64 {
		testTxid = testTxid[:64]
	}

	totalBTC := float64(subsidySats+feesSats) / 1e8
	fiatGBP := totalBTC * settings.BTCPriceGBP
	rec := storage.BlockRecord{
		FoundAt:      now.Unix(),
		Coin:         strings.ToUpper(s.engine.Coin()),
		Height:       height,
		BlockHash:    testHash,
		CoinbaseTxID: testTxid,
		PayoutWallet: wallet,
		FinderWorker: worker,
		PortName:     portName,
		PoolMode:     "test",
		SubsidySats:  subsidySats,
		FeesSats:     feesSats,
		BTCPriceGBP:  settings.BTCPriceGBP,
		FiatValueGBP: fiatGBP,
		OutputsJSON:  "[]",
		IsTest:       true,
	}
	if err := s.db.RecordBlock(rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	s.engine.EmitEvent(stratum.LiveEvent{
		Type: "block_found",
		Payload: map[string]any{
			"height":        height,
			"block_hash":    testHash,
			"finder_worker": worker,
			"port_name":     portName,
			"total_btc":     totalBTC,
			"is_test":       true,
		},
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"block": rec,
	})
}

func (s *Server) handleTestClearBlocks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	deleted, err := s.db.DeleteTestBlocks()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.engine.EmitEvent(stratum.LiveEvent{
		Type:    "blocks_cleared",
		Payload: map[string]any{"deleted": deleted},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"deleted": deleted,
	})
}

func (s *Server) handleResetShareHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	resetTS, err := s.db.ResetShareHealth()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.engine.ResetSessionShareCounters()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"reset_ts": resetTS,
	})
}

func (s *Server) handleLanScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if s.scanner == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "scanner unavailable"})
		return
	}
	s.scanner.ScanNow()
	_, st := s.scanner.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": st,
	})
}

func (s *Server) handleSystemHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.sysHealth.Snapshot())
}

func coinFallbackSubsidy(coin string) int64 {
	// Never leak BTC's 3.125 BTC fallback onto BCH or DGB while syncing/IBD.
	if config.NormalizeCoin(coin) == config.CoinBTC {
		return 312500000
	}
	return 0
}
