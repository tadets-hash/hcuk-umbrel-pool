# HashChaser Umbrel Community App Store — BTC (`v1.0.0-beta.18`), BCH (`v1.0.0-beta.4`) & DGB (`v1.0.0-beta.1`) Solo Pools

> **Beta Pre-Release (`v1.0.0-beta.17`):** This is the initial beta pre-release of **HashChaserUK BTC Pool** (`Sortem Venor`), verified locally against Bitcoin Core `v28.1.0 -regtest` across all four Bitcoin address formats, Stratum V1 & V2, and all Trusted Family & Friends payout modes. Ready for review and controlled hardware testing before the `v1.0.0` stable tag.

An official-compliant **Umbrel Community App Store** repository shipping **HashChaserUK BTC Pool** — a self-hosted, single-binary Go Bitcoin solo & Trusted Family & Friends mining pool with SQLite persistence and the **Cosmos** dark-theme Web UI.

---

## Scrypt Merge Pool (`v1.0.0-beta.1`)

Install **hcukPOOL Scrypt Merge** from the same Umbrel community app store to run a separate Litecoin-parent Scrypt solo and AuxPoW merged-mining pool. Web UI: `:4360`; mining ports: Spark `:4361`, Orbit `:4363`, Supernova `:4365`, SV2 `:4366`, Trusted Family & Friends `:4367`. No payout addresses are preconfigured: after installing, enter and validate your own address for each selected coin. See [the Scrypt Merge Pool guide](hashchaser-scrypt-solo-pool/README.md) for optional coins and upstream licences.

Warm thanks to the **Litecoin Core**, **Dogecoin Core**, **Soqucoin**, **Pepecoin**, **Bellscoin**, **Junkcoin**, and **Scrypt Wallet** teams. All six bundled upstream nodes are MIT-licensed.
*Designed, directed, and hardware-tested by @HashChaserUK · Built with Grok Bot*

## DigiByte Pool (`v1.0.0-beta.1`)

Install **HashChaserUK DGB Pool** from the same Umbrel community app store to run a dedicated DigiByte (SHA256d algo) solo pool. Web UI: `:4350`; mining ports: Spark `:4351`, Orbit `:4353`, Supernova `:4355`, SV2 `:4356`, Trusted Pool `:4357`. Use a DigiByte payout address (`dgb1q…`, `dgb1p…`, `D…`, or `S…`).

The app bundles a pruned **DigiByte Core v9.26.7** node (`P2P :12024`, per-install RPC password). Its initial sync takes time and uses roughly 6–8 GB of disk at the default setting. `APP_DGB_PRUNE_MB` changes the pruning target in MiB after an app restart: default `5500`, minimum `550`; `2000` or higher is recommended. During initial sync (IBD), Stratum refuses connections so miners fail over cleanly to their backup pool until DigiByte Core is synced and ready.

Three-way **Cosmos Focus-Swap** lets BTC, BCH, and DGB pools discover each other automatically and jump between any installed pool from distant clusters or the floating focus-swap pill.

Warm thanks to the **DigiByte Core**, **Bitcoin Core**, **Bitcoin Cash Node**, and open-source Stratum/mining communities.
*Designed, directed, and hardware-tested by @HashChaserUK · Built with Grok Bot.*

## Bitcoin Cash Pool (`v1.0.0-beta.4`)

Install **HashChaserUK BCH Pool** from the same Umbrel community app store to run a separate BCH solo pool. Web UI: `:4340`; mining ports: Spark `:4341`, Orbit `:4343`, Supernova `:4345`, SV2 `:4346`, Trusted Pool `:4347`. Use a BCH CashAddr payout address.

The app bundles a pruned Bitcoin Cash Node. Its initial sync takes time and uses roughly 6–8 GB of disk at the default setting. `APP_BCH_PRUNE_MB` changes the pruning target in MiB after an app restart: default `5500`, minimum `550`; `2000` or higher is recommended. Lower values below `550` are raised to `550`, and invalid values use the default. Disabling pruning later requires downloading the pruned block data again.

## Features (`v1.0.0-beta.17`)

### What's new in BTC v1.0.0-beta.17
- **Cosmos BTC↔BCH Focus-Swap:** Tap the other native pool to bring its live telemetry into the foreground. Choose a return timeout and a Floating Pill (default) or Docked Bar banner in Settings.
- **SV2 VarDiff:** Idle difficulty step-downs are followed by a fresh mining job.
- **Active Miners:** See a note when local miners are working on another or backup pool.

