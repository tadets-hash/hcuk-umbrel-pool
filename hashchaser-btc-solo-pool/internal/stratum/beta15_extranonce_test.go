package stratum

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// TestBeta15Extranonce2PerPortAllMinerTypes simulates every target miner firmware
// (Bitaxe/NerdQAxe/NerdQX ESP-Miner, BitForge ForgeOS, Avalon Nano 3S Mujina,
// CYD/NerdMiner, Thor OS, and HashStrike rental) against BOTH 4-byte (default)
// and 8-byte extranonce2 ports over real SV1 TCP connections.
func TestBeta15Extranonce2PerPortAllMinerTypes(t *testing.T) {
	minerProfiles := []struct {
		name           string
		userAgent      string
		versionRolling bool
	}{
		{"Bitaxe_ESP-Miner", "bitaxe/BM1370/hcukOS-v2.1.0", true},
		{"NerdQX_ESP-Miner", "NerdQAxe++/BM1370/hcukOS-v2.1.0-rc5", true},
		{"BitForge_ForgeOS", "BitForge-Nano/ForgeOS/hcukOS-v0.1.0-beta.5", true},
		{"Nano3S_Mujina", "mujina/hcukOS-nano3s-v0.1.0-beta.3", true},
		{"CYD_NerdMiner", "NerdMinerV2/hcukOS-CYD-v0.1.0-beta.3", false},
		{"ThorOS_Miner", "ThorOS/1.4.2", true},
		{"HashStrike_Rental", "HashStrike-Proxy/2.0", true},
	}

	for _, en2Size := range []int{4, 8} {
		t.Run(fmt.Sprintf("EN2_%dB", en2Size), func(t *testing.T) {
			eng, _, cleanup := newTestSV2Engine(t)
			defer cleanup()

			eng.mu.Lock()
			eng.settings.PortExtranonce2 = map[string]int{"Orbit": en2Size}
			tpl := makeTestBlockTemplate(900100, "0000000000000000000000000000000000000000000000000000000000001234", 1700001000)
			eng.template = tpl
			eng.mu.Unlock()

			spec := PortSpec{Name: "Orbit", Port: 4333, Protocol: "SV1+SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 0.00001}

			for _, mp := range minerProfiles {
				t.Run(mp.name, func(t *testing.T) {
					cliConn, srvConn := net.Pipe()
					defer cliConn.Close()
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					go eng.handleSV1Conn(ctx, srvConn, spec)

					r := bufio.NewReader(cliConn)
					send := func(v any) {
						b, _ := json.Marshal(v)
						_, _ = cliConn.Write(append(b, '\n'))
					}
					readMsg := func() map[string]any {
						_ = cliConn.SetReadDeadline(time.Now().Add(3 * time.Second))
						line, err := r.ReadBytes('\n')
						if err != nil {
							t.Fatalf("read error: %v", err)
						}
						var m map[string]any
						if err := json.Unmarshal(line, &m); err != nil {
							t.Fatalf("unmarshal %q: %v", string(line), err)
						}
						return m
					}

					// Optional mining.configure for AsicBoost miners
					if mp.versionRolling {
						send(map[string]any{
							"id": 1, "method": "mining.configure",
							"params": []any{[]string{"version-rolling"}, map[string]any{"version-rolling.mask": "1fffe000"}},
						})
						cfgResp := readMsg()
						if cfgResp["error"] != nil {
							t.Fatalf("configure error: %+v", cfgResp)
						}
					}

					// 1) Subscribe -> verify announced extranonce2_size matches en2Size!
					send(map[string]any{"id": 2, "method": "mining.subscribe", "params": []any{mp.userAgent}})
					subResp := readMsg()
					resArr := subResp["result"].([]any)
					en1Hex := resArr[1].(string)
					announcedEN2 := int(resArr[2].(float64))
					if announcedEN2 != en2Size {
						t.Fatalf("expected announced extranonce2_size=%d, got %d", en2Size, announcedEN2)
					}
					en1, _ := hex.DecodeString(en1Hex)

					// 2) Authorize -> expect result:true, set_difficulty, mining.notify
					addr := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
					send(map[string]any{"id": 3, "method": "mining.authorize", "params": []any{addr + "." + mp.name, "x"}})
					assignedDiff := 0.000001
					var notifyParams []any
					for i := 0; i < 5 && notifyParams == nil; i++ {
						m := readMsg()
						if m["method"] == "mining.set_difficulty" {
							if ps, ok := m["params"].([]any); ok && len(ps) > 0 {
								assignedDiff = ps[0].(float64)
							}
						}
						if m["method"] == "mining.notify" {
							notifyParams = m["params"].([]any)
						}
					}
					if notifyParams == nil {
						t.Fatal("did not receive mining.notify")
					}
					jobID := notifyParams[0].(string)
					cb1, _ := hex.DecodeString(notifyParams[2].(string))
					cb2, _ := hex.DecodeString(notifyParams[3].(string))
					verU64, _ := hex.DecodeString(notifyParams[5].(string))
					version := binary.BigEndian.Uint32(verU64)
					nbitsBytes, _ := hex.DecodeString(notifyParams[6].(string))
					nbits := binary.BigEndian.Uint32(nbitsBytes)
					ntimeBytes, _ := hex.DecodeString(notifyParams[7].(string))
					ntime := binary.BigEndian.Uint32(ntimeBytes)

					// 3) Mine valid share with exact en2Size bytes -> MUST BE ACCEPTED
					en2 := make([]byte, en2Size)
					en2[en2Size-1] = 0x42
					cbNonWit := bitcoin.AssembleCoinbaseNonWitness(cb1, en1, en2, cb2)
					cbTxid := bitcoin.DoubleSHA256(cbNonWit)
					merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, nil)
					prevBytes, _ := hex.DecodeString(tpl.PreviousBlockHash)
					var prevInt [32]byte
					copy(prevInt[:], bitcoin.ReverseBytes(prevBytes))

					target := bitcoin.DifficultyToTarget(assignedDiff)
					var goodNonce uint32
					found := false
					for n := uint32(0); n < 500000; n++ {
						hdr := bitcoin.BuildBlockHeader(version, prevInt, merkleRoot, ntime, nbits, n)
						if bitcoin.HashToBig(bitcoin.DoubleSHA256(hdr[:])).Cmp(target) <= 0 {
							goodNonce = n
							found = true
							break
						}
					}
					if !found {
						t.Fatal("could not find valid nonce")
					}

					send(map[string]any{
						"id": 4, "method": "mining.submit",
						"params": []any{addr + "." + mp.name, jobID, hex.EncodeToString(en2), fmt.Sprintf("%08x", ntime), fmt.Sprintf("%08x", goodNonce)},
					})
					submResp := readMsg()
					if submResp["result"] != true {
						t.Fatalf("expected valid %d-byte extranonce2 share to be accepted for %s, got %+v", en2Size, mp.name, submResp)
					}

					// 4) Wrong extranonce2 length (e.g. 8B on 4B port or 4B on 8B port) -> MUST BE REJECTED
					wrongSize := 8
					if en2Size == 8 {
						wrongSize = 4
					}
					send(map[string]any{
						"id": 5, "method": "mining.submit",
						"params": []any{addr + "." + mp.name, jobID, hex.EncodeToString(make([]byte, wrongSize)), fmt.Sprintf("%08x", ntime), fmt.Sprintf("%08x", goodNonce)},
					})
					wrongResp := readMsg()
					if wrongResp["result"] != false {
						t.Fatalf("expected wrong extranonce2 length (%d vs %d) to be rejected, got %+v", wrongSize, en2Size, wrongResp)
					}
				})
			}
		})
	}
}

