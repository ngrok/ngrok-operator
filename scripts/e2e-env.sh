#!/usr/bin/env bash
# Source locally before deploy/test, or execute as a GitHub Actions step.
export E2E_RUN_ID=${E2E_RUN_ID:-ci-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')}
[[ "$E2E_RUN_ID" =~ ^ci-[0-9a-f]{16}$ ]] || { echo 'Invalid E2E_RUN_ID' >&2; return 1 2>/dev/null || exit 1; }
export CHAINSAW_NGROK_DOMAIN_SUFFIX="-$E2E_RUN_ID.ngrok.app"
export CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES=${CHAINSAW_NGROK_DOMAIN_SUFFIX//./-}
export E2E_NAMESPACE="e2e-$E2E_RUN_ID"
export E2E_NAMESPACE_A="ns-a-$E2E_RUN_ID"
export E2E_NAMESPACE_B="ns-b-$E2E_RUN_ID"
if [[ -n "${GITHUB_ENV:-}" ]]; then
    for variable in E2E_RUN_ID CHAINSAW_NGROK_DOMAIN_SUFFIX CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES E2E_NAMESPACE E2E_NAMESPACE_A E2E_NAMESPACE_B; do
        printf '%s=%s\n' "$variable" "${!variable}" >> "$GITHUB_ENV"
    done
fi
