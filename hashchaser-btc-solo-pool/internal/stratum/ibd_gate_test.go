package stratum

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
)

func TestIBDStratumGatingRefusesConnectionsUntilReady(t *testing.T) {
	cfg := config.Config{
		Coin:       config.CoinDGB,
		Network:    "mainnet",
		BindAddr:   "127.0.0.1",
		SparkPort:  0,
	}
	eng := &PoolEngine{
		cfg:       cfg,
		rpc:       bitcoin.NewRPCClient("127.0.0.1", 1, "u", "p"),
		listeners: make(map[string]*portListener),
		sessions:  make(map[string]*sv1Session),
		sv2Sess:   make(map[string]*sv2Session),
	}

	// 1. No template yet -> not ready
	if ready, _ := eng.IsStratumReady(); ready {
		t.Fatal("expected IsStratumReady=false when template is nil")
	}

	// 2. Template present, but node still in IBD -> not ready
	eng.mu.Lock()
	eng.template = &bitcoin.BlockTemplate{Height: 100}
	eng.chainInfo = &bitcoin.BlockchainInfo{InitialBlockDownload: true}
	eng.mu.Unlock()
	if ready, _ := eng.IsStratumReady(); ready {
		t.Fatal("expected IsStratumReady=false during IBD")
	}

	// 3. Verify acceptLoop immediately closes TCP connections during IBD so miners fail over
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	pl := &portListener{spec: PortSpec{Name: "Spark", Port: 4351}, ln: ln, listening: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go eng.acceptLoop(ctx, pl)

	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 16)
	_, err = conn.Read(buf)
	if err != io.EOF {
		t.Fatalf("expected immediate EOF/close during IBD, got err=%v", err)
	}

	// 4. IBD finished + template ready -> IsStratumReady=true
	eng.mu.Lock()
	eng.chainInfo = &bitcoin.BlockchainInfo{InitialBlockDownload: false}
	eng.mu.Unlock()
	if ready, reason := eng.IsStratumReady(); !ready {
		t.Fatalf("expected IsStratumReady=true after IBD, got false (%s)", reason)
	}
}
