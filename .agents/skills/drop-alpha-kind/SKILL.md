---
name: drop-alpha-kind
description: >
  Removes a kind's v1alpha1 support for 1.0 by restoring its controller to the
  0.24 shape (BaseController, no dual-kind wrapper types or pair reconcilers),
  renamed to the ngrok.com/v1 kind, then re-applying the features and fixes
  that landed since 0.24. Use when asked to drop alpha support for
  TrafficPolicy, Domain, IPPolicy, KubernetesOperator, AgentEndpoint or
  CloudEndpoint, to "go back to the 0.24 controller", or to work a
  K8SOP-359..364 ticket. Pair with the review-drop-alpha-kind skill.
---

# Drop a kind's v1alpha1 support (1.0)

0.25 served each kind as an alpha/v1 twin. The migration PRs did more than add
a second kind. They moved controllers off `BaseController`, added wrapper types
(`Resource`, `Pair`, `FromV1`), `sync`/`reconcileInternal`/`writeStatus`
helpers and `LEGACY-<kind>-kind` markers. Stripping the alpha half out of main
leaves that hybrid shape behind. So the 0.24 controller is the starting point,
not main.

The target is **the 0.24 file, renamed to the v1 kind, plus every keeper since
0.24**. Keepers are post-0.24 features and fixes (Domain wildcard support, the
reservation race fix, the flags rewrite, CloudEndpoint shim removal). They
also include deliberate fixes bundled into a migration commit, such as #875's
HTTPRoute TrafficPolicy store feed. A migration commit is provenance, not a
verdict.

The tool is `tools/v1review` (see its README). Each kind has a config in
`tools/v1review/kinds/<kind>.yaml` with the 0.24 baseline (`2f557153`, the
0.24 cut on main), the migration commits, file renames, identifier rewrites
for the restore, kind-scoped rewrites for shared files, and the kind's alpha
names.

## 1.0 policy (all kinds)

These decisions win over `docs/developer-guide/passivity-shims.md`, the
`LEGACY-*` comments in the code and `specs/crd-group-migration.md` wherever
they disagree. When the kind's section of the passivity doc says otherwise,
fix that section in the same PR, briefly.

- **Controllers stop reading the alpha kind.** The only code that reads alpha
  objects at 1.0 is the finalizer sweeper (`internal/legacy`, api-manager).
- **No late ID adoption.** Users migrate on 0.25 before upgrading, so no new
  alpha objects appear and no v1 object waits for an alpha ID. Don't add code
  that reads a legacy object's `status.id`, even where the spec or passivity
  doc asks for it.
- **The alpha Go types stay until 1.1**, with their scheme registration and
  generated legacy CRD. Delete only accessors and helpers that served the
  wrapper interfaces. (This overrides the passivity doc for
  KubernetesOperator, Domain and IPPolicy.)
- **`PROJECT` entry and lint exclusion go in the cleanup PR.** Remove the
  kind's alpha `PROJECT` entry and its `.golangci.yml` SA1019 exclusion.
  Nothing in the build reads `PROJECT`, and once the controllers stop using
  the alpha type the exclusion has nothing left to suppress. Fix any other
  exclusion comment that pointed at the removed one.
- **Leftover alpha objects go inert.** The sweeper strips their ngrok
  finalizers, nothing reconciles or deletes them, and they disappear when 1.1
  removes the CRDs. That includes alpha objects the operator generated
  (AgentEndpoint, CloudEndpoint). Nothing to add for them.
- **Drain drops its legacy entries at 1.0.** With the finalizers swept and the
  v1 object owning the remote resource, deleting the alpha copy at uninstall
  does nothing, so the drainer needs no access to legacy kinds.
- **RBAC.** The api-manager role keeps one rule on the legacy kind for the
  sweeper, with `get`, `list`, `watch` and `patch`. (The sweeper's `Get` reads
  the cache, so `get` isn't strictly needed. Every kind keeps it anyway, for
  consistency.) It needs no `/finalizers` or `/status` rule: the sweeper
  patches `metadata.finalizers` on the object itself. Tag that rule
  `# LEGACY-<kind>-kind: drop with the legacy CRD in 1.1.` Legacy
  rules in the agent, bindings-forwarder and cleanup-hook roles go. The
  crd-access editor and viewer roles keep their legacy rules until 1.1.
