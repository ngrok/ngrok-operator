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

The tool is `tools/v1review`. Each kind has a config in
`tools/v1review/kinds/<kind>.yaml` with the 0.24 baseline (`2f557153`, the
0.24 cut on main), the migration commits, file renames and identifier rewrites.

## Kinds

| Kind | Ticket | Config | Migration commits | 0.24 controller path |
|---|---|---|---|---|
| TrafficPolicy | K8SOP-362 | trafficpolicy.yaml | #875 | `internal/controller/ngrok/ngroktrafficpolicy_controller.go` |
| Domain | K8SOP-360 | domain.yaml | #923 | `internal/controller/ingress/domain_controller.go` |
| IPPolicy | K8SOP-361 | ippolicy.yaml | #892 #913 #915 #916 | `internal/controller/ingress/ippolicy_controller.go` |
| KubernetesOperator | K8SOP-359 | kubernetesoperator.yaml | #921 | same path |
| AgentEndpoint | K8SOP-363 | agentendpoint.yaml | #929 | same path |
| CloudEndpoint | K8SOP-364 | cloudendpoint.yaml | #930 | same path |

Conditions files moved into the kind package for Domain, IPPolicy and
CloudEndpoint (`internal/<kind>/conditions.go`). IPPolicy's #915 ("kind-agnostic
interface") is migration scaffolding and counts as a migration commit.

## Rules

- Work in a git worktree. Never switch branches in the main checkout.
- Branch off a fresh `origin/main`, and rebase onto it again before every
  report and before pushing. A stale base makes the review attribute main's
  newer work to the wrong place (a keeper looks lost when the branch is only
  behind).
- Use the plain API types. Controllers and kind packages take and return
  `*ngrokv1.<Kind>` directly. Remove the internal structs and interfaces that
  wrap them (`Resource`, `Pair`, `FromV1`, the kind-agnostic syncer/diff
  interfaces in `internal/ippolicy` and `internal/cloudendpoint`). A helper in
  a kind package may stay only as a plain function over the v1 type that a
  keeper needs.
- 1.0 does not accept the alpha kinds anywhere except the legacy sweeper
  (`internal/legacy`). A ref that names an alpha kind or group is rejected, not
  aliased.
- What goes at 1.0 and what waits for 1.1 differs per kind. Read the kind's
  section in `docs/developer-guide/passivity-shims.md` (its "R2 — 1.0" and
  "CRD removal (1.1)" items). TrafficPolicy keeps its alpha Go types and
  crd-access roles until 1.1. KubernetesOperator deletes its alpha Go types at
  1.0. The legacy CRDs themselves stay in the chart until 1.1 for every kind.
- Don't extract helpers. Keepers go inside the 0.24 functions they belong to
  (`create`, `update`, `delete`, `updateStatus`). Add a function only when a
  keeper truly needs one and 0.24 has no place for it, and say why in the
  commit. A helper the migration introduced (`pushSpec`,
  `updateStatusForWildcardCoverage` on the Domain branch) must not come back
  under a new name.
- Keep the sweeper's RBAC. `internal/legacy` runs in api-manager and needs
  get, list, watch and patch on every legacy kind until 1.1. When removing a
  kind's legacy rules, keep (or add) that rule in the api-manager role. Rules
  in the agent and bindings-forwarder roles can go, since those don't run the
  sweeper. For Domain and KubernetesOperator this can mean moving a rule from
  those roles to api-manager rather than deleting it.
- Ask the user before dropping anything that looks like a fix, even if it
  blames to a migration commit.

## Steps

Make one commit per step so the review can follow each one.

### 0. Inventory

```sh
git fetch origin
git rebase origin/main      # on an existing branch
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base origin/main -head origin/main -o local/<kind>-main.md
go run ./tools/v1review restore -n -config tools/v1review/kinds/<kind>.yaml
```

The first report is the starting distance from 0.24. Its "By commit" table
lists every commit behind the current difference. R is this kind's migration,
O is other post-0.24 work, X is another kind's migration. `restore -n` lists the
files it will write, the files the migration commits added, and the commits
that touched the kind's files since 0.24, labelled **re-apply** or skip.

Write a keeper list from the O rows and the re-apply lines. For each keeper,
note whether it touched the old path (it predates the migration, so it can
apply mechanically) or the new path (it was written against the hybrid
controller and has to be ported by hand). Read every R commit's description
for bundled fixes and add those too. Show the list to the user before step 2.
Ask about anything ambiguous.

If the config is missing or wrong, fix it first. The 0.24 tree is
`git ls-tree -r 2f557153`. Migration commits are the ones that blame to the
kind's `LEGACY-<kind>-kind` markers
(`git grep -n LEGACY-<kind>-kind origin/main` then `git blame`).

### 1. Restore 0.24 (mechanical)

```sh
go run ./tools/v1review restore -config tools/v1review/kinds/<kind>.yaml
```

This writes each kind-owned 0.24 file to its current path. It applies the
config's rewrites (alpha types to `ngrokv1`, `NgrokTrafficPolicy` to
`TrafficPolicy`, ngrok-api-go v7 to v9), sets the package clause and drops
duplicate imports. Commit the result untouched, even though it does not build.
Message: `Restore the 0.24 <Kind> controller, renamed to ngrok.com/v1`. The
reviewer checks this commit by running `restore` themselves and diffing.

### 2. Re-apply keepers

Go oldest first.

- **Pre-migration keepers** (touched the old path). Remap the path and apply:
  ```sh
  git format-patch -1 --stdout <sha> -- <old path> \
    | sed 's#<old path>#<new path>#g' | git apply -3
  ```
