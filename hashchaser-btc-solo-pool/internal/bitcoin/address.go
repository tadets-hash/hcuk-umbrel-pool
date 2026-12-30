package bitcoin

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

type AddressType string

const (
	AddrP2PKH  AddressType = "Legacy (P2PKH)"
	AddrP2SH   AddressType = "Nested SegWit (P2SH)"
	AddrP2WPKH AddressType = "Native SegWit (P2WPKH)"
	AddrP2WSH  AddressType = "Native SegWit (P2WSH)"
	AddrP2TR   AddressType = "Taproot (P2TR)"
)

type DecodedAddress struct {
	Address      string
	Type         AddressType
	Network      string // "mainnet", "testnet", "regtest"
	ScriptPubKey []byte
}

// ShortenAddress formats a Bitcoin address like "bc1q9f…4k2m"
func ShortenAddress(addr string) string {
	if len(addr) <= 12 {
		return addr
	}
	if idx := strings.IndexByte(addr, ':'); idx > 0 && idx+7 < len(addr) {
		return addr[:idx+6] + "…" + addr[len(addr)-4:]
	}
	return addr[:6] + "…" + addr[len(addr)-4:]
}

// ParseWorkerUser splits "<address>.<worker>" into address and worker name.
func ParseWorkerUser(raw string) (addr string, worker string) {
	raw = strings.TrimSpace(raw)
	if idx := strings.IndexByte(raw, '.'); idx >= 0 {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+1:])
	}
	return raw, "default"
}

// DecodeAddress decodes any valid Bitcoin address (Legacy 1../m../n.., Nested SegWit 3../2..,
// Native SegWit bc1q../tb1q../bcrt1q.., Taproot bc1p../tb1p../bcrt1p..) and returns its scriptPubKey.
func DecodeAddress(addr string) (*DecodedAddress, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("empty bitcoin address")
	}

	lower := strings.ToLower(addr)
	if strings.HasPrefix(lower, "bc1") || strings.HasPrefix(lower, "tb1") || strings.HasPrefix(lower, "bcrt1") {
		return decodeBech32Address(addr)
	}
	return decodeBase58Address(addr)
}

// --- Base58Check ---

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

func base58Decode(s string) ([]byte, error) {
	result := big.NewInt(0)
	base := big.NewInt(58)
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(base58Alphabet, s[i])
		if idx < 0 {
			return nil, fmt.Errorf("invalid base58 character %q", s[i])
		}
		result.Mul(result, base)
		result.Add(result, big.NewInt(int64(idx)))
	}
	decoded := result.Bytes()
	leadingZeros := 0
	for i := 0; i < len(s) && s[i] == '1'; i++ {
		leadingZeros++
	}
	out := make([]byte, leadingZeros+len(decoded))
	copy(out[leadingZeros:], decoded)
	return out, nil
}

func decodeBase58Address(addr string) (*DecodedAddress, error) {
	raw, err := base58Decode(addr)
	if err != nil {
		return nil, err
	}
	if len(raw) != 25 {
		return nil, fmt.Errorf("invalid base58check length %d (want 25)", len(raw))
	}
	payload := raw[:21]
	checksum := raw[21:]
	h1 := sha256.Sum256(payload)
	h2 := sha256.Sum256(h1[:])
	if !bytes.Equal(checksum, h2[:4]) {
		return nil, errors.New("invalid base58check checksum")
	}

	version := payload[0]
	hash160 := payload[1:]

	switch version {
	case 0x00: // Mainnet P2PKH (1...)
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{Address: addr, Type: AddrP2PKH, Network: "mainnet", ScriptPubKey: spk}, nil
	case 0x6f: // Testnet/Regtest P2PKH (m.../n...)
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{Address: addr, Type: AddrP2PKH, Network: "testnet", ScriptPubKey: spk}, nil
	case 0x05: // Mainnet P2SH (3...)
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x87)
		return &DecodedAddress{Address: addr, Type: AddrP2SH, Network: "mainnet", ScriptPubKey: spk}, nil
	case 0xc4: // Testnet/Regtest P2SH (2...)
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x87)
		return &DecodedAddress{Address: addr, Type: AddrP2SH, Network: "testnet", ScriptPubKey: spk}, nil
	default:
		return nil, fmt.Errorf("unsupported base58 version byte 0x%02x", version)
	}
}

// --- Bech32 / Bech32m (BIP173 & BIP350) ---

const bech32Charset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

const (
	bech32Const  = 1
	bech32mConst = 0x2bc830a3
)

func bech32Polymod(values []byte) uint32 {
	gen := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	chk := uint32(1)
	for _, v := range values {
		b := chk >> 25
		chk = ((chk & 0x1ffffff) << 5) ^ uint32(v)
		for i := 0; i < 5; i++ {
			if (b>>uint(i))&1 != 0 {
				chk ^= gen[i]
			}
		}
	}
	return chk
}

