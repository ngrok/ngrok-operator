# Plan: faster CI and concurrent merges

Make remote resources and cleanup run-scoped before increasing E2E concurrency. In parallel, reduce repeated build/setup work and decide which post-merge tests justify consuming the same account capacity again.

This is a proposal only. The [current-state investigation](./ci.md) contains source paths, settings, run links and limitations as of 2026-12-15. No CI implementation or GitHub settings change is included. Changes below require separate review, and settings/account changes need an authorized administrator.

## The measured opportunity is broader than long test bodies

The sampled successful runs lasted 22m02s to 34m09s; uninstall jobs occupied 12m05s to 16m43s. One candidate waited 8m12s to start E2E, and another lost its pending E2E request to the shared concurrency group. Five queue build slots feed one E2E slot. Main pushes also repeat real-account validation, including one verified identical-SHA pair.

For a concrete, conditional model, run 49422960495 occupied E2E for 200 + 196 + 759 = 1155 seconds (19m15s). At those service times, a saturated singleton has an upper bound of 3600 ÷ 1155 ≈ 3.1 full validations per hour, before scheduling gaps and retries. If each merge also incurs an identical post-merge validation, the bound is about 1.6 merges per hour. These are illustrative capacity calculations, not measured sustained throughput; durations vary and job stages interleave.

Running those three suites concurrently on independent, isolated clusters would reduce their combined critical path from 19m15s to at least 12m39s, a theoretical 6m36s saving before prerequisites, scheduling, resource contention or artifact transfer. It would consume roughly the same runner work at higher peak account load. Reducing uninstall time and duplicate work matters even after removing serialization.

## 1. Establish the acceptance contract and a baseline

Before changing required checks or the job graph:

- Have an administrator export main's branch protection, required check names and app IDs, queue requirement, bypass rules, and any organization policies. The investigation could read queue configuration and organization rules, but not branch protection. Preserve the existing protection until a replacement is proven.
- Collect at least a week of PR, merge-group and main runs, including failures, cancellations and reruns. Record run ID, attempt, event, SHA, group base/head, job creation/start/completion, step duration, changed-path outputs, result, and cancellation annotation. Separate concurrency wait from execution and runner availability; use queue entry/removal timestamps for enqueue-to-merge latency.
- Report p50/p95 latency, E2E slot utilization, validations per merged PR, queue invalidations, timeout and pending-replacement counts, cost, and cleanup failures. Do not derive percentiles from the selected successful sample in the investigation.
- Record account limits and current usage for domains, endpoints, sessions, operators, bindings, and API requests. Measure API throttling under load. Read-only account inventory must not become an unscoped deletion mechanism.

Proposed acceptance criteria: preserve full pre-merge real-account coverage for relevant changes; zero cross-run deletion or assertion contamination; no lost pending required checks; no increase in flakes or leaked resources; lower p95 enqueue-to-merge latency at equal workload. Choose numeric latency/cost targets after baseline collection rather than promising a speculative percentage now.

## 2. Fix ownership before releasing the singleton

Keep the global E2E lock while implementing and validating isolation. Owners: `.github/workflows/ci.yaml`, `.github/actions/build-and-test/action.yaml`, `tools/make/test.mk`, deploy targets, and all three invoked Chainsaw suites.

Use one bounded, DNS-safe identity containing run ID, run attempt and suite; include shard/scenario when those can overlap. For example, `ci-<run_id>-<attempt>-<suite>`. A PR number is useful metadata, not sufficient uniqueness. Merge groups and main pushes may have no PR number. Retries and manual reruns must receive different identities. Bound the longest rendered DNS label, hostname, Kubernetes name and binding name, accounting for fixed test prefixes; use a short hash if necessary.

Extend the existing suffix contract for public-domain templates, for example `-<identity>.ngrok.app`, after verifying the CI account can reserve those names. Also thread the identity into:

- Every fixed public hostname and its assertions, including `app.example.com` and `foo.bar.com`, or move truly local-only behavior to envtest while preserving real-account coverage where required.
- Every account-visible internal endpoint URL and all traffic-policy references, ingress/Gateway hostnames and API assertions. Keep `.internal` semantics while making its names run-specific.
- Kubernetes-binding endpoint/service names and their consumers. Verify registration/binding selection uses an actual supported selector or identity; the unused `E2E_BINDING_NAME` export provides no guarantee.
- Retain/Delete and legacy-upgrade scenarios, including shell snippets, generated fixtures, ID inventories, catch handlers, and cleanup helpers. Unique creation without unique observation and deletion is insufficient.