### What's new in v1.0.0-beta.16
- **Download pool log:** One click from the Dashboard Active Miners card or Settings downloads a single diagnostic JSON file. An optional CSV exports connection events. Wallet addresses are always masked; Privacy Lock also hides wallets, network addresses and block-found details.
- **Connection History:** A shortcut at the top of the Dashboard opens Connection History, which now displays the reason for each event.
- **Fullscreen Cosmos:** **✕ Dismiss Celebration** clears all active celebrations and stays in sync with the Dashboard.
- **Cosmos legend:** A collapsible legend on the Dashboard and in fullscreen explains miner rings, celebrations, shields and port colours.

### What's new in `v1.0.0-beta.15`
- **Stale-burst hardening & diagnostics:** Per-session serialized job store+send lock (no out-of-order notifies), 60-second retired-job stale-tolerance window (accepts same-prevhash retired jobs, labels previous-block shares `stale-previous-block` without ever crediting them to the new block), auto-closing SV1 sessions on notify write failure so miners reconnect cleanly, and live `diagnostics` counters (job-not-found, stale-previous-block, notify write failures, template build time).
- **SV2 SetTarget grace fix:** Previous-target grace survives clean new-block jobs until the first share at the new target arrives (with a 90s cap), and a fresh active job is pushed right after `SetTarget`.
- **Connection history:** Exposes up to 200 connection events with explicit disconnect reasons (`client-closed`, `write-error`, `read-error`, `kicked-by-admin`, `server-shutdown`).
- **Per-port Extranonce2 size (4B / 8B):** Default 4 bytes for home miners; switch any port to 8 bytes in Settings for hashrate rental services (such as HashStrike).
- **Cosmos & UI polish:** 20% smaller spinning block (fullscreen + dashboard), always-upright block height text, +35% Supernova fullscreen orbit, placeholder orbs removed, dual-pool local miner popovers, Rabid Mining pool links (`https://pool.rabidmining.com/<coin>#mystats`) with no dead links for unmapped stratum hosts, new-block pulse + `N miners notified`, multi-port toggle filters, 24H Best Share KPI card, 6-band Best Shares colour ladder (crimson `1T+`, cyber teal `100T+`), `hcukOS Theme` setting (Subtle / Outlined), plain-English Coinbase preview summary with shortened addresses, Show More +10, Dec 2026–current month selector, and Share Health explainer.

### What's new in `v1.0.0-beta.14`

- **Dual-protocol SV1 + SV2 auto-detect on all Stratum ports (`:4331`, `:4333`, `:4335`, `:4337`):** Every port listener peeks at the opening bytes of each TCP connection and automatically routes plaintext JSON-RPC to SV1 and Noise NX / plaintext SV2 to SV2 — inheriting that port's exact difficulty tier and Trusted Pool coinbase role (so SV2 Standard and Extended channels on `:4337` build identical Trusted Family coinbase outputs, and SV2 on `:4335` uses Supernova's high-diff tier). Port `:4336` remains active as a backwards-compatible dedicated SV2 Solo alias.
- **SV2 `SetTarget` previous-target grace window & damped VarDiff:** In-flight shares submitted at the prior target remain accepted for 45 s after an upward `SetTarget` bump (cleared on `clean=true` new-block jobs), and SV2 VarDiff step factors are capped to `0.5×–2.0×` with a 25% deadband / 30 s min interval so steady ASICs settle smoothly without oscillating.
- **Cosmos live share-pulse beams for SV2 rigs + unified reject tracking:** Accepted SV2 shares now emit live `share` events to Cosmos Swarm view, SV2 rejections populate `last_reject_reason` in `/api/clients`, and SV1/SV2 low-difficulty rejects are unified under `difficulty-too-low`.
- **Cosmos Multi-Axis 3D Orbits & log-scaled hashrate speed:** Miners orbit on distinct tilted 3D orbital planes (capped at 4 axes per port) with true front/back depth sorting around the central BTC block cube, selectable `Multi-Axis 3D` (default) vs `Classic Flat Plane` Orbit Style in Cosmos Visuals, smooth `log10(hashrate)` angular speed scaling, and improved bottom-left Distant View HUD clearance.
- **Fullscreen & Pure Space auto-hiding HUD + discreet ghost exit:** Top-right controls fade out after ~3.5 s of inactivity in both standard Fullscreen and Pure Space (waking on pointer move, tap, or `Esc`), with a subtle translucent ghost `✕` exit control.
- **Cyber Teal (`#2DD4BF`) `hcukOS` Ecosystem Aura & unified `hcukPOOL` branding:** Any orbiting `hcukOS` rig automatically glows with a subtle Cyber Teal halo and popover badge, the header/footer adopt the unified `hc` (White) · `uk` (Crimson Red) · `POOL` (Bitcoin Orange) wordmark, and `*.harlolabs.com` now maps out of the box to HarloLabs Pool.

