# CI and the merge queue

The merge queue can build five entries concurrently, but every real-account E2E job competes for one repository-wide concurrency group. The configurable domain suffix covers only part of the test resources, so removing that lock today would be unsafe.

This describes the repository at `55120f3ce7332062f38e10fe8539162cadc81185` and GitHub settings and run evidence read on 2026-12-15. It documents existing behavior, not authorization to change workflows or repository settings.

See the [CI optimization plan](./ci-optimization-plan.md) for proposed improvements and the isolation gates required before concurrent E2E runs.

## CI runs on PRs, synthetic merge groups, and main

[ci.yaml](../../.github/workflows/ci.yaml) runs on PRs targeting main, pushes to main, and `merge_group: checks_requested`. A merge-group run checks GitHub's synthetic candidate containing the queued change(s) and their base, rather than simply reusing the PR head's checks. The queue may invalidate and rebuild candidates when earlier entries change or fail.

The [changes action](../../.github/actions/changes/action.yaml) uses `dorny/paths-filter`. On PRs it uses the PR file list; other events use the action's push/branch comparison behavior with its default base. There is no merge-group-specific base override. Therefore verify actual changed-path outputs before relying on group-level filtering or batching. A group containing several changes is not equivalent to filtering each PR independently.

| Job | When selected | Dependencies and work |
| --- | --- | --- |
| `changes` | All CI events | Computes actions, charts, Chart.yaml, Go, VERSION, tests, Make and Nix flags |
| `Basic Tests` | Called on every CI run; individual jobs filter | Manifest generation, chart schema, lint, tidy, go fix, unit/envtest and coverage; see [basic-tests.yaml](../../.github/workflows/basic-tests.yaml) |
| `Manifest Bundle Diff` | Charts, Make or Nix | Generates and compares the manifest bundle |
| `helm` | Charts or Nix | Chart lint and Helm unit tests |
| `Build Images` | Go or Nix | Waits for all basic tests; cross-compiles amd64/arm64 and builds without publishing |
| `build-and-test` | Main push, or actions/Go/charts/Chart.yaml/tests/Make/Nix | Waits for basic tests; creates kind, builds, and installs demo mode without real-account E2E |
| `e2e` | Upstream repository only; main push or merge group; Go/charts/Chart.yaml/tests/Make/Nix | Waits for basic tests and helm; kind, build, real deployment, main Chainsaw suite, cleanup |
| `e2e-multi-namespace` | Same E2E selection | Waits for `e2e`; new kind cluster, build, two namespace-scoped operators, tests, cleanup |
| `e2e-uninstall` | Same E2E selection | Waits for multi-namespace; new kind cluster, sequential install/uninstall/upgrade scenarios, cleanup |

E2E conditions use `always() && !failure() && !cancelled()` to tolerate skipped dependencies, such as helm on a Go-only change, while rejecting failed or cancelled dependencies. The three E2E jobs form a serial chain even within one workflow. `build-and-test` and `Build Images` are parallel siblings of E2E, not E2E prerequisites.

PRs do not run real-account E2E, including same-repository PRs. The demo job supports forks without the CI account secret. Documentation-only PRs normally skip the expensive jobs; on a main push the demo job runs even for docs. An actions-only change selects the demo job but does **not** select real E2E. Private-endpoint Chainsaw tests have a Make target but are not invoked by this CI workflow.

Other workflows have different purposes:

- `actions.yml` checks the Actions lockfile on PRs and main pushes, not merge groups.
- `basic-tests.yaml` also runs every eight hours. Its scheduled unit-tests condition explicitly selects tests; other jobs depend on workflow-call inputs, so do not assume the schedule runs every basic check.
- `docker.yaml` builds and publishes latest on main pushes, and version tags/releases when VERSION changes. It is separate from CI and does not wait for CI success.
- `helm_release.yaml` publishes charts on main pushes touching chart version files, separately from CI. `docker-branch.yaml` and `install-relased-helm.yaml` are manual publishing/install workflows.
- PR-target workflows label PRs, generate chart documentation, and comment on version changes. Copilot setup has its own scoped push/PR/manual triggers. None provides merge-group E2E isolation.

## Five queue builds share one E2E slot

All three E2E jobs declare the literal concurrency group `e2e`, with `cancel-in-progress: false`. That group spans runs and event types in this repository. A post-merge main run competes with the next merge-group run; the main run can repeat the full real-account suite immediately after a successful queue run of the same SHA.

`cancel-in-progress: false` protects the running job, not every pending job. No `queue` option is configured. GitHub's default permits one running and one pending request; a newer pending request replaces the previous pending request. It is not a durable FIFO backlog of all candidate jobs. A suite finishing one stage releases the slot and must acquire it again for its next stage, allowing other runs to interleave.

GitHub's [concurrency documentation](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency) now also describes `queue: max` for a larger pending backlog. That option is not present here; it would preserve serialization, not improve its throughput.

The readable GraphQL merge queue configuration was:

