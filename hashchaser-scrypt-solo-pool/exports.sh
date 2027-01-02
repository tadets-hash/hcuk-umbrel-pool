#!/usr/bin/env bash
set -euo pipefail

# Persist auto-generated RPC passwords per Scrypt coin under APP_DATA_DIR
DATA_ROOT="${APP_DATA_DIR:-/data}"
mkdir -p "${DATA_ROOT}/data" "${DATA_ROOT}/litecoin-data" "${DATA_ROOT}/dogecoin-data"

gen_or_load_pass() {
  local file="${DATA_ROOT}/data/.rpc_pass_$1"
  if [ ! -f "$file" ]; then
    head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$file"
    chmod 600 "$file"
  fi
  cat "$file"
}

export APP_SCRYPT_LTC_RPC_PASS_EFFECTIVE="${APP_SCRYPT_LTC_RPC_PASS:-$(gen_or_load_pass ltc)}"
export APP_SCRYPT_DOGE_RPC_PASS_EFFECTIVE="${APP_SCRYPT_DOGE_RPC_PASS:-$(gen_or_load_pass doge)}"
export APP_SCRYPT_SOQ_RPC_PASS_EFFECTIVE="${APP_SCRYPT_SOQ_RPC_PASS:-$(gen_or_load_pass soq)}"
export APP_SCRYPT_PEP_RPC_PASS_EFFECTIVE="${APP_SCRYPT_PEP_RPC_PASS:-$(gen_or_load_pass pep)}"
export APP_SCRYPT_BELLS_RPC_PASS_EFFECTIVE="${APP_SCRYPT_BELLS_RPC_PASS:-$(gen_or_load_pass bells)}"
export APP_SCRYPT_JKC_RPC_PASS_EFFECTIVE="${APP_SCRYPT_JKC_RPC_PASS:-$(gen_or_load_pass jkc)}"

# Opt-in coin lifecycle via COMPOSE_PROFILES (written by hcuk-pool on Settings/Coin Picker changes)
# Only ticked opt-in coins are included in COMPOSE_PROFILES, so unselected images never download.
PROFILES_FILE="${DATA_ROOT}/data/scrypt-profiles.env"
if [ -f "$PROFILES_FILE" ]; then
  # shellcheck disable=SC1090
  source "$PROFILES_FILE"
  export COMPOSE_PROFILES="${COMPOSE_PROFILES:-}"
else
  export COMPOSE_PROFILES=""
fi

# Safe cleanup for coins explicitly unticked with "Delete data" in Settings -> Coins.
# Strictly allowlisted to known aux coin data directories; LTC parent data is never deleted here.
PENDING_DEL="${DATA_ROOT}/data/scrypt-pending-delete.list"
if [ -f "$PENDING_DEL" ]; then
  while IFS= read -r coin; do
    case "$coin" in
      doge)  rm -rf "${DATA_ROOT}/dogecoin-data" ;;
      soq)   rm -rf "${DATA_ROOT}/soqucoin-data" ;;
      pep)   rm -rf "${DATA_ROOT}/pepecoin-data" ;;
      bells) rm -rf "${DATA_ROOT}/bellscoin-data" ;;
      jkc)   rm -rf "${DATA_ROOT}/junkcoin-data" ;;
    esac
  done < "$PENDING_DEL"
  rm -f "$PENDING_DEL"
fi
