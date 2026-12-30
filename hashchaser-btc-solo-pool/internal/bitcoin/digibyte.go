package bitcoin

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

const (
	// DigiByte block header multi-algo version bits (src/primitives/block.h).
	// Bits 8..11 encode the PoW algorithm; BIP320 version rolling uses bits 13..28
	// (0x1fffe000), which does not overlap 0x0F00.
	DGBBlockVersionAlgoMask uint32 = 15 << 8 // 0x0F00
	DGBBlockVersionSHA256D  uint32 = 2 << 8  // 0x0200

	// DigiByte policy DUST_RELAY_TX_FEE is 30,000 sat/kvB (10x Bitcoin's 3,000),
	// making P2PKH dust 5,460 sats and P2WPKH dust 2,940 sats. Use 10,000 sats
	// (0.0001 DGB) as a safe dust floor for all output types.
	DGBDustLimitSats int64 = 10_000

	DGBTargetBlockTimeSec     = 15
	DGBAlgoTargetBlockTimeSec = 75 // 5 active algos * 15s
	DGBPeriodVIStartHeight    = int64(1_430_000)
	DGBMonthlyReductionBlocks = int64(172_800) // 30d * 86400s / 15s
	DGBLastRewardBlock        = int64(41_668_798)
	DGBCoinbaseMaturity       = 100
)

// DustLimitForCoin returns the safe dust limit in base units (satoshis) for the coin.
func DustLimitForCoin(coin string) int64 {
	if strings.EqualFold(strings.TrimSpace(coin), "dgb") {
		return DGBDustLimitSats
	}
	return DustLimitSats
}

// DecodeDigiByteAddress decodes a DigiByte payout address:
//   - Native SegWit Bech32: dgb1q... (mainnet), dgbt1q... (testnet), dgbrt1q... (regtest)
//   - Taproot Bech32m:      dgb1p... (mainnet), dgbt1p... (testnet), dgbrt1p... (regtest)
//   - Legacy P2PKH Base58:  D... (0x1e mainnet), s.../t... (0x7e testnet/regtest)
//   - Script P2SH Base58:   S... (0x3f mainnet), 3... (0x05 legacy mainnet), y... (0x8c testnet/regtest)
func DecodeDigiByteAddress(addr string) (*DecodedAddress, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, errors.New("empty DigiByte address")
	}
	lower := strings.ToLower(addr)
	if strings.HasPrefix(lower, "bc1") || strings.HasPrefix(lower, "tb1") || strings.HasPrefix(lower, "bcrt1") {
		return nil, errors.New("Bitcoin (bc1...) addresses are not valid on DigiByte (DGB); use a dgb1q..., dgb1p..., D..., or S... address")
	}
	if strings.HasPrefix(lower, "bitcoincash:") || strings.HasPrefix(lower, "bchtest:") || strings.HasPrefix(lower, "bchreg:") {
		return nil, errors.New("Bitcoin Cash CashAddr addresses are not valid on DigiByte (DGB); use a dgb1q..., dgb1p..., D..., or S... address")
	}
	if strings.HasPrefix(lower, "dgb1") || strings.HasPrefix(lower, "dgbt1") || strings.HasPrefix(lower, "dgbrt1") {
		return decodeDGBBech32Address(addr)
	}
	return decodeDGBBase58Address(addr)
}

func decodeDGBBase58Address(addr string) (*DecodedAddress, error) {
	raw, err := base58Decode(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid DigiByte address: %w", err)
	}
	if len(raw) != 25 {
		return nil, fmt.Errorf("invalid DigiByte base58check length %d (want 25)", len(raw))
	}
	payload := raw[:21]
	checksum := raw[21:]
	h1 := sha256.Sum256(payload)
	h2 := sha256.Sum256(h1[:])
	if !bytes.Equal(checksum, h2[:4]) {
		return nil, errors.New("invalid DigiByte base58check checksum")
	}

	version := payload[0]
	hash160 := payload[1:]

	switch version {
	case 30: // 0x1e Mainnet P2PKH (D...)
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{Address: addr, Type: AddrP2PKH, Network: "mainnet", ScriptPubKey: spk}, nil
	case 126: // 0x7e Testnet/Regtest P2PKH (s.../t...)
		spk := make([]byte, 0, 25)
		spk = append(spk, 0x76, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x88, 0xac)
		return &DecodedAddress{Address: addr, Type: AddrP2PKH, Network: "testnet", ScriptPubKey: spk}, nil
	case 63, 5: // 0x3f Mainnet P2SH (S...), 0x05 legacy P2SH (3...)
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x87)
		return &DecodedAddress{Address: addr, Type: AddrP2SH, Network: "mainnet", ScriptPubKey: spk}, nil
	case 140: // 0x8c Testnet/Regtest P2SH (y...)
		spk := make([]byte, 0, 23)
		spk = append(spk, 0xa9, 0x14)
		spk = append(spk, hash160...)
		spk = append(spk, 0x87)
		return &DecodedAddress{Address: addr, Type: AddrP2SH, Network: "testnet", ScriptPubKey: spk}, nil
	default:
		return nil, fmt.Errorf("unsupported DigiByte base58 version byte 0x%02x (expected D..., S..., or dgb1...)", version)
	}
}

func decodeDGBBech32Address(addr string) (*DecodedAddress, error) {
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
	case "dgb":
		netName = "mainnet"
	case "dgbt":
		netName = "testnet"
	case "dgbrt":
		netName = "regtest"
	default:
		return nil, fmt.Errorf("unsupported DigiByte bech32 hrp %q", hrp)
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

// DigiByteBlockSubsidy mirrors DigiByte Core's GetBlockSubsidy (src/validation.cpp)
// for mainnet heights, returning the subsidy in satoshis (1 DGB = 100,000,000 sats).
func DigiByteBlockSubsidy(height int64) int64 {
	const coin int64 = 100_000_000
	if height < 0 {
		return 0
	}
	if height < 67_200 {
		switch {
		case height < 1_440:
			return 72_000 * coin
		case height < 5_760:
			return 16_000 * coin
		default:
			return 8_000 * coin
		}
	}
	if height < 400_000 {
		sub := 8_000 * coin
		weeks := ((height - 67_200) / 10_080) + 1
		for i := int64(0); i < weeks; i++ {
			sub -= sub / 200
		}
		return sub
	}
	if height < DGBPeriodVIStartHeight {
		sub := 2_459 * coin
		months := ((height - 400_000) / 80_160) + 1
		for i := int64(0); i < months; i++ {
			sub -= sub / 100
		}
		return sub
	}
	// Period VI: 1.43M+ monthly decay 98884/100000 every 172,800 blocks (~30 days at 15s)
	sub := 2_157 * coin / 2
	months := (height - DGBPeriodVIStartHeight) / DGBMonthlyReductionBlocks
	for i := int64(0); i < months; i++ {
		sub = (sub * 98_884) / 100_000
	}
	if sub < coin {
		return 0
	}
	return sub
}