Replace broad endpoint regex cleanup with an inventory of resources owned by the current identity, preferably recorded remote IDs plus ownership metadata. If URL matching remains necessary, escape regex metacharacters and anchor the complete run identity. Existence/absence assertions must fail on API/list errors rather than treating failed listing as absence. Names and labels alone are not proof that a resource belongs to this run.

Preserve normal finalizer deletion while controllers are alive. Have final cleanup attempt all owned resources even if one deletion fails; report incomplete cleanup and retain a non-secret ownership inventory for recovery. Retain-policy tests need explicit remote deletion after their assertions. A later TTL janitor can recover resources after hard cancellation, but must check ownership, age and active-run status and must never sweep generic test prefixes from a live shared account. A janitor is a separate shared-state change requiring approval.

Validation before changing concurrency:

1. Render fixtures for two identities and two attempts. Compare all account-visible URLs, binding targets and deletion/query selectors. Assert disjoint ownership sets; audit the fixtures that must remain identical within one scenario.
2. Run two copies concurrently on separate disposable clusters, initially in dedicated test accounts if available. Keep one run's resources alive while the other executes every startup/Retain/failure cleanup path. Assert the surviving run's recorded IDs remain present and unchanged and both runs' assertions refer only to their own IDs.
3. Inject failure after creation, during Retain tests, during cleanup, and during legacy upgrade. Cancel one run and rerun with a new attempt. Verify recovery removes only the abandoned run's resources. Check DNS-length boundaries and malformed/empty identity handling.
4. Compare owned-resource inventories before and after, allowing documented backend propagation delays. Exercise pagination and API-error cases in cleanup, and audit logs for 429s and quota failures.

Do not perform those real-account writes as part of this documentation task. The future implementation must arrange isolated accounts or coordinate the shared CI account safely. Prefixes do not partition account quotas. Separate credentials for the same account do not partition account resources either.

## 3. Improve ordinary CI without weakening the merge gate

These changes can be reviewed independently of remote-resource isolation:

| Proposal and owner | Evidence and expected benefit | Tradeoff and validation |
| --- | --- | --- |
| Cache Go modules and compiled packages in Nix setup/build jobs | Nix store caching exists, but the workflows have no explicit Go module/build cache. Unit-test execution took 4m19s in one run. | Benchmark cold/warm runs. Key by OS/arch, pinned Go/Nix toolchain and dependency inputs; preserve source-sensitive Go build invalidation. Restrict cache writers and keep secrets/untrusted artifacts out. Nix caching does not automatically prove Go caches persist. |
| Build the tested native image once per candidate and reuse it across demo/E2E jobs | The composite explicitly runs `docker-build`, then `deploy_for_e2e` depends on phony `docker-build` again. Other jobs build independently; each uninstall scenario also has setup costs. | Remove the within-job duplicate first. Benchmark image artifact save/upload/download/load versus rebuild. Key artifacts by exact candidate SHA, toolchain and platform; never reuse a different PR head or mutable latest image. Keep arm64/multi-arch validation on a reviewed path. |
| Reduce Nix/bootstrap overhead for tiny checks | One run spent 1m53s setting up Nix before tests; several jobs repeat setup. | Measure cache hits and post-cache upload time. Consider grouping small deterministic checks on one runner only when saved startup exceeds lost parallelism and failure visibility remains clear. Retain pinned tools. |
| Decouple expensive builds/E2E setup from completion of every basic-test job | `Build Images`, demo and E2E wait for the whole reusable basic workflow. | Starting preparation earlier shortens the critical path but spends runner minutes on doomed candidates. Keep acceptance dependent on every required result; benchmark the cost/latency balance. Do not let secrets reach untrusted PR code through PR-target workflows. |
| Make Helm dependency setup reproducible and reusable | Run 49421005719 failed fetching Bitnami's index with EOF; chart setup repeatedly runs repo/dependency setup. | Cache locked dependencies or avoid unnecessary network refresh while preserving Chart.lock verification. Use bounded retries only for transient fetch failures; never retry assertions to hide regressions. |
| Make changed-path selection explicit and test it | Actions-only changes do not select real E2E; docs skip most PR work but not main demo deployment. | Cover docs, workflow/action, Go, chart, CRD, Make, Nix, tests and mixed merge groups with a trigger/filter contract test. Ensure workflow changes exercise the jobs they modify. Do not add workflow-level path skips that leave required checks permanently pending. |
| Cancel obsolete PR-only checks | No workflow-wide supersession policy currently cancels stale PR work. | Scope cancellation to the same PR's non-secret validation. Do not broadly cancel merge groups or remote-resource jobs until cancellation cleanup is proven. Runner savings are unmeasured. |

