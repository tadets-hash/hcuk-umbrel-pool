package bitcoin

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// MergedMiningMagic is the 4-byte AuxPoW commitment header placed in the parent coinbase scriptSig.
var MergedMiningMagic = [4]byte{0xfa, 0xbe, 0x6d, 0x6d}

// ScryptCoinSpec describes each coin supported by hcukPOOL Scrypt.
type ScryptCoinSpec struct {
	Code             string  `json:"code"`              // ltc, doge, soq, pep, bells, jkc
	Ticker           string  `json:"ticker"`            // LTC, DOGE, SOQ, PEP, BELLS, JKC
	ExplorerSymbol   string  `json:"explorer_symbol"`   // Scrypt Explorer API symbol (PEP -> PEPE)
	Name             string  `json:"name"`
	Role             string  `json:"role"`              // "parent" or "aux"
	AuxChainID       uint32  `json:"aux_chain_id"`      // 0 for parent LTC
	AuxChainIDHex    string  `json:"aux_chain_id_hex"`
	StrictChainID    bool    `json:"strict_chain_id"`
	AuxMergeable     bool    `json:"aux_mergeable"`
	AllowStandalone  bool    `json:"allow_standalone"`  // true if mainnet accepts non-AuxPoW blocks
	DefaultEnabled   bool    `json:"default_enabled"`
	Required         bool    `json:"required"`
	PrunedDiskGB     int     `json:"pruned_disk_gb"`
	RAMLimitMB       int     `json:"ram_limit_mb"`
	ColorHex         string  `json:"color_hex"`
	BlockTimeSec     int     `json:"block_time_sec"`
	DefaultRPCPort   int     `json:"default_rpc_port"`
	DefaultP2PPort   int     `json:"default_p2p_port"`
	UpstreamRepo     string  `json:"upstream_repo"`
	License          string  `json:"license"`
	AddressHint      string  `json:"address_hint"`
	Notes            string  `json:"notes"`
}

// AllScryptCoins returns the verified coin catalog for hcukPOOL Scrypt.
// Every AuxPoW chain ID and rule was verified against upstream chainparams.cpp.
func AllScryptCoins() []ScryptCoinSpec {
	return []ScryptCoinSpec{
		{
			Code: "ltc", Ticker: "LTC", ExplorerSymbol: "LTC", Name: "Litecoin",
			Role: "parent", AuxChainID: 0, AuxChainIDHex: "—", StrictChainID: false,
			AuxMergeable: false, AllowStandalone: true, DefaultEnabled: true, Required: true,
			PrunedDiskGB: 6, RAMLimitMB: 1536, ColorHex: "#345D9D", BlockTimeSec: 150,
			DefaultRPCPort: 9332, DefaultP2PPort: 9333,
			UpstreamRepo: "litecoin-project/litecoin", License: "MIT",
			AddressHint: "ltc1q..., ltc1p..., L..., or M...",
			Notes: "Parent Scrypt chain. Always active in merged and LTC-solo modes.",
		},
		{
			Code: "doge", Ticker: "DOGE", ExplorerSymbol: "DOGE", Name: "Dogecoin",
			Role: "aux", AuxChainID: 0x0062, AuxChainIDHex: "0x0062 (98)", StrictChainID: true,
			AuxMergeable: true, AllowStandalone: false, DefaultEnabled: true, Required: false,
			PrunedDiskGB: 15, RAMLimitMB: 2048, ColorHex: "#C2A633", BlockTimeSec: 60,
			DefaultRPCPort: 22555, DefaultP2PPort: 22556,
			UpstreamRepo: "dogecoin/dogecoin", License: "MIT",
			AddressHint: "D... (P2PKH) or 9.../A... (P2SH)",
			Notes: "Default AuxPoW merge-mined chain (fAllowLegacyBlocks=false from block 371,337).",
		},
		{
			Code: "soq", Ticker: "SOQ", ExplorerSymbol: "SOQ", Name: "Soqucoin",
			Role: "aux", AuxChainID: 0x5351, AuxChainIDHex: "0x5351 (21329)", StrictChainID: true,
			AuxMergeable: true, AllowStandalone: true, DefaultEnabled: false, Required: false,
			PrunedDiskGB: 3, RAMLimitMB: 1024, ColorHex: "#D47E4A", BlockTimeSec: 60,
			DefaultRPCPort: 18443, DefaultP2PPort: 18444,
			UpstreamRepo: "soqucoin/soqucoin", License: "MIT",
			AddressHint: "sq1p... / sq1q... (Bech32) or legacy Base58",
			Notes: "Officially supported by Scrypt Wallet. AuxPoW from genesis AND supports standalone solo mining (fAllowLegacyBlocks=true).",
		},
		{
			Code: "pep", Ticker: "PEP", ExplorerSymbol: "PEPE", Name: "Pepecoin",
			Role: "aux", AuxChainID: 0x003f, AuxChainIDHex: "0x003f (63)", StrictChainID: true,
			AuxMergeable: true, AllowStandalone: false, DefaultEnabled: false, Required: false,
			PrunedDiskGB: 4, RAMLimitMB: 1024, ColorHex: "#26A17B", BlockTimeSec: 60,
			DefaultRPCPort: 33873, DefaultP2PPort: 33874,
			UpstreamRepo: "pepecoinppc/pepecoin", License: "MIT",
			AddressHint: "P... (P2PKH) or 9.../A... (P2SH)",
			Notes: "AuxPoW required on mainnet from block 42,000. Uses symbol PEPE on Scrypt Explorer API.",
		},
		{
			Code: "bells", Ticker: "BELLS", ExplorerSymbol: "BELLS", Name: "Bellscoin",
			Role: "aux", AuxChainID: 0x0010, AuxChainIDHex: "0x0010 (16)", StrictChainID: true,
			AuxMergeable: true, AllowStandalone: false, DefaultEnabled: false, Required: false,
			PrunedDiskGB: 3, RAMLimitMB: 1024, ColorHex: "#E5B84B", BlockTimeSec: 60,
			DefaultRPCPort: 19918, DefaultP2PPort: 19919,
			UpstreamRepo: "BellsChain/bellscoin", License: "MIT",
			AddressHint: "bel1q... / bel1p... or B... / D...",
			Notes: "Bellscoin v3 AuxPoW active from block 144,000.",
		},
		{
			Code: "jkc", Ticker: "JKC", ExplorerSymbol: "JKC", Name: "Junkcoin",
			Role: "aux", AuxChainID: 0x2020, AuxChainIDHex: "0x2020 (8224)", StrictChainID: true,
			AuxMergeable: true, AllowStandalone: false, DefaultEnabled: false, Required: false,
			PrunedDiskGB: 3, RAMLimitMB: 1024, ColorHex: "#9B7EDE", BlockTimeSec: 60,
			DefaultRPCPort: 9771, DefaultP2PPort: 9772,
			UpstreamRepo: "Junkcoin-Foundation/junkcoin-core", License: "MIT",
			AddressHint: "jc1q... / jc1p... or 7... / 3...",
			Notes: "Junkcoin v4 AuxPoW active from block 173,000.",
		},
	}
}

