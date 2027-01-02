package bitcoin

import (
	"encoding/hex"
	"testing"
)

func TestScryptHashLitecoinGenesis(t *testing.T) {
	// Litecoin mainnet genesis block header (80 bytes)
	// DoubleSHA256 block hash: 12a765e31ffd4059bada1e25190f6e98c99d9714d334efa41a195a7e7e04bfe2
	// Scrypt PoW hash must be <= target(0x1e0ffff0)
	hdrHex := "010000000000000000000000000000000000000000000000000000000000000000000000d9ced4ed1130f7b7faad9be25323ffafa33232a17c3edf6cfd97bee6bafbdd97b9aa8e4ef0ff0f1ecd513f7c"
	hdr, err := hex.DecodeString(hdrHex)
	if err != nil || len(hdr) != 80 {
		t.Fatalf("bad genesis header")
	}
	blkHash := DoubleSHA256(hdr)
	gotBlk := hex.EncodeToString(ReverseBytes(blkHash[:]))
	wantBlk := "12a765e31ffd4059bada1e25190f6e98c99d9714d334efa41a195a7e7e04bfe2"
	if gotBlk != wantBlk {
		t.Fatalf("Litecoin genesis block hash mismatch: got %s, want %s", gotBlk, wantBlk)
	}
	pow := ScryptHash(hdr)
	powTarget := CompactToBig(0x1e0ffff0)
	if HashToBig(pow).Cmp(powTarget) > 0 {
		t.Fatalf("Litecoin genesis Scrypt PoW hash %x exceeds genesis target %x", ReverseBytes(pow[:]), powTarget)
	}
	diff := ScryptHashToDifficulty(pow)
	if diff <= 0.0001 {
		t.Fatalf("unexpected genesis diff: %f", diff)
	}
}

func TestAuxMerkleTreeAllFiveCoins(t *testing.T) {
	specs := AllScryptCoins()
	var works []AuxBlockTemplate
	for _, s := range specs {
		if s.Role != "aux" {
			continue
		}
		var h [32]byte
		h[0] = byte(s.AuxChainID & 0xff)
		h[1] = byte((s.AuxChainID >> 8) & 0xff)
		h[31] = 0x42
		works = append(works, AuxBlockTemplate{
			Coin:         s.Code,
			HashInternal: h,
			HashHex:      hex.EncodeToString(ReverseBytes(h[:])),
			ChainID:      s.AuxChainID,
			Height:       1000,
		})
	}
	if len(works) != 5 {
		t.Fatalf("expected 5 aux coins, got %d", len(works))
	}

	// Test every subset size from 1 to 5
	for n := 1; n <= len(works); n++ {
		sub := works[:n]
		tree, err := BuildAuxMerkleTree(sub)
		if err != nil {
			t.Fatalf("BuildAuxMerkleTree(n=%d) failed: %v", n, err)
		}
		commit := tree.CoinbaseCommitment()
		if len(commit) != 44 {
			t.Fatalf("commitment len = %d, want 44", len(commit))
		}
		// Build a real parent coinbase + header and verify every aux chain's CAuxPow proof!
		spk := []byte{0x00, 0x14, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
		cb1, cb2, err := BuildCoinbasePartsWithAux(123456, "/hcukPOOL/", commit, []TxOutput{{ValueSats: 625000000, ScriptPubKey: spk}}, "", 4)
		if err != nil {
			t.Fatalf("BuildCoinbasePartsWithAux(n=%d) failed: %v", n, err)
		}
		en1 := []byte{0xaa, 0xbb, 0xcc, 0xdd}
		en2 := []byte{0x01, 0x02, 0x03, 0x04}
		cbNonWit := AssembleCoinbaseNonWitness(cb1, en1, en2, cb2)
		cbTxid := DoubleSHA256(cbNonWit)
		merkleRoot := ComputeMerkleRoot(cbTxid, nil)
		hdr := BuildBlockHeader(0x20000000, [32]byte{}, merkleRoot, 1735776000, 0x1d00ffff, 42)

		for _, w := range sub {
			slot := tree.Slots[w.ChainID]
			branch := tree.Branches[w.ChainID]
			if err := VerifyAuxPowProof(w.HashInternal, w.ChainID, true, cbNonWit, hdr, nil, branch, slot); err != nil {
				t.Fatalf("VerifyAuxPowProof failed for %s (n=%d): %v", w.Coin, n, err)
			}
			auxHex := BuildAuxPowHex(cbNonWit, hdr, nil, branch, slot)
			if len(auxHex) < 200 {
				t.Fatalf("unexpectedly short auxpow hex for %s", w.Coin)
			}
		}
	}
}

func TestValidateScryptCoinAddresses(t *testing.T) {
	valid := []struct {
		coin string
		addr string
	}{
		{"ltc", "LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr"},
		{"doge", "D8vFz4p1L37jdg47HXKtSujChhP9f3doTK"},
	}
	for _, tc := range valid {
		if _, err := ValidateScryptCoinAddress(tc.coin, tc.addr); err != nil {
			t.Errorf("expected valid %s address %s, got error: %v", tc.coin, tc.addr, err)
		}
	}
	// Cross-chain rejection: LTC address must NOT validate as DOGE and vice versa
	if _, err := ValidateScryptCoinAddress("doge", "LhK2kQwiaAvhjWY799cZvMyYwnQAcxkarr"); err == nil {
		t.Errorf("LTC address should not validate as DOGE")
	}
	if _, err := ValidateScryptCoinAddress("ltc", "D8vFz4p1L37jdg47HXKtSujChhP9f3doTK"); err == nil {
		t.Errorf("DOGE address should not validate as LTC")
	}
	if _, err := ValidateScryptCoinAddress("pep", "D8vFz4p1L37jdg47HXKtSujChhP9f3doTK"); err == nil {
		t.Errorf("DOGE address should not validate as PEP")
	}
}