- **Plain API types.** Controllers and kind packages take and return
  `*ngrokv1.<Kind>`. Remove the internal structs and interfaces that wrap them
  (`internal/domain/resource.go`, `Pair`, `FromV1`, the syncer/diff
  interfaces in `internal/ippolicy` and `internal/cloudendpoint`). A kind
  package keeps only plain functions over the v1 type that a keeper needs.
- **Reject alpha refs.** Where a spec names a kind or group (TrafficPolicy
  refs), an alpha name is rejected, not aliased.
- Remove the `helm.sh/resource-policy=keep` marker from the v1 CRD and every
  `+kubebuilder:rbac` marker from the kind's controller files.

## Order

Do the kinds in this order, merging each before the next one's restore. A
restore renames 0.24's references to other kinds into v1 ones, which is right
only once those kinds are done. Otherwise their legacy watches have to be
carried back by hand (`restore` lists them).

| # | Kind | Ticket | Config | Migration commits | 0.24 controller path |
|---|---|---|---|---|---|
| 1 | TrafficPolicy | K8SOP-362 | trafficpolicy.yaml | #875 | `internal/controller/ngrok/ngroktrafficpolicy_controller.go` |
| 2 | KubernetesOperator | K8SOP-359 | kubernetesoperator.yaml | #921 | same path |
| 3 | Domain | K8SOP-360 | domain.yaml | #923 | `internal/controller/ingress/domain_controller.go` |
| 4 | IPPolicy | K8SOP-361 | ippolicy.yaml | #892 #913 #915 #916 | `internal/controller/ingress/ippolicy_controller.go` |
| 5 | AgentEndpoint | K8SOP-363 | agentendpoint.yaml | #929 | same path |
| 6 | CloudEndpoint | K8SOP-364 | cloudendpoint.yaml | #930 | same path |

KubernetesOperator touches no other kind and can go any time. The endpoint
kinds go last because their controllers watch Domains and TrafficPolicies.
CloudEndpoint goes after AgentEndpoint because #930 built on #929's code. The
kinds share the Helm roles, `internal/drain/drain.go`, `cmd/api-manager.go`
and the upgrade guide, so rebase after each merge.

## Per kind

**TrafficPolicy.** Done on `alex/k8sop-362-trafficpolicy-v1-only`. Refs naming
`NgrokTrafficPolicy` or `ngrok.k8s.ngrok.com` are rejected. A rejected
HTTPRoute ExtensionRef filter is skipped and the route serves without it.

**KubernetesOperator.** #921 kept `BaseController`, so the controller only
loses its LEGACY blocks and `APIReader`. Most of the work is elsewhere:
`internal/kubernetesoperator/lookup.go` goes (callers use a plain v1 Get), the
cleanup hook drops its legacy step, and seven Helm files lose legacy rules. The
legacy KubernetesOperator lives in the release namespace, so the sweeper
depends on api-manager's legacy cache entry: keep it, keyed by a
`metav1.PartialObjectMetadata` with the legacy GVK. Without it the sweeper
either never sees the object (with a watch namespace) or lists cluster-wide
and fails to sync. Its sweeper RBAC rule lives in the release-namespace Role.

