package stratum

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func holdTestEngine(t *testing.T, coin string) *PoolEngine {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := config.Config{Coin: coin, Network: "mainnet", BindAddr: "127.0.0.1", DataDir: dir}
	eng, err := NewPoolEngine(cfg, db, bitcoin.NewRPCClient("127.0.0.1", 1, "u", "p"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		eng.waitTemplateCache(3 * time.Second)
		eng.cancel()
	})
	eng.mu.Lock()
	eng.chainInfo = &bitcoin.BlockchainInfo{InitialBlockDownload: false, Blocks: 100}
	eng.mu.Unlock()
	return eng
}

func startHoldListener(t *testing.T, eng *PoolEngine) net.Addr {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	pl := &portListener{spec: PortSpec{Name: "Orbit", Port: 4353, StartDiff: 512, MinDiff: 0.001, MaxDiff: 1e9}, ln: ln, listening: true}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go eng.acceptLoop(ctx, pl)
	return ln.Addr()
}

type sv1Line map[string]any

func readSV1(t *testing.T, r *bufio.Reader, conn net.Conn, timeout time.Duration) (sv1Line, error) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	var m sv1Line
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &m); err != nil {
		return nil, err
	}
	return m, nil
}

func testTemplate(height int64) *bitcoin.BlockTemplate {
	return &bitcoin.BlockTemplate{
		Version:           0x20000000,
		PreviousBlockHash: fmt.Sprintf("%064x", height-1),
		Height:            height,
		CurTime:           uint32(time.Now().Unix()),
		Bits:              "1d00ffff",
		CoinbaseValue:     312500000,
	}
}

// A miner connecting after a pool restart, before the first template, must be
// accepted, subscribed and authorized, and must receive work once the template arrives.
func TestHoldConnectionUntilFirstTemplate(t *testing.T) {
	for _, coin := range []string{"btc", "bch", "dgb"} {
		t.Run(coin, func(t *testing.T) {
			eng := holdTestEngine(t, coin)
			addr := startHoldListener(t, eng)
			conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			r := bufio.NewReader(conn)
			fmt.Fprintf(conn, "{\"id\":1,\"method\":\"mining.subscribe\",\"params\":[\"hold-test/1.0\"]}\n")
			sub, err := readSV1(t, r, conn, 3*time.Second)
			if err != nil {
				t.Fatalf("subscribe before first template: connection not held: %v", err)
			}
			if sub["error"] != nil || sub["result"] == nil {
				t.Fatalf("bad subscribe response: %v", sub)
			}
			user := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4.rig1"
			switch coin {
			case "bch":
				user = "bitcoincash:qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqfnhks603.rig1"
			case "dgb":
				user = "dgb1qw508d6qejxtdg4y5r3zarvary0c5xw7kmudfnm.rig1"
			}
			fmt.Fprintf(conn, "{\"id\":2,\"method\":\"mining.authorize\",\"params\":[%q,\"x\"]}\n", user)
			auth, err := readSV1(t, r, conn, 3*time.Second)
			if err != nil {
				t.Fatalf("authorize before first template: %v", err)
			}
			if auth["result"] != true {
				t.Fatalf("authorize rejected before first template: %v", auth)
			}
			// Next line should be set_difficulty; no job may be sent before a template exists.
			diff, err := readSV1(t, r, conn, 3*time.Second)
			if err != nil {
				t.Fatalf("expected set_difficulty: %v", err)
			}
			if diff["method"] != "mining.set_difficulty" {
				t.Fatalf("expected set_difficulty, got %v", diff)
			}
			if extra, err := readSV1(t, r, conn, 700*time.Millisecond); err == nil {
				t.Fatalf("unexpected message before any template (bogus work?): %v", extra)
			}

			// First template arrives (as RefreshTemplateWithSource would apply it).
			eng.applyFetchedTemplate(testTemplate(101), "poll", time.Now())
			gotJob := false
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				m, err := readSV1(t, r, conn, time.Until(deadline))
				if err != nil {
					break
				}
				if m["method"] == "mining.notify" {
					params, _ := m["params"].([]any)
					if len(params) < 9 {
						t.Fatalf("short notify: %v", m)
					}
					if prev, _ := params[1].(string); len(prev) != 64 {
						t.Fatalf("notify prevhash invalid: %v", params[1])
					}
					gotJob = true
					break
				}
			}
			if !gotJob {
				t.Fatal("held miner did not receive work after the first template arrived")
			}
		})
	}
}

// If no template arrives within the bounded wait, held connections are closed so the
// miner can fail over.
func TestHeldConnectionBoundedWait(t *testing.T) {
	eng := holdTestEngine(t, "btc")
	eng.firstTemplateWaitOverride = 1500 * time.Millisecond
	addr := startHoldListener(t, eng)
	conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "{\"id\":1,\"method\":\"mining.subscribe\",\"params\":[\"hold-test/1.0\"]}\n")
	r := bufio.NewReader(conn)
	if _, err := readSV1(t, r, conn, 2*time.Second); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(6 * time.Second))
	start := time.Now()
	for {
		_, err := r.ReadString('\n')
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("held connection was not closed after the bounded wait")
			}
			break
		}
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("bounded wait took too long: %v", time.Since(start))
	}
}

// During IBD, connections are still refused immediately.
func TestIBDStillRefusesConnections(t *testing.T) {
	eng := holdTestEngine(t, "dgb")
	eng.mu.Lock()
	eng.chainInfo = &bitcoin.BlockchainInfo{InitialBlockDownload: true}
	eng.mu.Unlock()
	addr := startHoldListener(t, eng)
	conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 16)
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("expected close during IBD")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("connection held during IBD; expected immediate close")
	}
}
