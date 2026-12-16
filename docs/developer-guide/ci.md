# CI and the merge queue

Real-account E2E runs in the merge queue, and each run names everything it creates in the ngrok account after its own run ID. Runs never share a name, so merge queue entries test at the same time instead of waiting for one shared E2E slot. A full run takes about 6 minutes on hosted runners, down from 22 to 34 minutes with the shared slot.

The rest of this page covers what runs when, how runs stay apart, how they clean up, what is still slow, and how to run everything on a branch.

## What runs when

[ci.yaml](../../.github/workflows/ci.yaml) runs on pull requests, pushes to main, merge groups, and manual dispatch. The [changes action](../../.github/actions/changes/action.yaml) selects jobs by changed paths, so a docs-only change skips the expensive ones.

| Check | Pull request | Merge queue | Push to main |
| --- | --- | --- | --- |
| Basic Tests (lint, unit/envtest, generated files), helm, Manifest Bundle Diff | yes | yes | yes |
| Build Images, build-and-test (demo mode, no account) | yes | yes | yes |
| e2e, e2e-multi-namespace, e2e-uninstall (real account) | no | yes | no |

Pull requests don't run real-account E2E because forks can't read the CI token. Pushes to main don't either: the merge queue fast-forwards main to the exact commit it just tested.

Every job starts as soon as `changes` finishes. The check names that branch protection knows (`Build Images`, `build-and-test`, `e2e`, `e2e-multi-namespace`, `e2e-uninstall`) are small gate jobs that pass only when their work job and its prerequisites passed, so a fast E2E job can't hide a failed unit test:

- `Build Images` and `build-and-test` need Basic Tests and their build.
- `e2e` needs Basic Tests, helm, and the main suite.
- `e2e-multi-namespace` needs `e2e` and the multi-namespace suite.
- `e2e-uninstall` needs `e2e-multi-namespace` and all three uninstall shards.

`go test ./scripts` (part of the unit tests) runs each gate's real command against success, failure, cancelled and skipped results.

## Each run names its resources after its run ID

The E2E jobs run [e2e-env.sh](../../scripts/e2e-env.sh) first. It picks a random `ci-<16 hex digits>` ID and derives the domain suffix and namespaces from it. [e2e-render.sh](../../scripts/e2e-render.sh) then copies the Chainsaw suite to a temporary directory and rewrites every fixed name in it, including the shell assertions, so the run's domains, internal endpoint URLs, namespaces and operator registration all contain the ID:

| Resource | Carries the run ID in |
| --- | --- |
| Reserved domains | the domain, such as `lb-test-ci-….ngrok.app` |
| Cloud endpoints | the URL, such as `https://uninstall-ci-…-cloud-ep.internal` |
| Operator registrations | the deployment namespace, or the description `e2e ci-…` for the main suite |
| TCP addresses | the Service namespace in their metadata |
| IP policies | the description |

Because runs no longer share names, the E2E jobs have no concurrency group. GitHub keeps only one pending job per group, so the old shared `e2e` group cancelled a waiting merge group's job whenever another entry queued behind it, and the queue then dropped that PR as failed.

Three checks in `go test ./scripts` keep this true as tests change:

- Rendering a suite for two IDs must leave no fixed name, and every `*.internal`, `*.ngrok.app` or `kubernetes://` literal must contain the ID. A new fixture with a hardcoded hostname fails until `e2e-render.sh` scopes it.
- Endpoint assertions and deletes only see the run's own endpoints, across pages, and API errors fail rather than count as "absent".
- The uninstall matrix must list every scenario directory exactly once.

Each uninstall shard gets its own runner and kind cluster. Scenarios within a shard still run in order, because each one installs and removes cluster-scoped CRDs.

## Cleanup has three layers

