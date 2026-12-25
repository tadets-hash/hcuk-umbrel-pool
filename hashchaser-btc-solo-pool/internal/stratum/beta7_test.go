package stratum

import (
	"testing"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

const prevTip = "0000000000000000000123abc0000000000000000000000000000000000000aa"
const newTip = "0000000000000000000456def0000000000000000000000000000000000000bb"

func prevTemplate(height int64) *bitcoin.BlockTemplate {
	return &bitcoin.BlockTemplate{
		Version:                  0x20000000,
		PreviousBlockHash:        prevTip,
		Height:                   height,
		Bits:                     "17021369",
		CurTime:                  1798000000,
		CoinbaseValue:            312540000,
		DefaultWitnessCommitment: "6a24aa21a9ed",
		Transactions:             []bitcoin.TemplateTx{{TxID: prevTip, Data: "00", Fee: 40000}},
		LongPollID:               "lp1",
	}
}

func TestBeta7EmptyPreviewTemplate(t *testing.T) {
	prev := prevTemplate(981497)
	now := time.Unix(1798000010, 0)
	tpl, ok := BuildEmptyPreviewTemplate(prev, newTip, now)
	if !ok || tpl == nil {
		t.Fatalf("expected preview template")
	}
	if tpl.Height != 981498 {
		t.Fatalf("height = %d, want 981498", tpl.Height)
	}
	if tpl.PreviousBlockHash != newTip {
		t.Fatalf("previousblockhash mismatch")
	}
	if tpl.Bits != prev.Bits || tpl.Version != prev.Version {
		t.Fatalf("bits/version not carried over")
	}
	if len(tpl.Transactions) != 0 {
		t.Fatalf("preview must be 0-tx, got %d", len(tpl.Transactions))
	}
	if tpl.CoinbaseValue != 312500000 {
		t.Fatalf("coinbase value = %d, want subsidy 312500000", tpl.CoinbaseValue)
	}
	if tpl.DefaultWitnessCommitment != "" {
		t.Fatalf("0-tx preview must omit the witness commitment")
	}
	if tpl.CurTime != uint32(now.Unix()) {
		t.Fatalf("curtime should advance to now when newer")
	}

	// Coinbase + merkle generation for the 0-tx preview must succeed with an empty branch.
	outs := []bitcoin.TxOutput{{ValueSats: tpl.CoinbaseValue, ScriptPubKey: []byte{0x00, 0x14, 0x01, 0x02}}}
	c1, c2, err := bitcoin.BuildCoinbaseParts(tpl.Height, "/HashChaserUK/", outs, tpl.DefaultWitnessCommitment)
	if err != nil {
		t.Fatalf("coinbase: %v", err)
	}
	branch := bitcoin.ComputeMerkleBranch(nil)
	if len(branch) != 0 {
		t.Fatalf("0-tx merkle branch must be empty, got %d", len(branch))
	}
	cb := bitcoin.AssembleCoinbaseNonWitness(c1, []byte{1, 2, 3, 4}, []byte{0, 0, 0, 0}, c2)
	root := bitcoin.ComputeMerkleRoot(bitcoin.DoubleSHA256(cb), branch)
	if root != bitcoin.DoubleSHA256(cb) {
		t.Fatalf("0-tx merkle root must equal the coinbase txid")
	}
	if _, err := bitcoin.StratumPrevHash(tpl.PreviousBlockHash); err != nil {
		t.Fatalf("stratum prevhash: %v", err)
	}
	// Non-witness serialisation for submitblock (no witness transactions in the block).
	hdr := bitcoin.BuildBlockHeader(tpl.Version, [32]byte{}, root, tpl.CurTime, 0x17021369, 1)
	if _, err := bitcoin.SerializeBlock(hdr, bitcoin.AssembleCoinbaseForBlock(c1, []byte{1, 2, 3, 4}, []byte{0, 0, 0, 0}, c2, false), nil); err != nil {
		t.Fatalf("serialize: %v", err)
	}

}

func TestBeta7EmptyPreviewSkipsEpochBoundary(t *testing.T) {
	// prev height 983807 -> new height 983808 = 488 * 2016, a retarget boundary.
	if (983807+1)%2016 != 0 {
		t.Fatalf("test setup: 983808 should be a retarget height")
	}
	if _, ok := BuildEmptyPreviewTemplate(prevTemplate(983807), newTip, time.Now()); ok {
		t.Fatalf("preview must be skipped at difficulty retarget boundaries")
	}
	// The block right after the boundary is fine again.
	if _, ok := BuildEmptyPreviewTemplate(prevTemplate(983808), newTip, time.Now()); !ok {
		t.Fatalf("preview should be allowed right after a retarget boundary")
	}
}

func TestBeta7EmptyPreviewRejectsInvalidOrDuplicate(t *testing.T) {
	if _, ok := BuildEmptyPreviewTemplate(nil, newTip, time.Now()); ok {
		t.Fatalf("nil previous template must skip")
	}
	if _, ok := BuildEmptyPreviewTemplate(prevTemplate(100), "not-a-hash", time.Now()); ok {
		t.Fatalf("invalid hash must skip")
	}
	if _, ok := BuildEmptyPreviewTemplate(prevTemplate(100), prevTip, time.Now()); ok {
		t.Fatalf("duplicate notification for the current tip must skip")
	}
}

func TestBeta7BlockSubsidy(t *testing.T) {
	cases := map[int64]int64{0: 5000000000, 210000: 2500000000, 840000: 312500000, 981498: 312500000, 1050000: 156250000}
	for h, want := range cases {
		if got := BlockSubsidySats(h); got != want {
			t.Fatalf("subsidy(%d) = %d, want %d", h, got, want)
		}
	}
}

func TestBeta7FastSwitchDefaultOff(t *testing.T) {
	if config.DefaultSettings().FastSwitchEmptyPreview {
		t.Fatalf("fast_switch_empty_preview must default to false")
	}
}
