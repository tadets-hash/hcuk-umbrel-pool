package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

const defaultScryptExplorerBase = "https://explorer.scryptwallet.io"

type ScryptExplorerTx struct {
	TxID   string  `json:"txid"`
	Height int64   `json:"height"`
	Time   int64   `json:"time"`
	Delta  float64 `json:"delta"`
}

type ScryptWalletCoinBalance struct {
	Code             string             `json:"code"`
	Ticker           string             `json:"ticker"`
	ExplorerSymbol   string             `json:"explorer_symbol"`
	Name             string             `json:"name"`
	Role             string             `json:"role"`
	Address          string             `json:"address"`
	Balance          float64            `json:"balance"`
	Received         float64            `json:"received"`
	Sent             float64            `json:"sent"`
	TransactionCount int                `json:"transaction_count"`
	UTXOCount        int                `json:"utxo_count"`
	RecentTxs        []ScryptExplorerTx `json:"recent_txs"`
	Status           string             `json:"status"` // "ok", "degraded", "offline", "unconfigured"
	LastSuccessAt    int64              `json:"last_success_at,omitempty"`
	LastAttemptAt    int64              `json:"last_attempt_at,omitempty"`
	LastError        string             `json:"last_error,omitempty"`
	BackoffUntil     int64              `json:"backoff_until,omitempty"`
	ConsecutiveFails int                `json:"consecutive_fails"`
}

type scryptExplorerAddressResp struct {
	Type       string `json:"type"`
	Hash       string `json:"hash"`
	CoinSymbol string `json:"coinSymbol"`
	Data       struct {
		Address          string             `json:"address"`
		Balance          float64            `json:"balance"`
		Received         float64            `json:"received"`
		Sent             float64            `json:"sent"`
		TransactionCount int                `json:"transactionCount"`
		UTXOCount        int                `json:"utxoCount"`
		Txs              []ScryptExplorerTx `json:"txs"`
	} `json:"data"`
	Error string `json:"error"`
}

// scryptWalletTracker polls the free, read-only Scrypt Explorer API every ~5 min with jitter and exponential backoff.
type scryptWalletTracker struct {
	baseURL string
	client  *http.Client

	mu            sync.RWMutex
	cache         map[string]*ScryptWalletCoinBalance
	lastManualAt  time.Time
	stopCh        chan struct{}
	started       bool
}

func newScryptWalletTracker(baseURL string) *scryptWalletTracker {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultScryptExplorerBase
	}
	return &scryptWalletTracker{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 12 * time.Second},
		cache:   make(map[string]*ScryptWalletCoinBalance),
		stopCh:  make(chan struct{}),
	}
}

func (t *scryptWalletTracker) Start(getAddrs func() map[string]string) {
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.started = true
	t.mu.Unlock()

	go func() {
		// Initial jittered delay (3..12s) so startup isn't thundering-herd
		initWait := time.Duration(3+rand.Intn(10)) * time.Second
		select {
		case <-t.stopCh:
			return
		case <-time.After(initWait):
		}
		t.PollAll(context.Background(), getAddrs(), false)

		for {
			// ~5 minutes + 0..60s random jitter
			interval := 5*time.Minute + time.Duration(rand.Intn(60))*time.Second
			select {
			case <-t.stopCh:
				return
			case <-time.After(interval):
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				t.PollAll(ctx, getAddrs(), false)
				cancel()
			}
		}
	}()
}

func (t *scryptWalletTracker) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.started {
		t.started = false
		close(t.stopCh)
	}
}

func backoffDuration(fails int) time.Duration {
	switch {
	case fails <= 1:
		return 1 * time.Minute
	case fails == 2:
		return 2 * time.Minute
	case fails == 3:
		return 5 * time.Minute
	case fails == 4:
		return 10 * time.Minute
	default:
		return 15 * time.Minute
	}
}

// PollAll refreshes balances for every configured coin address, respecting backoff unless force is true.
func (t *scryptWalletTracker) PollAll(ctx context.Context, addrs map[string]string, force bool) {
	now := time.Now().UTC()
	for _, spec := range bitcoin.AllScryptCoins() {
		addr := strings.TrimSpace(addrs[spec.Code])
		if addr == "" {
			t.mu.Lock()
			t.cache[spec.Code] = &ScryptWalletCoinBalance{
				Code:           spec.Code,
				Ticker:         spec.Ticker,
				ExplorerSymbol: spec.ExplorerSymbol,
				Name:           spec.Name,
				Role:           spec.Role,
				Status:         "unconfigured",
			}
			t.mu.Unlock()
			continue
		}

		t.mu.RLock()
		prev := t.cache[spec.Code]
		skipBackoff := prev != nil && !force && prev.Address == addr && prev.BackoffUntil > now.Unix()
		t.mu.RUnlock()
		if skipBackoff {
			continue
		}

		t.pollOne(ctx, spec, addr)
	}
}

