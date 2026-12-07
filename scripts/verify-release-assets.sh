#!/usr/bin/env bash
# CI/maintainer verification of the exact three-target distribution, before publication.
set -euo pipefail
if [[ $# -ne 3 ]]; then
  echo "Usage: verify-release-assets.sh RELEASE_DIR VERSION VERIFIER" >&2
  exit 2
fi
dir="$1"
version="$2"
verifier="$3"
key="${YTK_MEMORY_SIGNING_PUBLIC_KEY:-}"
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || { echo "Invalid release version." >&2; exit 1; }
[[ "$key" =~ ^[0-9a-f]{64}$ ]] || { echo "Approved 32-byte lowercase hex public key required." >&2; exit 1; }
[[ -d "$dir" && -x "$verifier" ]] || { echo "Release directory or verifier unavailable." >&2; exit 1; }
trusted="$(mktemp)"
trap 'rm -f "$trusted"' EXIT
printf '%s\n' "$key" > "$trusted"
shopt -s nullglob dotglob
entries=("$dir"/*)
[[ ${#entries[@]} -eq 15 ]] || { echo "Expected exactly 15 release assets." >&2; exit 1; }

for target in "linux amd64 tar.gz" "windows amd64 zip" "darwin arm64 tar.gz"; do
  read -r goos goarch format <<< "$target"
  name="ytk-memory_${version}_${goos}_${goarch}.${format}"
  artifact="$dir/$name"
  for suffix in "" ".manifest.json" ".sig" ".pub" ".sha256"; do
    path="${artifact}${suffix}"
    [[ -f "$path" && ! -L "$path" && -s "$path" ]] || { echo "Missing or invalid asset: $name$suffix" >&2; exit 1; }
  done
  # The asset's public key is not an authority. Pass the independent pinned key to Verify.
  cmp -s "${artifact}.pub" "$trusted" || { echo "Public key mismatch: $name" >&2; exit 1; }
  hash="$(sha256sum "$artifact" | cut -d ' ' -f 1)"
  cmp -s "${artifact}.sha256" <(printf '%s  %s\n' "$hash" "$name") || { echo "Checksum mismatch: $name" >&2; exit 1; }
  verified="$("$verifier" release verify --artifact "$artifact" \
    --manifest "${artifact}.manifest.json" --signature "${artifact}.sig" \
    --public-key "$trusted" --json)"
  jq -e --arg name "$name" --arg version "$version" --arg goos "$goos" \
    --arg goarch "$goarch" --arg format "$format" --arg hash "$hash" --arg key "$key" '
      .verified == true and (.manifest |
        .artifact == $name and .version == $version and .goos == $goos and
        .goarch == $goarch and .format == $format and .sha256 == $hash and
        .publicKey == $key and .schemaVersion == "1" and .protocolVersion == "1" and
        .ephemeralSignature == false)
    ' <<< "$verified" >/dev/null || { echo "Signed manifest violates release contract: $name" >&2; exit 1; }
done
# Fingerprint the decoded 32 bytes (not the ASCII hex string).
printf '%s' "$key" | xxd -r -p | sha256sum | cut -d ' ' -f 1