- **Post-migration keepers** (touched the new, hybrid file). Read
  `git show <sha>` and port the intent onto the 0.24 shape. Don't copy the
  hybrid code around it.
- **Fixes bundled in a migration commit.** Port them the same way.
- **Mechanical repo-wide changes** (go version bumps, `new(expr)` cleanups,
  renamed helpers) only need to make the code build and match its neighbours.

Then make it build. Shared code changed under the restored files: the flags
package, `internal/store`, the ngrokapi clientset, test helpers in
`internal/testutils`. Prefer adapting a call site to inventing a helper.
New helpers that 0.24 did not have show up as P in review and need a reason.

One commit per keeper when that is practical (`Re-apply #887 wildcard domains`).
Otherwise make one commit that lists the keepers.

### 3. Remove the dual-kind code

- Delete files the migration commits added that only served the twin
  (`restore` lists them). Examples are `resource_legacy.go`, `*_twin_test.go`,
  `*_migration_test.go`, `resource.go` wrappers, `syncer.go`/`diff.go`
  interfaces and `lookup.go` adapters. Keep a file only if it holds a keeper,
  and then rewrite it over the plain v1 type.
- Sweep shared files for the kind's markers. Delete `BEGIN`/`END` blocks and
  marked lines (see `docs/developer-guide/passivity-shims.md`):
  ```sh
  git grep -n 'LEGACY-<kind>-kind'
  ```
- Remove the kind's registration as a pair in `cmd/` and the driver, and
  restore the 0.24 single-kind wiring with v1 types.
- Reject alpha refs. Wherever a spec can name a kind or group (TrafficPolicy
  refs, for example), the alpha name must fail validation or be ignored with a
  condition. It must not resolve. Read the caller to see what the user gets.
  A rejection that is logged and skipped can fail open (HTTPRoute ExtensionRef
  filters keep serving the route without the policy). Tell the user when it
  does.

### 4. CRD and RBAC cleanup

- Remove the keep annotation marker, and the `LEGACY-<kind>-kind` comment
  above it, from `api/ngrok/v1/<kind>_types.go`:
  ```
  // +kubebuilder:metadata:annotations="helm.sh/resource-policy=keep"
  ```
  The tool's diffs skip `api/`, so this one is easy to miss. The report's
  "Legacy names left in api/ngrok/v1" list catches it, along with field docs
  that still name the alpha kind and become `kubectl explain` text.
  Then run `make manifests` so `helm/ngrok-crds/templates/ngrok.com_<plural>.yaml`
  drops `helm.sh/resource-policy: keep`. Add a line for the kind to
  `helm/ngrok-crds/CHANGELOG.md` only if the release skill will not pick it up.
- Strip every `// +kubebuilder:rbac` marker from the kind's controller files.
  0.24 had none and nothing generates RBAC from them. RBAC is hand-managed in
  the Helm chart (`specs/rbac/`). Check the chart already grants what the v1
  controller needs (`git grep -n '<plural>' helm/ngrok-operator/templates`),
  and that the sweeper rule above survives.

### 5. Upgrade guide

Add a short entry to `docs/upgrading-to-1.0.md` in the same PR (its
maintainer comment asks for that). Usually one or two sentences are enough:
1.0 no longer reconciles the alpha kind, so migrate on 0.25 first, with a
link to the kind's section of the 0.25 guide. Say more only for a behaviour
change users must act on, such as rejected references. The guide is reviewed
as a whole before the tag is cut, so don't polish it here.

### 6. Generate, lint, test

```sh
make generate manifests manifest-bundle helm-update-snapshots
make lint
make go-fix        # must leave a clean diff
make test          # several minutes: start it in the background, keep working
```

Alternatively push the branch and let CI run the suite
(`gh pr checks --watch`, then `gh run view <id> --log-failed` for failures).

Use envtest suites for controller behaviour. The restored 0.24 tests are the
baseline. Add tests for keepers only where 0.24 lacked them. Don't test
reconcilers against a fake client.

### 7. Review

Hand off to the `review-drop-alpha-kind` skill. The target state is no R lines
in code files except keepers the user agreed to. Every P line should be either
a keeper port or a build fix. No O row present on main should disappear
without a reason.

## Done when

- `git grep -n 'LEGACY-<kind>-kind'` lists only what the passivity doc
  schedules for 1.1.
- No wrapper types remain. `git grep -nE 'type (Resource|Pair)\b' internal/<kind>`
  is empty and nothing calls `FromV1`.
- `git grep -nE '<alpha type>|<alpha group>' -- ':!internal/legacy' ':!api'`
  is empty. Examples are `NgrokTrafficPolicy`, `ngrok.k8s.ngrok.com` for that
  kind, and `ingressv1alpha1.Domain`.
- The controller's shape matches 0.24 (`git show 2f557153:<0.24 path>`): the
  same `BaseController` use (TrafficPolicy never had one) and the same
  function set, give or take keepers. The review report's "only on the branch"
  and "only in 0.24" declaration lists show this directly.
- No `+kubebuilder:rbac` markers remain in the kind's controller files, and no
  keep annotation remains on its CRD.
- The api-manager role still grants get, list, watch and patch on the legacy
  kind for the sweeper.
- `docs/upgrading-to-1.0.md` has the kind's entry.
- No function exists on the branch that neither 0.24 nor a keeper explains
  (the review's "only on the branch" list, P items).
- The branch is rebased on current `origin/main`.
- `make lint`, `make go-fix` (clean) and `make test` pass.
- The review report was shown to the user with every R and P group explained.
