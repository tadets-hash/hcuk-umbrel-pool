#!/usr/bin/env bash
set -euo pipefail

# Persist auto-generated RPC passwords per Scrypt coin under APP_DATA_DIR
mkdir -p "${APP_DATA_DIR:-/data}/data" "${APP_DATA_DIR:-/data}/litecoin-data" "${APP_DATA_DIR:-/data}/dogecoin-data"

gen_or_load_pass() {
  local file="${APP_DATA_DIR:-/data}/data/.rpc_pass_$1"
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
