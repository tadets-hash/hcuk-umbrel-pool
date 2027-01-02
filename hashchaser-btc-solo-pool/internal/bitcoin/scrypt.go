package bitcoin

import (
	"math/big"

	"golang.org/x/crypto/scrypt"
)

// ScryptDiff1Target is the Litecoin / Dogecoin Scrypt difficulty-1 target:
// 0x0000ffff00000000000000000000000000000000000000000000000000000000 (2^224 approx,
// i.e. 65536 = 2^16 hashes on average per diff-1 share).
var ScryptDiff1Target = func() *big.Int {
	t := new(big.Int).SetUint64(0xffff)
	t.Lsh(t, 208)
	return t
}()

// ScryptHash computes Scrypt(N=1024, r=1, p=1, dkLen=32) over an 80-byte block header.
// Returned bytes are in internal little-endian order (same order as DoubleSHA256).
func ScryptHash(header80 []byte) [32]byte {
	dk, err := scrypt.Key(header80, header80, 1024, 1, 1, 32)
	var out [32]byte
	if err == nil && len(dk) == 32 {
		copy(out[:], dk)
	}
	return out
}

// ScryptHashToDifficulty computes the Scrypt share difficulty of an internal-order Scrypt PoW hash.
func ScryptHashToDifficulty(hashInternal [32]byte) float64 {
	h := HashToBig(hashInternal)
	if h.Sign() <= 0 {
		return 1e30
	}
	num := new(big.Float).SetPrec(256).SetInt(ScryptDiff1Target)
	den := new(big.Float).SetPrec(256).SetInt(h)
	f, _ := new(big.Float).Quo(num, den).Float64()
	return f
}

// ScryptDifficultyToTarget converts a Scrypt Stratum difficulty to a 256-bit target.
func ScryptDifficultyToTarget(diff float64) *big.Int {
	if diff <= 0 {
		return new(big.Int).Set(ScryptDiff1Target)
	}
	num := new(big.Float).SetPrec(256).SetInt(ScryptDiff1Target)
	den := new(big.Float).SetPrec(256).SetFloat64(diff)
	res, _ := new(big.Float).Quo(num, den).Int(nil)
	if res == nil || res.Sign() <= 0 {
		return big.NewInt(1)
	}
	return res
}