// ScryptCoinByCode looks up a ScryptCoinSpec by code (case-insensitive).
func ScryptCoinByCode(code string) (ScryptCoinSpec, bool) {
	c := strings.ToLower(strings.TrimSpace(code))
	for _, spec := range AllScryptCoins() {
		if spec.Code == c || strings.ToLower(spec.Ticker) == c {
			return spec, true
		}
	}
	return ScryptCoinSpec{}, false
}

// AuxBlockTemplate holds the response from createauxblock / getauxblock.
type AuxBlockTemplate struct {
	Coin         string   `json:"coin"`
	HashHex      string   `json:"hash"`         // Display (big-endian) hex from RPC
	HashInternal [32]byte `json:"-"`            // Internal (little-endian) byte order
	ChainID      uint32   `json:"chainid"`
	PrevHashHex  string   `json:"previousblockhash"`
	CoinbaseVal  int64    `json:"coinbasevalue"`
	BitsHex      string   `json:"bits"`
	Height       int64    `json:"height"`
	TargetHex    string   `json:"target"`       // May be little-endian (Dogecoin) or big-endian; we prefer bits!
	Target       *big.Int `json:"-"`
}

// AuxMerkleTree represents a collision-free AuxPoW chain merkle tree for 1..N aux chains.
type AuxMerkleTree struct {
	Size       uint32
	Height     uint32
	Nonce      uint32
	Root       [32]byte            // Internal byte order
	Slots      map[uint32]uint32   // chainID -> slot index
	Branches   map[uint32][][32]byte // chainID -> merkle branch
	Works      []AuxBlockTemplate
}

// ExpectedAuxSlot implements Dogecoin/Namecoin's CAuxPow::getExpectedIndex(nNonce, nChainId, h).
func ExpectedAuxSlot(nonce uint32, chainID uint32, height uint32) uint32 {
	if height == 0 {
		return 0
	}
	var rand uint32 = chainID
	rand = rand*1103515245 + 12345
	rand += nonce
	rand = rand*1103515245 + 12345
	return rand % (1 << height)
}

