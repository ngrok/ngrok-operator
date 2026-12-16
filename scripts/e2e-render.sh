#!/usr/bin/env bash
# Render a private copy of the fixtures, including shell assertions and cleanup.
# Keep the checked-in fixtures readable; every account-visible name and every
# observer of that name must use the same identity.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
source_dir=${1:?suite directory required}
destination=${2:?destination required}
: "${E2E_RUN_ID:?set E2E_RUN_ID to ci-<16 lowercase hex digits>}"
[[ "$E2E_RUN_ID" =~ ^ci-[0-9a-f]{16}$ ]] || { echo 'Invalid E2E_RUN_ID' >&2; exit 1; }
[[ ! -e "$destination" ]] || { echo 'Destination already exists' >&2; exit 1; }
mkdir -p "$destination"
cp -R "$source_dir/." "$destination/"
mkdir -p "$destination/tmp"
while IFS= read -r -d '' file; do
    # Deliberately use different prefixes from the old account-wide sweeper,
    # so runs of the old workflow cannot delete this run's endpoints.
    sed -i \
        -e "s|/tmp/|$destination/tmp/|g" \
        -e "s|\.\./\.\./\.\./|$root/|g" \
        -e 's/uninstall-test-svc/backend/g' \
        -e "s/uninstall-test/uninstall-$E2E_RUN_ID/g" \
        -e "s/upgrade-legacy/upgrade-$E2E_RUN_ID/g" \
        -e "s/namespace-a/ns-a-$E2E_RUN_ID/g" \
        -e "s/namespace-b/ns-b-$E2E_RUN_ID/g" \
        -e "s/aep-ns-a/aep-a-$E2E_RUN_ID/g" \
        -e "s/aep-ns-b/aep-b-$E2E_RUN_ID/g" \
        -e "s/aep-unwatched/aep-unwatched-$E2E_RUN_ID/g" \
        -e "s/app\.example\.com/app-$E2E_RUN_ID.ngrok.app/g" \
        -e "s/app-example-com/app-$E2E_RUN_ID-ngrok-app/g" \
        -e "s/foo\.bar\.com/finalizers-$E2E_RUN_ID.ngrok.app/g" \
        -e "s/foo\.internal/foo-$E2E_RUN_ID.internal/g" \
        -e "s/foo-internal/foo-$E2E_RUN_ID-internal/g" \
        -e "s/service\.namespace\.internal/service-$E2E_RUN_ID.internal/g" \
        -e "s/service-namespace-internal/service-$E2E_RUN_ID-internal/g" \
        -e "s/ing-test-unwatched\.ngrok\.app/ing-unwatched-$E2E_RUN_ID.ngrok.app/g" \
        "$file"
done < <(find "$destination" -type f \( -name '*.yaml' -o -name '*.sh' \) -print0)
for side in a b; do
    while IFS= read -r -d '' directory; do
        mv "$directory" "${directory%/*}/ns-$side-$E2E_RUN_ID"
    done < <(find "$destination" -depth -type d -name "namespace-$side" -print0)
done
