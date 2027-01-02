package tests

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func findRegtestBin(name string) string {
	candidates := []string{
		filepath.Join("/workspace/hashchaser-fleet/scrypt-pool-build/regtest-bins", name),
	}
	if p, err := exec.LookPath(name); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freeTCPPort: %v", err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p
}

func waitRPCReady(t *testing.T, rpc *bitcoin.RPCClient, label string) {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err := rpc.GetBlockCount(ctx)
		cancel()
		if err == nil {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("%s RPC did not become ready in time", label)
}

func TestScryptMergedMiningLTCAndDOGERegtest(t *testing.T) {
	ltcBin := findRegtestBin("litecoind")
	dogeBin := findRegtestBin("dogecoind")
	if ltcBin == "" || dogeBin == "" {
		t.Skipf("skipping live regtest: litecoind=%q dogecoind=%q", ltcBin, dogeBin)
	}

	tmp := t.TempDir()
	ltcDir := filepath.Join(tmp, "ltc")
	dogeDir := filepath.Join(tmp, "doge")
	poolDir := filepath.Join(tmp, "pool")
	_ = os.MkdirAll(ltcDir, 0755)
	_ = os.MkdirAll(dogeDir, 0755)
	_ = os.MkdirAll(poolDir, 0755)

	ltcRPCPort := freeTCPPort(t)
	ltcP2PPort := freeTCPPort(t)
	dogeRPCPort := freeTCPPort(t)
	dogeP2PPort := freeTCPPort(t)
	sparkPort := freeTCPPort(t)

	// Start litecoind -regtest
	ltcCmd := exec.Command(ltcBin,
		"-regtest",
		"-datadir="+ltcDir,
		"-server=1",
		"-daemon=0",
		"-listen=0",
		"-rpcbind=127.0.0.1",
		fmt.Sprintf("-rpcport=%d", ltcRPCPort),
		fmt.Sprintf("-port=%d", ltcP2PPort),
		"-rpcuser=hcukltc",
		"-rpcpassword=regtestpass",
		"-fallbackfee=0.0001",
	)
	if err := ltcCmd.Start(); err != nil {
		t.Fatalf("start litecoind: %v", err)
	}
	defer func() { _ = ltcCmd.Process.Kill(); _ = ltcCmd.Wait() }()

	// Start dogecoind -regtest
	dogeCmd := exec.Command(dogeBin,
		"-regtest",
		"-datadir="+dogeDir,
		"-server=1",
		"-daemon=0",
		"-listen=0",
		"-rpcbind=127.0.0.1",
		fmt.Sprintf("-rpcport=%d", dogeRPCPort),
		fmt.Sprintf("-port=%d", dogeP2PPort),
		"-rpcuser=hcukdoge",
		"-rpcpassword=regtestpass",
	)
	if err := dogeCmd.Start(); err != nil {
		t.Fatalf("start dogecoind: %v", err)
	}
	defer func() { _ = dogeCmd.Process.Kill(); _ = dogeCmd.Wait() }()

	ltcRPC := bitcoin.NewRPCClient("127.0.0.1", ltcRPCPort, "hcukltc", "regtestpass")
	ltcRPC.SetCoin(config.CoinScrypt)
	dogeRPC := bitcoin.NewRPCClient("127.0.0.1", dogeRPCPort, "hcukdoge", "regtestpass")
	waitRPCReady(t, ltcRPC, "litecoind")
	waitRPCReady(t, dogeRPC, "dogecoind")

	ctx := context.Background()
	// Create wallet on Litecoin Core v0.21+ and mine 10 blocks so template/IBD is ready
	var dummy any
	_ = ltcRPC.Call(ctx, "createwallet", []any{"testwallet"}, &dummy)
	var ltcAddr string
	if err := ltcRPC.Call(ctx, "getnewaddress", []any{"", "bech32"}, &ltcAddr); err != nil {
		t.Fatalf("ltc getnewaddress: %v", err)
	}
	var genHashes []string
	if err := ltcRPC.Call(ctx, "generatetoaddress", []any{10, ltcAddr}, &genHashes); err != nil {
		t.Fatalf("ltc generatetoaddress: %v", err)
	}

	// Get Dogecoin regtest address and mine 25 blocks (Dogecoin regtest activates AuxPoW at block 20)
	var dogeAddr string
	if err := dogeRPC.Call(ctx, "getnewaddress", nil, &dogeAddr); err != nil {
		t.Fatalf("doge getnewaddress: %v", err)
	}
	if err := dogeRPC.Call(ctx, "generatetoaddress", []any{25, dogeAddr}, &genHashes); err != nil {
		// Older dogecoind uses generate
		if err2 := dogeRPC.Call(ctx, "generate", []any{25}, &genHashes); err2 != nil {
			t.Fatalf("doge generate: %v / %v", err, err2)
		}
	}

	// Verify both payout addresses validate with our per-coin validator!
	if _, err := bitcoin.ValidateScryptCoinAddress("ltc", ltcAddr); err != nil {
		t.Fatalf("LTC regtest address %s failed validation: %v", ltcAddr, err)
	}
	if _, err := bitcoin.ValidateScryptCoinAddress("doge", dogeAddr); err != nil {
		t.Fatalf("DOGE regtest address %s failed validation: %v", dogeAddr, err)
	}

	ltcHeightBefore, _ := ltcRPC.GetBlockCount(ctx)
	dogeHeightBefore, _ := dogeRPC.GetBlockCount(ctx)
	t.Logf("Before merged mining: LTC height=%d (addr=%s), DOGE height=%d (addr=%s)", ltcHeightBefore, ltcAddr, dogeHeightBefore, dogeAddr)

	// Start hcukPOOL Scrypt engine!
	db, err := storage.Open(poolDir)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()
	db.SetCoinTicker("LTC")

	cfg := config.Config{
		Coin:           config.CoinScrypt,
		DataDir:        poolDir,
		Network:        "regtest",
		BitcoinRPCHost: "127.0.0.1",
		BitcoinRPCPort: ltcRPCPort,
		BitcoinRPCUser: "hcukltc",
		BitcoinRPCPass: "regtestpass",
		SparkPort:      sparkPort,
		OrbitPort:      freeTCPPort(t),
		SupernovaPort:  freeTCPPort(t),
		SV2Port:        freeTCPPort(t),
		FamilyPort:     freeTCPPort(t),
		BindAddr:       "127.0.0.1",
	}
	engine, err := stratum.NewPoolEngine(cfg, db, ltcRPC)
	if err != nil {
		t.Fatalf("NewPoolEngine: %v", err)
	}
	engine.Aux().RegisterAuxRPC("doge", dogeRPC, dogeAddr)

	// Enable only Spark port for test cleanliness
	s := engine.Settings()
	s.SparkEnabled = true
	s.OrbitEnabled = false
	s.SupernovaEnabled = false
	s.SV2Enabled = false
	s.ZMQEnabled = false
	s.ScryptMiningMode = "merged"
	_ = engine.ApplySettings(s)

	if err := engine.Start(); err != nil {
		t.Fatalf("engine.Start: %v", err)
	}
	defer engine.Stop()

	// Ensure aux tree is populated before miner connects
	engine.Aux().PollOnce(ctx)
	if engine.Aux().ActiveAuxTree() == nil {
		t.Fatalf("expected non-nil ActiveAuxTree after PollOnce")
	}

	// Connect CPU Scrypt Stratum V1 miner!
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", sparkPort), 5*time.Second)
	if err != nil {
		t.Fatalf("dial stratum: %v", err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)

	sendReq := func(id int, method string, params []any) {
		b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		_, _ = conn.Write(append(b, '\n'))
	}

	sendReq(1, "mining.subscribe", []any{"hcuk-scrypt-cpu-miner/1.0"})
	var en1Hex string
	var en2Size int
	var notifyParams []any

	// Authorize right after subscribe response
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && notifyParams == nil {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("stratum read: %v", err)
		}
		t.Logf("STRATUM <- %s", strings.TrimSpace(line))
		var msg map[string]any
		_ = json.Unmarshal([]byte(line), &msg)
		if id, ok := msg["id"].(float64); ok && id == 1 {
			res := msg["result"].([]any)
			en1Hex = res[1].(string)
			en2Size = int(res[2].(float64))
			sendReq(2, "mining.authorize", []any{ltcAddr + ".polaris-regtest", "x"})
		}
		if m, _ := msg["method"].(string); m == "mining.notify" {
			notifyParams = msg["params"].([]any)
		}
	}
	if notifyParams == nil {
		t.Fatalf("did not receive mining.notify")
	}

	jobID := notifyParams[0].(string)
	prevHashStratum := notifyParams[1].(string)
	coinb1Hex := notifyParams[2].(string)
	coinb2Hex := notifyParams[3].(string)
	versionHex := notifyParams[5].(string)
	nbitsHex := notifyParams[6].(string)
	ntimeHex := notifyParams[7].(string)

	// Confirm the 0xfabe6d6d AuxPoW merged-mining magic is embedded in coinb1!
	if !strings.Contains(strings.ToLower(coinb1Hex), "fabe6d6d") {
		t.Fatalf("coinb1 %s missing AuxPoW magic fabe6d6d!", coinb1Hex)
	}
	t.Logf("Verified AuxPoW magic 0xfabe6d6d in Stratum coinb1 (job %s)", jobID)

	// CPU Scrypt mine a nonce that meets regtest block target (both LTC & DOGE regtest have easy diff ~0x207fffff)!
	en1, _ := hex.DecodeString(en1Hex)
	en2 := make([]byte, en2Size)
	en2Hex := hex.EncodeToString(en2)
	cb1, _ := hex.DecodeString(coinb1Hex)
	cb2, _ := hex.DecodeString(coinb2Hex)
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(cb1, en1, en2, cb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)

	// Reconstruct prevHashInternal from Stratum prevhash word-swapped hex
	prevBytes, _ := hex.DecodeString(prevHashStratum)
	var prevInt [32]byte
	for i := 0; i < 32; i += 4 {
		prevInt[i+0] = prevBytes[i+3]
		prevInt[i+1] = prevBytes[i+2]
		prevInt[i+2] = prevBytes[i+1]
		prevInt[i+3] = prevBytes[i+0]
	}
	verB, _ := hex.DecodeString(versionHex)
	nbitsB, _ := hex.DecodeString(nbitsHex)
	ntimeB, _ := hex.DecodeString(ntimeHex)
	version := binary.BigEndian.Uint32(verB)
	nbits := binary.BigEndian.Uint32(nbitsB)
	ntime := binary.BigEndian.Uint32(ntimeB)
	blockTarget := bitcoin.CompactToBig(nbits)

	// Compute merkle root with any tx branch
	branchAny := notifyParams[4].([]any)
	branch := make([][32]byte, len(branchAny))
	for i, bh := range branchAny {
		b, _ := hex.DecodeString(bh.(string))
		copy(branch[i][:], b)
	}
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, branch)

	var foundNonce uint32
	found := false
	for nonce := uint32(0); nonce < 100000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(version, prevInt, merkleRoot, ntime, nbits, nonce)
		pow := bitcoin.ScryptHash(hdr[:])
		if bitcoin.HashToBig(pow).Cmp(blockTarget) <= 0 {
			foundNonce = nonce
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("CPU Scrypt miner did not find a regtest block in 100k nonces")
	}

	nonceHex := fmt.Sprintf("%08x", foundNonce)
	sendReq(3, "mining.submit", []any{ltcAddr + ".polaris-regtest", jobID, en2Hex, ntimeHex, nonceHex})

	// Wait for submit response
	accepted := false
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read submit reply: %v", err)
		}
		var msg map[string]any
		_ = json.Unmarshal([]byte(line), &msg)
		if id, ok := msg["id"].(float64); ok && id == 3 {
			if r, _ := msg["result"].(bool); r {
				accepted = true
			}
			break
		}
	}
	if !accepted {
		t.Fatalf("merged block share was NOT accepted by stratum")
	}

	// Give async block submissions a moment to settle
	time.Sleep(500 * time.Millisecond)

	ltcHeightAfter, _ := ltcRPC.GetBlockCount(ctx)
	dogeHeightAfter, _ := dogeRPC.GetBlockCount(ctx)
	t.Logf("After merged mining: LTC height=%d (+%d), DOGE height=%d (+%d)",
		ltcHeightAfter, ltcHeightAfter-ltcHeightBefore, dogeHeightAfter, dogeHeightAfter-dogeHeightBefore)

	if ltcHeightAfter <= ltcHeightBefore {
		t.Fatalf("Litecoin regtest did NOT accept parent block! before=%d after=%d", ltcHeightBefore, ltcHeightAfter)
	}
	if dogeHeightAfter <= dogeHeightBefore {
		t.Fatalf("Dogecoin regtest did NOT accept merged AuxPoW block! before=%d after=%d", dogeHeightBefore, dogeHeightAfter)
	}

	// Confirm both LTC and DOGE blocks are recorded in SQLite blocks_found!
	blocks := db.ListBlocks(0, 0)
	gotLTC, gotDOGE := false, false
	for _, b := range blocks {
		t.Logf("SQLite block record: coin=%s height=%d mode=%s worker=%s hash=%s", b.Coin, b.Height, b.PoolMode, b.FinderWorker, b.BlockHash[:16])
		if b.Coin == "LTC" {
			gotLTC = true
		}
		if b.Coin == "DOGE" {
			gotDOGE = true
		}
	}
	if !gotLTC || !gotDOGE {
		t.Fatalf("expected both LTC and DOGE in blocks_found (gotLTC=%v, gotDOGE=%v)", gotLTC, gotDOGE)
	}
}