// BuildAuxMerkleTree constructs the minimal collision-free AuxPoW merkle tree for the given aux works.
func BuildAuxMerkleTree(works []AuxBlockTemplate) (*AuxMerkleTree, error) {
	if len(works) == 0 {
		return nil, errors.New("aux merkle tree requires at least one aux work")
	}
	// Check duplicate chain IDs
	seenChain := make(map[uint32]string, len(works))
	for _, w := range works {
		if prev, dup := seenChain[w.ChainID]; dup {
			return nil, fmt.Errorf("duplicate aux chain ID 0x%04x (%s and %s)", w.ChainID, prev, w.Coin)
		}
		seenChain[w.ChainID] = w.Coin
	}

	// Single aux chain: height=0, size=1, nonce=0, root = hashAuxBlock
	if len(works) == 1 {
		w := works[0]
		return &AuxMerkleTree{
			Size:     1,
			Height:   0,
			Nonce:    0,
			Root:     w.HashInternal,
			Slots:    map[uint32]uint32{w.ChainID: 0},
			Branches: map[uint32][][32]byte{w.ChainID: nil},
			Works:    append([]AuxBlockTemplate(nil), works...),
		}, nil
	}

	// Minimal power-of-2 size >= len(works)
	var height uint32 = 1
	for (uint32(1) << height) < uint32(len(works)) {
		height++
	}

	var chosenNonce uint32
	var slots map[uint32]uint32
	found := false
	outer:
	for ; height <= 10; height++ {
		for nonce := uint32(0); nonce < 1024; nonce++ {
			used := make(map[uint32]struct{}, len(works))
			cand := make(map[uint32]uint32, len(works))
			ok := true
			for _, w := range works {
				slot := ExpectedAuxSlot(nonce, w.ChainID, height)
				if _, taken := used[slot]; taken {
					ok = false
					break
				}
				used[slot] = struct{}{}
				cand[w.ChainID] = slot
			}
			if ok {
				chosenNonce = nonce
				slots = cand
				found = true
				break outer
			}
		}
	}
	if !found {
		return nil, errors.New("could not find collision-free aux merkle tree")
	}

	size := uint32(1) << height
	leaves := make([][32]byte, size)
	for _, w := range works {
		leaves[slots[w.ChainID]] = w.HashInternal
	}

	// Build all tree levels so we can extract exact merkle branches for each chain
	levels := make([][][32]byte, height+1)
	levels[0] = leaves
	for lvl := uint32(0); lvl < height; lvl++ {
		cur := levels[lvl]
		next := make([][32]byte, len(cur)/2)
		for i := 0; i < len(next); i++ {
			var pair [64]byte
			copy(pair[:32], cur[2*i][:])
			copy(pair[32:], cur[2*i+1][:])
			next[i] = DoubleSHA256(pair[:])
		}
		levels[lvl+1] = next
	}

	branches := make(map[uint32][][32]byte, len(works))
	for _, w := range works {
		idx := slots[w.ChainID]
		branch := make([][32]byte, height)
		for lvl := uint32(0); lvl < height; lvl++ {
			sibling := idx ^ 1
			branch[lvl] = levels[lvl][sibling]
			idx >>= 1
		}
		branches[w.ChainID] = branch
	}

	return &AuxMerkleTree{
		Size:     size,
		Height:   height,
		Nonce:    chosenNonce,
		Root:     levels[height][0],
		Slots:    slots,
		Branches: branches,
		Works:    append([]AuxBlockTemplate(nil), works...),
	}, nil
}

// CoinbaseCommitment returns the 44-byte AuxPoW commitment placed inside the parent coinbase scriptSig:
//   0xfa 0xbe 0x6d 0x6d || reverse(Root) || uint32_le(Size) || uint32_le(Nonce)
func (t *AuxMerkleTree) CoinbaseCommitment() []byte {
	out := make([]byte, 44)
	copy(out[0:4], MergedMiningMagic[:])
	revRoot := ReverseBytes(t.Root[:])
	copy(out[4:36], revRoot)
	binary.LittleEndian.PutUint32(out[36:40], t.Size)
	binary.LittleEndian.PutUint32(out[40:44], t.Nonce)
	return out
}

