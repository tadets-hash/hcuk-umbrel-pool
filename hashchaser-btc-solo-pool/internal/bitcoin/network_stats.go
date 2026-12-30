package bitcoin

import (
	"context"
	"math"
	"time"
)

const (
	DifficultyAdjustmentInterval = 2016
	TargetBlockTimeSeconds       = 600
	HalvingIntervalBlocks        = 210000
)

// NetworkStats holds locally-computed Bitcoin Difficulty Adjustment & Halving Countdown metrics.
type NetworkStats struct {
	Available     bool   `json:"available"`
	Coin          string `json:"coin,omitempty"`
	DAA           string `json:"daa,omitempty"`
	MaxBlockBytes int64  `json:"max_block_bytes,omitempty"`
	Height        int64  `json:"height"`
	TipTime   int64 `json:"tip_time"`

	// Difficulty Adjustment (2,016-block epoch)
	EpochIndex                int64   `json:"epoch_index"`
	EpochBlocksDone           int64   `json:"epoch_blocks_done"`
	EpochBlocksRemaining      int64   `json:"epoch_blocks_remaining"`
	EpochProgressPct          float64 `json:"epoch_progress_pct"`
	AvgBlockTimeSec           float64 `json:"avg_block_time_sec"`
	EstimatedChangePct        float64 `json:"estimated_change_pct"`
	PreviousChangePct         float64 `json:"previous_change_pct"`
	HasPreviousChange         bool    `json:"has_previous_change"`
	EstimatedRetargetSeconds  int64   `json:"estimated_retarget_seconds"`
	EstimatedRetargetUnix     int64   `json:"estimated_retarget_unix"`
	CurrentDifficulty         float64 `json:"current_difficulty"`

	// Halving Countdown (210,000-block epoch)
	HalvingEpoch             int64   `json:"halving_epoch"`
	NextHalvingHeight        int64   `json:"next_halving_height"`
	HalvingBlocksDone        int64   `json:"halving_blocks_done"`
	HalvingBlocksRemaining   int64   `json:"halving_blocks_remaining"`
	HalvingProgressPct       float64 `json:"halving_progress_pct"`
	EstimatedHalvingSeconds  int64   `json:"estimated_halving_seconds"`
	EstimatedHalvingUnix     int64   `json:"estimated_halving_unix"`
	CurrentSubsidyBTC        float64 `json:"current_subsidy_btc"`
	NextSubsidyBTC           float64 `json:"next_subsidy_btc"`
	UpdatedAt                int64   `json:"updated_at"`
}

// ComputeNetworkStats computes Difficulty Adjustment and Halving Countdown purely from
// Bitcoin block header fields (100% offline / self-hosted, zero external APIs).
func ComputeNetworkStats(tipHeight, tipTime int64, tipDiff float64, epochStartTime int64, prevEpochDiff float64) *NetworkStats {
	if tipHeight < 0 {
		tipHeight = 0
	}
	if tipTime <= 0 {
		tipTime = time.Now().UTC().Unix()
	}

	// Difficulty adjustment epoch
	epochIdx := tipHeight / DifficultyAdjustmentInterval
	blocksDone := tipHeight % DifficultyAdjustmentInterval
	blocksRem := DifficultyAdjustmentInterval - blocksDone
	progressPct := (float64(blocksDone) / float64(DifficultyAdjustmentInterval)) * 100.0

	avgBlockSec := float64(TargetBlockTimeSeconds)
	if blocksDone > 0 && epochStartTime > 0 && tipTime > epochStartTime {
		avgBlockSec = float64(tipTime-epochStartTime) / float64(blocksDone)
		if avgBlockSec < 1 {
			avgBlockSec = 1
		}
	}

	// Consensus retarget factor = target_timespan / actual_timespan = 600 / avgBlockSec, clamped to [0.25, 4.0]
	estChangePct := (float64(TargetBlockTimeSeconds)/avgBlockSec - 1.0) * 100.0
	if estChangePct < -75.0 {
		estChangePct = -75.0
	}
	if estChangePct > 300.0 {
		estChangePct = 300.0
	}

	prevChangePct := 0.0
	hasPrev := false
	if prevEpochDiff > 0 && tipDiff > 0 {
		prevChangePct = ((tipDiff - prevEpochDiff) / prevEpochDiff) * 100.0
		hasPrev = true
	}

	estRetargetSec := int64(math.Round(float64(blocksRem) * avgBlockSec))
	if estRetargetSec < 0 {
		estRetargetSec = 0
	}

	// Halving countdown
	halvingEpoch := tipHeight / HalvingIntervalBlocks
	nextHalvingHeight := (halvingEpoch + 1) * HalvingIntervalBlocks
	halvingDone := tipHeight % HalvingIntervalBlocks
	halvingRem := nextHalvingHeight - tipHeight
	halvingPct := (float64(halvingDone) / float64(HalvingIntervalBlocks)) * 100.0
	estHalvingSec := halvingRem * TargetBlockTimeSeconds
	curSubsidy := 50.0 / math.Pow(2, float64(halvingEpoch))
	if halvingEpoch >= 33 {
		curSubsidy = 0
	}

	return &NetworkStats{
		Available:                true,
		Height:                   tipHeight,
		TipTime:                  tipTime,
		EpochIndex:               epochIdx,
		EpochBlocksDone:          blocksDone,
		EpochBlocksRemaining:     blocksRem,
		EpochProgressPct:         math.Round(progressPct*100) / 100,
		AvgBlockTimeSec:          math.Round(avgBlockSec*10) / 10,
		EstimatedChangePct:       math.Round(estChangePct*100) / 100,
		PreviousChangePct:        math.Round(prevChangePct*100) / 100,
		HasPreviousChange:        hasPrev,
		EstimatedRetargetSeconds: estRetargetSec,
		EstimatedRetargetUnix:    tipTime + estRetargetSec,
		CurrentDifficulty:        tipDiff,
		HalvingEpoch:             halvingEpoch,
		NextHalvingHeight:        nextHalvingHeight,
		HalvingBlocksDone:        halvingDone,
		HalvingBlocksRemaining:   halvingRem,
		HalvingProgressPct:       math.Round(halvingPct*100) / 100,
		EstimatedHalvingSeconds:  estHalvingSec,
		EstimatedHalvingUnix:     tipTime + estHalvingSec,
		CurrentSubsidyBTC:        curSubsidy,
		NextSubsidyBTC:           curSubsidy / 2.0,
		UpdatedAt:                time.Now().UTC().Unix(),
	}
}