1. **The test itself.** Normal Chainsaw cleanup and `helm uninstall` let the operator's finalizers delete what it created. The uninstall worker also records every remote ID in its cluster and deletes them on exit, including the resources the Retain scenarios keep on purpose.
2. **An `always()` sweep in every E2E job.** It deletes the job's kind cluster, then deletes every account resource named for the job's run ID (`ngrok-api-helper.sh sweep`). It runs after failures, cancellation and step timeouts; each long step has its own timeout so the sweep still gets time to run. On a passing job it finds nothing.
3. **A scheduled orphan sweep.** [e2e-gc.yaml](../../.github/workflows/e2e-gc.yaml) runs every six hours and deletes resources named for any `ci-<16 hex>` run that are older than two hours, longer than any E2E job can run. This catches runners that died before their sweep.

The sweep never touches names without a run ID, so it can't delete resources that people or older workflows created in the same account.

## What is still slow

These are full runs (`full=true`, every job selected) dispatched three at a time on hosted runners, measured from run creation to the last job's completion:

| Run | Total | Unit Tests | Slowest uninstall shard | e2e-tests | e2e-multi-namespace-tests |
| --- | --- | --- | --- | --- | --- |
| [49850082633](https://github.com/ngrok/ngrok-operator/actions/runs/49850082633) | 6m04s | 5m19s | 5m47s | 4m03s | 3m37s |
| [49850091993](https://github.com/ngrok/ngrok-operator/actions/runs/49850091993) | 6m12s | 4m54s | 5m55s | 3m43s | 3m25s |
| [49850101744](https://github.com/ngrok/ngrok-operator/actions/runs/49850101744) | 6m16s | 4m16s | 5m56s | 4m20s | 3m17s |
| [49853589021](https://github.com/ngrok/ngrok-operator/actions/runs/49853589021) | 5m49s | 4m31s | 5m22s | 3m46s | 3m31s |
| [49853598423](https://github.com/ngrok/ngrok-operator/actions/runs/49853598423) | 6m17s | 5m01s | 5m54s | 3m41s | 3m00s |
| [49853612476](https://github.com/ngrok/ngrok-operator/actions/runs/49853612476) | 5m53s | 5m11s | 5m33s | 4m13s | 3m46s |

Jobs started 11 to 21 seconds after each run was created, so no run waited on another. Sampled successful merge queue runs before this change took 22m02s to 34m09s, with up to 8m12s spent waiting for the shared E2E slot.

The critical path is now the uninstall shards and Unit Tests, both about 5 to 6 minutes. Inside them:

- **Compiling Go without a cache, in every job.** Each E2E job spends about 95 seconds building the operator image before it tests anything. In Unit Tests, `go vet ./...` (a dependency of `make test`) takes about 99 seconds, almost all of it compiling. A Go build cache is the next change to try; it hasn't been measured.
- **Envtest suites.** `go test` itself takes about 140 seconds; the gateway controller suite alone takes 96 seconds.
- **Nix setup.** Every job spends 30 to 57 seconds installing Nix and the dev shell from the cache.
- **Uninstall scenarios.** A shard spends 130 to 150 seconds running scenarios. `upgrade-legacy-finalizers` is the longest at about 78 seconds, so shard 1 can't drop much below that plus setup.

The image build is deliberately repeated per job rather than built once and shared: a separate build job would make every E2E job wait for Nix setup plus the build (about 2.5 minutes) before starting, which is longer than building in parallel.

## Running CI on a branch

Run every check, including real-account E2E, on any branch in this repository:

```sh
gh workflow run ci.yaml --ref <branch> -f full=true
```

Dispatching it several times at once is safe and exercises concurrent runs. Locally, `make e2e-uninstall SCENARIO="<names>"` and `make e2e-uninstall-all` run uninstall scenarios in a private kind cluster; see the [uninstall tests README](../../tests/chainsaw-uninstall/README.md).

## Settings this relies on

The merge queue builds up to five entries at once. Each entry runs five real-account E2E jobs (main, multi-namespace, three uninstall shards) with up to nine operator registrations between them, so a full queue runs 25 E2E runners against the CI account at the same moment. The six runs measured above, three at a time, hit no account limits or API errors; five at once hasn't been tried. Lower the queue's build limit if the account or the organization's runner limit can't take that.

Branch protection should keep requiring the existing check names above. The matrix jobs are named `e2e-uninstall-tests (1)` through `(3)`; don't require those directly, since `e2e-uninstall` already covers them.
