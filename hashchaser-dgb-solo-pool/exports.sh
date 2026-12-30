export APP_HCUK_DGB_POOL_WEB_PORT="4350"
export APP_HCUK_DGB_POOL_SPARK_PORT="4351"
export APP_HCUK_DGB_POOL_ORBIT_PORT="4353"
export APP_HCUK_DGB_POOL_SUPERNOVA_PORT="4355"
export APP_HCUK_DGB_POOL_SV2_PORT="4356"
export APP_HCUK_DGB_POOL_FAMILY_PORT="4357"

# Bundled DigiByte Core pruning target in MiB. Default: 5500. Minimum: 550.
# Recommended: 2000 or higher. Restart the app after changing this value.
_hcuk_dgb_prune="${APP_DGB_PRUNE_MB:-5500}"
case "$_hcuk_dgb_prune" in
  ""|*[!0-9]*) _hcuk_dgb_prune=5500 ;;
esac
# Strip leading zeros safely in POSIX sh (avoids octal interpretation)
_hcuk_dgb_prune="$(printf '%s' "$_hcuk_dgb_prune" | sed 's/^0*//')"
[ -z "$_hcuk_dgb_prune" ] && _hcuk_dgb_prune=0
if [ "${#_hcuk_dgb_prune}" -gt 9 ]; then
  _hcuk_dgb_prune=5500
fi
if [ "$_hcuk_dgb_prune" -lt 550 ]; then
  _hcuk_dgb_prune=550
fi
export APP_DGB_PRUNE_EFFECTIVE="$_hcuk_dgb_prune"
unset _hcuk_dgb_prune

# Per-install RPC password for the bundled DigiByte Core node.
# Persisted under APP_DATA_DIR so restarts keep the same credential.
if [ -n "${APP_DGB_RPC_PASS:-}" ]; then
  export APP_DGB_RPC_PASS_EFFECTIVE="${APP_DGB_RPC_PASS}"
else
  _hcuk_dgb_pass_file="${APP_DATA_DIR:-/tmp}/.dgb-rpc-pass"
  if [ -r "$_hcuk_dgb_pass_file" ] && [ -s "$_hcuk_dgb_pass_file" ]; then
    _hcuk_dgb_rpc_pass="$(cat "$_hcuk_dgb_pass_file")"
  else
    _hcuk_dgb_rpc_pass="$(od -An -tx1 -N16 /dev/urandom 2>/dev/null | tr -d ' \n')"
    if [ -z "$_hcuk_dgb_rpc_pass" ]; then
      _hcuk_dgb_rpc_pass="hcukdgb$(date +%s)"
    fi
    if [ -n "${APP_DATA_DIR:-}" ] && [ -d "${APP_DATA_DIR}" ]; then
      (umask 077 && printf '%s' "$_hcuk_dgb_rpc_pass" > "$_hcuk_dgb_pass_file") 2>/dev/null || true
    fi
  fi
  export APP_DGB_RPC_PASS_EFFECTIVE="$_hcuk_dgb_rpc_pass"
  unset _hcuk_dgb_pass_file _hcuk_dgb_rpc_pass
fi
