package bitcoin

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const (
	LockedCoinbaseTag     = "Sortem Venor"
	MaxCoinbaseScriptSize = 100
	Extranonce1Size       = 4
	Extranonce2Size       = 4
)

type TxOutput struct {
	ValueSats    int64
	ScriptPubKey []byte
	Address      string // informational
}

// DoubleSHA256 computes SHA256(SHA256(b)).
func DoubleSHA256(b []byte) [32]byte {
	h1 := sha256.Sum256(b)
	return sha256.Sum256(h1[:])
}

// ReverseBytes returns a reversed copy of b.
func ReverseBytes(b []byte) []byte {
	out := make([]byte, len(b))
	for i := range b {
		out[i] = b[len(b)-1-i]
	}
	return out
}

// EncodeVarInt encodes a Bitcoin CompactSize unsigned integer.
func EncodeVarInt(n uint64) []byte {
	switch {
	case n < 0xfd:
		return []byte{byte(n)}
	case n <= 0xffff:
		b := make([]byte, 3)
		b[0] = 0xfd
		binary.LittleEndian.PutUint16(b[1:], uint16(n))
		return b
	case n <= 0xffffffff:
		b := make([]byte, 5)
		b[0] = 0xfe
		binary.LittleEndian.PutUint32(b[1:], uint32(n))
		return b
	default:
		b := make([]byte, 9)
		b[0] = 0xff
		binary.LittleEndian.PutUint64(b[1:], n)
		return b
	}
}

// EncodeBIP34Height encodes block height as CScript minimal little-endian integer push (BIP34).
func EncodeBIP34Height(height int64) []byte {
	if height == 0 {
		return []byte{0x00} // OP_0
	}
	if height >= 1 && height <= 16 {
		return []byte{byte(0x50 + height)} // OP_1..OP_16 (matches Bitcoin Core CScript() << nHeight)
	}
	var le []byte
	v := height
	for v > 0 {
		le = append(le, byte(v&0xff))
		v >>= 8
	}
	// If MSB has sign bit set, append 0x00 so CScriptNum interprets as positive
	if le[len(le)-1]&0x80 != 0 {
		le = append(le, 0x00)
	}
	out := make([]byte, 0, 1+len(le))
	out = append(out, byte(len(le)))
	out = append(out, le...)
	return out
}

// NormalizeExtranonce2Size returns 8 when n == 8 (hashrate rental mode), else 4 (default).
func NormalizeExtranonce2Size(n int) int {
	if n == 8 {
		return 8
	}
	return Extranonce2Size
}

// CoinbaseTagBytes builds the dual coinbase tag ("Sortem Venor" + custom tag) using default 4-byte extranonce2.
func CoinbaseTagBytes(height int64, customTag string) (tagBytes []byte, totalScriptLen int, maxCustomBytes int, err error) {
	return CoinbaseTagBytesWithExtranonce(height, customTag, Extranonce2Size)
}

// CoinbaseTagBytesWithExtranonce builds the dual coinbase tag for a configurable extranonce2 byte size (4 or 8).
func CoinbaseTagBytesWithExtranonce(height int64, customTag string, en2Size int) (tagBytes []byte, totalScriptLen int, maxCustomBytes int, err error) {
	en2Size = NormalizeExtranonce2Size(en2Size)
	bip34 := EncodeBIP34Height(height)
	prefix := LockedCoinbaseTag
	custom := strings.TrimSpace(customTag)

	baseOverhead := len(bip34) + Extranonce1Size + en2Size + len(prefix)
	if custom != "" {
		baseOverhead++ // separating space
	}
	_ = baseOverhead
	maxCustomBytes = MaxCoinbaseScriptSize - (len(bip34) + Extranonce1Size + en2Size + len(prefix) + 1)
	if maxCustomBytes < 0 {
		maxCustomBytes = 0
	}

	fullTag := prefix
	if custom != "" {
		fullTag = prefix + " " + custom
	}
	tagBytes = []byte(fullTag)
	totalScriptLen = len(bip34) + Extranonce1Size + en2Size + len(tagBytes)
	if totalScriptLen > MaxCoinbaseScriptSize {
		return nil, totalScriptLen, maxCustomBytes, fmt.Errorf("coinbase scriptSig %d bytes exceeds 100-byte consensus limit", totalScriptLen)
	}
	return tagBytes, totalScriptLen, maxCustomBytes, nil
}