### What's new in `v1.0.0-beta.13`

- **Stratum V2 Noise NX write-deadline & concurrency fix (`:4336`):** `writeFrames` now serializes all SV2 frame writes under a dedicated `writeMu`, refreshes and clears the TCP write deadline on every write (instead of leaving an expired 4s deadline from `pushPreparedJob`), coalesces Noise NX header + payload chunks into a single write, and closes the session cleanly on write errors so ChaCha20-Poly1305 nonces can never drift. Fixes both the synchronised 45–90s BitForge disconnects on fee-refresh ticks and the missing `SubmitShares.Success` (`0x1c`) / `SetTarget` (`0x21`) updates.

### What's new in `v1.0.0-beta.12`

- **Mineshop BCH miner page:** `bch.solo.mineshop.eu`, and any Mineshop host paid to a CashAddr, now opens `https://solo.mineshop.eu/miner/bch/?wallet=<addr>`. A leading `bitcoincash:` prefix is stripped case-insensitively, and `.worker` is stripped first, so `bitcoincash:qz546...` becomes `wallet=qz546...`. If no address is present, the link falls back to `https://solo.mineshop.eu/?coin=bch`. BTC `solo.mineshop.eu` still opens `https://solo.mineshop.eu/miner/?wallet=<addr>`.

### What's new in `v1.0.0-beta.9`

- **Mineshop BCH:** `bch.solo.mineshop.eu`, and any Mineshop host whose payout is a CashAddr (`bitcoincash:q...` or bare `q...`), now opens `https://solo.mineshop.eu/?coin=bch`. Mineshop's `/miner/` page is BTC-only and rejects CashAddr. BTC `solo.mineshop.eu` still opens `https://solo.mineshop.eu/miner/?wallet=<addr>`.
- **Paperclip Pool:** a direct `paperclip-xbt.xyz` or `paperclippool.xyz` host opens `https://pool.paperclip-xbt.xyz/address/#address=<addr>`, or `https://pool.paperclip-xbt.xyz/address/` when no address is present.
- **LAN DATUM Gateway:** a LAN pool on stratum `:23334` opens `http://<host>:7152/`. LAN pools on `:23335`, `:23336` (the Umbrel BLAKE2b DATUM port used by the Goldshell/CGMiner rigs) or `:28915` open `http://<host>:7153/`. HashChaser `:4331`–`:4337` still opens `http://<host>:4330/`. Other LAN pools still open `http://<host>/`.
- **Custom Pool Link Overrides** in Settings: optional rows of pool host (or `host:port`) → URL template, with an optional label. Templates may use `{address}` for the wallet with `.worker` stripped. Overrides are checked first (exact `host:port`, then host) and stored in the existing SQLite settings record. Nothing is pre-filled.

### What's new in `v1.0.0-beta.8`

- **Cosmos Active Pool quick-link hotfix**: the Active Pool link in the Cosmos quick-link popover now lands on each pool's live wallet page. DirectPool (BTC and BCH) now links to `https://directpool.io/address/<addr>/` instead of the `/miner/` path that returned 404; Mineshop Solo now links to `https://solo.mineshop.eu/miner/?wallet=<addr>` instead of the Mineshop homepage; AtlasPool now links to `https://atlaspool.io/` instead of its `/miner/` 404. Public Pool, Solo/EU CKPool, Ocean, Braiins, the local HashChaser pool (`:4330/`) and local 5tratumOS links are unchanged. The `.worker` suffix is still stripped from the wallet first.

### What's new in `v1.0.0-beta.7`

