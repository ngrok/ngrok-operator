# CI and the merge queue

Every E2E run names what it creates in the ngrok account after its own run ID, and cleans up by that ID when it finishes, even when it fails or is cancelled. Runs never share a name, so merge queue entries run E2E at the same time instead of waiting for one shared slot.

## What runs when

[ci.yaml](../../.github/workflows/ci.yaml) runs on pull requests, pushes to main, merge groups and manual dispatch. The [changes action](../../.github/actions/changes/action.yaml) selects jobs by changed paths, so a docs-only change skips the expensive ones.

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
- `e2e-uninstall` needs `e2e-multi-namespace` and the uninstall suite.

The uninstall suite runs its scenarios one after another in one kind cluster, because each scenario installs and removes cluster-scoped CRDs.

The E2E jobs have no concurrency group. They used to share one, `e2e`, but GitHub keeps only one pending job per group and cancels any other waiting job. When a third merge queue entry arrived, the waiting entry's E2E job was cancelled ("Canceling since a higher priority waiting request for e2e exists"), and the queue dropped that PR as failed. Run IDs make the group unnecessary.

## Each run names its resources after its run ID

Each E2E job runs [e2e-env.sh](../../scripts/e2e-env.sh) first. It picks a random `ci-<16 hex digits>` ID and sets `E2E_RUN_ID` and the domain suffix from it. Locally, `make` picks one per invocation; export `E2E_RUN_ID` to keep one across invocations.

The Chainsaw tests build every name the ngrok account sees from that ID. Each test has a `run` binding, `(env('E2E_RUN_ID'))`, and fixtures write hostnames as expressions such as `url: (join('', ['https://', $run, '.uninstall-test-cloud-ep.internal']))`. Public hostnames use the domain suffix the same way, as the suite already did. Kubernetes-only names such as namespaces stay fixed, because each run has its own cluster.

| Resource | Carries the run ID in |
| --- | --- |
| Reserved domains | the domain, such as `lb-test-ci-….ngrok.app` |
| Cloud endpoints | the URL, such as `https://ci-….uninstall-test-cloud-ep.internal` |
| Operator registrations | the description, `e2e ci-…`, set on every Helm install |
| TCP addresses | the Service namespace in their metadata (`e2e-ci-…`) |
| IP policies | the description |

A new fixture must follow the same rule: build any hostname or URL the account will see from `$run` or the domain suffix. A plain string such as `url: https://my-test.internal` would be shared by every run, and reviewers need to catch it.

## Cleanup has three layers

1. **The test itself.** Normal Chainsaw cleanup and `helm uninstall` let the operator's finalizers delete what it created. The Retain scenarios keep some resources on purpose, and the main suite uninstalls the operator before it releases its TCP address; the next layer removes both.
2. **An `always()` sweep in every E2E job.** It deletes the job's kind cluster, then deletes every account resource named for the job's run ID (`ngrok-api-helper.sh sweep`). It runs after failures and cancellation. A sweep error doesn't fail the job.
3. **A scheduled orphan sweep.** [e2e-gc.yaml](../../.github/workflows/e2e-gc.yaml) runs every six hours and deletes resources named for any `ci-<16 hex>` run that are older than two hours, longer than any E2E job can run. This catches runners that died before their sweep.

The sweep never touches names without a run ID, so it can't delete resources that people or older workflows created in the same account.

## Running CI on a branch

Run every check, including real-account E2E, on any branch in this repository:

```sh
gh workflow run ci.yaml --ref <branch> -f full=true
```

Dispatching it several times at once is safe and exercises concurrent runs.

## Settings this relies on

The merge queue builds up to five entries at once, and each entry runs its three real-account E2E jobs at once, so a full queue runs up to fifteen E2E jobs against the CI account at the same moment.

Branch protection should keep requiring the existing check names above. The work jobs behind them (`e2e-tests`, `e2e-multi-namespace-tests`, `e2e-uninstall-tests`, `Build Images (execution)`, `build-and-test-execution`) don't need to be required.
