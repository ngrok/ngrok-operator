#!/usr/bin/env bash

set -eu -o pipefail

# The required minor comes from go.mod rather than being hardcoded here, so
# that a Go version bump only touches flake.nix and go.mod. The exact patch
# version is whatever flake.nix pins, and is not checked: the image is built
# from that same toolchain (see scripts/build.sh), so there is nothing to drift.
REQUIRED_MINOR="$(go mod edit -json | jq -r '.Go' | cut -d. -f1,2)"
GOVERSION="$(go env GOVERSION || echo "not installed")"

if ! [[ "$GOVERSION" == "go${REQUIRED_MINOR}" || "$GOVERSION" = "go${REQUIRED_MINOR}."* ]]; then
  echo "Detected go version $GOVERSION, but ${REQUIRED_MINOR} is required"
  exit 1
fi

if ! command -v controller-gen >/dev/null 2>&1; then
  echo "ERROR: controller-gen not found on PATH."
  echo "Use 'nix develop' (recommended), or install controller-gen >= v0.19.0 manually:"
  echo "  go install sigs.k8s.io/controller-tools/cmd/controller-gen@v0.19.0"
  exit 1
fi

if ! command -v helm >/dev/null 2>&1; then
  echo "ERROR: helm not found on PATH."
  echo "Use 'nix develop' (recommended), or install Helm 3 manually:"
  echo "  https://helm.sh/docs/intro/install/"
  exit 1
fi

if ! helm plugin list 2>/dev/null | tail -n +2 | awk '{print $1}' | grep -qx "unittest"; then
  echo "ERROR: helm-unittest plugin not found."
  echo "Use 'nix develop' (recommended), or install the plugin manually:"
  echo "  helm plugin install https://github.com/helm-unittest/helm-unittest --version 0.6.1"
  exit 1
fi

if command -v docker >/dev/null 2>&1 && ! docker buildx version >/dev/null 2>&1; then
  echo "WARNING: docker buildx not found, so 'make docker-build' and 'make deploy' will fail."
  echo "Install the buildx plugin, e.g. on Debian/Ubuntu with Docker's apt repository:"
  echo "  sudo apt-get install docker-buildx-plugin"
fi

echo "Preflight passed ✅"
