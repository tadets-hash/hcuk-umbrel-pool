package bitcoin

import (
	"errors"
	"fmt"
	"strings"
)

const (
	AddrCashP2PKH AddressType = "CashAddr (P2PKH)"
	AddrCashP2SH  AddressType = "CashAddr (P2SH)"
)

const cashAddrCharset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

func cashAddrPolymod(values []byte) uint64 {
	c := uint64(1)
	for _, d := range values {
		c0 := byte(c >> 35)
		c = ((c & 0x07ffffffff) << 5) ^ uint64(d)
		if c0&0x01 != 0 {
			c ^= 0x98f2bc8e61
		}
		if c0&0x02 != 0 {
			c ^= 0x79b76d99e2
		}
		if c0&0x04 != 0 {
			c ^= 0xf33e5fb3c4
		}
		if c0&0x08 != 0 {
			c ^= 0xae2eabe2a8
		}
		if c0&0x10 != 0 {
			c ^= 0x1e4f43e470
		}
	}
	return c ^ 1
}

func cashAddrPrefixExpand(prefix string) []byte {
	out := make([]byte, len(prefix)+1)
	for i := 0; i < len(prefix); i++ {
		out[i] = prefix[i] & 0x1f
	}
	out[len(prefix)] = 0
	return out
}

// IsCashAddrCandidate returns true if the string looks like a Bitcoin Cash CashAddr
// (with or without the bitcoincash:/bchtest:/bchreg: prefix).
func IsCashAddrCandidate(addr string) bool {
	s := strings.TrimSpace(addr)
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "bitcoincash:") || strings.HasPrefix(low, "bchtest:") || strings.HasPrefix(low, "bchreg:") {
		return true
	}
	// Prefixless CashAddr starts with q or p (mainnet/testnet) and is 42+ chars of cashAddrCharset
	if (strings.HasPrefix(low, "q") || strings.HasPrefix(low, "p")) && len(low) >= 42 && len(low) <= 55 {
		for i := 0; i < len(low); i++ {
			if strings.IndexByte(cashAddrCharset, low[i]) < 0 {
				return false
			}
		}
		return true
	}
	return false
}

// DecodeCashAddr decodes and validates a Bitcoin Cash CashAddr (P2PKH or P2SH).
// Supports bitcoincash:, bchtest:, bchreg: prefixes as well as prefixless mainnet q.../p... addresses.
func DecodeCashAddr(addr string) (*DecodedAddress, error) {
	raw := strings.TrimSpace(addr)
	if raw == "" {
		return nil, errors.New("empty cashaddr")
	}
	// Mixed case is forbidden by the CashAddr spec
	hasLower := false
	hasUpper := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c >= 'a' && c <= 'z' {
			hasLower = true
		} else if c >= 'A' && c <= 'Z' {
			hasUpper = true
		}
	}
	if hasLower && hasUpper {
		return nil, errors.New("mixed case cashaddr")
	}

	low := strings.ToLower(raw)
	prefix := "bitcoincash"
	payloadStr := low
	if idx := strings.IndexByte(low, ':'); idx >= 0 {
		prefix = low[:idx]
		payloadStr = low[idx+1:]
	}

	var network string
	switch prefix {
	case "bitcoincash":
		network = "mainnet"
	case "bchtest":
		network = "testnet"
	case "bchreg":
		network = "regtest"
	default:
		return nil, fmt.Errorf("unsupported cashaddr prefix %q", prefix)
	}

	if len(payloadStr) < 10 {
		return nil, errors.New("cashaddr payload too short")
	}
	data := make([]byte, len(payloadStr))
	for i := 0; i < len(payloadStr); i++ {
		v := strings.IndexByte(cashAddrCharset, payloadStr[i])
		if v < 0 {
			return nil, fmt.Errorf("invalid cashaddr character %q", payloadStr[i])
		}
		data[i] = byte(v)
	}

	chk := append(cashAddrPrefixExpand(prefix), data...)
	if cashAddrPolymod(chk) != 0 {
		return nil, errors.New("invalid cashaddr checksum")
	}

	// Strip 8-char (40-bit) checksum and convert 5-bit groups to 8-bit bytes (no padding)
	body5 := data[:len(data)-8]
	payload, err := convertBits(body5, 5, 8, false)
	if err != nil || len(payload) < 2 {
		return nil, errors.New("invalid cashaddr payload encoding")
	}

	versionByte := payload[0]
	hash := payload[1:]
	addrTypeBits := (versionByte >> 3) & 0x1f
	sizeBits := versionByte & 0x07

	// Standard 160-bit hash size (sizeBits == 0 -> 20 bytes)
	if sizeBits != 0 || len(hash) != 20 {
		return nil, fmt.Errorf("unsupported cashaddr hash size %d bytes", len(hash))
	}

	canonical := prefix + ":" + payloadStr
	switch addrTypeBits {
	case 0: // P2PKH
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{
			Address:      canonical,
			Type:         AddrCashP2PKH,
			Network:      network,
			ScriptPubKey: spk,
		}, nil
	case 1: // P2SH
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash...)
		spk = append(spk, 0x87)
		return &DecodedAddress{
			Address:      canonical,
			Type:         AddrCashP2SH,
			Network:      network,
			ScriptPubKey: spk,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported cashaddr type %d", addrTypeBits)
	}
}

