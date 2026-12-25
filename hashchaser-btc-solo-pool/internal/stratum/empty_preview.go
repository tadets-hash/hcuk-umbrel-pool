package stratum

import (
	"encoding/hex"
	"strings"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// DifficultyRetargetInterval is the number of blocks between Bitcoin difficulty retargets.
const DifficultyRetargetInterval int64 = 2016

// BlockSubsidySats returns the Bitcoin block subsidy (satoshis) for a block at the given height.
// 50 BTC halved every 210,000 blocks (3.125 BTC from height 840,000 until 1,050,000).
func BlockSubsidySats(height int64) int64 {
	if height < 0 {
		return 0
	}
	halvings := height / 210000
	if halvings >= 64 {
		return 0
	}
	return int64(50*100000000) >> uint(halvings)
}

// IsHexBlockHash reports whether s is a 64-character hex block hash.
func IsHexBlockHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// BuildEmptyPreviewTemplate builds a lightweight 0-transaction template for the block AFTER the
// newly found block blockHashHex, derived entirely from the previous template (no RPC needed).
//
// The preview pays only the block subsidy (no fees) and carries NO witness commitment: a block
// whose only transaction is the coinbase has no witness transactions, and Bitcoin Core only
// requires (and checks) the commitment when the coinbase actually commits to witness data, so a
// commitment-free, non-witness-serialised coinbase-only block is consensus valid.
//
// ok=false means the preview must be skipped (caller falls back to the normal getblocktemplate path).
func BuildEmptyPreviewTemplate(prev *bitcoin.BlockTemplate, blockHashHex string, now time.Time) (*bitcoin.BlockTemplate, bool) {
	if prev == nil || prev.Height <= 0 || prev.Bits == "" || prev.Version == 0 {
		return nil, false
	}
	blockHashHex = strings.ToLower(strings.TrimSpace(blockHashHex))
	if !IsHexBlockHash(blockHashHex) {
		return nil, false
	}
	// Already mining on top of this block (duplicate notification or already switched).
	if strings.EqualFold(prev.PreviousBlockHash, blockHashHex) {
		return nil, false
	}
	newHeight := prev.Height + 1
	// Bits retarget at epoch boundaries: the previous template's Bits would be wrong.
	if newHeight%DifficultyRetargetInterval == 0 {
		return nil, false
	}
	subsidy := BlockSubsidySats(newHeight)
	if subsidy <= 0 {
		return nil, false
	}
	curTime := prev.CurTime
	if n := uint32(now.Unix()); n > curTime {
		curTime = n
	}
	return &bitcoin.BlockTemplate{
		Version:                  prev.Version,
		PreviousBlockHash:        blockHashHex,
		Transactions:             nil,
		CoinbaseValue:            subsidy,
		Bits:                     prev.Bits,
		Height:                   newHeight,
		CurTime:                  curTime,
		MinTime:                  prev.MinTime,
		LongPollID:               prev.LongPollID,
		DefaultWitnessCommitment: "",
	}, true
}
