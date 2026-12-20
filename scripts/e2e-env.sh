#!/usr/bin/env bash
# Give this CI job its own E2E run ID. Every name the tests create in the ngrok
# account includes it, so concurrent runs never collide, and the sweep in
# tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh deletes by it.
set -euo pipefail
id=ci-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
suffix="-$id.ngrok.app"
cat >> "${GITHUB_ENV:?run this as a GitHub Actions step}" <<VARS
E2E_RUN_ID=$id
E2E_NAMESPACE=e2e-$id
CHAINSAW_NGROK_DOMAIN_SUFFIX=$suffix
CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES=${suffix//./-}
VARS
