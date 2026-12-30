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

	// Node sync progress (BCH beta.2; populated for both coins, shown by the UI during IBD)
	Syncing         bool    `json:"syncing"`
	SyncProgressPct float64 `json:"sync_progress_pct"`
	NodeBlocks      int64   `json:"node_blocks"`
	NodeHeaders     int64   `json:"node_headers"`
	SyncETASeconds  int64   `json:"sync_eta_seconds"`

	// BCH ASERT view
	Difficulty24hAgo    float64 `json:"difficulty_24h_ago,omitempty"`
	Difficulty24hChange float64 `json:"difficulty_24h_change_pct,omitempty"`
	Has24hChange        bool    `json:"has_24h_change,omitempty"`
	Trend               string  `json:"trend,omitempty"`
	SampleBlocks        int64   `json:"sample_blocks,omitempty"`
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
	if coin == "bch" && info != nil {
		ns.NodeBlocks = info.Blocks
		ns.NodeHeaders = info.Headers
		ns.SyncProgressPct = math.Round(info.VerificationProgress*10000) / 100
		ns.Syncing = info.InitialBlockDownload || (info.Headers > 0 && info.Blocks < info.Headers-1) || info.VerificationProgress < 0.9999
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
		ns.EstimatedChangePct = 0
		ns.HasPreviousChange = false
		ns.PreviousChangePct = 0
		if ns.Height > 144 && !ns.Syncing {
			target := ns.TipTime - 86400
			for h := ns.Height - 100; h > ns.Height-400 && h > 0; h -= 12 {
				hh, err := rpc.GetBlockHash(ctx, h)
				if err != nil {
					break
				}
				hd, err := rpc.GetBlockHeader(ctx, hh)
				if err != nil {
					break
				}
				if hd.Time <= target {
					if hd.Difficulty > 0 && ns.CurrentDifficulty > 0 {
						ns.Difficulty24hAgo = hd.Difficulty
						ns.Difficulty24hChange = math.Round(((ns.CurrentDifficulty-hd.Difficulty)/hd.Difficulty)*10000) / 100
						ns.Has24hChange = true
					}
					break
				}
			}
		}
		switch {
		case ns.AvgBlockTimeSec < 570:
			ns.Trend = "faster"
		case ns.AvgBlockTimeSec > 630:
			ns.Trend = "slower"
		default:
			ns.Trend = "on-target"
		}
		ns.SampleBlocks = 144
		// BCH halving every 210,000 blocks; next at 1,050,000 after the 2024 halving.
		avg := ns.AvgBlockTimeSec
		if avg <= 0 || ns.Syncing {
			avg = TargetBlockTimeSeconds
		}
		ns.EstimatedHalvingSeconds = int64(math.Round(float64(ns.HalvingBlocksRemaining) * avg))
		ns.EstimatedHalvingUnix = ns.TipTime + ns.EstimatedHalvingSeconds
		if ns.Syncing {
			ns.Has24hChange = false
		}
	} else if coin == "dgb" {
		ns.Coin = "dgb"
		ns.DAA = "MultiShield (per-algo)"
		ns.MaxBlockBytes = 4_000_000
		shaDiff := info.EffectiveDifficulty("dgb")
		if shaDiff > 0 {
			ns.CurrentDifficulty = shaDiff
		}
		// Overall block cadence over last 240 blocks (~1h at 15s target)
		sampleN := int64(240)
		if ns.Height < sampleN {
			sampleN = ns.Height
		}
		ns.AvgBlockTimeSec = float64(DGBTargetBlockTimeSec)
		if sampleN > 0 {
			if h, err := rpc.GetBlockHash(ctx, ns.Height-sampleN); err == nil {
				if hdr, err := rpc.GetBlockHeader(ctx, h); err == nil && ns.TipTime > hdr.Time {
					ns.AvgBlockTimeSec = math.Round((float64(ns.TipTime-hdr.Time)/float64(sampleN))*10) / 10
				}
			}
		}
		// 24h SHA256d difficulty (~5760 blocks ago at 15s spacing); search +/-25 blocks for a sha256d header
		dayBlocks := int64(5760)
		if !ns.Syncing && ns.Height > dayBlocks {
			baseH := ns.Height - dayBlocks
			for off := int64(0); off <= 25; off++ {
				cand := baseH - off
				if cand < 0 {
					break
				}
				if h, err := rpc.GetBlockHash(ctx, cand); err == nil {
					if hdr, err := rpc.GetBlockHeader(ctx, h); err == nil && hdr.PowAlgo == "sha256d" && hdr.Difficulty > 0 {
						ns.Difficulty24hAgo = hdr.Difficulty
						if ns.CurrentDifficulty > 0 {
							ns.Difficulty24hChange = math.Round(((ns.CurrentDifficulty-hdr.Difficulty)/hdr.Difficulty)*10000) / 100
							ns.Has24hChange = true
						}
						break
					}
				}
			}
		}
		switch {
		case ns.AvgBlockTimeSec < 13.5:
			ns.Trend = "faster"
		case ns.AvgBlockTimeSec > 16.5:
			ns.Trend = "slower"
		default:
			ns.Trend = "on-target"
		}
		ns.SampleBlocks = sampleN
		// DigiByte 1% monthly reward reduction schedule (Period VI: every 172,800 blocks from 1,430,000)
		curSub := float64(DigiByteBlockSubsidy(ns.Height)) / 1e8
		ns.CurrentSubsidyBTC = math.Round(curSub*1e4) / 1e4
		if ns.Height >= DGBPeriodVIStartHeight && ns.Height < DGBLastRewardBlock {
			monthIdx := (ns.Height - DGBPeriodVIStartHeight) / DGBMonthlyReductionBlocks
			nextRedHeight := DGBPeriodVIStartHeight + (monthIdx+1)*DGBMonthlyReductionBlocks
			blocksDone := (ns.Height - DGBPeriodVIStartHeight) % DGBMonthlyReductionBlocks
			blocksRem := nextRedHeight - ns.Height
			ns.HalvingEpoch = monthIdx
			ns.NextHalvingHeight = nextRedHeight
			ns.HalvingBlocksDone = blocksDone
			ns.HalvingBlocksRemaining = blocksRem
			ns.HalvingProgressPct = math.Round((float64(blocksDone)/float64(DGBMonthlyReductionBlocks))*10000) / 100
			nextSub := float64(DigiByteBlockSubsidy(nextRedHeight)) / 1e8
			ns.NextSubsidyBTC = math.Round(nextSub*1e4) / 1e4
			avg := ns.AvgBlockTimeSec
			if avg <= 0 || ns.Syncing {
				avg = float64(DGBTargetBlockTimeSec)
			}
			ns.EstimatedHalvingSeconds = int64(math.Round(float64(blocksRem) * avg))
			ns.EstimatedHalvingUnix = ns.TipTime + ns.EstimatedHalvingSeconds
		} else {
			ns.NextSubsidyBTC = math.Round((curSub*0.98884)*1e4) / 1e4
		}
		if ns.Syncing {
			ns.Has24hChange = false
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