// BuildCoinbaseParts builds Stratum V1 coinb1 and coinb2 using the default 4-byte extranonce2.
func BuildCoinbaseParts(height int64, customTag string, outputs []TxOutput, witnessCommitmentHex string) (coinb1 []byte, coinb2 []byte, err error) {
	return BuildCoinbasePartsWithExtranonce(height, customTag, outputs, witnessCommitmentHex, Extranonce2Size)
}

// BuildCoinbasePartsWithExtranonce builds Stratum coinb1 and coinb2 for a configurable extranonce2 size (4 or 8 bytes).
// If witnessCommitmentHex is non-empty, a 0-satoshi OP_RETURN output with that scriptPubKey is appended.
func BuildCoinbasePartsWithExtranonce(height int64, customTag string, outputs []TxOutput, witnessCommitmentHex string, en2Size int) (coinb1 []byte, coinb2 []byte, err error) {
	if len(outputs) == 0 {
		return nil, nil, errors.New("coinbase requires at least one payout output")
	}
	bip34 := EncodeBIP34Height(height)
	tagBytes, scriptLen, _, err := CoinbaseTagBytesWithExtranonce(height, customTag, en2Size)
	if err != nil {
		return nil, nil, err
	}

	// coinb1:
	// - nVersion (4 bytes LE, 2)
	// - vin count (1 byte = 0x01)
	// - prevout hash (32 zero bytes)
	// - prevout index (0xffffffff)
	// - scriptSig length (varint)
	// - BIP34 height bytes + tagBytes
	var b1 bytes.Buffer
	_ = binary.Write(&b1, binary.LittleEndian, uint32(2))
	b1.WriteByte(0x01)
	b1.Write(make([]byte, 32))
	b1.Write([]byte{0xff, 0xff, 0xff, 0xff})
	b1.Write(EncodeVarInt(uint64(scriptLen)))
	b1.Write(bip34)
	b1.Write(tagBytes)

	// (extranonce1 + extranonce2 go right between coinb1 and coinb2)

	// coinb2:
	// - nSequence (0xffffffff)
	// - vout count
	// - outputs (+ optional SegWit witness commitment output)
	// - nLockTime (0x00000000)
	allOuts := make([]TxOutput, 0, len(outputs)+1)
	allOuts = append(allOuts, outputs...)
	if witnessCommitmentHex != "" {
		wc, decErr := hex.DecodeString(witnessCommitmentHex)
		if decErr != nil {
			return nil, nil, fmt.Errorf("invalid witness commitment hex: %w", decErr)
		}
		allOuts = append(allOuts, TxOutput{ValueSats: 0, ScriptPubKey: wc})
	}

	var b2 bytes.Buffer
	b2.Write([]byte{0xff, 0xff, 0xff, 0xff})
	b2.Write(EncodeVarInt(uint64(len(allOuts))))
	for _, o := range allOuts {
		_ = binary.Write(&b2, binary.LittleEndian, uint64(o.ValueSats))
		b2.Write(EncodeVarInt(uint64(len(o.ScriptPubKey))))
		b2.Write(o.ScriptPubKey)
	}
	_ = binary.Write(&b2, binary.LittleEndian, uint32(0))

	return b1.Bytes(), b2.Bytes(), nil
}

// AssembleCoinbaseNonWitness concatenates coinb1 + extranonce1 + extranonce2 + coinb2.
func AssembleCoinbaseNonWitness(coinb1, extranonce1, extranonce2, coinb2 []byte) []byte {
	out := make([]byte, 0, len(coinb1)+len(extranonce1)+len(extranonce2)+len(coinb2))
	out = append(out, coinb1...)
	out = append(out, extranonce1...)
	out = append(out, extranonce2...)
	out = append(out, coinb2...)
	return out
}

// AssembleCoinbaseForBlock produces the SegWit-encoded coinbase (if hasWitness) for submitblock.
func AssembleCoinbaseForBlock(coinb1, extranonce1, extranonce2, coinb2 []byte, hasWitness bool) []byte {
	raw := AssembleCoinbaseNonWitness(coinb1, extranonce1, extranonce2, coinb2)
	if !hasWitness {
		return raw
	}
	// Insert marker=0x00, flag=0x01 after 4-byte nVersion, and witness stack before 4-byte nLockTime
	var buf bytes.Buffer
	buf.Write(raw[:4])                        // nVersion
	buf.Write([]byte{0x00, 0x01})             // SegWit marker & flag
	buf.Write(raw[4 : len(raw)-4])            // vin + vout
	buf.Write([]byte{0x01, 0x20})             // 1 witness item, 32 bytes
	buf.Write(make([]byte, 32))               // 32-byte zero witness reserved value
	buf.Write(raw[len(raw)-4:])               // nLockTime
	return buf.Bytes()
}