**Domain.** Conditions stay in `internal/domain/conditions.go`, where #923 put
them: `internal/domain/manager.go` reads the Ready condition, and the ngrok
controllers import `internal/domain`, so moving them beside the controller is
an import cycle. Export the names the controller calls (`ConditionReady`,
`UpdateConditions`, `IsReady`, as on main). `internal/domain` loses its
wrappers and keeps `manager.go` and the conditions. The Domain envtest
now runs in the ngrok suite, which needs a namespace-scoped manager for the
Domain reconciler (CloudEndpoint specs create Domains by hand). Keepers: #878,
#886, #887 (wildcard, including `updateStatusForWildcardCoverage`), #889,
#934, plus fixes bundled in #923: adopting a reservation pushes the spec right
away, a failed spec push records the reservation as the API returned it, and a
deleting `.internal` Domain stops after dropping its finalizer. Prefer putting
them inside the 0.24 `create`/`update`/`Reconcile`; keeping `pushSpec` is
acceptable when the PR says why. The mock's
`Description`/`Metadata` echo in `nmockapi/domain_client.go` is a #923 fix
too. Main dropped 0.24's `TestBuildResolvesTo*`; they test controller functions,
so they come back in a controller-package test file. Accessors on the v1
type (`GetResolvesTo`, `GetMetadataAPIString`) that keep 0.24 text compiling
are acceptable; the config rewrites the calls to fields if you'd rather not.

**IPPolicy.** Conditions go back beside the controller and `internal/ippolicy`
goes. Bundled in #915: status is written when the remote create or update
fails. #917 (drain v1 IPPolicies) and #918 are keepers. No refs to reject.

**AgentEndpoint.** About 60% of #929 is outside the controller: the Service
controller wrapper, managerdriver legacy list and delete, `pkg/agent`'s
`EndpointSpec` (goes back to the plain v1 spec), drain ordering. Bundled
fixes to keep: the orphaned-tunnel close on other replicas
(`agent_endpoint_replicas_test.go` tests it), the Service controller skipping
non-delete reconciles while draining, the 100ms drain poll, the managerdriver
AlreadyExists skip, the Service subresource create on a copy, and the warning
dedupe in both managers. `serviceOwnerUID` and the always-run cleanup are used
by CloudEndpoint's legacy code too, so they stay until CloudEndpoint's
cleanup. Restored `BaseController` reconcilers need `SetupWithManager` before
a test calls `Reconcile`.

**CloudEndpoint.** Conditions go back beside the controller and
`internal/cloudendpoint` goes, except #930's `MetadataEqual` (compare
metadata JSON by value), which stays as a plain function used by the 0.24
`endpointNeedsUpdate`. Keepers: #886 `NilIfEmpty`, #887, #920, the
managerdriver AlreadyExists skip, the mock's pooled-URL behaviour, the drain
entry for v1 CloudEndpoints. Remove `serviceOwnerUID` and the always-run
cleanup if AgentEndpoint's cleanup has merged and nothing else uses them.
The `api/ngrok/v1` accessors that served the `Resource` interface go.

## Rules

- Work in a git worktree. Never switch branches in the main checkout.
- Branch off a fresh `origin/main`, and rebase onto it again before every
  report and before pushing.
