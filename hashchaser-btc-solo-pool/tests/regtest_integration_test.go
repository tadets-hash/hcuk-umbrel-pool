package tests

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func findBitcoind() string {
	candidates := []string{
		"/tmp/bitcoin-core/bin/bitcoind",
		"/usr/local/bin/bitcoind",
		"/usr/bin/bitcoind",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	if p, err := exec.LookPath("bitcoind"); err == nil {
		return p
	}
	return ""
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

type decodedBlock struct {
	Hash   string `json:"hash"`
	Height int64  `json:"height"`
	Tx     []struct {
		TxID string `json:"txid"`
		Vin  []struct {
			Coinbase string `json:"coinbase"`
		} `json:"vin"`
		Vout []struct {
			Value        float64 `json:"value"`
			ScriptPubKey struct {
				Address string `json:"address"`
				Type    string `json:"type"`
				Hex     string `json:"hex"`
			} `json:"scriptPubKey"`
		} `json:"vout"`
	} `json:"tx"`
}

// mineOneBlockSV1 connects a real Stratum V1 client to addrPort, authorizes as <btcAddr>.<worker>,
// receives mining.notify, grinds a real nonce meeting the regtest block target, submits via mining.submit,
// and waits for bitcoind height to advance.
func mineOneBlockSV1(t *testing.T, rpc *bitcoin.RPCClient, addrPort, btcAddr, worker string) decodedBlock {
	t.Helper()
	ctx := context.Background()
	startHeight, err := rpc.GetBlockCount(ctx)
	if err != nil {
		t.Fatalf("getblockcount: %v", err)
	}

	conn, err := net.DialTimeout("tcp", addrPort, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addrPort, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(25 * time.Second))

	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = rw.Write(append(b, '\n'))
		_ = rw.Flush()
	}

	// 1. configure (version-rolling)
	send(map[string]any{"id": 1, "method": "mining.configure", "params": []any{[]string{"version-rolling"}, map[string]any{"version-rolling.mask": "1fffe000"}}})
	// 2. subscribe
	send(map[string]any{"id": 2, "method": "mining.subscribe", "params": []any{"hcuk-regtest-miner/1.0"}})
	// 3. authorize
	send(map[string]any{"id": 3, "method": "mining.authorize", "params": []any{btcAddr + "." + worker, "x"}})

	var en1Hex string
	var notifyParams []json.RawMessage
	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			t.Fatalf("read stratum: %v", err)
		}
		var msg map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		// Subscribe response (id=2)
		if string(msg["id"]) == "2" {
			var res []json.RawMessage
			_ = json.Unmarshal(msg["result"], &res)
			if len(res) >= 2 {
				_ = json.Unmarshal(res[1], &en1Hex)
			}
		}
		// Authorize response (id=3)
		if string(msg["id"]) == "3" {
			var ok bool
			_ = json.Unmarshal(msg["result"], &ok)
			if !ok {
				t.Fatalf("authorize rejected for %s.%s: %s", btcAddr, worker, line)
			}
		}
		// mining.notify
		if string(msg["method"]) == `"mining.notify"` {
			_ = json.Unmarshal(msg["params"], &notifyParams)
			if en1Hex != "" && len(notifyParams) >= 9 {
				break
			}
		}
	}

	var jobID, stratumPrev, coinb1Hex, coinb2Hex, verHex, nbitsHex, ntimeHex string
	var branchHex []string
	_ = json.Unmarshal(notifyParams[0], &jobID)
	_ = json.Unmarshal(notifyParams[1], &stratumPrev)
	_ = json.Unmarshal(notifyParams[2], &coinb1Hex)
	_ = json.Unmarshal(notifyParams[3], &coinb2Hex)
	_ = json.Unmarshal(notifyParams[4], &branchHex)
	_ = json.Unmarshal(notifyParams[5], &verHex)
	_ = json.Unmarshal(notifyParams[6], &nbitsHex)
	_ = json.Unmarshal(notifyParams[7], &ntimeHex)

	en1, _ := hex.DecodeString(en1Hex)
	en2 := []byte{0x00, 0x00, 0x00, 0x01}
	coinb1, _ := hex.DecodeString(coinb1Hex)
	coinb2, _ := hex.DecodeString(coinb2Hex)
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(coinb1, en1, en2, coinb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)

	var branch [][32]byte
	for _, bh := range branchHex {
		b, _ := hex.DecodeString(bh)
		var h [32]byte
		copy(h[:], b)
		branch = append(branch, h)
	}
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, branch)

	// Reconstruct internal prevhash from Stratum V1 prevhash (reverse each 4-byte word)
	spBytes, _ := hex.DecodeString(stratumPrev)
	var prevInternal [32]byte
	for i := 0; i < 8; i++ {
		prevInternal[i*4+0] = spBytes[i*4+3]
		prevInternal[i*4+1] = spBytes[i*4+2]
		prevInternal[i*4+2] = spBytes[i*4+1]
		prevInternal[i*4+3] = spBytes[i*4+0]
	}

	verVal, _ := strconv.ParseUint(verHex, 16, 32)
	nbitsVal, _ := strconv.ParseUint(nbitsHex, 16, 32)
	ntimeVal, _ := strconv.ParseUint(ntimeHex, 16, 32)
	blockTarget := bitcoin.CompactToBig(uint32(nbitsVal))

	var foundNonce uint32
	found := false
	for nonce := uint32(0); nonce < 5000000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(uint32(verVal), prevInternal, merkleRoot, uint32(ntimeVal), uint32(nbitsVal), nonce)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(blockTarget) <= 0 {
			foundNonce = nonce
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("failed to grind regtest nonce")
	}

	// Submit found block!
	send(map[string]any{
		"id":     4,
		"method": "mining.submit",
		"params": []any{
			btcAddr + "." + worker,
			jobID,
			hex.EncodeToString(en2),
			ntimeHex,
			fmt.Sprintf("%08x", foundNonce),
		},
	})

	// Wait for submit ack
	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			t.Fatalf("read submit ack: %v", err)
		}
		var msg map[string]json.RawMessage
		_ = json.Unmarshal([]byte(line), &msg)
		if string(msg["id"]) == "4" {
			var ok bool
			_ = json.Unmarshal(msg["result"], &ok)
			if !ok {
				t.Fatalf("mining.submit rejected: %s", line)
			}
			break
		}
	}

	// Wait for bitcoind block count to increment
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h, _ := rpc.GetBlockCount(ctx)
		if h > startHeight {
			var blockHash string
			if err := rpc.Call(ctx, "getblockhash", []any{h}, &blockHash); err != nil {
				t.Fatalf("getblockhash: %v", err)
			}
			var blk decodedBlock
			if err := rpc.Call(ctx, "getblock", []any{blockHash, 2}, &blk); err != nil {
				t.Fatalf("getblock: %v", err)
			}
			return blk
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("bitcoind height did not advance past %d after submitblock", startHeight)
	return decodedBlock{}
}