// ComputeMerkleBranch returns the Stratum V1 merkle branch (array of 32-byte internal-order hashes)
// for a block whose transactions after the coinbase have the given internal-order txids.
func ComputeMerkleBranch(txidHashes [][32]byte) [][32]byte {
	if len(txidHashes) == 0 {
		return nil
	}
	// Build tree with placeholder at index 0 (coinbase)
	level := make([][32]byte, len(txidHashes)+1)
	copy(level[1:], txidHashes)

	var branch [][32]byte
	for len(level) > 1 {
		branch = append(branch, level[1])
		if len(level)%2 == 1 {
			level = append(level, level[len(level)-1])
		}
		next := make([][32]byte, len(level)/2)
		for i := 1; i < len(next); i++ {
			var pair [64]byte
			copy(pair[:32], level[2*i][:])
			copy(pair[32:], level[2*i+1][:])
			next[i] = DoubleSHA256(pair[:])
		}
		level = next
	}
	return branch
}

// ComputeMerkleRoot combines coinbaseTxid (internal order) with merkleBranch (internal order).
func ComputeMerkleRoot(coinbaseTxid [32]byte, branch [][32]byte) [32]byte {
	cur := coinbaseTxid
	for _, sibling := range branch {
		var pair [64]byte
		copy(pair[:32], cur[:])
		copy(pair[32:], sibling[:])
		cur = DoubleSHA256(pair[:])
	}
	return cur
}

// StratumPrevHash converts a Bitcoin RPC previousblockhash (big-endian display hex)
// into Stratum V1 prevhash format (8 4-byte words in reversed word order).
func StratumPrevHash(rpcPrevHashHex string) (string, error) {
	b, err := hex.DecodeString(rpcPrevHashHex)
	if err != nil || len(b) != 32 {
		return "", errors.New("invalid previousblockhash hex")
	}
	out := make([]byte, 32)
	for i := 0; i < 8; i++ {
		copy(out[i*4:(i+1)*4], b[(7-i)*4:(8-i)*4])
	}
	return hex.EncodeToString(out), nil
}

// BuildBlockHeader constructs the 80-byte Bitcoin block header.
// prevHashInternal is 32-byte internal byte order (full reverse of RPC hex).
// merkleRootInternal is 32-byte internal byte order.
func BuildBlockHeader(version uint32, prevHashInternal [32]byte, merkleRootInternal [32]byte, ntime uint32, nbits uint32, nonce uint32) [80]byte {
	var hdr [80]byte
	binary.LittleEndian.PutUint32(hdr[0:4], version)
	copy(hdr[4:36], prevHashInternal[:])
	copy(hdr[36:68], merkleRootInternal[:])
	binary.LittleEndian.PutUint32(hdr[68:72], ntime)
	binary.LittleEndian.PutUint32(hdr[72:76], nbits)
	binary.LittleEndian.PutUint32(hdr[76:80], nonce)
	return hdr
}

// SerializeBlock builds the full raw block hex ready for Bitcoin Core submitblock.
func SerializeBlock(header [80]byte, coinbaseTx []byte, txsRawHex []string) (string, error) {
	var buf bytes.Buffer
	buf.Write(header[:])
	buf.Write(EncodeVarInt(uint64(1 + len(txsRawHex))))
	buf.Write(coinbaseTx)
	for _, txHex := range txsRawHex {
		raw, err := hex.DecodeString(txHex)
		if err != nil {
			return "", fmt.Errorf("invalid tx hex: %w", err)
		}
		buf.Write(raw)
	}
	return hex.EncodeToString(buf.Bytes()), nil
}

// CompactToBig converts Bitcoin nBits compact format to a 256-bit target big.Int.
func CompactToBig(compact uint32) *big.Int {
	mantissa := compact & 0x007fffff
	isNegative := (compact & 0x00800000) != 0
	exponent := uint(compact >> 24)
	var bn *big.Int
	if exponent <= 3 {
		mantissa >>= 8 * (3 - exponent)
		bn = big.NewInt(int64(mantissa))
	} else {
		bn = big.NewInt(int64(mantissa))
		bn.Lsh(bn, 8*(exponent-3))
	}
	if isNegative {
		bn.Neg(bn)
	}
	return bn
}

