export APP_HCUK_BCH_POOL_WEB_PORT="4340"
export APP_HCUK_BCH_POOL_SPARK_PORT="4341"
export APP_HCUK_BCH_POOL_ORBIT_PORT="4343"
export APP_HCUK_BCH_POOL_SUPERNOVA_PORT="4345"
export APP_HCUK_BCH_POOL_SV2_PORT="4346"
export APP_HCUK_BCH_POOL_FAMILY_PORT="4347"

# Bundled BCHN pruning target in MiB. Default: 5500. Minimum: 550.
# Recommended: 2000 or higher. Restart the app after changing this value.
_hcuk_bch_prune="${APP_BCH_PRUNE_MB:-5500}"
case "$_hcuk_bch_prune" in
  *[!0-9]*) _hcuk_bch_prune=5500 ;;
esac
if [ "${#_hcuk_bch_prune}" -gt 9 ]; then
  _hcuk_bch_prune=5500
fi
_hcuk_bch_prune=$((10#$_hcuk_bch_prune))
if [ "$_hcuk_bch_prune" -lt 550 ]; then
  _hcuk_bch_prune=550
fi
export APP_BCH_PRUNE_EFFECTIVE="$_hcuk_bch_prune"
unset _hcuk_bch_prune
