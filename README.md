# HashChaser Umbrel Community App Store — BTC Solo Pool (`v1.0.0-beta.2`)

> **Beta Pre-Release (`v1.0.0-beta.2`):** This is the initial beta pre-release of **HashChaser BTC Solo Pool** (`Sortem Venor`), verified locally against Bitcoin Core `v28.1.0 -regtest` across all four Bitcoin address formats, Stratum V1 & V2, and all Trusted Family & Friends payout modes. Ready for review and controlled hardware testing before the `v1.0.0` stable tag.

An official-compliant **Umbrel Community App Store** repository shipping **HashChaser BTC Solo Pool** — a self-hosted, single-binary Go Bitcoin solo & Trusted Family & Friends mining pool with SQLite persistence and the **Cosmos** dark-theme Web UI.

---

## Features (`v1.0.0-beta.2`)

- **Multi-Port Stratum V1 & V2 Engine**
  - `:4330` — **Cosmos Web UI** + REST & WebSocket API
  - `:4331` — **Spark** (SV1 low-diff for ESP32 / NerdMiners / CYDs, default **ON**)
  - `:4333` — **Orbit** (SV1 auto-VarDiff for Home ASICs — Bitaxe, NerdQX, Nano 3S, Avalons, default **ON**)
  - `:4335` — **Supernova** (SV1 high-diff for rentals / PH/s rigs, default **OFF**)
  - `:4336` — **Stratum V2** (SV2 binary framing + auto-VarDiff, default **ON**)
  - `:4337` — **Trusted Family & Friends** (dedicated port, stays **CLOSED** until Solo / PROP / PPLNS / Bonus is selected; separate **LAN-Only / External** toggle so home-hosted miners keep running while external access stays closed)
- **Multi-Wallet & All 4 Bitcoin Address Formats**
  - Workers connect as `<address>.<worker>` (e.g., `bc1q….Tabit`) and receive per-worker coinbase payout scripts dynamically.
  - Full Base58Check + Bech32/Bech32m decoding: **Legacy (`1…` P2PKH)**, **Nested SegWit (`3…` P2SH)**, **Native SegWit (`bc1q…` P2WPKH/P2WSH)**, and **Taproot (`bc1p…` P2TR)**.
- **DATUM-Style Dual Coinbase Tag**
  - Locked `Sortem Venor` prefix + user-editable custom tag (e.g. `/HashChaserUK/`) with strict **100-byte** Bitcoin consensus `scriptSig` enforcement and live byte counter in Settings.
- **Trusted Family & Friends Modes (`:4337`)**
  - **Solo** (default 0% fee), **PROP** (proportional to shares since last block), **PPLNS** (proportional to most recent `N` shares), and **Bonus** (optional fee % first → finder bonus % → remainder split equally among all active miners including the finder — all built directly into the coinbase transaction).
  - Optional pool fee % + fee address in every mode. Finder bonus % applies **only** to Bonus mode.
  - **Anti-rented-hash-power decay**: if a miner is idle for `>= 12 hours`, its share weight decays linearly over `48 hours` and redistributes to active miners.
- **Cosmos Dark Web UI & SQLite Persistence**
  - Live 3D-isometric Bitcoin block in translucent force field, orbiting miners, share sparks, and Fullscreen Cosmos with distant coin-coloured planet orbits (**BTC** orange, **BCH** green, **DGB** blue, **XEC** teal).
  - All **15 hcukOS-style Best Shares milestone windows** (24h → 365d + All-Time) with dimmed filling state, calendar-month selector, year heatmap, rolling 13-month archive, and CSV exports (Per Month / Per Quarter Q1–Q4 / Full Calendar Year `01/01`–`31/12`).
  - Tax-ready **Blocks Found & Earnings** log with frozen GBP value at find time, maturity tracker (`X/100`), optional password privacy lock, and CSV exports.

---

## Repository Structure

```text
hcuk-umbrel-pool/
├── umbrel-app-store.yml                  # Official Umbrel Community App Store manifest
├── README.md
├── TESTING.md                            # Local regtest + Umbrel/Schedar walkthrough
├── LICENSE                               # MIT
└── hashchaser-btc-solo-pool/
    ├── umbrel-app.yml                    # Umbrel app manifest (v1.0.0-beta.2, depends on bitcoin)
    ├── docker-compose.yml                # Standard Umbrel env vars & port mappings
    ├── exports.sh                        # Standard Umbrel app exports
    ├── Dockerfile                        # Multi-stage static Go build (pure-Go SQLite)
    ├── cmd/hcuk-pool/main.go
    ├── internal/{bitcoin,config,storage,stratum,web}/
    └── tests/regtest_integration_test.go # Automated real bitcoind -regtest verification
```

---

## Installing on Umbrel (Once Published)

1. Open your Umbrel dashboard → **App Store** → **Community App Stores** (`⋮` menu).
2. Add this GitHub repository URL: `https://github.com/tadets-hash/hcuk-umbrel-pool`
3. Install **HashChaser BTC Solo Pool** (requires Umbrel's official **Bitcoin Node** app).
4. Open the **Cosmos Web UI** on port `:4330` and follow the **Connect** tab to point your miners at `:4331` (Spark), `:4333` (Orbit), `:4336` (SV2), or `:4337` (Trusted Family & Friends).
5. For remote miners (e.g., off-site / solar shed), use Umbrel's **Tailscale** app rather than exposing Stratum ports directly to the internet.

---

## Support · Buy Me a Coffee

The pool is free and open-source (0% default solo fee). If it helps your home mining, you can support HashChaserUK with the same Buy Me a Coffee setup as the hcukOS miners:

- **Lightning address:** `chasingtheblocks@mannabitcoin.com`
- **Bitcoin address (on-chain, the hcukOS donation QR):** `bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q`

---

## Credits

Designed, directed, and hardware-tested by @HashChaserUK · Built with Grok Bot