- **ZMQ hot-path fix (poll lock contention)**: while ZMQ is connected, the 2-second safety tick now calls the sub-millisecond `getbestblockhash` RPC instead of a full `getblocktemplate`, and only builds a new template when the chain tip actually changed. The 45-second mid-block fee refresh keeps its own timer, a 15-second full-template fallback runs only when ZMQ is disconnected or no template exists yet, and the Bitcoin Core HTTP RPC client reuses persistent keep-alive connections.
- **Optional Fast-Switch Empty Preview** (Settings, default off): on a ZMQ `hashblock` for a new tip, immediately pushes a 0-tx coinbase-only job (subsidy only, `clean_jobs=true`), then follows with the full fee-bearing template using `clean_jobs=false` so shares found on the preview stay valid. Skipped at 2,016-block difficulty retarget boundaries. Telemetry records `empty_preview_ms` and the follow-up full-template time.
- **Locked stepped Best Shares highlight rule**: `ALL-TIME BEST` is always highlighted, `24H BEST` from Day 1 once a share exists, and each longer window stays dimmed until pool history passes the previous window (`7D` on Day 2, `30D` on Day 8, `60D` on Day 31, …, `365D` on Day 331). `/api/best-shares` now returns `history_days`, `pool_started_ts`, `first_share_ts` and a per-window `highlight` flag.
- **iPad / tablet table overflow fix**: Blocks & Earnings, Top Shares, Active Miners, Connection History, Coinbase outputs and Live Stratum Clients tables scroll horizontally inside their cards.
- **Cosmos fullscreen ghost Forge Sparks fix**: Forge Sparks and shooting comets are scoped per canvas (Dashboard vs Fullscreen).
- **Clickable Cosmos quick links**: tapping an orbiting miner, or a distant LAN pool/ticker system in Fullscreen, opens a dark-glass popover with each miner's name, IP, model/hashrate, a Miner Dashboard link and an Active Pool wallet link. The canvas stays clean at rest; the popover closes on outside click, `Esc`, or `×`.

### What's new in `v1.0.0-beta.6`

- **Real ZMQ `hashblock` + `longpollid` instant wake**: wires the *ZMQ instant block templates* toggle to a pure-Go ZMTP 3.0 `SUB` client (zero CGo, `linux/amd64` & `linux/arm64` ready) on port `28334`, with automatic `getblocktemplate` `longpollid` fallback and the 2-second poll retained strictly as a safety net.
- **Pre-built templates, concurrent broadcast & mid-block fee refresh**: moves `getblockchaininfo` off the hot new-block path, pre-computes the shared merkle branch and Trusted Pool (`:4337`) SQLite payout snapshot once per template, fans out SV1 & SV2 jobs concurrently per client with 4-second write timeouts, refreshes mid-block fees every 45 seconds (`clean_jobs=false`), and keeps SV2 `NewMiningJob` / `SetNewPrevHash` ordering spec-compliant.
- **Transparent Template Switch Speed telemetry**: displays wake source (`ZMQ Live` / `LongPoll` / `Poll Fallback`), millisecond timings (`detect → template`, `broadcast`, `total`, and 10-block rolling average), clients notified, mid-block refresh count, and live reject-reason pills on the Dashboard and Coinbase tab.
- **Difficulty Adjustment & Halving Countdown card**: 100% local Bitcoin Core RPC toggle card (`Difficulty | Halving`) on the Dashboard showing 2,016-block epoch progress, estimated & previous adjustment %, retarget ETA, and 210,000-block halving countdown.
- **Best Shares milestone highlighting & upgraded 1-Year Heatmap**: populated `7D`–`365D` milestone cards now highlight cleanly with warm orange/gold borders; the 1-Year Best-Share Heatmap now renders column-first weeks (Mon–Sun × 53 week columns, Jan→Dec) with month headers, weekday labels, log-scale difficulty bands (`Offline / 0`, `< 50M`, `50M – 250M`, `250M – 1G`, `1G+`), hover tooltips, and active / `1G+` day counts.
- **Cosmos Orbit stability, hashpower orbits & Best-Share celebrations**: deterministically sorts active miners on the Go API, persists per-worker orbit state in `cosmos.js` with wider log-scale hashpower orbits and smooth lerping (eliminating ring-swapping), keeps the block force-field shimmer running through all 100 confirmations, and adds individual miner Personal Best Forge Sparks + global Pool All-Time Best Shooting Star Comet celebrations with configurable durations, Preview, and Dismiss controls.
- **Crisp `hcukOS`-style table typography**: unified spacing, tabular numerals, and hover alignment across Top Shares, Active Miners, Connection History, Luck & Quality, Blocks, and Coinbase tables.

