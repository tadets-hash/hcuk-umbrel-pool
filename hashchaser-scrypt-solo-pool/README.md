# hcukPOOL Scrypt Merge (v1.0.0-beta.1)

Self-hosted Litecoin-parent Scrypt solo & AuxPoW merged-mining pool for UmbrelOS.

## Opt-in Coin Toggle Architecture (`COMPOSE_PROFILES` via `exports.sh`)

Opt-in AuxPoW coins (`soq`, `pep`, `bells`, `jkc`) use Docker Compose `profiles` controlled by `exports.sh`:

- **Why this approach:** Zero Docker socket mounting inside the web container (no root/host privilege escalation), zero extra sidecar RAM, and unselected node images are **never downloaded**.
- **Enable a coin:** Enter a validated payout address in the First-Run Coin Picker or Settings → Coins. `hcuk-pool` writes `COMPOSE_PROFILES=<active-opt-ins>` to `${APP_DATA_DIR}/data/scrypt-profiles.env`. Restart the app in Umbrel to pull and start the newly enabled node container.
- **Pause (keep data):** Immediately stops AuxPoW polling and removes the coin from `COMPOSE_PROFILES` while leaving `${APP_DATA_DIR}/<coin>-data` intact on disk for instant re-enable later.
- **Delete data:** Removes the coin from `COMPOSE_PROFILES` and queues it in `scrypt-pending-delete.list`. On the next app restart, `exports.sh` safely deletes only that allowlisted `<coin>-data` directory to reclaim disk space.

## Supported Coins & Upstream Licences

All 6 upstream node implementations are **MIT-licensed**:
- **Litecoin Core v0.21.5.8** (`litecoin-project/litecoin`, MIT) — Parent chain, ~6 GB pruned, 1.5 GB RAM cap
- **Dogecoin Core v1.14.9** (`dogecoin/dogecoin`, MIT) — Default AuxPoW (chain ID `0x0062` / 98), ~15 GB pruned, 2 GB RAM cap
- **Soqucoin Core v2.7.0** (`soqucoin/soqucoin`, MIT) — Opt-in AuxPoW (`0x5351` / 21329) & standalone solo via `getblocktemplate`, ~3 GB pruned, 1 GB RAM cap
- **Pepecoin Core v1.1.0** (`pepecoinppc/pepecoin`, MIT) — Opt-in AuxPoW (`0x003f` / 63), ~4 GB pruned, 1 GB RAM cap
- **Bellscoin Core v4.0.0rc2** (`BellsChain/bellscoin`, MIT) — Opt-in AuxPoW (`0x0010` / 16), ~3 GB pruned, 1 GB RAM cap
- **Junkcoin Core v4.0.3.1** (`Junkcoin-Foundation/junkcoin-core`, MIT) — Opt-in AuxPoW (`0x2020` / 8224), ~3 GB pruned, 1 GB RAM cap

## Credits

Warm shout-outs to the Litecoin Core, Dogecoin Core, Soqucoin, Pepecoin, Bellscoin, Junkcoin, and Scrypt Wallet teams.

Designed, directed, and hardware-tested by @HashChaserUK · Built with Grok Bot