// CheckMerkleBranchIndex computes the merkle root from leaf hash, branch, and leaf index.
func CheckMerkleBranchIndex(leaf [32]byte, branch [][32]byte, index uint32) [32]byte {
	cur := leaf
	for _, step := range branch {
		var pair [64]byte
		if (index & 1) != 0 {
			copy(pair[:32], step[:])
			copy(pair[32:], cur[:])
		} else {
			copy(pair[:32], cur[:])
			copy(pair[32:], step[:])
		}
		cur = DoubleSHA256(pair[:])
		index >>= 1
	}
	return cur
}

// BuildAuxPowHex serializes a consensus-valid CAuxPow proof for submitauxblock.
//   - parentCoinbaseNonWit: non-witness serialized parent coinbase transaction
//   - parentHeader: 80-byte parent block header
//   - parentCoinbaseBranch: parent block's merkle branch for tx index 0 (coinbase)
//   - chainBranch: aux chain's merkle branch inside the AuxMerkleTree
//   - chainIndex: aux chain's slot index in the AuxMerkleTree
func BuildAuxPowHex(
	parentCoinbaseNonWit []byte,
	parentHeader [80]byte,
	parentCoinbaseBranch [][32]byte,
	chainBranch [][32]byte,
	chainIndex uint32,
) string {
	var buf bytes.Buffer
	// 1. Parent coinbase transaction (non-witness)
	buf.Write(parentCoinbaseNonWit)
	// 2. Parent block hash (DoubleSHA256 of parent header, internal order)
	parentHash := DoubleSHA256(parentHeader[:])
	buf.Write(parentHash[:])
	// 3. Parent coinbase merkle branch + nIndex (0)
	buf.Write(EncodeVarInt(uint64(len(parentCoinbaseBranch))))
	for _, h := range parentCoinbaseBranch {
		buf.Write(h[:])
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	// 4. Aux chain merkle branch + nChainIndex
	buf.Write(EncodeVarInt(uint64(len(chainBranch))))
	for _, h := range chainBranch {
		buf.Write(h[:])
	}
	_ = binary.Write(&buf, binary.LittleEndian, chainIndex)
	// 5. 80-byte parent block header
	buf.Write(parentHeader[:])
	return hex.EncodeToString(buf.Bytes())
}

// VerifyAuxPowProof verifies an AuxPoW proof against the Dogecoin/Namecoin consensus rules
// from CAuxPow::check (auxpow.cpp). Useful for unit testing and pre-submission sanity checks.
func VerifyAuxPowProof(
	auxHashInternal [32]byte,
	chainID uint32,
	strictChainID bool,
	parentCoinbaseNonWit []byte,
	parentHeader [80]byte,
	parentCoinbaseBranch [][32]byte,
	chainBranch [][32]byte,
	chainIndex uint32,
) error {
	if len(chainBranch) > 30 {
		return errors.New("aux chain merkle branch too long")
	}
	// Check parent version chain ID rule if strict
	parentVersion := binary.LittleEndian.Uint32(parentHeader[0:4])
	parentChainID := parentVersion >> 16
	if strictChainID && parentChainID == chainID {
		return fmt.Errorf("parent block carries aux chain ID 0x%04x", chainID)
	}
	// 1. Verify parent coinbase is in parentHeader's merkle root
	cbTxid := DoubleSHA256(parentCoinbaseNonWit)
	calcMerkleRoot := CheckMerkleBranchIndex(cbTxid, parentCoinbaseBranch, 0)
	var headerMerkleRoot [32]byte
	copy(headerMerkleRoot[:], parentHeader[36:68])
	if calcMerkleRoot != headerMerkleRoot {
		return errors.New("parent coinbase merkle root mismatch")
	}
	// 2. Compute aux chain merkle root & reversed commitment
	auxRoot := CheckMerkleBranchIndex(auxHashInternal, chainBranch, chainIndex)
	revAuxRoot := ReverseBytes(auxRoot[:])

	// 3. Extract scriptSig from parentCoinbaseNonWit:
	// nVersion(4) + vinCount(1=0x01) + prevout(32) + prevIdx(4) + scriptLen(varint) + scriptSig
	if len(parentCoinbaseNonWit) < 42 {
		return errors.New("parent coinbase too short")
	}
	scriptLen := int(parentCoinbaseNonWit[41])
	if 42+scriptLen > len(parentCoinbaseNonWit) {
		return errors.New("parent coinbase scriptSig truncated")
	}
	scriptSig := parentCoinbaseNonWit[42 : 42+scriptLen]

	headIdx := bytes.Index(scriptSig, MergedMiningMagic[:])
	if headIdx < 0 {
		return errors.New("missing merged mining magic 0xfabe6d6d in parent coinbase")
	}
	if bytes.Index(scriptSig[headIdx+1:], MergedMiningMagic[:]) >= 0 {
		return errors.New("multiple merged mining headers in parent coinbase")
	}
	rootIdx := bytes.Index(scriptSig, revAuxRoot)
	if rootIdx < 0 {
		return errors.New("aux chain merkle root not found in parent coinbase")
	}
	if headIdx+4 != rootIdx {
		return errors.New("merged mining magic is not immediately before aux merkle root")
	}
	if rootIdx+32+8 > len(scriptSig) {
		return errors.New("missing merkle size and nonce after aux root")
	}
	merkleSize := binary.LittleEndian.Uint32(scriptSig[rootIdx+32 : rootIdx+36])
	merkleNonce := binary.LittleEndian.Uint32(scriptSig[rootIdx+36 : rootIdx+40])
	if merkleSize != (uint32(1) << uint32(len(chainBranch))) {
		return fmt.Errorf("merkle size %d does not match branch length %d", merkleSize, len(chainBranch))
	}
	expectedSlot := ExpectedAuxSlot(merkleNonce, chainID, uint32(len(chainBranch)))
	if chainIndex != expectedSlot {
		return fmt.Errorf("aux chain slot %d does not match expected slot %d", chainIndex, expectedSlot)
	}
	return nil
}

// --- AuxPoW RPC helpers on RPCClient ---

type rpcAuxBlockResult struct {
	Hash              string `json:"hash"`
	ChainID           uint32 `json:"chainid"`
	PreviousBlockHash string `json:"previousblockhash"`
	CoinbaseValue     int64  `json:"coinbasevalue"`
	Bits              string `json:"bits"`
	Height            int64  `json:"height"`
	Target            string `json:"target"`
}

func parseAuxBlockResult(coin string, res rpcAuxBlockResult) (*AuxBlockTemplate, error) {
	hashBytes, err := hex.DecodeString(strings.TrimSpace(res.Hash))
	if err != nil || len(hashBytes) != 32 {
		return nil, fmt.Errorf("invalid auxblock hash %q", res.Hash)
	}
	var hashInt [32]byte
	copy(hashInt[:], ReverseBytes(hashBytes))

	var target *big.Int
	if res.Bits != "" {
		b, berr := hex.DecodeString(res.Bits)
		if berr == nil && len(b) == 4 {
			target = CompactToBig(binary.BigEndian.Uint32(b))
		}
	}
	if target == nil && res.Target != "" {
		// Dogecoin's getauxblock/createauxblock returns _target in big-endian or little-endian depending on version;
		// bits is always unambiguous, so target hex is only a fallback.
		tb, terr := hex.DecodeString(strings.TrimSpace(res.Target))
		if terr == nil && len(tb) == 32 {
			target = new(big.Int).SetBytes(tb)
		}
	}
	if target == nil {
		return nil, errors.New("auxblock missing bits and target")
	}

	return &AuxBlockTemplate{
		Coin:         coin,
		HashHex:      res.Hash,
		HashInternal: hashInt,
		ChainID:      res.ChainID,
		PrevHashHex:  res.PreviousBlockHash,
		CoinbaseVal:  res.CoinbaseValue,
		BitsHex:      res.Bits,
		Height:       res.Height,
		TargetHex:    res.Target,
		Target:       target,
	}, nil
}

// CreateAuxBlock calls createauxblock <address> on an AuxPoW-capable daemon (Dogecoin, Soqucoin, Pepecoin, Bellscoin, Junkcoin).
func (c *RPCClient) CreateAuxBlock(ctx context.Context, coin, payoutAddr string) (*AuxBlockTemplate, error) {
	var res rpcAuxBlockResult
	if err := c.Call(ctx, "createauxblock", []any{payoutAddr}, &res); err != nil {
		return nil, err
	}
	return parseAuxBlockResult(coin, res)
}

// GetAuxBlock calls legacy getauxblock (no args, uses node wallet) as a fallback.
func (c *RPCClient) GetAuxBlock(ctx context.Context, coin string) (*AuxBlockTemplate, error) {
	var res rpcAuxBlockResult
	if err := c.Call(ctx, "getauxblock", nil, &res); err != nil {
		return nil, err
	}
	return parseAuxBlockResult(coin, res)
}

// SubmitAuxBlock calls submitauxblock <hash> <auxpow_hex> and returns true if accepted.
func (c *RPCClient) SubmitAuxBlock(ctx context.Context, hashHex, auxPowHex string) (bool, error) {
	var ok bool
	if err := c.Call(ctx, "submitauxblock", []any{hashHex, auxPowHex}, &ok); err != nil {
		return false, err
	}
	return ok, nil
}
