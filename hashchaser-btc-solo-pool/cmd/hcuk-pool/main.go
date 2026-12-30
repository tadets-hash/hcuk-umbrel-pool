package main

import (
	"context"
	"log"
	"os"
	"strings"
	"os/signal"
	"syscall"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/lan"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/poollog"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/stratum"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/web"
)

func main() {
	poollog.Install()
	cfg := config.LoadFromEnv()
	prof := cfg.CoinProfile()
	log.Printf("[hcuk-pool] %s v%s starting (coin=%s, network=%s, web=:%d, rpc=%s:%d)",
		prof.AppName, cfg.AppVersion(), prof.Coin, cfg.Network, cfg.WebPort, cfg.BitcoinRPCHost, cfg.BitcoinRPCPort)

	db, err := storage.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("open sqlite db: %v", err)
	}
	defer db.Close()
	db.SetCoinTicker(strings.ToUpper(cfg.EffectiveCoin()))

	rpc := bitcoin.NewRPCClient(cfg.BitcoinRPCHost, cfg.BitcoinRPCPort, cfg.BitcoinRPCUser, cfg.BitcoinRPCPass)
	rpc.SetCoin(cfg.EffectiveCoin())
	engine, err := stratum.NewPoolEngine(cfg, db, rpc)
	if err != nil {
		log.Fatalf("init pool engine: %v", err)
	}
	if err := engine.Start(); err != nil {
		log.Fatalf("start pool engine: %v", err)
	}
	defer engine.Stop()

	lanScanner := lan.NewScanner(cfg, engine.Settings, engine.ActiveMinerIPs)
	lanScanner.Start()
	defer lanScanner.Stop()

	webSrv := web.NewServer(cfg, db, engine, lanScanner)
	go func() {
		if err := webSrv.Start(); err != nil {
			log.Printf("[web] server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("[hcuk-pool] received %v, shutting down cleanly...", sig)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = webSrv.Stop(ctx)
}