// DecodeAddressForCoin decodes a payout address strictly according to the active coin's rules:
//   - "btc" (default): Legacy 1..., Nested SegWit 3..., Native SegWit bc1q..., Taproot bc1p... (rejects CashAddr)
//   - "bch": CashAddr (bitcoincash:q.../p..., bchtest:..., bchreg:..., or prefixless q.../p...) and Legacy 1.../3... (rejects SegWit/Taproot bc1...)
func DecodeAddressForCoin(addr, coin string) (*DecodedAddress, error) {
	switch strings.ToLower(strings.TrimSpace(coin)) {
	case "scrypt", "ltc":
		return ValidateScryptCoinAddress("ltc", addr)
	case "soq":
		return ValidateScryptCoinAddress("soq", addr)
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("empty payout address")
	}
	low := strings.ToLower(addr)
	coinNorm := strings.ToLower(strings.TrimSpace(coin))
	if coinNorm == "dgb" {
		return DecodeDigiByteAddress(addr)
	}
	if strings.HasPrefix(low, "dgb1") || strings.HasPrefix(low, "dgbt1") || strings.HasPrefix(low, "dgbrt1") {
		return nil, fmt.Errorf("DigiByte (dgb1...) addresses are not valid on the %s pool", strings.ToUpper(coinNorm))
	}
	if coinNorm == "bch" {
		if strings.HasPrefix(low, "bc1") || strings.HasPrefix(low, "tb1") || strings.HasPrefix(low, "bcrt1") {
			return nil, errors.New("SegWit/Taproot addresses (bc1...) are not valid on Bitcoin Cash (BCH); use a CashAddr (bitcoincash:q...) or Legacy (1...) address")
		}
		if IsCashAddrCandidate(addr) {
			return DecodeCashAddr(addr)
		}
		dec, err := decodeBase58Address(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid BCH address: %w", err)
		}
		if dec.Type == AddrP2SH {
			dec.Type = "Legacy P2SH"
		}
		return dec, nil
	}
	// BTC mode: reject CashAddr explicitly
	if strings.HasPrefix(low, "bitcoincash:") || strings.HasPrefix(low, "bchtest:") || strings.HasPrefix(low, "bchreg:") {
		return nil, errors.New("Bitcoin Cash CashAddr addresses are not valid on the BTC pool; use a Bitcoin address (bc1q..., bc1p..., 3..., or 1...)")
	}
	return DecodeAddress(addr)
}
