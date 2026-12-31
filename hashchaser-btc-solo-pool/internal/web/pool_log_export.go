package web

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/poollog"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

const hiddenExportValue = "[hidden]"

var (
	exportTokenRE   = regexp.MustCompile("[A-Za-z0-9]+")
	exportBech32RE  = regexp.MustCompile("(?i)(bcrt1|bc1|tb1)[ac-hj-np-z02-9]{8,87}")
	exportLegacyRE  = regexp.MustCompile("^[123mn][1-9A-HJ-NP-Za-km-z]{25,34}$")
	exportURLCredRE = regexp.MustCompile("(?i)([a-z][a-z0-9+.-]*://)[^/\\s@]+@")
	exportIPv4RE    = regexp.MustCompile("\\b(?:[0-9]{1,3}\\.){3}[0-9]{1,3}\\b")
	exportIPv6RE    = regexp.MustCompile("(?i)(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}")
)

type poolExportRedactor struct {
	locked  bool
	wallets map[string]bool
	ips     []string
	secrets []string
}

func maskExportWallet(addr string, locked bool) string {
	if addr == "" {
		return ""
	}
	r := []rune(addr)
	if locked || len(r) <= 13 {
		return hiddenExportValue
	}
	return string(r[:8]) + "…" + string(r[len(r)-5:])
}

func (s *Server) newPoolExportRedactor(data *storage.DiagnosticData) *poolExportRedactor {
	red := &poolExportRedactor{locked: data.PrivacyLocked, wallets: map[string]bool{}}
	add := func(a string) {
		if a != "" {
			red.wallets[strings.ToLower(a)] = true
		}
	}
	for _, a := range data.Wallets {
		add(a)
	}
	st := s.engine.Settings()
	add(st.FamilyFeeAddress)
	add(st.DonationAddress)
	ips := map[string]bool{}
	for _, ip := range data.RemoteIPs {
		ips[ip] = true
	}
	for _, c := range s.engine.StratumClients() {
		add(c.Address)
		ips[c.RemoteIP] = true
	}
	if s.cfg.BitcoinRPCPass != "" {
		red.secrets = append(red.secrets, s.cfg.BitcoinRPCPass)
	}
	for _, key := range []string{"sv2_authority_privkey", "privacy_lock_hash"} {
		if v, ok := s.db.GetMeta(key); ok && v != "" {
			red.secrets = append(red.secrets, v)
		}
	}
	if red.locked {
		for ip := range ips {
			if ip != "" {
				red.ips = append(red.ips, ip)
			}
		}
		sort.Slice(red.ips, func(i, j int) bool { return len(red.ips[i]) > len(red.ips[j]) })
	}
	return red
}

func mixedExportLetters(s string) bool {
	var upper, lower, digit bool
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= 'a' && c <= 'z':
			lower = true
		case c >= '0' && c <= '9':
			digit = true
		}
	}
	return upper && lower && digit
}

func (r *poolExportRedactor) text(in string) string {
	if in == "" {
		return ""
	}
	out := in
	for _, secret := range r.secrets {
		if len(secret) >= 4 {
			out = strings.ReplaceAll(out, secret, hiddenExportValue)
		}
	}
	out = exportURLCredRE.ReplaceAllString(out, "${1}"+hiddenExportValue+"@")
	out = exportTokenRE.ReplaceAllStringFunc(out, func(tok string) string {
		if r.wallets[strings.ToLower(tok)] {
			return maskExportWallet(tok, r.locked)
		}
		if exportBech32RE.MatchString(tok) {
			return exportBech32RE.ReplaceAllStringFunc(tok, func(a string) string {
				return maskExportWallet(a, r.locked)
			})
		}
		if exportLegacyRE.MatchString(tok) {
			_, btcErr := bitcoin.DecodeAddress(tok)
			_, bchErr := bitcoin.DecodeCashAddr(tok)
			if btcErr == nil || bchErr == nil || mixedExportLetters(tok) {
				return maskExportWallet(tok, r.locked)
			}
		}
		return tok
	})
	if r.locked {
		for _, ip := range r.ips {
			out = strings.ReplaceAll(out, ip, hiddenExportValue)
		}
		out = exportIPv4RE.ReplaceAllStringFunc(out, func(v string) string {
			if net.ParseIP(v) != nil {
				return hiddenExportValue
			}
			return v
		})
		out = exportIPv6RE.ReplaceAllStringFunc(out, func(v string) string {
			if strings.Count(v, ":") >= 2 && net.ParseIP(v) != nil {
				return hiddenExportValue
			}
			return v
		})
	}
	return out
}

