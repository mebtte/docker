#!/usr/bin/env bash
set -euo pipefail

# Read the image index to compare both build inputs and verify both Linux platforms.
jq --arg caddy_version "$1" --arg build_revision "$2" '
  .annotations["org.opencontainers.image.version"] != $caddy_version
  or .annotations["io.github.mebtte.caddy.build.revision"] != $build_revision
  or ([.manifests[]? | select(.platform.os == "linux") | .platform.architecture]
      | (index("amd64") == null or index("arm64") == null))
'