// TestBeta15SV2ExtendedExtranonce8Bytes proves SV2 Extended Channels honor per-port 8-byte extranonce2.
func TestBeta15SV2ExtendedExtranonce8Bytes(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	eng.mu.Lock()
	eng.settings.PortExtranonce2 = map[string]int{"SV2": 8}
	tpl := makeTestBlockTemplate(900200, "0000000000000000000000000000000000000000000000000000000000005678", 1700002000)
	eng.template = tpl
	eng.mu.Unlock()

	cliNet, srvNet := net.Pipe()
	defer cliNet.Close()
	defer srvNet.Close()

	frameCh := make(chan sv2Frame, 16)
	go func() {
		for {
			mt, p, err := readSV2Frame(cliNet)
			if err != nil {
				return
			}
			frameCh <- sv2Frame{mt, p}
		}
	}()

	spec := PortSpec{Name: "SV2", Port: 4336, Protocol: "SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 1e9}
	sess := &sv2Session{
		engine:          eng,
		conn:            srvNet,
		portSpec:        spec,
		id:              "sv2-en2-8",
		channelID:       7,
		extranonce1:     []byte{0x01, 0x02, 0x03, 0x04},
		extranonce2Size: eng.PortExtranonce2Size("SV2"),
		remoteIP:        "127.0.0.1",
		currentDiff:     0.000001,
		jobs:            make(map[uint32]*sv1Job),
		retiredJobs:     make(map[uint32]*retiredJob),
		seenShares:      make(map[string]struct{}),
		connectedAt:     time.Now().UTC(),
		lastVarDiffAt:   time.Now().UTC(),
	}

	// OpenExtendedMiningChannel requesting min_extranonce_size = 8
	var openPld []byte
	var u4 [4]byte
	binary.LittleEndian.PutUint32(u4[:], 1)
	openPld = append(openPld, u4[:]...)
	user := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4.RentalSV2"
	openPld = append(openPld, byte(len(user)))
	openPld = append(openPld, []byte(user)...)
	openPld = append(openPld, 0, 0, 0, 0) // nominal_hash_rate float32
	openPld = append(openPld, make([]byte, 32)...) // max_target
	var u2 [2]byte
	binary.LittleEndian.PutUint16(u2[:], 8)
	openPld = append(openPld, u2[:]...)
	sess.handleOpenChannel(openPld, true)

	okFrame := <-frameCh
	if okFrame.msgType != SV2MsgOpenExtendedMiningChannelOk {
		t.Fatalf("expected OpenExtendedMiningChannel.Success (0x14), got 0x%02x", okFrame.msgType)
	}
	gotEN2 := binary.LittleEndian.Uint16(okFrame.payload[40:42])
	if gotEN2 != 8 {
		t.Fatalf("expected announced SV2 extranonce_size=8, got %d", gotEN2)
	}
	<-frameCh // NewExtendedMiningJob
	<-frameCh // SetNewPrevHash
}
