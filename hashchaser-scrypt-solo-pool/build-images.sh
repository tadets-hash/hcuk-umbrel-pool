#!/usr/bin/env bash
set -euo pipefail
# Build hcukPOOL Scrypt and all 6 node images locally (multi-arch amd64 + arm64).
# Does NOT push to GHCR. Run on a Docker host with buildx enabled.
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
PLATFORMS="${PLATFORMS:-linux/amd64,linux/arm64}"
LOAD_OR_CACHE="${BUILDX_OUTPUT:-}"
if [ -z "$LOAD_OR_CACHE" ] && [[ "$PLATFORMS" != *","* ]]; then LOAD_OR_CACHE="--load"; fi

echo "Building hcuk-scrypt-solo-pool:1.0.0-beta.1..."
docker buildx build --platform "${PLATFORMS}" -t ghcr.io/tadets-hash/hcuk-scrypt-solo-pool:1.0.0-beta.1 -f "${ROOT_DIR}/hashchaser-btc-solo-pool/Dockerfile" --build-arg DEFAULT_COIN=scrypt "${ROOT_DIR}/hashchaser-btc-solo-pool" ${LOAD_OR_CACHE}

for pair in \
  "litecoind:0.21.5.8" \
  "dogecoind:1.14.9" \
  "soqucoind:2.7.0" \
  "pepecoind:1.1.0" \
  "bellscoind:4.0.0rc2" \
  "junkcoind:4.0.3.1"; do
  name="${pair%%:*}"
  ver="${pair##*:}"
  echo "Building hcuk-${name}:${ver}..."
  docker buildx build --platform "${PLATFORMS}" -t "ghcr.io/tadets-hash/hcuk-${name}:${ver}" -f "${ROOT_DIR}/hashchaser-scrypt-solo-pool/Dockerfile.${name}" "${ROOT_DIR}/hashchaser-scrypt-solo-pool" ${LOAD_OR_CACHE}
done