Keep controller behavior in envtest, pure branching in unit tests, and real ngrok/cluster behavior in Chainsaw. Profile uninstall scenarios before moving coverage: lifecycle hooks, CRD deletion, Retain semantics and published-chart upgrades need real clusters. Separate scenario duration from repeated build, Helm download and deployment time. Preserve independent scenario state even when reusing immutable image/dependency artifacts.

## 4. Increase merge throughput in controlled steps

Choose the rollout according to proven isolation, not the current setting of five build slots:

| Option | Benefit | Cost or risk |
| --- | --- | --- |
| Keep singleton; use a durable pending queue, or temporarily lower queue build concurrency | Avoids pending replacement while isolation work proceeds. GitHub currently documents `queue: max`; validate support and semantics before adopting. | No throughput increase. Main pushes still compete; lower build concurrency can reduce speculation. Raising the check-response timeout alone only tolerates longer waits. |
| Run two isolated candidate validations concurrently | First useful throughput experiment after the isolation gate passes. | Higher peak account/API load. A group name containing the run ID removes serialization but does **not** impose a two-run cap; use a real bounded scheduler/account pool or retain a suitable admission limit. Main pushes need the same limit. |
| Run the three suites concurrently in separate clusters | Shortens each candidate's critical path after cross-suite isolation is proven. | Multiplies peak account load by suite count as well as candidate count. Remove only ordering that exists to protect shared state; keep genuine prerequisites. Do not run uninstall scenarios concurrently in one cluster. |
| Shard uninstall scenarios across independent clusters | Attacks the longest stage. | More cluster setup, builds and account load; isolation identity must include shard/scenario. Balance shards from measured timings and retain all required scenario results. Start with a small number of shards. |
| Replace duplicate full main E2E with a smaller smoke check and scheduled full validation | Recovers account capacity currently spent repeating queue validation. | Loses a second full post-merge signal. First verify the merged SHA matches the validated candidate, including squash behavior, and handle bypass/direct pushes. If that cannot be guaranteed, keep full validation for unmatched commits. Never skip based only on branch name. |
| Tune batching and speculative build count | Can amortize work across compatible PRs and reduce redundant invalidated builds. | Maximum merge size is not a promise of one build per batch. Larger groups delay feedback and amplify rebuilds after failures. Keep ALLGREEN initially; trial small batches and compare actual group composition and invalidation rates. |

After isolation, begin with two concurrent full validations and the current serial suite layout. Measure account usage, flakes, resource leaks, queue p95 and cost over comparable workloads. Then trial parallel suites or uninstall sharding, one variable at a time. Increase the five-entry build setting only if it helps rather than creating speculative work that outstrips account capacity.

Define a stable required acceptance check for PR and merge-group events if the administrator's required-check audit supports it. It must wait for every selected job, require success for selected tests, accept only intentional path-based skips, and fail on failure, cancellation, missing output or unexpected skips. `always()` by itself must not turn a failed dependency into a green gate. Test docs-only and mixed groups and ensure external required contexts exist on merge-group SHAs before changing protection. Keep old checks required until the new gate reports correctly, then make the settings transition with an administrator.

## Roll back concurrency without restoring unsafe cleanup

Stop increasing concurrency on any cross-run mutation, false assertion, orphan-resource growth, throttling, quota error or higher flake rate. Drain active remote-resource jobs safely and restore the repository-wide lock/admission limit; keep run-specific identities and ownership-safe cleanup. Do not roll back to broad regex sweeps while isolated runs may still be alive.

Retain the full pre-merge suite while evaluating performance. Timeout increases, dropped required tests, `HEADGREEN`, or PR-only validation are coverage/reliability decisions, not default performance optimizations. Review them separately if measurements show they are necessary.

The next decision is to authorize a separate implementation effort: first baseline/required-check access and ownership-safe isolation, then measured build/setup improvements, then a two-candidate concurrency trial. This draft does not authorize any of those changes.