// FetchNetworkStats queries the local Bitcoin Core node to compute Difficulty Adjustment & Halving metrics.
// FetchNetworkStatsForCoin queries the node for network difficulty & halving stats with coin-specific DAA handling.
func FetchNetworkStatsForCoin(ctx context.Context, rpc *RPCClient, info *BlockchainInfo, coin string) (*NetworkStats, error) {
	ns, err := FetchNetworkStats(ctx, rpc, info)
	if err != nil {
		return nil, err
	}
	if coin == "bch" {
		ns.Coin = "bch"
		ns.DAA = "ASERT (per-block)"
		ns.MaxBlockBytes = 32_000_000
		ns.EpochBlocksDone = 1
		ns.EpochBlocksRemaining = 1
		ns.EpochProgressPct = 100
		ns.EstimatedRetargetSeconds = TargetBlockTimeSeconds
		ns.EstimatedRetargetUnix = ns.TipTime + TargetBlockTimeSeconds
		if ns.Height > 144 {
			if h144, herr := rpc.GetBlockHash(ctx, ns.Height-144); herr == nil {
				if hdr144, herr2 := rpc.GetBlockHeader(ctx, h144); herr2 == nil && ns.TipTime > hdr144.Time {
					ns.AvgBlockTimeSec = float64(ns.TipTime-hdr144.Time) / 144.0
					ns.EstimatedChangePct = (float64(TargetBlockTimeSeconds)/ns.AvgBlockTimeSec - 1.0) * 100.0
					if ns.EstimatedChangePct < -50 {
						ns.EstimatedChangePct = -50
					} else if ns.EstimatedChangePct > 100 {
						ns.EstimatedChangePct = 100
					}
				}
			}
		}
	} else {
		ns.Coin = "btc"
		ns.DAA = "2016-block retarget"
		ns.MaxBlockBytes = 4_000_000
	}
	return ns, nil
}

func FetchNetworkStats(ctx context.Context, rpc *RPCClient, info *BlockchainInfo) (*NetworkStats, error) {
	if rpc == nil {
		return nil, nil
	}
	var err error
	if info == nil {
		info, err = rpc.GetBlockchainInfo(ctx)
		if err != nil {
			return nil, err
		}
	}
	tipHeight := info.Blocks
	tipHash := info.BestBlockHash
	if tipHash == "" && tipHeight >= 0 {
		tipHash, err = rpc.GetBlockHash(ctx, tipHeight)
		if err != nil {
			return nil, err
		}
	}
	tipHdr, err := rpc.GetBlockHeader(ctx, tipHash)
	if err != nil {
		return nil, err
	}

	epochStartHeight := tipHeight - (tipHeight % DifficultyAdjustmentInterval)
	epochStartTime := tipHdr.Time
	if epochStartHeight != tipHeight && epochStartHeight >= 0 {
		if h, err := rpc.GetBlockHash(ctx, epochStartHeight); err == nil {
			if hdr, err := rpc.GetBlockHeader(ctx, h); err == nil {
				epochStartTime = hdr.Time
			}
		}
	}

	var prevEpochDiff float64
	if epochStartHeight > 0 {
		if h, err := rpc.GetBlockHash(ctx, epochStartHeight-1); err == nil {
			if hdr, err := rpc.GetBlockHeader(ctx, h); err == nil {
				prevEpochDiff = hdr.Difficulty
			}
		}
	}

	return ComputeNetworkStats(tipHeight, tipHdr.Time, tipHdr.Difficulty, epochStartTime, prevEpochDiff), nil
}