func (r *poolExportRedactor) walk(v any) any {
	switch x := v.(type) {
	case string:
		return r.text(x)
	case []any:
		for i := range x {
			x[i] = r.walk(x[i])
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			key := r.text(k)
			if str, ok := val.(string); ok && str != "" {
				switch strings.ToLower(k) {
				case "address", "short_address", "payout_wallet", "family_fee_address", "donation_address", "primary_wallet":
					out[key] = maskExportWallet(str, r.locked)
					continue
				case "remote_ip", "ip", "zmq_endpoint":
					if r.locked {
						out[key] = hiddenExportValue
						continue
					}
				}
			}
			out[key] = r.walk(val)
		}
		return out
	default:
		return v
	}
}

func (r *poolExportRedactor) sanitize(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	return r.walk(generic), nil
}

func checkPoolExportMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "cross-site diagnostic download refused", http.StatusForbidden)
		return false
	}
	return true
}

func sendPoolExport(w http.ResponseWriter, r *http.Request, contentType, filename string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func privateBlockLog(line string) bool {
	l := strings.ToLower(line)
	return strings.Contains(l, "block found") || strings.Contains(l, "submitblock") || strings.Contains(l, "serialize block")
}

func (s *Server) handleExportPoolLog(w http.ResponseWriter, r *http.Request) {
	if !checkPoolExportMethod(w, r) {
		return
	}
	data, err := s.db.DiagnosticSnapshot(false)
	if err != nil {
		http.Error(w, "could not read pool diagnostics", http.StatusInternalServerError)
		return
	}
	red := s.newPoolExportRedactor(data)
	now := time.Now().UTC()
	settings := s.engine.Settings()
	status := s.engine.PortStatus()
	roles := s.engine.PortRoles()
	ports := []map[string]any{}
	for _, spec := range s.engine.PortSpecs() {
		ports = append(ports, map[string]any{
			"name": spec.Name, "port": spec.Port, "protocol": spec.Protocol,
			"listening": status[spec.Name], "role": roles[spec.Name],
			"start_diff": spec.StartDiff, "min_diff": spec.MinDiff, "max_diff": spec.MaxDiff,
			"is_family": spec.IsFamily, "extranonce2_size": s.engine.PortExtranonce2Size(spec.Name),
		})
	}
	miners := s.engine.ActiveMiners("all")
	clients := s.engine.StratumClients()
	var acc, rej, stale int64
	for _, m := range miners {
		acc += m.Accepted
		rej += m.Rejected
		stale += m.Stale
	}

	tpl, info, online, lastErr := s.engine.TemplateState()
	var height int64
	if info != nil {
		height = info.Blocks
	}
	if tpl != nil {
		height = tpl.Height
	}
	events := []stratum.RecentPoolEvent{}
	for _, ev := range s.engine.RecentPoolEvents() {
		if red.locked && (ev.Type == "block" || ev.Type == "block_found" || ev.Type == "blocks_cleared") {
			continue
		}
		events = append(events, ev)
	}
	lines := []string{}
	for _, line := range poollog.Recent() {
		if red.locked && privateBlockLog(line) {
			continue
		}
		lines = append(lines, line)
	}
	walletMode := "masked"
	if red.locked {
		walletMode = "hidden"
	}
	report := map[string]any{
		"format":         "hcuk-pool-log",
		"format_version": 1,
		"generated_at":   now.Format(time.RFC3339),
		"pool": map[string]any{
			"version":        config.Version,
			"network":        s.engine.Network(),
			"started_at":     s.engine.StartedAt().UTC().Format(time.RFC3339),
			"uptime_seconds": int64(now.Sub(s.engine.StartedAt()).Seconds()),
			"platform":       runtime.GOOS + "/" + runtime.GOARCH,
		},
		"privacy": map[string]any{
			"privacy_lock_enabled":     red.locked,
			"wallets":                  walletMode,
			"network_addresses_hidden": red.locked,
			"earnings_exported":        false,
		},
		"node":        map[string]any{"online": online, "height": height, "last_error": lastErr},
		"port_status": status,
		"ports":       ports,
		"settings": map[string]any{
			"zmq_enabled":                settings.ZMQEnabled,
			"fast_switch_empty_preview":  settings.FastSwitchEmptyPreview,
			"trusted_pool_mode":          settings.FamilyMode,
			"trusted_pool_external_open": settings.FamilyExternalOpen,
			"lan_scan_enabled":           settings.LanScanEnabled,
		},
		"miners":            miners,
		"connected_clients": clients,
		"connection_events": data.Connections,
		"share_health": map[string]any{
			"live_session": map[string]any{
				"accepted": acc, "rejected": rej, "stale": stale,
				"source": "currently connected miners",
			},
			"last_24h":        data.Last24h,
			"all_retained":    data.Retained,
			"reset_timestamp": data.ResetTS,
		},
		"diagnostics":        s.engine.Diagnostics(),
		"switch_telemetry":   s.engine.SwitchTelemetry(),
		"recent_pool_events": events,
		"recent_log_lines":   lines,
		"limits": map[string]any{
			"connection_events":  storage.DiagnosticConnectionLimit,
			"recent_pool_events": stratum.RecentPoolEventLimit,
			"recent_log_lines":   poollog.Limit,
			"memory_retention":   "recent pool events and log lines are retained since the current pool start",
		},
	}
	clean, err := red.sanitize(report)
	if err != nil {
		http.Error(w, "could not encode pool diagnostics", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(clean); err != nil {
		http.Error(w, "could not encode pool diagnostics", http.StatusInternalServerError)
		return
	}
	ticker := s.cfg.CoinProfile().Ticker
	sendPoolExport(w, r, "application/json; charset=utf-8", fmt.Sprintf("hcukPOOL-%s-pool-log-%sUTC.json", ticker, now.Format("20060102-150405")), buf.Bytes())
}

func safeExportCSV(v string) string {
	trimmed := strings.TrimLeftFunc(v, unicode.IsSpace)
	if trimmed != "" {
		first, _ := utf8.DecodeRuneInString(trimmed)
		if strings.ContainsRune("=+-@", first) {
			return "'" + v
		}
	}
	if strings.HasPrefix(v, "\t") || strings.HasPrefix(v, "\r") || strings.HasPrefix(v, "\n") {
		return "'" + v
	}
	return v
}

func (s *Server) handleExportConnectionEventsCSV(w http.ResponseWriter, r *http.Request) {
	if !checkPoolExportMethod(w, r) {
		return
	}
	data, err := s.db.DiagnosticSnapshot(true)
	if err != nil {
		http.Error(w, "could not read connection events", http.StatusInternalServerError)
		return
	}
	red := s.newPoolExportRedactor(data)
	clean, err := red.sanitize(data.Connections.Events)
	if err != nil {
		http.Error(w, "could not encode connection events", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"ID", "Time (UTC)", "Worker", "Wallet", "Port", "Event", "Reason", "User Agent", "Remote IP"})
	str := func(m map[string]any, k string) string {
		if v, ok := m[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	for _, item := range clean.([]any) {
		m := item.(map[string]any)
		ts, _ := strconv.ParseInt(str(m, "timestamp"), 10, 64)
		row := []string{
			str(m, "id"), time.Unix(ts, 0).UTC().Format(time.RFC3339),
			str(m, "worker"), str(m, "address"), str(m, "port_name"),
			str(m, "event"), str(m, "reason"), str(m, "user_agent"), str(m, "remote_ip"),
		}
		for i := range row {
			row[i] = safeExportCSV(row[i])
		}
		if err := cw.Write(row); err != nil {
			http.Error(w, "could not encode connection events", http.StatusInternalServerError)
			return
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		http.Error(w, "could not encode connection events", http.StatusInternalServerError)
		return
	}
	ticker := s.cfg.CoinProfile().Ticker
	name := fmt.Sprintf("hcukPOOL-%s-connection-events-%sUTC.csv", ticker, time.Now().UTC().Format("20060102-150405"))
	sendPoolExport(w, r, "text/csv; charset=utf-8", name, buf.Bytes())
}
