package stratum

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

// frozenBackfillLoop reconstructs the frozen %-of-network-difficulty for shares recorded
// before beta.23. Step 1 copies exact values from near_misses. Step 2 rebuilds the
// difficulty history from the node's own block headers (kept even on pruned nodes).
// It never deletes or rewrites share rows other than filling the two new columns.
func (e *PoolEngine) frozenBackfillLoop() {
	if e.db == nil {
		return
	}
	if n, err := e.db.BackfillFrozenFromNearMisses(); err != nil {
		log.Printf("frozen-pct backfill (near misses): %v", err)
	} else if n > 0 {
		log.Printf("frozen-pct backfill: %d shares filled from near-miss records", n)
	}
	if e.rpc == nil {
		return
	}
	for {
		select {
		case <-e.ctx.Done():
			return
		default:
		}
		minTS, _, count, ok := e.db.PendingFrozenRange()
		if !ok {
			return
		}
		e.mu.RLock()
		info := e.chainInfo
		e.mu.RUnlock()
		if info == nil || info.InitialBlockDownload || info.Blocks <= 0 {
			if !e.sleepOrDone(60 * time.Second) {
				return
			}
			continue
		}
		points, err := e.chainDifficultyHistory(minTS, info.Blocks)
		if err != nil {
			log.Printf("frozen-pct backfill: chain history unavailable (%v); retrying later", err)
			if !e.sleepOrDone(5 * time.Minute) {
				return
			}
			continue
		}
		n, err := e.db.BackfillFrozenFromChain(points)
		if err != nil {
			log.Printf("frozen-pct backfill: %v", err)
			return
		}
		log.Printf("frozen-pct backfill: %d of %d historic shares filled from %d chain difficulty points", n, count, len(points))
		return
	}
}

func (e *PoolEngine) sleepOrDone(d time.Duration) bool {
	select {
	case <-e.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (e *PoolEngine) headerAt(ctx context.Context, height int64) (ts int64, diff float64, algo string, err error) {
	h, err := e.rpc.GetBlockHash(ctx, height)
	if err != nil {
		return 0, 0, "", err
	}
	hdr, err := e.rpc.GetBlockHeader(ctx, h)
	if err != nil {
		return 0, 0, "", err
	}
	return hdr.Time, hdr.Difficulty, hdr.PowAlgo, nil
}

// chainDifficultyHistory returns (time, difficulty) points from just before sinceTS to the tip.
func (e *PoolEngine) chainDifficultyHistory(sinceTS, tip int64) ([]storage.ChainDiffPoint, error) {
	ctx, cancel := context.WithTimeout(e.ctx, 20*time.Minute)
	defer cancel()
	coin := e.Coin()
	// binary search: first height whose header time >= sinceTS
	lo, hi := int64(1), tip
	for lo < hi {
		mid := (lo + hi) / 2
		ts, _, _, err := e.headerAt(ctx, mid)
		if err != nil {
			return nil, err
		}
		if ts < sinceTS {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	start := lo - 1
	if coin == "dgb" {
		start -= 20 // make sure a sha256d block before the first share is included
	}
	if start < 1 {
		start = 1
	}
	var pts []storage.ChainDiffPoint
	lastDiff := 0.0
	for h := start; h <= tip; h++ {
		ts, diff, algo, err := e.headerAt(ctx, h)
		if err != nil {
			return nil, err
		}
		if coin == "dgb" && algo != "" && !strings.EqualFold(algo, "sha256d") {
			continue
		}
		if diff <= 0 {
			continue
		}
		if diff != lastDiff || len(pts) == 0 {
			pts = append(pts, storage.ChainDiffPoint{TS: ts, Diff: diff})
			lastDiff = diff
		}
		if h%200 == 0 {
			select {
			case <-e.ctx.Done():
				return nil, e.ctx.Err()
			default:
			}
		}
	}
	return pts, nil
}
