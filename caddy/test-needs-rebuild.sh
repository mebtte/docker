#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
caddy_version=2.11.9
build_revision=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

# Buildx adds attestations alongside the platform manifests.
published_index='{
  "annotations": {
    "org.opencontainers.image.version": "2.11.9",
    "io.github.mebtte.caddy.build.revision": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
  },
  "manifests": [
    {"platform": {"os": "linux", "architecture": "amd64"}},
    {"platform": {"os": "unknown", "architecture": "unknown"}},
    {"platform": {"os": "linux", "architecture": "arm64"}}
  ]
}'

assert_rebuild() {
  local description=$1
  local expected=$2
  local index=$3
  local actual

  actual=$(bash "$script_dir/needs-rebuild.sh" "$caddy_version" "$build_revision" <<< "$index")
  if [[ "$actual" != "$expected" ]]; then
    printf '%s: expected rebuild=%s, got %s\n' "$description" "$expected" "$actual" >&2
    exit 1
  fi
  printf 'PASS %s\n' "$description"
}

assert_rebuild 'Versions match and both platforms are present' false "$published_index"
assert_rebuild 'Only Caddy has updated' true "$(
  jq '.annotations["org.opencontainers.image.version"] = "2.11.8"' <<< "$published_index"
)"
assert_rebuild 'Only the build sources have updated' true "$(
  jq '.annotations["io.github.mebtte.caddy.build.revision"] = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"' <<< "$published_index"
)"
assert_rebuild 'Build revision is missing' true "$(
  jq 'del(.annotations["io.github.mebtte.caddy.build.revision"])' <<< "$published_index"
)"
assert_rebuild 'arm64 manifest is missing' true "$(
  jq 'del(.manifests[] | select(.platform.architecture == "arm64"))' <<< "$published_index"
)"
assert_rebuild 'arm64 manifest has the wrong OS' true "$(
  jq '(.manifests[] | select(.platform.architecture == "arm64") | .platform.os) = "windows"' <<< "$published_index"
)"
assert_rebuild 'Architecture with an amd64 prefix is not amd64' true "$(
  jq '(.manifests[] | select(.platform.architecture == "amd64") | .platform.architecture) = "amd64p32"' <<< "$published_index"
)"