func bech32HRPExpand(hrp string) []byte {
	ret := make([]byte, 0, len(hrp)*2+1)
	for i := 0; i < len(hrp); i++ {
		ret = append(ret, hrp[i]>>5)
	}
	ret = append(ret, 0)
	for i := 0; i < len(hrp); i++ {
		ret = append(ret, hrp[i]&31)
	}
	return ret
}

func convertBits(data []byte, fromBits, toBits uint, pad bool) ([]byte, error) {
	acc := uint32(0)
	bits := uint(0)
	maxv := uint32((1 << toBits) - 1)
	var ret []byte
	for _, value := range data {
		if uint32(value)>>fromBits != 0 {
			return nil, errors.New("invalid data range in convertBits")
		}
		acc = (acc << fromBits) | uint32(value)
		bits += fromBits
		for bits >= toBits {
			bits -= toBits
			ret = append(ret, byte((acc>>bits)&maxv))
		}
	}
	if pad {
		if bits > 0 {
			ret = append(ret, byte((acc<<(toBits-bits))&maxv))
		}
	} else if bits >= fromBits || ((acc<<(toBits-bits))&maxv) != 0 {
		return nil, errors.New("invalid padding in convertBits")
	}
	return ret, nil
}

func decodeBech32Address(addr string) (*DecodedAddress, error) {
	// Reject mixed case
	if addr != strings.ToLower(addr) && addr != strings.ToUpper(addr) {
		return nil, errors.New("mixed case bech32 address")
	}
	lower := strings.ToLower(addr)
	pos := strings.LastIndexByte(lower, '1')
	if pos < 1 || pos+7 > len(lower) || len(lower) > 90 {
		return nil, errors.New("invalid bech32 separator or length")
	}
	hrp := lower[:pos]
	dataPart := lower[pos+1:]
	data := make([]byte, len(dataPart))
	for i := 0; i < len(dataPart); i++ {
		idx := strings.IndexByte(bech32Charset, dataPart[i])
		if idx < 0 {
			return nil, fmt.Errorf("invalid bech32 character %q", dataPart[i])
		}
		data[i] = byte(idx)
	}

	expanded := append(bech32HRPExpand(hrp), data...)
	pm := bech32Polymod(expanded)

	var isBech32m bool
	switch pm {
	case bech32Const:
		isBech32m = false
	case bech32mConst:
		isBech32m = true
	default:
		return nil, errors.New("invalid bech32/bech32m checksum")
	}

	payload := data[:len(data)-6]
	if len(payload) < 1 {
		return nil, errors.New("empty witness payload")
	}
	witVer := payload[0]
	if witVer > 16 {
		return nil, fmt.Errorf("invalid witness version %d", witVer)
	}
	if witVer == 0 && isBech32m {
		return nil, errors.New("witness v0 must use bech32, not bech32m")
	}
	if witVer > 0 && !isBech32m {
		return nil, errors.New("witness v1+ must use bech32m")
	}

	prog, err := convertBits(payload[1:], 5, 8, false)
	if err != nil {
		return nil, err
	}
	if len(prog) < 2 || len(prog) > 40 {
		return nil, fmt.Errorf("invalid witness program length %d", len(prog))
	}
	if witVer == 0 && len(prog) != 20 && len(prog) != 32 {
		return nil, fmt.Errorf("witness v0 program must be 20 or 32 bytes, got %d", len(prog))
	}
	if witVer == 1 && len(prog) != 32 {
		return nil, fmt.Errorf("taproot witness v1 program must be 32 bytes, got %d", len(prog))
	}

	var netName string
	switch hrp {
	case "bc":
		netName = "mainnet"
	case "tb":
		netName = "testnet"
	case "bcrt":
		netName = "regtest"
	default:
		return nil, fmt.Errorf("unsupported bech32 hrp %q", hrp)
	}

	var op byte
	if witVer == 0 {
		op = 0x00
	} else {
		op = 0x50 + witVer
	}
	spk := make([]byte, 0, 2+len(prog))
	spk = append(spk, op, byte(len(prog)))
	spk = append(spk, prog...)

	var aType AddressType
	switch {
	case witVer == 0 && len(prog) == 20:
		aType = AddrP2WPKH
	case witVer == 0 && len(prog) == 32:
		aType = AddrP2WSH
	case witVer == 1 && len(prog) == 32:
		aType = AddrP2TR
	default:
		aType = AddressType(fmt.Sprintf("SegWit v%d", witVer))
	}

	return &DecodedAddress{
		Address:      addr,
		Type:         aType,
		Network:      netName,
		ScriptPubKey: spk,
	}, nil
}