- Don't extract helpers. Keepers go inside the 0.24 functions they belong to
  (`create`, `update`, `delete`, `updateStatus`). Add a function only when a
  keeper truly needs one and 0.24 has no place for it, and say why in the
  commit. Prefer not to keep a helper the migration introduced (Domain's
  `pushSpec`); if one stays, say why in the PR. Keepers' own functions are fine
  (`updateStatusForWildcardCoverage` is #887's).
- Before reverting a migration hunk in a shared file, check whether a later
  kind's migration built on it (`git log -L<start>,<end>:<file>`, or blame).
  A marker that names two kinds (`LEGACY-agentendpoint-kind,
  LEGACY-cloudendpoint-kind`) loses only this kind's half.
- Ask the user before dropping anything that looks like a fix, even if it
  blames to a migration commit.
- Use bash for shell loops (zsh does not split `$FILES`). Don't put `.go`
  files in `local/`; `make lint` typechecks them.

## Steps

Make one commit per step so the review can follow each one.

### 0. Inventory

```sh
git fetch origin && git rebase origin/main      # on an existing branch
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base origin/main -head origin/main -json local/<kind>-main.json
go run ./tools/v1review restore -n -config tools/v1review/kinds/<kind>.yaml
go run ./tools/v1review revert-shared -n -config tools/v1review/kinds/<kind>.yaml
git grep -nE '<alphaNames from the config>' -- ':!api' ':!internal/legacy'
```

The baseline JSON is the starting distance from 0.24. `restore -n` lists the
files it will write, the migration-added files to delete, other kinds' marker
lines in the files it will overwrite, and the commits since 0.24 that touched
the kind's files (**re-apply**, or skip). A re-apply line is a candidate: a
commit whose hunk only touched twin code ports to nothing (#965 for every
kind). `revert-shared -n` lists the shared Go files the migration changed. The
grep finds 0.24 code outside both lists that still uses the alpha kind (drain
tests, other packages' tests).

Write a keeper list: the re-apply commits, the kind's notes above, and fixes
bundled in each migration commit (`git show <sha>` prints the PR description,
which lists them). Show it to the user before step 2.

If the config looks wrong, fix it first and say why in the commit. Every
non-`api/`, non-`helm/` 0.24 file of the kind (`git ls-tree -r --name-only
2f557153 | grep -i <kind>`) should be in `owned` or `renames`.

### 1. Restore 0.24 (mechanical)

```sh
go run ./tools/v1review restore -config tools/v1review/kinds/<kind>.yaml
```

This writes each kind-owned 0.24 file, tests included, to its current path
with the config's rewrites, the destination package clause and duplicate
imports dropped. Commit the result untouched, even though it does not build.
Message: `Restore the 0.24 <Kind> controller, renamed to ngrok.com/v1`. The
reviewer reruns `restore` and diffs against this commit.

### 2. Re-apply keepers

Go oldest first (by commit date).

- **Commits that touched the restored files**:
  ```sh
  go run ./tools/v1review patch -config tools/v1review/kinds/<kind>.yaml -apply <sha>...
  ```
  It rewrites each commit's diff the way `restore` rewrote the files (paths,
  names, package clause) and applies it file by file. Hunks that don't apply
  go to `<file>.rej`; port those by hand and delete the `.rej`. Commits
  written against the hybrid controller (after the migration) usually reject
  and need porting: read `git show <sha>` and carry the intent onto the 0.24
  shape, not the hybrid code around it.
- **go-fix keepers** (#878's modernizers): `make go-fix` redoes them.
- **Fixes bundled in a migration commit**: port them the same way.

One commit per keeper when practical (`Re-apply #887 wildcard domains`).

### 3. Remove the dual-kind code and make it build

The restored files won't build until the wrappers are gone, so this step ends
with a build.

- Delete the files `restore` listed as migration-added, unless they hold a
  keeper (then rewrite the keeper over the plain v1 type).
- Revert the migration in shared files:
  ```sh
  go run ./tools/v1review revert-shared -config tools/v1review/kinds/<kind>.yaml
  ```
  It reverse-applies the migration commits to each shared Go file, renames
  only this kind's alpha identifiers, adds the `ngrokv1` import, and reports
  conflicts, changed `AddToScheme` lines (a revert puts back the alpha scheme
  registration; tests then fail with "no kind is registered") and lost marker
  lines of other kinds. Read every file's diff. A revert also undoes fixes the
  migration bundled there; put those back. Run goimports, then
  `git grep -n 'LEGACY-<kind>-kind'` for what is left (Helm, YAML, comments).
- Remove the kind's pair registration in `cmd/` and restore 0.24's
  single-kind wiring with v1 types.
- Fix the alpha-name grep hits from step 0.
- Reject alpha refs where the kind is referenced. Read the caller to see what
  the user gets, and tell the user when a rejection fails open.
- `go build ./... && go vet ./...`

### 4. CRD and RBAC cleanup

- Remove the keep marker, and any comment above it, from
  `api/ngrok/v1/<kind>_types.go`. Fix doc comments there that name the alpha
  kind or group (they are `kubectl explain` text; the report's legacy-names
  list finds them). Run `make manifests`.
- Update the deprecation warning on the alpha type
  (`+kubebuilder:deprecatedversion:warning=`) where it promises something 1.0
  no longer does (IPPolicy's says the policy keeps its ID).
- Strip `+kubebuilder:rbac` markers from the kind's controller files.
- Helm roles per the policy above. Check the v1 rules cover what the
  controller needs (`git grep -n '<plural>' helm/ngrok-operator/templates`).

### 5. Docs

- Add a short entry to `docs/upgrading-to-1.0.md` (append at the end). Usually
  one or two sentences: 1.0 no longer reconciles the alpha kind, migrate on
  0.25 first, link to the 0.25 guide. Say more only for something users must
  act on, such as rejected refs. Check each claim against the code. The guide
  is reviewed as a whole before the tag cut, so don't polish it.
- Fix the kind's section of `docs/developer-guide/passivity-shims.md` where
  it contradicts the policy above. A line or two each. Don't rewrite the doc.

### 6. Generate, lint, test

```sh
make generate manifests manifest-bundle helm-update-snapshots
make lint          # "parallel golangci-lint is running" means another run holds the lock; retry
make go-fix        # must leave a clean diff
make test > local/make-test.log 2>&1; echo EXIT=$? >> local/make-test.log   # in the background; poll for EXIT=
```

Targeted runs while iterating: `go test ./internal/controller/ngrok/... -args
-ginkgo.focus=<Kind>` (add `-v` to see how many specs ran). `cmd` tests need
`make _helm_setup` first in a fresh worktree. Or push and let CI run the suite
(`gh pr checks --watch`, `gh run view <id> --log-failed`).

Use envtest for controller behaviour. The restored 0.24 tests are the
baseline. Add tests for keepers only where 0.24 lacked them. Don't test
reconcilers against a fake client.

### 7. Review

Hand off to the `review-drop-alpha-kind` skill. The target is no R lines in
code except keepers the user agreed to, every P line a keeper port or a build
fix, and every keeper fully present in the review's keeper table.

### 8. Explain the deletions on the PR

The 0.25 code was heavily commented to explain the dual-kind logic, and the
cleanup deletes those comments with the code. Once the PR is open, post one
GitHub review (event `COMMENT`) with a comment on each non-obvious deletion so
a reviewer can see why it is safe. Ask the user before posting.

- One comment per removed function or block, on the deleted side
  (`"side": "LEFT"`, old line number), saying what it did for the twin and
  why 1.0 doesn't need it. Name the 0.24 code or keeper that covers what's
  left.
- A comment on the added side (`"side": "RIGHT"`) for restored 0.24 behaviour
  that differs from main, for each rejection (what the user sees, fail open
  or closed), and for rules kept until 1.1 on purpose (the sweeper RBAC).
- One line for each deleted test: what it covered, deleted with what.
- Write in the user's voice, without colons or semicolons in the prose.

```sh
gh api -X POST repos/ngrok/ngrok-operator/pulls/<n>/reviews --input review.json
# {"event":"COMMENT","body":"...","comments":[{"path":"...","line":67,"side":"LEFT","body":"..."}]}
```

Line numbers are the base file's for LEFT and the branch file's for RIGHT. A
large review can return HTTP 502 and still post. List the PR's comments
before retrying. PRs #970 (TrafficPolicy) and #971 (CloudEndpoint) are
examples.

## Done when

- `git grep -n 'LEGACY-<kind>-kind'` lists only 1.1 items: the alpha Go types,
  the api-manager sweeper rule, the crd-access roles, docs.
- No wrapper types remain, and nothing calls `FromV1`.
- The alpha-name grep outside `api/`, `internal/legacy` and the expected hits
  the review skill lists is empty.
- The controller's shape matches 0.24: the same `BaseController` use and the
  same function set, give or take keepers.
- No `+kubebuilder:rbac` markers in the kind's controller files, no keep
  annotation on its CRD.
- The api-manager role grants `get`, `list`, `watch` and `patch` on the legacy
  kind, with the 1.1 tag, and nothing else on it.
- The kind's alpha `PROJECT` entry and SA1019 exclusion are gone.
- `docs/upgrading-to-1.0.md` has the kind's entry.
- The branch is rebased on current `origin/main`.
- `make lint`, `make go-fix` (clean) and `make test` pass.
- The review report was shown to the user with every R and P group explained.
- The PR has review comments explaining the non-obvious deletions.
