package stratum

import (
	"encoding/json"
	"log"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

// Last-good template cache.
//
// After a pool restart/update the bundled node can take minutes to answer
// getblocktemplate (for example DigiByte Core reloading its block index). Held
// miners that are authorized but receive no mining.notify are treated by hcukOS
// firmware as "no valid work": after 90 s the connection fails over to its backup
// pool, and the backup is only left when the primary is rechecked (default every
// 15 min). To keep those miners working, the last template fetched from the node is
// saved in kv_meta and, when the node cannot provide a template at startup, served
// again until the fresh template arrives. Jobs from the cached template are normal
// jobs; once the fresh template lands it is broadcast with clean=true if the tip
// changed, so late shares on the cached job follow the usual stale rules.

const (
	lastTemplateMetaPrefix = "last_block_template_"
	// cachedTemplateMaxAge bounds how old a saved template may be to be reused.
	cachedTemplateMaxAge = 2 * time.Hour
	// cachedTemplateSaveEvery rate-limits cache writes for unchanged tips.
	cachedTemplateSaveEvery = 60 * time.Second
)

type cachedTemplateRecord struct {
	Coin    string                 `json:"coin"`
	SavedAt int64                  `json:"saved_at"`
	Tpl     *bitcoin.BlockTemplate `json:"template"`
}

func (e *PoolEngine) lastTemplateMetaKey() string {
	return lastTemplateMetaPrefix + e.Coin()
}

// saveLastTemplate queues a template fetched from the node (never a cached or preview one).
// The database write happens in the background so a busy database never holds up
// new mining work. Only the newest pending template is kept.
func (e *PoolEngine) saveLastTemplate(tpl *bitcoin.BlockTemplate) {
	if e.db == nil || tpl == nil || tpl.Height <= 0 || tpl.PreviousBlockHash == "" || tpl.Bits == "" {
		return
	}
	e.tplCacheMu.Lock()
	defer e.tplCacheMu.Unlock()
	sameTip := e.tplCacheHeight == tpl.Height && e.tplCachePrev == tpl.PreviousBlockHash
	if sameTip && time.Since(e.tplCacheSavedAt) < cachedTemplateSaveEvery {
		return
	}
	e.tplCacheHeight = tpl.Height
	e.tplCachePrev = tpl.PreviousBlockHash
	e.tplCacheSavedAt = time.Now()
	e.tplCachePending = &pendingTemplateCache{
		db:  e.db,
		key: e.lastTemplateMetaKey(),
		rec: cachedTemplateRecord{Coin: e.Coin(), SavedAt: time.Now().UTC().Unix(), Tpl: tpl},
	}
	if !e.tplCacheWriting {
		e.tplCacheWriting = true
		e.tplCacheDone = make(chan struct{})
		go e.writeTemplateCache(e.tplCacheDone)
	}
}

type pendingTemplateCache struct {
	db  *storage.DB
	key string
	rec cachedTemplateRecord
}

func (e *PoolEngine) writeTemplateCache(done chan struct{}) {
	for {
		e.tplCacheMu.Lock()
		p := e.tplCachePending
		if p == nil {
			e.tplCacheWriting = false
			close(done)
			e.tplCacheMu.Unlock()
			return
		}
		e.tplCachePending = nil
		e.tplCacheMu.Unlock()

		b, err := json.Marshal(p.rec)
		if err != nil {
			continue
		}
		start := time.Now()
		if err := p.db.SetMeta(p.key, string(b)); err != nil {
			log.Printf("[stratum] could not save last block template: %v", err)
		} else if took := time.Since(start); took >= 2*time.Second {
			log.Printf("[stratum] saving last block template took %s (%d bytes)", took.Round(time.Millisecond), len(b))
		}
	}
}

// waitTemplateCache waits for queued cache writes, up to timeout.
func (e *PoolEngine) waitTemplateCache(timeout time.Duration) bool {
	e.tplCacheMu.Lock()
	writing, done := e.tplCacheWriting, e.tplCacheDone
	e.tplCacheMu.Unlock()
	if !writing {
		return true
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// restoreCachedTemplate serves the last saved template when the node has not yet
// provided one at startup. Returns true when a cached template was installed.
func (e *PoolEngine) restoreCachedTemplate() bool {
	if e.db == nil || e.rpc == nil {
		return false
	}
	e.mu.RLock()
	have := e.template != nil
	e.mu.RUnlock()
	if have {
		return false
	}
	if e.nodeInIBD() {
		return false
	}
	raw, ok := e.db.GetMeta(e.lastTemplateMetaKey())
	if !ok || raw == "" {
		return false
	}
	var rec cachedTemplateRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil || rec.Tpl == nil {
		log.Printf("[stratum] saved block template unreadable; waiting for the node instead")
		return false
	}
	if rec.Coin != e.Coin() {
		return false
	}
	age := time.Since(time.Unix(rec.SavedAt, 0))
	if rec.SavedAt <= 0 || age > cachedTemplateMaxAge || age < -5*time.Minute {
		log.Printf("[stratum] saved block template is too old (%s); waiting for the node instead", age.Round(time.Second))
		return false
	}
	tpl := rec.Tpl
	if tpl.Height <= 0 || len(tpl.PreviousBlockHash) != 64 || tpl.Bits == "" {
		return false
	}
	prep, err := e.PrepareTemplate(tpl)
	if err != nil || prep == nil {
		return false
	}

	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()
	e.mu.Lock()
	if e.template != nil {
		e.mu.Unlock()
		return false
	}
	e.template = tpl
	e.prepared = prep
	e.lastBroadcastAt = time.Now()
	e.lastTplValue = tpl.CoinbaseValue
	e.lastTplTxCount = len(tpl.Transactions)
	e.cachedTemplateActive = true
	e.mu.Unlock()
	log.Printf("[stratum] node has not provided a block template yet; serving the last saved template (height %d, saved %s ago) so miners get work straight away", tpl.Height, age.Round(time.Second))
	return true
}

// cachedTemplatePending reports whether the current template came from the cache
// and no fresh template from the node has replaced it yet.
func (e *PoolEngine) cachedTemplatePending() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cachedTemplateActive
}