func (t *scryptWalletTracker) pollOne(ctx context.Context, spec bitcoin.ScryptCoinSpec, addr string) {
	now := time.Now().UTC()
	url := fmt.Sprintf("%s/api/address/%s/%s", t.baseURL, spec.ExplorerSymbol, addr)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.recordError(spec, addr, now, err.Error())
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "hcukPOOL-Scrypt/1.0")

	resp, err := t.client.Do(req)
	if err != nil {
		t.recordError(spec, addr, now, fmt.Sprintf("explorer unreachable: %v", err))
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		t.recordError(spec, addr, now, err.Error())
		return
	}
	if resp.StatusCode != http.StatusOK {
		t.recordError(spec, addr, now, fmt.Sprintf("explorer HTTP %d", resp.StatusCode))
		return
	}
	var parsed scryptExplorerAddressResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.recordError(spec, addr, now, fmt.Sprintf("invalid explorer JSON: %v", err))
		return
	}
	if parsed.Error != "" {
		t.recordError(spec, addr, now, parsed.Error)
		return
	}

	txs := parsed.Data.Txs
	if len(txs) > 12 {
		txs = txs[:12]
	}

	t.mu.Lock()
	t.cache[spec.Code] = &ScryptWalletCoinBalance{
		Code:             spec.Code,
		Ticker:           spec.Ticker,
		ExplorerSymbol:   spec.ExplorerSymbol,
		Name:             spec.Name,
		Role:             spec.Role,
		Address:          addr,
		Balance:          parsed.Data.Balance,
		Received:         parsed.Data.Received,
		Sent:             parsed.Data.Sent,
		TransactionCount: parsed.Data.TransactionCount,
		UTXOCount:        parsed.Data.UTXOCount,
		RecentTxs:        txs,
		Status:           "ok",
		LastSuccessAt:    now.Unix(),
		LastAttemptAt:    now.Unix(),
		ConsecutiveFails: 0,
	}
	t.mu.Unlock()
}

func (t *scryptWalletTracker) recordError(spec bitcoin.ScryptCoinSpec, addr string, now time.Time, errMsg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	prev := t.cache[spec.Code]
	if prev != nil && prev.Address == addr && prev.LastSuccessAt > 0 {
		cp := *prev
		cp.ConsecutiveFails++
		cp.LastAttemptAt = now.Unix()
		cp.LastError = errMsg
		cp.Status = "degraded"
		cp.BackoffUntil = now.Add(backoffDuration(cp.ConsecutiveFails)).Unix()
		t.cache[spec.Code] = &cp
		return
	}
	fails := 1
	if prev != nil && prev.Address == addr {
		fails = prev.ConsecutiveFails + 1
	}
	t.cache[spec.Code] = &ScryptWalletCoinBalance{
		Code:             spec.Code,
		Ticker:           spec.Ticker,
		ExplorerSymbol:   spec.ExplorerSymbol,
		Name:             spec.Name,
		Role:             spec.Role,
		Address:          addr,
		Status:           "offline",
		LastAttemptAt:    now.Unix(),
		LastError:        errMsg,
		ConsecutiveFails: fails,
		BackoffUntil:     now.Add(backoffDuration(fails)).Unix(),
	}
}

func (t *scryptWalletTracker) Snapshot(addrs map[string]string) ([]ScryptWalletCoinBalance, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]ScryptWalletCoinBalance, 0, len(bitcoin.AllScryptCoins()))
	anyOutage := false
	for _, spec := range bitcoin.AllScryptCoins() {
		addr := strings.TrimSpace(addrs[spec.Code])
		if b, ok := t.cache[spec.Code]; ok && (addr == "" || b.Address == addr) {
			cp := *b
			if cp.Status == "degraded" || cp.Status == "offline" {
				anyOutage = true
			}
			out = append(out, cp)
		} else {
			st := "unconfigured"
			if addr != "" {
				st = "pending"
			}
			out = append(out, ScryptWalletCoinBalance{
				Code:           spec.Code,
				Ticker:         spec.Ticker,
				ExplorerSymbol: spec.ExplorerSymbol,
				Name:           spec.Name,
				Role:           spec.Role,
				Address:        addr,
				Status:         st,
			})
		}
	}
	return out, anyOutage
}
