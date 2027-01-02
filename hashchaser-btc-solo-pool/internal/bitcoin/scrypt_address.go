package bitcoin

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

// ValidateScryptCoinAddress validates a payout address for any of the 6 Scrypt coins
// (ltc, doge, soq, pep, bells, jkc) using verified mainnet/testnet/regtest prefixes and checksums.
func ValidateScryptCoinAddress(coin, addr string) (*DecodedAddress, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("empty payout address")
	}
	c := strings.ToLower(strings.TrimSpace(coin))
	lower := strings.ToLower(addr)

	switch c {
	case "ltc", "scrypt":
		if strings.HasPrefix(lower, "ltc1") || strings.HasPrefix(lower, "tltc1") || strings.HasPrefix(lower, "rltc1") {
			return decodeBech32WithHRPs(addr, map[string]string{"ltc": "mainnet", "tltc": "testnet", "rltc": "regtest"})
		}
		return decodeBase58WithVersions(addr,
			map[byte]string{48: "mainnet", 111: "testnet"},          // P2PKH: L..., m/n...
			map[byte]string{50: "mainnet", 5: "mainnet", 58: "testnet", 196: "testnet"}, // P2SH: M..., 3..., Q..., 2...
		)

	case "doge":
		return decodeBase58WithVersions(addr,
			map[byte]string{30: "mainnet", 113: "testnet", 111: "regtest"}, // P2PKH: D..., n..., m/n...
			map[byte]string{22: "mainnet", 196: "testnet"},                  // P2SH: 9.../A..., 2...
		)

	case "soq":
		if strings.HasPrefix(lower, "sq1") || strings.HasPrefix(lower, "ssq1") || strings.HasPrefix(lower, "tsq1") || strings.HasPrefix(lower, "rsq1") {
			return decodeBech32WithHRPs(addr, map[string]string{"sq": "mainnet", "ssq": "testnet", "tsq": "testnet", "rsq": "regtest"})
		}
		// Soqucoin legacy Base58 uses 2-byte prefixes on mainnet ([63,22] P2PKH, [9,18] P2SH) and 1-byte on testnet/regtest (113, 111, 196)
		if d, err := decodeBase58TwoByte(addr, [2]byte{63, 22}, [2]byte{9, 18}); err == nil {
			return d, nil
		}
		return decodeBase58WithVersions(addr,
			map[byte]string{113: "testnet", 111: "regtest"},
			map[byte]string{196: "testnet"},
		)

	case "pep":
		return decodeBase58WithVersions(addr,
			map[byte]string{56: "mainnet", 113: "testnet", 111: "regtest"}, // P2PKH: P...
			map[byte]string{22: "mainnet", 196: "testnet"},                  // P2SH: 9.../A...
		)

	case "bells":
		if strings.HasPrefix(lower, "bel1") || strings.HasPrefix(lower, "tbel1") || strings.HasPrefix(lower, "tb1") || strings.HasPrefix(lower, "bcrt1") {
			return decodeBech32WithHRPs(addr, map[string]string{"bel": "mainnet", "tbel": "testnet", "tb": "testnet", "bcrt": "regtest"})
		}
		return decodeBase58WithVersions(addr,
			map[byte]string{25: "mainnet", 33: "testnet", 111: "regtest"}, // P2PKH: B...
			map[byte]string{30: "mainnet", 22: "testnet", 196: "regtest"}, // P2SH: D...
		)

	case "jkc":
		if strings.HasPrefix(lower, "jc1") || strings.HasPrefix(lower, "tjc1") || strings.HasPrefix(lower, "rjc1") {
			return decodeBech32WithHRPs(addr, map[string]string{"jc": "mainnet", "tjc": "testnet", "rjc": "regtest"})
		}
		return decodeBase58WithVersions(addr,
			map[byte]string{16: "mainnet", 111: "testnet"}, // P2PKH: 7...
			map[byte]string{5: "mainnet", 196: "testnet"},  // P2SH: 3...
		)

	default:
		return nil, fmt.Errorf("unsupported Scrypt coin %q", coin)
	}
}

func decodeBase58WithVersions(addr string, p2pkh map[byte]string, p2sh map[byte]string) (*DecodedAddress, error) {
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
	ver := payload[0]
	hash160 := payload[1:]
	if net, ok := p2pkh[ver]; ok {
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{Address: addr, Type: AddrP2PKH, Network: net, ScriptPubKey: spk}, nil
	}
	if net, ok := p2sh[ver]; ok {
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x87)
		return &DecodedAddress{Address: addr, Type: AddrP2SH, Network: net, ScriptPubKey: spk}, nil
	}
	return nil, fmt.Errorf("address version byte 0x%02x (%d) does not match this coin", ver, ver)
}

func decodeBase58TwoByte(addr string, p2pkhPrefix, p2shPrefix [2]byte) (*DecodedAddress, error) {
	raw, err := base58Decode(addr)
	if err != nil {
		return nil, err
	}
	if len(raw) != 26 {
		return nil, fmt.Errorf("invalid 2-byte prefix base58check length %d", len(raw))
	}
	payload := raw[:22]
	checksum := raw[22:]
	h1 := sha256.Sum256(payload)
	h2 := sha256.Sum256(h1[:])
	if !bytes.Equal(checksum, h2[:4]) {
		return nil, errors.New("invalid base58check checksum")
	}
	pref := [2]byte{payload[0], payload[1]}
	hash160 := payload[2:]
	if pref == p2pkhPrefix {
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{Address: addr, Type: AddrP2PKH, Network: "mainnet", ScriptPubKey: spk}, nil
	}
	if pref == p2shPrefix {
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x87)
		return &DecodedAddress{Address: addr, Type: AddrP2SH, Network: "mainnet", ScriptPubKey: spk}, nil
	}
	return nil, errors.New("unrecognized 2-byte base58 prefix")
}

func decodeBech32WithHRPs(addr string, hrpNets map[string]string) (*DecodedAddress, error) {
	if addr != strings.ToLower(addr) && addr != strings.ToUpper(addr) {
		return nil, errors.New("mixed case bech32 address")
	}
	lower := strings.ToLower(addr)
	pos := strings.LastIndexByte(lower, '1')
	if pos < 1 || pos+7 > len(lower) || len(lower) > 90 {
		return nil, errors.New("invalid bech32 separator or length")
	}
	hrp := lower[:pos]
	net, ok := hrpNets[hrp]
	if !ok {
		return nil, fmt.Errorf("unexpected bech32 HRP %q for this coin", hrp)
	}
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
	var addrType AddressType
	var verOp byte
	if witVer == 0 {
		verOp = 0x00
		if len(prog) == 20 {
			addrType = AddrP2WPKH
		} else if len(prog) == 32 {
			addrType = AddrP2WSH
		} else {
			return nil, fmt.Errorf("witness v0 program must be 20 or 32 bytes, got %d", len(prog))
		}
	} else {
		verOp = 0x50 + witVer
		if witVer == 1 && len(prog) == 32 {
			addrType = AddrP2TR
		} else {
			addrType = AddressType("WITNESS")
		}
	}
	spk := make([]byte, 0, 2+len(prog))
	spk = append(spk, verOp, byte(len(prog)))
	spk = append(spk, prog...)
	return &DecodedAddress{Address: addr, Type: addrType, Network: net, ScriptPubKey: spk}, nil
}
