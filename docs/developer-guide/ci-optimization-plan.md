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

## 4. Decompose uninstall at scenario boundaries

Chainsaw v0.2.15 already supports test-level parallelism, and main/multi-namespace tests already use its concurrent default. The [parallelism and timing investigation](./ci.md#chainsaw-already-parallelizes-tests-but-uninstall-bypasses-that-scheduler) verifies the pinned binary and source. Uninstall's 11 separate Chainsaw invocations serialize in the Make shell loop; `--parallel N` cannot accelerate a single Test's sequential lifecycle steps. This is a separate optimization from allowing multiple PRs or workflow jobs to run concurrently.

### Keep each lifecycle experiment intact

Use the existing scenario Tests as the initial units of decomposition. They exercise different contracts, rather than eleven interchangeable copies:

| Scenarios | Work that can run independently in isolated environments | Ordering that must remain inside each Test |
| --- | --- | --- |
| Delete/Retain × bundled/separate CRDs (four Tests) | Each policy/installation-mode experiment can overlap the others after account isolation. | Install, register and capture IDs; create direct CloudEndpoint/AgentEndpoint plus Ingress/Gateway/HTTPRoute resources; establish readiness/finalizers and remote presence; uninstall; assert policy results. Separate-CRD cases must verify CRDs remain before explicitly uninstalling the CRD chart and verifying deletion. Retain cases must prove remote retention before deleting remote resources. |
| Binding Delete/Retain (two Tests) | Two independent binding lifecycles can overlap other scenarios on distinct clusters and account-scoped targets. | Create target namespace; install/register; create CloudEndpoint; wait for BoundEndpoint and Services; uninstall; assert binding/remote/CRD/registration policy; clean retained resources. A Ready CloudEndpoint alone does not replace service-propagation checks. |
| Multi-namespace and multi-ingressclass × Delete/Retain (four Tests) | Each two-operator experiment can run independently of other scenarios. | Install shared CRDs and both operators; create and verify both sides; uninstall A; prove A drained and B remains registered with its resources/finalizers/endpoints; only then uninstall B and finally the shared CRD chart. Uninstalling A and B together destroys the isolation assertion. |
| Legacy-finalizer upgrade (one Test) | The entire upgrade experiment can overlap other scenarios on a separate cluster/account scope. | Install published 0.25.0; create legacy objects/twins; establish finalizers and record remote IDs; upgrade; await sweep; compare IDs; delete legacy CRDs; verify remote survival/no drain; cleanup. Separate disconnected tests would lose the migration-history contract. |

Within one phase, independent creates/readiness checks for CloudEndpoint, AgentEndpoint, Ingress and Gateway can potentially overlap. Native `steps`/`try` lists remain sequential in this version; splitting them into separate Tests requires independently provisioned resources and cleanup and may duplicate expensive installation. Controllers already reconcile resources asynchronously after creation, so sequential readiness assertions do not necessarily sum their full wait times. Profile first. Avoid shell-backgrounded assertions that lose Chainsaw reporting, error propagation or cleanup guarantees. Test-level concurrency across complete scenarios offers the clearer first win.

Do **not** replace the loop with a whole-directory concurrent run on today's cluster. All Tests set `skipDelete: true`, reuse fixed namespaces/releases, and call startup cleanup that strips finalizers/deletes CRDs cluster-wide. Bundled uninstall and explicit CRD-chart uninstall also remove shared API types. A unique namespace alone cannot protect sibling scenarios. `spec.concurrent: false` or `--parallel 1` would retain safety but retain serialization, and neither locks separate Chainsaw processes or PR runs.

### Start with two balanced scenario shards, not eleven fresh runners

After ownership-safe account isolation, retain one serial lifecycle stream per disposable cluster and distribute the existing scenario Tests over two clusters. This permits test-scenario parallelism even while admitting only one merge candidate at a time. Preserve complete scenario coverage and report all shard results through the acceptance gate. Rebalance with more run data rather than hard-coding the order's first scenario as intrinsically slow.

As a concrete initial partition using run 49422960495's scenario wall times:

- Shard A: bindings-delete, multi-ingressclass-retain, multi-ns-delete, retain-bundled, retain-separate. Sum: 312.36 seconds.
- Shard B: bindings-retain, delete-bundled, delete-separate, multi-ingressclass-delete, multi-ns-retain, upgrade. Sum: 327.60 seconds.

The observed serial sum was 639.96 seconds. With unchanged scenario costs and no added contention, those balanced shards have a modeled scenario-stage critical path of 327.60 seconds, about 5m12s shorter. **This is not a predicted job duration.** Both shards will pay cold build/load and cluster/bootstrap costs; the current serial run amortizes some of them. Artifact transfer, account throttling and changed cleanup add more uncertainty. The second sample varied substantially (914.92 seconds serial), so collect repeated cold/warm results before committing to this partition or claiming a speedup.

Two runners are the simplest execution-isolation boundary. Multiple kind clusters on one larger runner are another option, but require explicit per-worker kubeconfig/context, `KIND_CLUSTER_NAME`, image-loading target, scratch files (the current `/tmp/ko-id-*` and upgrade ID files are fixed), and build outputs. Shared Docker tags/build directories must become immutable/read-only inputs rather than simultaneous writers. Named-cluster support in Chainsaw helps route Kubernetes operations and scripts; it does not fix Make's default kind target, filesystem races, broad account cleanup or binding selection. Do not equate multi-cluster support with automatic isolation.

For a native single-process alternative, provision an isolated cluster per concurrent scenario and assign Tests to named clusters, then run directory discovery with bounded `--parallel`. This requires more adaptation/provisioning than two serial shard workers and brings no intrinsic time advantage over equally sized workers. Parameterized `spec.scenarios` can reduce fixture duplication but still need distinct lifecycle environments; they are not a shortcut around CRD teardown. Never use the default concurrent directory run against a finite cluster pool without explicit ownership/admission control.

### Remove repeated setup before multiplying it

The two profiled runs spent about 105 and 302 seconds outside reported Test bodies, plus job-level setup. Every recursive `make e2e-uninstall` depends on `_helm_setup`; every scenario builds/loads the image. First prepare verified chart dependencies, the candidate native image and Gateway API manifests once per worker/candidate, then let each scenario install and destroy its own operators/CRDs as the test requires. Share immutable inputs, not installed state under test. A scenario that verifies bundled CRD ownership must still install that chart's CRDs, and the legacy upgrade must still install the published version before the candidate.

Keep the binding discovery wait but improve its observation: match the current run's exact endpoint/BoundEndpoint instead of any item, and use condition-based waits with deadlines and useful diagnostics. Evaluate shorter test-only polling only after measuring backend propagation and confirming that it preserves production behavior coverage. Do not lower production polling intervals or shorten deletion grace periods just to make tests green.

Main and multi-namespace suites are poor first sharding targets: their slowest Tests in the profiled run took 6.52 and 10.89 seconds while the jobs took minutes. Preserve their existing concurrent directory runs and focus on setup savings. Further splitting the main internal-domain Test would at best remove seconds and could lose the paired internal/public-domain assertion; its two explicit three-second waits are a candidate for condition-based assertions, not evidence that another runner is needed.

Before rollout, enable test/step/operation reports and collect repeated per-scenario cold/warm timings. Validate each shard standalone and both together, then inject failure/cancellation during A's uninstall while sibling scenarios remain live. Prove B remains registered before its cleanup in multi-operator Tests; prove Retain survival before deletion; prove no cluster/account/filesystem cross-mutation and no leaked owned resources. Compare complete scenario counts/results, cost, resource peaks and critical-path time. Roll back to one serial worker if isolation or flake criteria fail, retaining ownership-safe cleanup.

## 5. Increase merge throughput in controlled steps

Choose the rollout according to proven isolation, not the current setting of five build slots:

| Option | Benefit | Cost or risk |
| --- | --- | --- |
| Keep singleton; use a durable pending queue, or temporarily lower queue build concurrency | Avoids pending replacement while isolation work proceeds. GitHub currently documents `queue: max`; validate support and semantics before adopting. | No throughput increase. Main pushes still compete; lower build concurrency can reduce speculation. Raising the check-response timeout alone only tolerates longer waits. |
| Run two isolated candidate validations concurrently | First useful throughput experiment after the isolation gate passes. | Higher peak account/API load. A group name containing the run ID removes serialization but does **not** impose a two-run cap; use a real bounded scheduler/account pool or retain a suitable admission limit. Main pushes need the same limit. |
| Run the three suites concurrently in separate clusters | Shortens each candidate's critical path after cross-suite isolation is proven. | Multiplies peak account load by suite count as well as candidate count. Remove only ordering that exists to protect shared state; keep genuine prerequisites. Do not run uninstall scenarios concurrently in one cluster. |
| Shard uninstall scenarios across independent clusters | Attacks the longest stage. | More cluster setup, builds and account load; isolation identity must include shard/scenario. Balance shards from measured timings and retain all required scenario results. Start with a small number of shards. |
| Replace duplicate full main E2E with a smaller smoke check and scheduled full validation | Recovers account capacity currently spent repeating queue validation. | Loses a second full post-merge signal. First verify the merged SHA matches the validated candidate, including squash behavior, and handle bypass/direct pushes. If that cannot be guaranteed, keep full validation for unmatched commits. Never skip based only on branch name. |
| Tune batching and speculative build count | Can amortize work across compatible PRs and reduce redundant invalidated builds. | Maximum merge size is not a promise of one build per batch. Larger groups delay feedback and amplify rebuilds after failures. Keep ALLGREEN initially; trial small batches and compare actual group composition and invalidation rates. |

After isolation, measure the two-shard uninstall trial within a single admitted candidate first, then separately trial two concurrent full candidate validations. Keep the product of candidate count, suite count and shard count within measured runner/account capacity; do not multiply all three at once. Measure account usage, flakes, resource leaks, queue p95 and cost over comparable workloads. Increase the five-entry build setting only if it helps rather than creating speculative work that outstrips account capacity.

Define a stable required acceptance check for PR and merge-group events if the administrator's required-check audit supports it. It must wait for every selected job, require success for selected tests, accept only intentional path-based skips, and fail on failure, cancellation, missing output or unexpected skips. `always()` by itself must not turn a failed dependency into a green gate. Test docs-only and mixed groups and ensure external required contexts exist on merge-group SHAs before changing protection. Keep old checks required until the new gate reports correctly, then make the settings transition with an administrator.

## Roll back concurrency without restoring unsafe cleanup

Stop increasing concurrency on any cross-run mutation, false assertion, orphan-resource growth, throttling, quota error or higher flake rate. Drain active remote-resource jobs safely and restore the repository-wide lock/admission limit; keep run-specific identities and ownership-safe cleanup. Do not roll back to broad regex sweeps while isolated runs may still be alive.

Retain the full pre-merge suite while evaluating performance. Timeout increases, dropped required tests, `HEADGREEN`, or PR-only validation are coverage/reliability decisions, not default performance optimizations. Review them separately if measurements show they are necessary.

The next decision is to authorize a separate implementation effort: first baseline/required-check access and ownership-safe isolation, then measured build/setup improvements, then a two-candidate concurrency trial. This draft does not authorize any of those changes.