func mineOneBlockSV2(t *testing.T, rpc *bitcoin.RPCClient, addrPort, btcAddr, worker string) decodedBlock {
	t.Helper()
	ctx := context.Background()
	startHeight, _ := rpc.GetBlockCount(ctx)

	conn, err := net.DialTimeout("tcp", addrPort, 5*time.Second)
	if err != nil {
		t.Fatalf("dial sv2 %s: %v", addrPort, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))

	writeFrame := func(msgType uint8, payload []byte) {
		var hdr [6]byte
		hdr[2] = msgType
		l := len(payload)
		hdr[3] = byte(l & 0xff)
		hdr[4] = byte((l >> 8) & 0xff)
		hdr[5] = byte((l >> 16) & 0xff)
		_, _ = conn.Write(hdr[:])
		if len(payload) > 0 {
			_, _ = conn.Write(payload)
		}
	}
	readFrame := func() (uint8, []byte) {
		var hdr [6]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			t.Fatalf("sv2 read hdr: %v", err)
		}
		l := int(hdr[3]) | (int(hdr[4]) << 8) | (int(hdr[5]) << 16)
		p := make([]byte, l)
		if l > 0 {
			if _, err := io.ReadFull(conn, p); err != nil {
				t.Fatalf("sv2 read payload: %v", err)
			}
		}
		return hdr[2], p
	}

	// SetupConnection
	writeFrame(stratum.SV2MsgSetupConnection, []byte{0, 2, 0, 2, 0})
	mt, _ := readFrame()
	if mt != stratum.SV2MsgSetupConnectionSuccess {
		t.Fatalf("sv2 expected SetupConnectionSuccess, got 0x%02x", mt)
	}

	// OpenStandardMiningChannel
	ident := btcAddr + "." + worker
	var openPayload []byte
	openPayload = append(openPayload, 1, 0, 0, 0) // request_id = 1
	openPayload = append(openPayload, byte(len(ident)))
	openPayload = append(openPayload, []byte(ident)...)
	writeFrame(stratum.SV2MsgOpenStandardMiningChannel, openPayload)
	mt, okPayload := readFrame()
	if mt != stratum.SV2MsgOpenStandardMiningChannelOk {
		t.Fatalf("sv2 expected OpenStandardMiningChannelOk, got 0x%02x", mt)
	}
	channelID := binary.LittleEndian.Uint32(okPayload[4:8])

	// Receive NewMiningJob + SetNewPrevHash
	var jobID, version, ntime, nbits uint32
	var merkleRoot, prevHash [32]byte
	for gotJob, gotPrev := false, false; !(gotJob && gotPrev); {
		m, p := readFrame()
		if m == stratum.SV2MsgNewMiningJob {
			jobID = binary.LittleEndian.Uint32(p[4:8])
			version = binary.LittleEndian.Uint32(p[9:13])
			copy(merkleRoot[:], p[13:45])
			gotJob = true
		} else if m == stratum.SV2MsgSetNewPrevHash {
			copy(prevHash[:], p[8:40])
			ntime = binary.LittleEndian.Uint32(p[40:44])
			nbits = binary.LittleEndian.Uint32(p[44:48])
			gotPrev = true
		}
	}

	target := bitcoin.CompactToBig(nbits)
	var nonce uint32
	for nonce = 0; nonce < 5000000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(version, prevHash, merkleRoot, ntime, nbits, nonce)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(target) <= 0 {
			break
		}
	}

	var sub [24]byte
	binary.LittleEndian.PutUint32(sub[0:4], channelID)
	binary.LittleEndian.PutUint32(sub[4:8], 1)
	binary.LittleEndian.PutUint32(sub[8:12], jobID)
	binary.LittleEndian.PutUint32(sub[12:16], nonce)
	binary.LittleEndian.PutUint32(sub[16:20], ntime)
	binary.LittleEndian.PutUint32(sub[20:24], version)
	writeFrame(stratum.SV2MsgSubmitSharesStandard, sub[:])

	mt, _ = readFrame()
	if mt != stratum.SV2MsgSubmitSharesSuccess {
		t.Fatalf("sv2 expected SubmitSharesSuccess, got 0x%02x", mt)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h, _ := rpc.GetBlockCount(ctx)
		if h > startHeight {
			var bh string
			_ = rpc.Call(ctx, "getblockhash", []any{h}, &bh)
			var blk decodedBlock
			_ = rpc.Call(ctx, "getblock", []any{bh, 2}, &blk)
			return blk
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("sv2 block did not advance height")
	return decodedBlock{}
}

func TestRegtestFullBlockHitAndCoinbaseVerification(t *testing.T) {
	bitcoindBin := findBitcoind()
	if bitcoindBin == "" {
		t.Skip("bitcoind not found")
	}

	tmpDir := t.TempDir()
	btcDir := filepath.Join(tmpDir, "bitcoind")
	poolDir := filepath.Join(tmpDir, "pool-data")
	_ = os.MkdirAll(btcDir, 0o755)

	rpcPort := freePort(t)
	p2pPort := freePort(t)
	rpcUser := "hcuktest"
	rpcPass := "hcuksecretpass"

	cmd := exec.Command(bitcoindBin,
		"-regtest",
		"-datadir="+btcDir,
		"-server=1",
		"-txindex=1",
		"-fallbackfee=0.0001",
		fmt.Sprintf("-rpcport=%d", rpcPort),
		fmt.Sprintf("-port=%d", p2pPort),
		"-rpcuser="+rpcUser,
		"-rpcpassword="+rpcPass,
		"-listen=0",
		"-daemon=0",
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start bitcoind: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	rpc := bitcoin.NewRPCClient("127.0.0.1", rpcPort, rpcUser, rpcPass)
	ctx := context.Background()

	// Wait for bitcoind RPC ready
	ready := false
	for i := 0; i < 60; i++ {
		if _, err := rpc.GetBlockchainInfo(ctx); err == nil {
			ready = true
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("bitcoind RPC did not become ready")
	}

	// Create wallet and generate 101 initial regtest blocks
	var walletRes any
	if err := rpc.Call(ctx, "createwallet", []any{"hcuk_test_wallet"}, &walletRes); err != nil {
		t.Fatalf("createwallet: %v", err)
	}

	getNewAddr := func(addrType string) string {
		var a string
		if err := rpc.Call(ctx, "getnewaddress", []any{"", addrType}, &a); err != nil {
			t.Fatalf("getnewaddress(%s): %v", addrType, err)
		}
		return a
	}

	addrLegacy := getNewAddr("legacy")
	addrP2SH := getNewAddr("p2sh-segwit")
	addrBech32 := getNewAddr("bech32")
	addrTaproot := getNewAddr("bech32m")
	addrFee := getNewAddr("bech32")

	var genHashes []string
	if err := rpc.Call(ctx, "generatetoaddress", []any{101, addrBech32}, &genHashes); err != nil {
		t.Fatalf("generatetoaddress 101: %v", err)
	}
	t.Logf("Regtest initialized at height 101 with 4 address types: Legacy=%s P2SH=%s Bech32=%s Taproot=%s",
		addrLegacy, addrP2SH, addrBech32, addrTaproot)

	// Start HashChaser Pool Engine
	cfg := config.Config{
		DataDir:        poolDir,
		WebPort:        freePort(t),
		Network:        "regtest",
		BitcoinRPCHost: "127.0.0.1",
		BitcoinRPCPort: rpcPort,
		BitcoinRPCUser: rpcUser,
		BitcoinRPCPass: rpcPass,
		SparkPort:      freePort(t),
		OrbitPort:      freePort(t),
		SupernovaPort:  freePort(t),
		SV2Port:        freePort(t),
		FamilyPort:     freePort(t),
		BindAddr:       "127.0.0.1",
	}

	db, err := storage.Open(poolDir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	engine, err := stratum.NewPoolEngine(cfg, db, rpc)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := engine.Start(); err != nil {
		t.Fatalf("start engine: %v", err)
	}
	defer engine.Stop()

	// === 1. Verify default port gating ===
	if !engine.IsPortListening("Spark") || !engine.IsPortListening("Orbit") || !engine.IsPortListening("SV2") {
		t.Fatalf("expected Spark, Orbit, SV2 listening by default: %+v", engine.PortStatus())
	}
	if engine.IsPortListening("Supernova") {
		t.Fatalf("expected Supernova CLOSED by default")
	}
	if engine.IsPortListening("Family") {
		t.Fatalf("expected Trusted Family & Friends (:4337) CLOSED until mode selected")
	}
	if stratum.IsPrivateLANIP("8.8.8.8") || stratum.IsPrivateLANIP("203.0.113.5") {
		t.Fatalf("public IP must be rejected by LAN-only gating")
	}
	if !stratum.IsPrivateLANIP("127.0.0.1") || !stratum.IsPrivateLANIP("192.168.50.104") || !stratum.IsPrivateLANIP("100.122.105.102") {
		t.Fatalf("private LAN & Tailscale IPs must be allowed")
	}

	orbitAddr := fmt.Sprintf("127.0.0.1:%d", cfg.OrbitPort)
	sv2Addr := fmt.Sprintf("127.0.0.1:%d", cfg.SV2Port)
	famAddr := fmt.Sprintf("127.0.0.1:%d", cfg.FamilyPort)

	verifyCoinbaseTag := func(blk decodedBlock) {
		cbHex := blk.Tx[0].Vin[0].Coinbase
		cbBytes, _ := hex.DecodeString(cbHex)
		if len(cbBytes) > 100 {
			t.Fatalf("coinbase scriptSig %d bytes > 100", len(cbBytes))
		}
		if !strings.Contains(string(cbBytes), "Sortem Venor") || !strings.Contains(string(cbBytes), "/HashChaserUK/") {
			t.Fatalf("coinbase tag missing dual tag: %q", string(cbBytes))
		}
	}

	// === 2. Mine 4 REAL regtest blocks covering all 4 Bitcoin address formats ===
	addrCases := []struct {
		label  string
		addr   string
		worker string
	}{
		{"Legacy-P2PKH", addrLegacy, "LegacyRig"},
		{"NestedSegWit-P2SH", addrP2SH, "NestedRig"},
		{"NativeSegWit-P2WPKH", addrBech32, "Tabit"},
		{"Taproot-P2TR", addrTaproot, "Bellatrix"},
	}
	for _, tc := range addrCases {
		blk := mineOneBlockSV1(t, rpc, orbitAddr, tc.addr, tc.worker)
		verifyCoinbaseTag(blk)
		gotAddr := blk.Tx[0].Vout[0].ScriptPubKey.Address
		gotSats := int64(blk.Tx[0].Vout[0].Value*1e8 + 0.5)
		if gotAddr != tc.addr {
			t.Fatalf("[%s] coinbase payout address = %s, want %s", tc.label, gotAddr, tc.addr)
		}
		if gotSats != 5000000000 {
			t.Fatalf("[%s] coinbase payout sats = %d, want 5000000000", tc.label, gotSats)
		}
		t.Logf("VERIFIED [%s] Block #%d hash=%s txid=%s payout=%s (%d sats)",
			tc.label, blk.Height, blk.Hash[:16], blk.Tx[0].TxID[:16], gotAddr, gotSats)
		engine.RefreshTemplate()
	}

	// === 3. Mine REAL regtest block over Stratum V2 (:4336) ===
	sv2Blk := mineOneBlockSV2(t, rpc, sv2Addr, addrTaproot, "AlnilamSV2")
	verifyCoinbaseTag(sv2Blk)
	if sv2Blk.Tx[0].Vout[0].ScriptPubKey.Address != addrTaproot {
		t.Fatalf("[SV2] payout address mismatch")
	}
	t.Logf("VERIFIED [Stratum V2] Block #%d hash=%s txid=%s payout=%s",
		sv2Blk.Height, sv2Blk.Hash[:16], sv2Blk.Tx[0].TxID[:16], sv2Blk.Tx[0].Vout[0].ScriptPubKey.Address)
	engine.RefreshTemplate()

	// === 4. Trusted Family & Friends (:4337) — Solo, PROP, PPLNS, Bonus ===
	// 4a. Solo mode with 2% optional pool fee
	st := engine.Settings()
	st.FamilyMode = "solo"
	st.FamilyExternalOpen = false // LAN-only (127.0.0.1 still connects!)
	st.FamilyFeePct = 2.0
	st.FamilyFeeAddress = addrFee
	if err := engine.ApplySettings(st); err != nil {
		t.Fatalf("ApplySettings solo: %v", err)
	}
	if !engine.IsPortListening("Family") {
		t.Fatalf("expected Family port OPEN once mode=solo selected")
	}
	soloBlk := mineOneBlockSV1(t, rpc, famAddr, addrBech32, "FamSoloFinder")
	verifyCoinbaseTag(soloBlk)
	soloOut := map[string]int64{}
	for _, vo := range soloBlk.Tx[0].Vout {
		if vo.ScriptPubKey.Address != "" {
			soloOut[vo.ScriptPubKey.Address] = int64(vo.Value*1e8 + 0.5)
		}
	}
	if soloOut[addrFee] != 100000000 || soloOut[addrBech32] != 4900000000 {
		t.Fatalf("[Family Solo+2%%Fee] unexpected outputs: %+v", soloOut)
	}
	t.Logf("VERIFIED [Family Solo + 2%% Fee] Block #%d: finder=%d sats, fee=%d sats", soloBlk.Height, soloOut[addrBech32], soloOut[addrFee])
	engine.RefreshTemplate()

	// 4b. PROP mode: seed shares since last block (Alice=75, Bob=25), 2% fee
	time.Sleep(1100 * time.Millisecond)
	now := time.Now().UTC()
	_ = db.RecordShare(storage.ShareInput{Time: now, Worker: "Alice", Address: addrBech32, PortName: "Family", AssignedDiff: 75, ShareDiff: 75, Accepted: true, FamilyPool: true})
	_ = db.RecordShare(storage.ShareInput{Time: now, Worker: "Bob", Address: addrLegacy, PortName: "Family", AssignedDiff: 25, ShareDiff: 25, Accepted: true, FamilyPool: true})
	st.FamilyMode = "prop"
	st.FamilyFeePct = 2.0
	st.FamilyFeeAddress = addrFee
	_ = engine.ApplySettings(st)
	propBlk := mineOneBlockSV1(t, rpc, famAddr, addrBech32, "Alice")
	propOut := map[string]int64{}
	for _, vo := range propBlk.Tx[0].Vout {
		if vo.ScriptPubKey.Address != "" {
			propOut[vo.ScriptPubKey.Address] = int64(vo.Value*1e8 + 0.5)
		}
	}
	// 2% fee = 100M sats; remaining 4,900M split 75% Alice (3,675M) / 25% Bob (1,225M)
	if propOut[addrFee] != 100000000 || propOut[addrBech32] != 3675000000 || propOut[addrLegacy] != 1225000000 {
		t.Fatalf("[Family PROP] unexpected outputs: %+v", propOut)
	}
	t.Logf("VERIFIED [Family PROP 75/25 + 2%% Fee] Block #%d: Alice=%d Bob=%d Fee=%d",
		propBlk.Height, propOut[addrBech32], propOut[addrLegacy], propOut[addrFee])
	engine.RefreshTemplate()

	// 4c. PPLNS mode (window N=4): record 4 recent shares (3 Bob, 1 Alice), 0% fee
	time.Sleep(1100 * time.Millisecond)
	t2 := time.Now().UTC()
	_ = db.RecordShare(storage.ShareInput{Time: t2, Worker: "Alice", Address: addrBech32, PortName: "Family", AssignedDiff: 10, ShareDiff: 10, Accepted: true, FamilyPool: true})
	_ = db.RecordShare(storage.ShareInput{Time: t2, Worker: "Bob", Address: addrP2SH, PortName: "Family", AssignedDiff: 10, ShareDiff: 10, Accepted: true, FamilyPool: true})
	_ = db.RecordShare(storage.ShareInput{Time: t2, Worker: "Bob", Address: addrP2SH, PortName: "Family", AssignedDiff: 10, ShareDiff: 10, Accepted: true, FamilyPool: true})
	_ = db.RecordShare(storage.ShareInput{Time: t2, Worker: "Bob", Address: addrP2SH, PortName: "Family", AssignedDiff: 10, ShareDiff: 10, Accepted: true, FamilyPool: true})
	st.FamilyMode = "pplns"
	st.FamilyFeePct = 0
	st.FamilyPPLNSWindow = 4
	_ = engine.ApplySettings(st)
	pplnsBlk := mineOneBlockSV1(t, rpc, famAddr, addrBech32, "Alice")
	pplnsOut := map[string]int64{}
	for _, vo := range pplnsBlk.Tx[0].Vout {
		if vo.ScriptPubKey.Address != "" {
			pplnsOut[vo.ScriptPubKey.Address] = int64(vo.Value*1e8 + 0.5)
		}
	}
	// Last 4 shares: 1 Alice (25% = 1,250M), 3 Bob (75% = 3,750M)
	if pplnsOut[addrBech32] != 1250000000 || pplnsOut[addrP2SH] != 3750000000 {
		t.Fatalf("[Family PPLNS N=4] unexpected outputs: %+v", pplnsOut)
	}
	t.Logf("VERIFIED [Family PPLNS N=4] Block #%d: Alice=%d Bob=%d", pplnsBlk.Height, pplnsOut[addrBech32], pplnsOut[addrP2SH])
	engine.RefreshTemplate()

	// 4d. beta.5 Trusted Pool BONUS: 5% pool fee first -> 25% finder bonus of the AFTER-FEE amount
	//     -> the rest split by PPLNS difficulty-weighted shares (window N=3: Alice 10, Bob 30, Carol 10).
	time.Sleep(1100 * time.Millisecond)
	t3 := time.Now().UTC()
	_ = db.RecordShare(storage.ShareInput{Time: t3, Worker: "Alice", Address: addrBech32, PortName: "Family", AssignedDiff: 10, ShareDiff: 10, Accepted: true, FamilyPool: true})
	_ = db.RecordShare(storage.ShareInput{Time: t3, Worker: "Bob", Address: addrLegacy, PortName: "Family", AssignedDiff: 30, ShareDiff: 30, Accepted: true, FamilyPool: true})
	_ = db.RecordShare(storage.ShareInput{Time: t3, Worker: "Carol", Address: addrTaproot, PortName: "Family", AssignedDiff: 10, ShareDiff: 10, Accepted: true, FamilyPool: true})
	st.FamilyMode = "bonus"
	st.FamilyFeePct = 5.0
	st.FamilyFeeAddress = addrFee
	st.FamilyFinderBonus = 25.0
	st.FamilyPPLNSWindow = 3
	_ = engine.ApplySettings(st)
	bonusBlk := mineOneBlockSV1(t, rpc, famAddr, addrBech32, "Alice")
	bonusOut := map[string]int64{}
	var bonusSum int64
	for _, vo := range bonusBlk.Tx[0].Vout {
		if vo.ScriptPubKey.Address != "" {
			sats := int64(vo.Value*1e8 + 0.5)
			bonusOut[vo.ScriptPubKey.Address] = sats
			bonusSum += sats
		}
	}
	// Total 5,000,000,000:
	// Fee 5% = 250,000,000 -> after fee 4,750,000,000
	// Finder bonus 25% of after fee = 1,187,500,000
	// Pot 3,562,500,000 split by PPLNS 20% / 60% / 20%:
	//   Alice 712,500,000 · Bob 2,137,500,000 · Carol 712,500,000
	// Alice = 1,187,500,000 + 712,500,000 = 1,900,000,000
	if bonusSum != 5000000000 ||
		bonusOut[addrFee] != 250000000 ||
		bonusOut[addrBech32] != 1900000000 ||
		bonusOut[addrLegacy] != 2137500000 ||
		bonusOut[addrTaproot] != 712500000 {
		t.Fatalf("[Trusted Pool BONUS] unexpected outputs: %+v (sum=%d)", bonusOut, bonusSum)
	}
	t.Logf("VERIFIED [Trusted Pool BONUS 5%%Fee/25%%FinderBonus-after-fee/PPLNS 20-60-20] Block #%d: Alice=%d Bob=%d Carol=%d Fee=%d (exact sum=%d)",
		bonusBlk.Height, bonusOut[addrBech32], bonusOut[addrLegacy], bonusOut[addrTaproot], bonusOut[addrFee], bonusSum)

	// Verify DB recorded all 9 blocks!
	blocks := db.ListBlocks(0, 0)
	if len(blocks) != 9 {
		t.Fatalf("expected 9 recorded blocks in SQLite, got %d", len(blocks))
	}
}
