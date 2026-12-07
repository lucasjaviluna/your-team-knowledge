#!/usr/bin/env bash
# Contract tests for orchestration. The verifier double does not prove signatures;
# Go release tests and the tag job verify real signatures independently.
set -euo pipefail
root="$(mktemp -d)"
trap 'rm -rf "$root"' EXIT
export YTK_MEMORY_SIGNING_PUBLIC_KEY="$(printf 'ab%.0s' {1..32})"
version=0.1.99
here="$(cd "$(dirname "$0")" && pwd)"
mkdir "$root/assets"
verifier="$root/verifier"
cat > "$verifier" <<'VERIFY'
#!/usr/bin/env bash
set -euo pipefail
[[ "$1" == release && "$2" == verify ]]
shift 2
while [[ $# -gt 0 ]]; do
  case "$1" in
    --manifest) manifest="$2"; shift 2 ;;
    --public-key) key="$2"; shift 2 ;;
    --artifact|--signature) shift 2 ;;
    --json) shift ;;
    *) exit 1 ;;
  esac
done
[[ "$(cat "$key")" == "$YTK_MEMORY_SIGNING_PUBLIC_KEY" ]]
jq -c '{verified:true,manifest:.}' "$manifest"
VERIFY
chmod +x "$verifier"
for target in "linux amd64 tar.gz" "windows amd64 zip" "darwin arm64 tar.gz"; do
  read -r goos goarch format <<< "$target"
  name="ytk-memory_${version}_${goos}_${goarch}.${format}"
  artifact="$root/assets/$name"
  printf 'fixture-%s\n' "$name" > "$artifact"
  hash="$(sha256sum "$artifact" | cut -d ' ' -f 1)"
  printf '%s  %s\n' "$hash" "$name" > "$artifact.sha256"
  printf '%s\n' "$YTK_MEMORY_SIGNING_PUBLIC_KEY" > "$artifact.pub"
  printf 'fixture-signature\n' > "$artifact.sig"
  jq -n --arg name "$name" --arg version "$version" --arg goos "$goos" --arg goarch "$goarch" \
    --arg format "$format" --arg hash "$hash" --arg key "$YTK_MEMORY_SIGNING_PUBLIC_KEY" \
    '{artifact:$name,version:$version,goos:$goos,goarch:$goarch,format:$format,sha256:$hash,publicKey:$key,schemaVersion:"1",protocolVersion:"1",ephemeralSignature:false}' > "$artifact.manifest.json"
done
run() { bash "$here/verify-release-assets.sh" "$root/assets" "$version" "$verifier"; }
reject() { if run >/dev/null 2>&1; then echo "Unexpected acceptance: $1" >&2; exit 1; fi; }
fingerprint="$(run)"
[[ "$fingerprint" == "$(printf '%s' "$YTK_MEMORY_SIGNING_PUBLIC_KEY" | xxd -r -p | sha256sum | cut -d ' ' -f 1)" ]]
a="$root/assets/ytk-memory_${version}_linux_amd64.tar.gz"
touch "$root/assets/extra"; reject extra; rm "$root/assets/extra"
mv "$a.sig" "$root/signature"; reject missing; mv "$root/signature" "$a.sig"
cp "$a.pub" "$root/original"; printf '%064d\n' 0 > "$a.pub"; reject wrong-key; cp "$root/original" "$a.pub"
cp "$a.sha256" "$root/original"; printf 'bad checksum\n' > "$a.sha256"; reject checksum; cp "$root/original" "$a.sha256"
cp "$a.manifest.json" "$root/original"
for change in '.ephemeralSignature = true' '.version = "0.1.98"' '.goarch = "arm64"' '.schemaVersion = "2"' '.protocolVersion = "2"'; do
  jq "$change" "$root/original" > "$a.manifest.json"
  reject "$change"
done
cp "$root/original" "$a.manifest.json"
cp "$a.sig" "$root/sig"; rm "$a.sig"; ln -s "$root/sig" "$a.sig"; reject symlink; rm "$a.sig"; cp "$root/sig" "$a.sig"
run >/dev/null
echo "Release distribution contract tests passed (synthetic verifier)."