// Diff1Target is the Bitcoin difficulty-1 target (0x00000000ffff0000...0000).
var Diff1Target = CompactToBig(0x1d00ffff)

// HashToBig converts a 32-byte internal-order block hash to a big.Int (big-endian numeric value).
func HashToBig(hashInternal [32]byte) *big.Int {
	be := ReverseBytes(hashInternal[:])
	return new(big.Int).SetBytes(be)
}

// HashToDifficulty computes the Bitcoin share difficulty of an internal-order block hash.
func HashToDifficulty(hashInternal [32]byte) float64 {
	hv := HashToBig(hashInternal)
	if hv.Sign() <= 0 {
		return 0
	}
	num := new(big.Float).SetInt(Diff1Target)
	den := new(big.Float).SetInt(hv)
	res, _ := new(big.Float).Quo(num, den).Float64()
	return res
}

// DifficultyToTarget returns the 256-bit target for a given share difficulty.
func DifficultyToTarget(diff float64) *big.Int {
	if diff <= 0 {
		return new(big.Int).Set(Diff1Target)
	}
	num := new(big.Float).SetInt(Diff1Target)
	den := new(big.Float).SetFloat64(diff)
	q := new(big.Float).Quo(num, den)
	out, _ := q.Int(nil)
	return out
}


// BuildCoinbasePartsWithAux builds Stratum coinb1 and coinb2 with an optional AuxPoW
// merged-mining commitment (44 bytes: 0xfabe6d6d || rev(auxRoot) || sizeLE || nonceLE)
// embedded in the coinbase scriptSig immediately after BIP34 height.
func BuildCoinbasePartsWithAux(height int64, customTag string, auxCommitment []byte, outputs []TxOutput, witnessCommitmentHex string, en2Size int) (coinb1 []byte, coinb2 []byte, err error) {
	if len(auxCommitment) == 0 {
		return BuildCoinbasePartsWithExtranonce(height, customTag, outputs, witnessCommitmentHex, en2Size)
	}
	if len(outputs) == 0 {
		return nil, nil, errors.New("coinbase requires at least one payout output")
	}
	if en2Size <= 0 {
		en2Size = Extranonce2Size
	}
	bip34 := EncodeBIP34Height(height)
	// Total coinbase scriptSig MUST be <= 100 bytes per consensus:
	// len(bip34) + len(auxCommitment) + len(tag) + Extranonce1Size + en2Size <= 100
	maxTag := 100 - len(bip34) - len(auxCommitment) - Extranonce1Size - en2Size
	if maxTag < 0 {
		return nil, nil, fmt.Errorf("aux commitment + extranonce exceeds 100-byte coinbase scriptSig limit (avail=%d)", maxTag)
	}
	tagBytes := []byte(strings.TrimSpace(customTag))
	if len(tagBytes) > maxTag {
		tagBytes = tagBytes[:maxTag]
	}
	scriptLen := len(bip34) + len(auxCommitment) + len(tagBytes) + Extranonce1Size + en2Size

	var b1 bytes.Buffer
	_ = binary.Write(&b1, binary.LittleEndian, uint32(2))
	b1.WriteByte(0x01)
	b1.Write(make([]byte, 32))
	b1.Write([]byte{0xff, 0xff, 0xff, 0xff})
	b1.Write(EncodeVarInt(uint64(scriptLen)))
	b1.Write(bip34)
	b1.Write(auxCommitment)
	b1.Write(tagBytes)

	allOuts := make([]TxOutput, 0, len(outputs)+1)
	allOuts = append(allOuts, outputs...)
	if witnessCommitmentHex != "" {
		wc, decErr := hex.DecodeString(witnessCommitmentHex)
		if decErr != nil {
			return nil, nil, fmt.Errorf("invalid witness commitment hex: %w", decErr)
		}
		allOuts = append(allOuts, TxOutput{ValueSats: 0, ScriptPubKey: wc})
	}

	var b2 bytes.Buffer
	b2.Write([]byte{0xff, 0xff, 0xff, 0xff})
	b2.Write(EncodeVarInt(uint64(len(allOuts))))
	for _, o := range allOuts {
		_ = binary.Write(&b2, binary.LittleEndian, uint64(o.ValueSats))
		b2.Write(EncodeVarInt(uint64(len(o.ScriptPubKey))))
		b2.Write(o.ScriptPubKey)
	}
	_ = binary.Write(&b2, binary.LittleEndian, uint32(0))
	return b1.Bytes(), b2.Bytes(), nil
}
