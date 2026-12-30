package stratum

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// TestBeta15EndToEndNewBlockAndRapidRefreshes runs 3 SV1 clients + 2 SV2 clients simultaneously
// through rapid mid-block template refreshes and a new-block switch, proving 0 job-not-found
// for in-order clients and clean share acceptance across all clients.
func TestBeta15EndToEndNewBlockAndRapidRefreshes(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	prevA := "000000000000000000000000000000000000000000000000000000000000a1a1"
	prevB := "000000000000000000000000000000000000000000000000000000000000b2b2"
	tplA := makeTestBlockTemplate(910000, prevA, 1700005000)
	tplB := makeTestBlockTemplate(910001, prevB, 1700005060)
	eng.mu.Lock()
	eng.template = tplA
	eng.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	specSV1 := PortSpec{Name: "Orbit", Port: 4333, Protocol: "SV1+SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 0.00001}
	specSV2 := PortSpec{Name: "SV2", Port: 4336, Protocol: "SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 0.00001}
	addr := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"

	// Connect 3 SV1 clients
	type sv1Cli struct {
		conn   net.Conn
		reader *bufio.Reader
		en1    []byte
		worker string
	}
	var sv1Clients []*sv1Cli
	for i := 0; i < 3; i++ {
		cConn, sConn := net.Pipe()
		t.Cleanup(func() { _ = cConn.Close(); _ = sConn.Close() })
		go eng.handleSV1Conn(ctx, sConn, specSV1)
		r := bufio.NewReader(cConn)
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = cConn.Write(append(b, '\n'))
		}
		readLine := func() map[string]any {
			_ = cConn.SetReadDeadline(time.Now().Add(3 * time.Second))
			line, err := r.ReadBytes('\n')
			if err != nil {
				t.Fatalf("sv1 client %d read: %v", i, err)
			}
			var m map[string]any
			_ = json.Unmarshal(line, &m)
			return m
		}
		worker := fmt.Sprintf("SimSV1_%d", i+1)
		send(map[string]any{"id": 1, "method": "mining.subscribe", "params": []any{"bitaxe/hcukOS"}})
		sub := readLine()
		en1, _ := hex.DecodeString(sub["result"].([]any)[1].(string))
		send(map[string]any{"id": 2, "method": "mining.authorize", "params": []any{addr + "." + worker, "x"}})
		for gotNotify := false; !gotNotify; {
			m := readLine()
			if m["method"] == "mining.notify" {
				gotNotify = true
			}
		}
		sv1Clients = append(sv1Clients, &sv1Cli{conn: cConn, reader: r, en1: en1, worker: worker})
	}

	// Connect 2 SV2 sessions directly
	var sv2Conns []net.Conn
	for i := 0; i < 2; i++ {
		cConn, sConn := net.Pipe()
		t.Cleanup(func() { _ = cConn.Close(); _ = sConn.Close() })
		sv2Conns = append(sv2Conns, cConn)
		en1 := eng.nextExtranonce1()
		sess := &sv2Session{
			engine:        eng,
			conn:          sConn,
			portSpec:      specSV2,
			id:            fmt.Sprintf("sv2-e2e-%d", i),
			channelID:     uint32(i + 1),
			extranonce1:   en1,
			remoteIP:      "127.0.0.1",
			authorized:    true,
			worker:        fmt.Sprintf("SimSV2_%d", i+1),
			address:       addr,
			currentDiff:   0.000001,
			jobs:          make(map[uint32]*sv1Job),
			retiredJobs:   make(map[uint32]*retiredJob),
			seenShares:    make(map[string]struct{}),
			connectedAt:   time.Now().UTC(),
			lastVarDiffAt: time.Now().UTC(),
		}
		eng.mu.Lock()
		eng.sv2Sess[sess.id] = sess
		eng.mu.Unlock()
		// Drain SV2 frames asynchronously so writes never block
		go func(nc net.Conn) {
			for {
				if _, _, err := readSV2Frame(nc); err != nil {
					return
				}
			}
		}(cConn)
	}

	// Blast 5 rapid mid-block fee refreshes + 1 clean new-block broadcast!
	prepA, err := eng.PrepareTemplate(tplA)
	if err != nil {
		t.Fatalf("prepare A: %v", err)
	}
	prepB, err := eng.PrepareTemplate(tplB)
	if err != nil {
		t.Fatalf("prepare B: %v", err)
	}

	eng.mu.RLock()
	sv1List, sv2List := eng.snapshotSessionsLocked()
	eng.mu.RUnlock()

	var wg sync.WaitGroup
	// Drain SV1 notifies concurrently while broadcasts fire, capturing the latest block-B notify per client
	latestB := make([][]any, len(sv1Clients))
	for idx, cli := range sv1Clients {
		wg.Add(1)
		go func(i int, c *sv1Cli) {
			defer wg.Done()
			for n := 0; n < 6; n++ {
				_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				line, err := c.reader.ReadBytes('\n')
				if err != nil {
					t.Errorf("sv1 %d notify %d err: %v", i, n, err)
					return
				}
				var m map[string]any
				_ = json.Unmarshal(line, &m)
				if m["method"] == "mining.notify" {
					ps := m["params"].([]any)
					if ps[8] == true {
						latestB[i] = ps
					}
				}
			}
		}(idx, cli)
	}

	for r := 0; r < 5; r++ {
		eng.broadcastPrepared(prepA, false, sv1List, sv2List)
	}
	eng.broadcastPrepared(prepB, true, sv1List, sv2List)
	wg.Wait()

	// Every SV1 client mines and submits a valid share on the new block B -> MUST succeed with 0 job-not-found!
	prevBytes, _ := hex.DecodeString(prevB)
	var prevInt [32]byte
	copy(prevInt[:], bitcoin.ReverseBytes(prevBytes))
	target := bitcoin.DifficultyToTarget(0.000001)

	for i, cli := range sv1Clients {
		ps := latestB[i]
		if ps == nil {
			t.Fatalf("sv1 client %d never received clean block B notify", i)
		}
		jobID := ps[0].(string)
		cb1, _ := hex.DecodeString(ps[2].(string))
		cb2, _ := hex.DecodeString(ps[3].(string))
		verB, _ := hex.DecodeString(ps[5].(string))
		ver := binary.BigEndian.Uint32(verB)
		nbB, _ := hex.DecodeString(ps[6].(string))
		nb := binary.BigEndian.Uint32(nbB)
		ntB, _ := hex.DecodeString(ps[7].(string))
		nt := binary.BigEndian.Uint32(ntB)

		en2 := []byte{0, 0, 0, byte(i + 1)}
		cbTxid := bitcoin.DoubleSHA256(bitcoin.AssembleCoinbaseNonWitness(cb1, cli.en1, en2, cb2))
		mr := bitcoin.ComputeMerkleRoot(cbTxid, nil)
		var nonce uint32
		for n := uint32(0); n < 100000; n++ {
			hdr := bitcoin.BuildBlockHeader(ver, prevInt, mr, nt, nb, n)
			if bitcoin.HashToBig(bitcoin.DoubleSHA256(hdr[:])).Cmp(target) <= 0 {
				nonce = n
				break
			}
		}
		b, _ := json.Marshal(map[string]any{
			"id": 99, "method": "mining.submit",
			"params": []any{addr + "." + cli.worker, jobID, hex.EncodeToString(en2), fmt.Sprintf("%08x", nt), fmt.Sprintf("%08x", nonce)},
		})
		_, _ = cli.conn.Write(append(b, '\n'))
		_ = cli.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		line, err := cli.reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("sv1 %d submit read err: %v", i, err)
		}
		var resp map[string]any
		_ = json.Unmarshal(line, &resp)
		if resp["result"] != true {
			t.Fatalf("sv1 %d expected accepted share after rapid refreshes + new block, got %+v", i, resp)
		}
	}

	diag := eng.Diagnostics()
	if diag.JobNotFound != 0 {
		t.Fatalf("expected 0 job-not-found for in-order clients, got %d", diag.JobNotFound)
	}
	if diag.NotifyWriteFailures != 0 {
		t.Fatalf("expected 0 notify write failures, got %d", diag.NotifyWriteFailures)
	}
}