### What's new in `v1.0.0-beta.5`

- **Trusted Pool Payout**: the former "Family & Friends" payout mode is now labelled **Trusted Pool** / **Trusted Pool Payout** across the web UI (Settings `Solo | Trusted Pool` port pills, Connect `Solo | Trusted Pool Payout` toggle, Coinbase tab inspector and proof labels, dashboard and Cosmos port labels). Internal port name `Family`, JSON keys (`family_*`) and database columns are unchanged, so existing settings carry over.
- **Trusted Pool BONUS fix**: pool fee is extracted first, the finder bonus is `FinderBonusPct` % of the amount left after the fee, and the remaining pot is split proportionally by PPLNS difficulty-weighted shares across all miners in the PPLNS window. The block finder receives the bonus plus their own PPLNS share; non-winning miners receive their proportional PPLNS share rather than an equal cut. With no PPLNS shares yet, 100 % of the after-fee amount goes to the finder. Outputs always sum to the coinbase value exactly.
- **UI polish**: "Coinbaser" typo fixed to "Coinbase"; Coinbase tab workers shown as wrapping chips so 6+ workers group neatly; grey browser scrollbar hidden in Cosmos Fullscreen; simulated test blocks (or height 0) no longer show a dead mempool link.

### What's new in `v1.0.0-beta.4`

- **Coinbase tab**: live decoded coinbase payout proof for Solo and Trusted Family & Friends splits (block height, network difficulty, coinbase signature text, reward + fees in exact 8-decimal BTC, every payout output with address / worker, 8-decimal BTC and % share, and the OP_RETURN SegWit witness commitment), a Coinbase Inspector that previews any connected miner or port, and a live Stratum client list (worker/address, IP, port + Solo/Family badge, hashrate, VarDiff, last share age, accepted/rejected with reject %, last reject reason, user agent) with a **Kick** button (honours the password lock).
- **Per-port Solo | Family**: Settings pills for :4331, :4333, :4335, :4336, :4337 (defaults: :4337 Family, others Solo), persisted and applied live. Family ports use smart User-Agent starting difficulty (ESP32 / NerdMiner ~0.002, Bitaxe-class ~1024, commercial ASICs ~16384) across the full VarDiff range.
- **Connect**: Solo | Family & Friends toggle that updates the recommended port and connection string and explains both payout modes.
- **Gentle ESP32 / NerdMiner VarDiff**: for NerdMiner / NMMiner / ESP32 / BitMaker user agents (or current diff < 0.1), ~30 s per share target, 120 s minimum between adjustments and a 50 % deadband, so ESP32 hashing loops are not stalled by frequent set_difficulty + notify pushes.
- **Cosmos fixes**: no fake placeholder orbs on an empty filtered port, no share beams from hidden ports, per-port Best Share strictly from that port; Fullscreen orthographic 3D cube (face text pixel-locked), confirming banner moved higher, ports bar kept clear of the Labels button.
- **LAN scanner**: CGMiner/BMMiner :4028 JSON and plain-text pipe-delimited pools, Goldshell /mcb/pools, Braiins OS+ / VNish / LuxOS /api/v1/pools, Antminer /cgi-bin/pools.cgi, plus AxeOS / hcukOS / ForgeOS / Lucky Miner.
- Display name is now **HashChaserUK BTC Pool** (app id hashchaser-btc-solo-pool unchanged, so Umbrel updates in place).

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
    ├── umbrel-app.yml                    # Umbrel app manifest (v1.0.0-beta.4, depends on bitcoin)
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
3. Install **HashChaserUK BTC Pool** (requires Umbrel's official **Bitcoin Node** app).
4. Open the **Cosmos Web UI** on port `:4330` and follow the **Connect** tab to point your miners at `:4331` (Spark), `:4333` (Orbit), `:4336` (SV2), or `:4337` (Trusted Family & Friends).
5. For remote miners (e.g., off-site / solar shed), use Umbrel's **Tailscale** app rather than exposing Stratum ports directly to the internet.

---

## Support · Buy Me a Coffee

The pool is free and open-source (0% default solo fee). If it helps your home mining, you can support HashChaserUK with the same Buy Me a Coffee setup as the hcukOS miners: