# Testing Walkthrough — HashChaser BTC Solo Pool (`v1.0.0-beta.2`)

This guide walks through verifying **every consensus-critical path** (coinbase scripts, BIP34 height, SegWit witness commitment, `submitblock`, all 4 address formats, and all Trusted Family & Friends payout modes) locally on `bitcoind -regtest` before ever deploying to your live Umbrel node (e.g., Schedar).

---

## 1. Automated Unit + Real `bitcoind -regtest` Verification Suite

### Prerequisites
- Go 1.23+
- Official Bitcoin Core (`bitcoind`) on `PATH` or at `/tmp/bitcoin-core/bin/bitcoind`

### Run the full verification suite
```bash
cd hashchaser-btc-solo-pool
go test -v -count=1 ./...
```

### What this test verifies automatically
1. **Unit Tests (`internal/bitcoin`)**:
   - Mainnet Base58Check & Bech32/Bech32m decoding for Legacy (`1…`), Nested SegWit (`3…`), Native SegWit (`bc1q…`), and Taproot (`bc1p…`).
   - Strict 100-byte coinbase `scriptSig` enforcement for the dual tag (`Sortem Venor` + custom tag).
   - Anti-rented-hash decay math (12h grace = `1.0`, 36h idle = `0.5`, 60h idle = `0.0`) and proportional redistribution.
2. **Real `bitcoind -regtest` Integration Test (`tests/regtest_integration_test.go`)**:
   - Spins up an isolated `bitcoind -regtest` node, creates a wallet, mines 101 initial blocks, and generates 4 real addresses (Legacy, P2SH-SegWit, Bech32, Taproot).
   - Verifies default port gating: Spark (`:4331`), Orbit (`:4333`), SV2 (`:4336`) **OPEN**; Supernova (`:4335`) **CLOSED**; Trusted Family & Friends (`:4337`) **CLOSED** until a mode is selected; public IPs blocked in LAN-only mode.
   - Mines **4 real regtest blocks** over Stratum V1 (one per address format) and verifies each accepted block via `getblock(hash, 2)` — exact payout address, exact satoshi amount, valid BIP34 height, valid SegWit witness commitment, and `Sortem Venor /HashChaserUK/` tag `<= 100` bytes.
   - Mines **1 real regtest block** over **Stratum V2** (`:4336`) and verifies acceptance on `bitcoind`.
   - Enables Trusted Family & Friends (`:4337`) and mines **4 real regtest blocks** verifying exact satoshi outputs in `bitcoind` for:
     - **Solo** + 2% optional pool fee
     - **PROP** (75/25 split + 2% fee)
     - **PPLNS** (window `N=4`, 25/75 split)
     - **Bonus** (5% fee → 25% finder bonus → remaining 70% split equally among all active miners including the finder)

---

## 2. Manual Local Regtest Run + Web UI Walkthrough

Start a standalone regtest `bitcoind` and run the pool binary directly:
```bash
APP_BITCOIN_NODE_IP=127.0.0.1 \
APP_BITCOIN_RPC_PORT=18443 \
APP_BITCOIN_RPC_USER=hcuktest \
APP_BITCOIN_RPC_PASS=hcuksecretpass \
APP_DATA_DIR=./regtest-data \
HCUK_NETWORK=regtest \
HCUK_WEB_PORT=4330 \
./hcuk-pool
```
Open `http://127.0.0.1:4330` in your browser and verify:
- **Dashboard**: 6 KPI cards, live Bitcoin Core height, Pool Uptime pill, Cosmos Orbit canvas, Active Miners table, Connection History, and Luck & Quality sub-tabs.
- **Best Shares**: All 15 milestone windows (24h → All-Time) with dimmed `filling` state, calendar-month selector, year heatmap, and CSV downloads (Month / Q1–Q4 / Full Calendar Year).
- **Blocks & Earnings**: Shortened Payout Wallet column, port & mode pills, frozen GBP values, maturity bar, tax CSV exports, and Privacy Lock password + verify check.
- **Cosmos Fullscreen**: Translucent force fields + distant planet orbits coloured by coin ticker (BTC orange, BCH green, DGB blue, XEC teal) + Pure Space toggle.
- **Connect**: All 5 ports, copyable stratum URLs, multi-wallet & 4 address format pills, firmware tabs, Tailscale note.
- **Settings**: Port toggles, Trusted Family & Friends mode + LAN-only toggle + fee/bonus/PPLNS/decay controls, dual coinbase tag with live 100-byte counter.

---

## 3. Controlled Hardware Test on Schedar (After Review)

1. Point a single test miner (e.g., **Tabit**) at `stratum+tcp://192.168.50.124:4333` with `<your-btc-address>.Tabit`.
2. Confirm clean share acceptance, VarDiff settling, low submission latency, and zero duplicate-share rejects in the Dashboard & Share Health card.
3. Verify `getblocktemplate` updates immediately when a new mainnet block arrives.
4. Keep `:4335` (Supernova) and `:4337` (Trusted Family & Friends) closed until explicitly needed.
