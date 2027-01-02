package tests

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
)

func TestScryptSOQStandaloneSoloGetBlockTemplate(t *testing.T) {
	var gbtCalled atomic.Bool
	var gbtHadMweb atomic.Bool
	var submitCalled atomic.Bool

	// Mock Soqucoin RPC server verifying getblocktemplate + submitblock
	soqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "getblockchaininfo":
			_, _ = w.Write([]byte(`{"id":1,"error":null,"result":{"chain":"regtest","blocks":500,"headers":500,"difficulty":0.000244,"verificationprogress":1.0,"initialblockdownload":false}}`))
		case "getblocktemplate":
			gbtCalled.Store(true)
			raw, _ := json.Marshal(req.Params)
			if strings.Contains(string(raw), "mweb") {
				gbtHadMweb.Store(true)
			}
			_, _ = w.Write([]byte(`{"id":1,"error":null,"result":{"version":536870912,"previousblockhash":"00000000000000000000000000000000000000000000000000000000000000aa","transactions":[],"coinbasevalue":1000000000000,"target":"7fffff0000000000000000000000000000000000000000000000000000000000","bits":"207fffff","height":501,"curtime":1767330000,"mintime":1767329000,"default_witness_commitment":""}}`))
		case "submitblock":
			submitCalled.Store(true)
			_, _ = w.Write([]byte(`{"id":1,"error":null,"result":null}`))
		default:
			_, _ = w.Write([]byte(`{"id":1,"error":null,"result":{}}`))
		}
	}))
	defer soqSrv.Close()

	// Parse host:port from httptest server
	hostPort := strings.TrimPrefix(soqSrv.URL, "http://")
	h, pStr, _ := net.SplitHostPort(hostPort)
	var soqPort int
	_, _ = fmt.Sscanf(pStr, "%d", &soqPort)

	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()

	sparkPort := freeTCPPort(t)
	ltcRPC := bitcoin.NewRPCClient("127.0.0.1", 19998, "u", "p")
	ltcRPC.SetCoin(config.CoinScrypt)
	soqRPC := bitcoin.NewRPCClient(h, soqPort, "hcuksoq", "pass")

	cfg := config.Config{
		Coin:           config.CoinScrypt,
		DataDir:        dir,
		Network:        "regtest",
		BitcoinRPCHost: "127.0.0.1",
		BitcoinRPCPort: 19998,
		SparkPort:      sparkPort,
		OrbitPort:      freeTCPPort(t),
		SupernovaPort:  freeTCPPort(t),
		SV2Port:        freeTCPPort(t),
		FamilyPort:     freeTCPPort(t),
		BindAddr:       "127.0.0.1",
	}
	eng, err := stratum.NewPoolEngine(cfg, db, ltcRPC)
	if err != nil {
		t.Fatalf("NewPoolEngine: %v", err)
	}
	// Valid Soqucoin regtest P2PKH address (version 111 -> m...)
	soqAddr := "mguVg6sAXYeQzigTd8qbaCQTiRB45ESP4C"
	eng.Aux().RegisterAuxRPC("soq", soqRPC, soqAddr)

	s := eng.Settings()
	s.SparkEnabled = true
	s.OrbitEnabled = false
	s.SupernovaEnabled = false
	s.SV2Enabled = false
	s.ZMQEnabled = false
	s.ScryptMiningMode = "solo_standalone"
	s.ScryptStandaloneCoin = "soq"
	s.ScryptCoinStates = map[string]string{"ltc": "active", "doge": "disabled", "soq": "active"}
	s.ScryptPayoutAddresses = map[string]string{"soq": soqAddr}
	if err := eng.ApplySettings(s); err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}

	// Verify COMPOSE_PROFILES was written with "soq"
	profBytes, err := os.ReadFile(filepath.Join(dir, "scrypt-profiles.env"))
	if err != nil || !strings.Contains(string(profBytes), "COMPOSE_PROFILES=soq") {
		t.Fatalf("expected scrypt-profiles.env with COMPOSE_PROFILES=soq, got %q (err=%v)", string(profBytes), err)
	}

	if err := eng.Start(); err != nil {
		t.Fatalf("eng.Start: %v", err)
	}
	defer eng.Stop()

	// Wait briefly for initial template from mock Soqucoin getblocktemplate
	eng.RefreshTemplateWithSource("test", time.Now())
	if !gbtCalled.Load() {
		t.Fatalf("expected standalone SOQ mode to call getblocktemplate on Soqucoin RPC")
	}
	if gbtHadMweb.Load() {
		t.Fatalf("standalone SOQ getblocktemplate must NOT request Litecoin mweb rule")
	}

	// Connect CPU Scrypt miner, authorize with SOQ address, mine 1 block, confirm submitblock -> SOQ!
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", sparkPort), 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	sendReq := func(id int, method string, params []any) {
		b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		_, _ = conn.Write(append(b, '\n'))
	}
	sendReq(1, "mining.subscribe", []any{"hcuk-soq-solo/1.0"})
	var en1Hex string
	var en2Size int
	var notify []any
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && notify == nil {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var msg map[string]any
		_ = json.Unmarshal([]byte(line), &msg)
		if id, ok := msg["id"].(float64); ok && id == 1 {
			res := msg["result"].([]any)
			en1Hex = res[1].(string)
			en2Size = int(res[2].(float64))
			sendReq(2, "mining.authorize", []any{soqAddr + ".soq-solo", "x"})
		}
		if m, _ := msg["method"].(string); m == "mining.notify" {
			notify = msg["params"].([]any)
		}
	}
	if notify == nil {
		t.Fatalf("no mining.notify received in SOQ standalone mode")
	}
	coinb1Hex := notify[2].(string)
	if strings.Contains(strings.ToLower(coinb1Hex), "fabe6d6d") {
		t.Fatalf("standalone SOQ coinb1 must NOT include AuxPoW fabe6d6d commitment")
	}

	// Mine 1 easy regtest Scrypt block
	en1, _ := hex.DecodeString(en1Hex)
	en2 := make([]byte, en2Size)
	cb1, _ := hex.DecodeString(coinb1Hex)
	cb2, _ := hex.DecodeString(notify[3].(string))
	cbNonWit := bitcoin.AssembleCoinbaseNonWitness(cb1, en1, en2, cb2)
	cbTxid := bitcoin.DoubleSHA256(cbNonWit)
	prevBytes, _ := hex.DecodeString(notify[1].(string))
	var prevInt [32]byte
	for i := 0; i < 32; i += 4 {
		prevInt[i+0], prevInt[i+1], prevInt[i+2], prevInt[i+3] = prevBytes[i+3], prevBytes[i+2], prevBytes[i+1], prevBytes[i+0]
	}
	verB, _ := hex.DecodeString(notify[5].(string))
	nbitsB, _ := hex.DecodeString(notify[6].(string))
	ntimeB, _ := hex.DecodeString(notify[7].(string))
	ver := binary.BigEndian.Uint32(verB)
	nbits := binary.BigEndian.Uint32(nbitsB)
	ntime := binary.BigEndian.Uint32(ntimeB)
	target := bitcoin.CompactToBig(nbits)
	merkle := bitcoin.ComputeMerkleRoot(cbTxid, nil)

	var foundNonce uint32
	for nonce := uint32(0); nonce < 100000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(ver, prevInt, merkle, ntime, nbits, nonce)
		if bitcoin.HashToBig(bitcoin.ScryptHash(hdr[:])).Cmp(target) <= 0 {
			foundNonce = nonce
			break
		}
	}
	sendReq(3, "mining.submit", []any{soqAddr + ".soq-solo", notify[0].(string), hex.EncodeToString(en2), notify[7].(string), fmt.Sprintf("%08x", foundNonce)})
	time.Sleep(400 * time.Millisecond)

	if !submitCalled.Load() {
		t.Fatalf("expected standalone SOQ block to be submitted via submitblock to Soqucoin RPC")
	}
	blocks := db.ListBlocks(0, 0)
	foundSOQ := false
	for _, b := range blocks {
		if b.Coin == "SOQ" {
			foundSOQ = true
		}
	}
	if !foundSOQ {
		t.Fatalf("expected SOQ block recorded in SQLite blocks_found, got %+v", blocks)
	}
	_ = context.Background()
}