| Setting | Observed value |
| --- | --- |
| `maximumEntriesToBuild` | 5 |
| `maximumEntriesToMerge` | 5 |
| `minimumEntriesToMerge` | 1 |
| `minimumEntriesToMergeWaitTime` | 300 seconds |
| `checkResponseTimeout` | 3600 seconds |
| `mergeMethod` | SQUASH |
| `mergingStrategy` | ALLGREEN |

Maximum build concurrency and maximum merge size are different controls. These settings do not establish that five PRs are tested in a single build, or that every merge waits five minutes. The minimum is one entry; inspect actual groups before attributing delay to batching.

The visible organization ruleset, [Main/Master Protection](https://github.com/ngrok/ngrok-operator/rules/3737949), requires one approval and prevents deletion and non-fast-forward updates. It does not enumerate status checks or require a merge queue. Branch-protection REST and GraphQL reads returned permission errors. **The exact required-check list and legacy branch-protection requirements remain unverified.** A successful Actions workflow is not proof that every job is required. In particular, a required check emitted only on PR events would need a merge-group counterpart or a settings change.

To reproduce the settings inspection with suitable permissions:

```sh
gh api repos/ngrok/ngrok-operator/rules/branches/main
gh api repos/ngrok/ngrok-operator/branches/main/protection
gh api graphql -f query='{repository(owner:"ngrok",name:"ngrok-operator"){mergeQueue{configuration{checkResponseTimeout maximumEntriesToBuild maximumEntriesToMerge minimumEntriesToMerge minimumEntriesToMergeWaitTime mergeMethod mergingStrategy}}}}'
```

## Execution limits do not bound total queue latency

Job execution limits are 20 minutes for main E2E, 30 for multi-namespace, and 60 for uninstall. Build Images and helm have 15-minute limits; lint has 10. Several other jobs omit a limit and use GitHub's default (normally 360 minutes). Unit tests also pass Go's `-timeout 300s`, a test-binary limit rather than a whole-workflow limit. Chainsaw invocations set cleanup timeout to two minutes, and scenarios override step timeouts.

The three E2E execution budgets sum to 110 minutes before setup prerequisites or waiting. These are ceilings, not observed durations. Waiting for a concurrency slot can consume the queue's one-hour check-response window without consuming a running job's execution budget. Pending replacement can fail a candidate much earlier. Do not diagnose a queue removal as an E2E timeout without the run annotations and queue event evidence.

## The suffix isolates some public names, not a run

[test.mk](../../tools/make/test.mk) defines `CHAINSAW_NGROK_DOMAIN_SUFFIX`, not a domain-prefix variable. It defaults to `.ngrok.app`, or `-<CODESPACE_NAME>.ngrok.app` in Codespaces. A value such as `-ci-123-1.ngrok.app` makes a template's `lb-test` become `lb-test-ci-123-1.ngrok.app`. `CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES` replaces dots with dashes for Domain object names.

Make exports the suffix to the main, multi-namespace and uninstall invocations; only the first two also export the derived dashes variable. Current GitHub workflows do not assign a run-specific suffix. PR numbers alone would collide across reruns, main/queue events and suites. A run ID alone also repeats across attempts.

| Resource or operation | Current behavior and isolation gap |
| --- | --- |
| Public domains/endpoints | Domain-label and LoadBalancer templates consume the suffix; multi-namespace ingress templates do too. The upgrade-legacy scenario consumes it. This is partial support, not universal isolation. |
| Fixed main-suite hostnames | `internal-domains/ingress-mixed-domains.yaml` uses `app.example.com`; `finalizers/ingress.yaml` uses `foo.bar.com`. The first also asserts a fixed Domain name. Whether remote reservation succeeds is account-dependent; neither is made unique by the suffix. |
| Multi-namespace internal endpoints | AgentEndpoints use `aep-ns-a.internal` and `aep-ns-b.internal`, without the suffix. Separate clusters do not isolate account endpoint URLs. The unwatched fixtures should not be reconciled, but that is behavior under test. |
| Uninstall internal endpoints | Fixtures use fixed URLs such as `https://uninstall-test-cloud-ep.internal` and gateway/ingress variants. `.internal` avoids public Domain reservation, not account-level endpoint naming. |
| Bindings | Uninstall tests use `http://bound-test-svc.bound-target-ns` with Kubernetes binding. Registration names and binding selection must be audited across clusters. The composite action exports `E2E_BINDING_NAME=k8s/e2e-<run_id>`, but repository search finds no consumer, so it is not evidence of isolation. |
| API queries and deletion | The uninstall helper lists **all account endpoints**, follows pagination, and matches URL regexes. Existence/absence checks and `delete-matching` can observe or delete another run's resources. Cleanup uses `^[a-z]+://(uninstall-test-|bound-test-svc[.])`; upgrade cleanup separately matches `upgrade-legacy-`. |
| Kubernetes state | Hosted jobs have separate runners and kind clusters, so fixed local namespaces/releases normally do not cross job boundaries. Uninstall scenarios intentionally remove CRDs and finalizers cluster-wide and reuse fixed namespaces. They cannot safely be parallelized in one cluster. |
| Remaining account resources | Operators register with ngrok; tests also create domains, endpoints, IP policies and bindings. Remote IDs may be unique while list/assert/delete scope remains shared. API rate limits, endpoint/session/domain/operator quotas and backend capacity are still shared; their actual limits were not inspected. |

Sources: [main tests](../../tests/chainsaw), [multi-namespace tests](../../tests/chainsaw-multi-ns), [uninstall fixtures](../../tests/chainsaw-uninstall/_fixtures), and [deploy targets](../../tools/make/deploy.mk). A disabled custom TLS-domain case explicitly mentions reservation conflicts, so it does not provide active isolation coverage.

## Cleanup is best effort and can leave remote resources

The composite action runs `make e2e-clean` under `always()` after real E2E. It deletes the test namespace, bound endpoints, services and operator registration before Helm uninstall. The recipe is sequential without ignoring errors, so an early failure can prevent later cleanup. The multi-namespace job uses `always()` and ignores registration-deletion/Helm-uninstall errors. The uninstall job's final cleanup force-removes releases and namespaces but is not a complete account inventory cleanup.

Uninstall scenarios deliberately test Retain and Delete policies. Retain cases explicitly delete remote endpoints later; a failure before that point can leak resources. The fixture cleanup strips finalizers and removes CRDs, then sweeps fixed endpoint patterns from the account. [PR #975](https://github.com/ngrok/ngrok-operator/pull/975) added that endpoint sweep to recover from earlier leaks. The upgrade scenario also records IDs and has targeted failure cleanup for domains, IP policies, endpoints and registrations. None guarantees recovery after runner loss or hard cancellation. Normal deletion/finalizers should run while the operator is alive; deleting a cluster first bypasses that cleanup.

## Recent runs show slot contention and repeated work

The following is a small, selected sample of completed successful runs, not a percentile estimate. Elapsed time is workflow `createdAt` to `updatedAt`; job durations are `startedAt` to `completedAt`, including setup and post steps. Source: `gh run view <id> --json createdAt,updatedAt,event,headSha,jobs`. Earlier revisions in the sample may differ from the documented source snapshot.

| Run | Event | Workflow elapsed | E2E | Multi-namespace | Uninstall |
| --- | --- | --- | --- | --- | --- |
| [48863170448](https://github.com/ngrok/ngrok-operator/actions/runs/48863170448) | merge_group | 32m45s | 3m27s | 5m56s | 16m43s |
| [49327321695](https://github.com/ngrok/ngrok-operator/actions/runs/49327321695) | merge_group | 22m02s | 3m26s | 6m14s | 12m05s |
| [49382119266](https://github.com/ngrok/ngrok-operator/actions/runs/49382119266) | merge_group | 27m17s | 3m43s | 4m01s | 12m59s |
| [49407082675](https://github.com/ngrok/ngrok-operator/actions/runs/49407082675) | merge_group | 27m14s | 4m18s | 3m51s | 13m15s |
| [49412251472](https://github.com/ngrok/ngrok-operator/actions/runs/49412251472) | push | 26m58s | 5m20s | 2m46s | 12m26s |
| [49422960495](https://github.com/ngrok/ngrok-operator/actions/runs/49422960495) | merge_group | 34m09s | 3m20s | 3m16s | 12m39s |

Specific observations distinguish causes:

- Run 49422960495's E2E job was created at 23:54:49 and started at 00:03:01: **8m12s waiting**. The preceding run 49421005719 held the slot through uninstall completion at 00:02:59. Runner allocation also contributes to creation-to-start time, but this adjacent occupied slot supports concurrency contention here.
- In that successful run, unit tests took 6m23s including 1m53s Nix setup and 4m19s test execution. The multi-namespace test step itself took 11 seconds in run 49421005719; its job took 4m07s. Setup, deployment and post steps matter as well as test bodies.
- [Run 49429149235](https://github.com/ngrok/ngrok-operator/actions/runs/49429149235)'s E2E check annotation says: `Canceling since a higher priority waiting request for e2e exists`. This directly confirms pending-job replacement despite `cancel-in-progress: false`. It was not a 20-minute E2E execution timeout.
- Run 49407082675 and the following main-push run 49412251472 tested the same SHA, `8e7dfc32a1e18c779d792f60745d25acefb1cd94`, and both ran all E2E stages. Post-merge duplication consumes the shared slot.
- [Run 49421005719](https://github.com/ngrok/ngrok-operator/actions/runs/49421005719) failed in demo deployment because fetching Bitnami's chart index returned EOF. Its real E2E stages succeeded. This is an observed external-dependency failure, not an E2E timeout.

This inspection did not establish a specific one-hour queue timeout, a population flake rate, account quota exhaustion, or the exact required checks. Alex's timeout report remains plausible given the topology, but the confirmed cancellation above has a different immediate cause. No real-account resources were created or modified for this investigation.
