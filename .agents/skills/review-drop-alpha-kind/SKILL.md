---
name: review-drop-alpha-kind
description: >
  Reviews and tests a PR that removes a kind's v1alpha1 support for 1.0. It
  runs tools/v1review to compare the branch with the 0.24 controller (across
  file moves) and attributes every remaining difference to a commit. It groups
  the findings as migration leftovers, this PR, keepers and other kinds'
  leftovers, reviews the diff against main, and runs the checks and tests.
  Use when asked to review or test a drop-alpha / v1-only / K8SOP-359..364
  branch or PR, or to check "how close is this to 0.24".
---

# Review a drop-alpha PR

A drop-alpha PR should restore the kind's 0.24 controller, renamed to the v1
kind, and keep what landed since. See the `drop-alpha-kind` skill. Two diffs
answer two questions.

| Diff | Question | Report tab |
|---|---|---|
| branch vs 0.24 | Did it really go back to the 0.24 shape? What is left, and why? | **vs 0.24** |
| branch vs main | Is the change correct and complete? | **vs main** (the GitHub diff, labelled) |

The HTML report has both tabs. In **vs main** every changed line is labelled
as removing the kind's migration code, restoring 0.24, a rename, gofmt, or
flagged ("need a look"). Expected hunks are folded, so the flagged lines are
the review surface. Files are grouped (kind-owned, shared, deleted, API,
Helm, docs, tests, generated).

GitHub can't do the second one. Files moved folders (Domain and IPPolicy
moved from `internal/controller/ingress` to `internal/controller/ngrok`, and
conditions moved into `internal/<kind>`), and the kind renamed its types.

## 0. Before anything else

```sh
git fetch origin
git merge-tree --write-tree --name-only origin/main origin/<branch>   # exit 0, or it lists conflicts
```

If the branch conflicts with main or sits well behind it, ask for a rebase
(or do it, on the user's own branch) before generating reports. A stale base
makes both tabs misleading. Main's newer work shows up as keepers "lost" on
the branch, and the vs main diff includes reverts of it.

Then start the slow checks so they run while you read. In a worktree on the
branch, run `make test` in the background (several minutes). If the branch
is pushed with a PR, CI runs the same suite (`gh pr checks <n> --watch`,
`gh run view <id> --log-failed`).

## 1. Run the report

Find the PR's base. Commits after `-base` count as "this PR". For a branch
stacked on another branch, use the parent of the PR's first commit.

```sh
BASE=origin/main   # or <first PR commit>^ when stacked
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base $BASE -head origin/<branch> -o local/<kind>-review.html -json local/<kind>-review.json
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base origin/main -head origin/main -json local/<kind>-main.json
open local/<kind>-review.html
```

The HTML is for the user. Read the JSON yourself. It holds, for vs 0.24, the
per-bucket counts, the "by commit" table, each file's R, P and unattributed
lines with their line numbers and commits, and the declarations only on one
side. For vs main it holds every flagged line per file with its category and
a `needsLook` count (docs and generated files are 0, they are read rather
than counted). It also lists `legacyNamesInV1API`, the lines in
`api/ngrok/v1` that still name the alpha kind. The `main` JSON is the
"before" picture for comparing keepers.

Buckets, per changed line:

| Tag | Meaning | What to do |
|---|---|---|
| R | blames to this kind's migration commit | Should be gone, unless it is a bundled fix |
| P | blames to this PR | Should be a keeper port or a build fix |
| O | other work since 0.24 | Keepers. Confirm they survived |
| X | another kind's migration commit | That kind's cleanup removes it. Ignore here |
| M | 0.24 code, moved within or across files | Ignore |

## 2. Triage, grouped

Present findings in this order, and label every item with its group and the
commit (PR number) it comes from.

**A. Leftover dual-kind code (R).** Start from the `R` entries in each file's
`onlyOnBranch` and the R count per file. For each
item, decide:
- *scaffolding to remove*: twin/pair types, `Resource`/`Pair`/`FromV1`
  wrappers and any other internal struct or interface around the v1 type
  (the target is plain `*ngrokv1.<Kind>` everywhere), `sync`/`reconcileInternal`/`writeStatus` style helpers, legacy
  lookups, marker blocks, alpha-ref fallbacks.
- *bundled fix to keep*: read the migration PR description
  (`gh pr view <n>`) and the hunk. Example: #875's HTTPRoute TrafficPolicy
  store feed and its guards. Say why it is a keeper.

R in test files matters less. Report the count and the notable helpers, not
every line.

**B. New in this PR (P).** For each "only on the branch" declaration and each
P hunk in code, decide which it is.
- *keeper port*: name the O commit whose intent it carries (#887 wildcard,
  #934 reservation race, and so on).
- *build fix*: adapting to an API that changed since 0.24.
- *new abstraction*: a helper 0.24 didn't have and no keeper needs. Flag it.
  Renamed leftovers show up here too. Jack's Domain branch had `pushSpec`
  and `updateStatusForWildcardCoverage`, both #923-style helpers rewritten
  under a new commit.

**C. Keepers (O).** Compare the O rows of `commits` in the review JSON with
the `main` JSON. A keeper commit that has lines on main but none (or far
fewer) on the branch may have been lost when the file was restored. Check each
drop with `git show <sha>` and confirm the behaviour still exists. Keepers
known per kind are in the `drop-alpha-kind` skill's inventory step.

**D. 0.24 code removed.** "Only in 0.24" declarations and big `−` runs
attributed to this PR mean 0.24 behaviour the branch dropped. Each one needs
a reason (replaced by a keeper, or moved to a shared package).

**E. Other kinds (X).** Mention the total only. Flag it if the PR *added* X
lines, which would mean it touched another kind's twin code.

## 3. Review the diff against main

Go through `vsMain.files` with `needsLook > 0`, then skim the docs. Kind-owned
files were reviewed through vs 0.24, so skim them here. Spend time on shared
code and Helm.

- Each removed marker block should be exactly the alpha half, with nothing
  the v1 path still needs.
- A removed watch, seed or scheme entry for the alpha kind should have its v1
  counterpart next to it.
- Helm roles must keep get, list, watch and patch on the legacy kind in the
  api-manager role, where the finalizer sweeper runs. Agent and
  bindings-forwarder rules can go.

## 4. Checks

Run these and report pass or fail with output.

```sh
git grep -n 'LEGACY-<kind>-kind' origin/<branch>                 # only items the passivity doc schedules for 1.1
git grep -nE '<alpha names>' origin/<branch> -- ':!internal/legacy' ':!api' ':!docs' ':!*CHANGELOG*'  # empty
git grep -n '+kubebuilder:rbac' origin/<branch> -- internal/controller   # none for this kind
git grep -n 'resource-policy' origin/<branch> -- api/ngrok/v1/<kind>_types.go 'helm/ngrok-crds/templates/ngrok.com_<plural>.yaml'  # empty
```

Alpha names per kind are `NgrokTrafficPolic|ngroktrafficpolic`
(TrafficPolicy), `ingressv1alpha1\.Domain|domains\.ingress\.k8s` (Domain),
`ingressv1alpha1\.IPPolicy|ippolicies\.ingress\.k8s` (IPPolicy), and
`ngrokv1alpha1\.<Kind>|<plural>\.ngrok\.k8s` (KubernetesOperator,
AgentEndpoint, CloudEndpoint). Don't grep the bare group names. Other kinds
still share them until their own cleanup. Also grep `api/ngrok/v1` doc
comments for the alpha kind name. They become `kubectl explain` text and the
`:!api` exclusion hides them.

`legacyNamesInV1API` in the JSON covers the `api/ngrok/v1` doc comments.
Each hit is either fixed or deliberate (migration history).

**Trace every user-facing rejection.** For each place the PR now rejects the
alpha kind or group (ref validation, translators, webhooks), read the caller
and write down what the user gets: a status condition, an event, a skipped
path, a dropped filter. Flag anything that fails open, meaning the resource
keeps serving with less policy than the user asked for. The TrafficPolicy
cleanup found one this way. A rejected HTTPRoute ExtensionRef filter is logged
and skipped, and the route serves without the policy.

Check the 1.0 upgrade guide has a short entry for the kind:

```sh
git show origin/<branch>:docs/upgrading-to-1.0.md | grep -n <Kind>
```

In a worktree on the branch (`make test` should already be running from
step 0):

```sh
make generate manifests manifest-bundle helm-update-snapshots && git status --short   # clean
make lint
make go-fix && git status --short   # clean
```

Ask before running e2e (`make e2e-tests` needs a kind cluster and an ngrok
account). Suggest it when the PR changes reconcile behaviour beyond the restore.

## 5. Annotate the report

Write what you found into a notes file and rebuild the HTML, so the user
reads your explanation next to the lines it is about.

```yaml
# local/<kind>-notes.yaml
synopsis: |
  Two or three short paragraphs. What the PR does, how close it is to 0.24,
  and what is left and why.

  Where to look
  - the few spots that need a human decision, each with file and function
files:
  internal/controller/ngrok/<kind>_controller.go:
    summary: |
      How this file differs from 0.24, in terms of functions and behaviour.
    lines:
      - new: 196            # branch line number as shown in the report (old: for a − line)
        match: pushSpec     # text the line must contain, guards against stale numbers
        note: |
          Why this line differs and whether it should stay.
```

Add a `main:` section with the same shape (`synopsis`, `files`) for the vs
main tab. Its line numbers are those of the diff against main. Take line
numbers from the JSON (`old` for a removed line, `new` for an added one). Notes support
paragraphs, `- ` lists, `**bold**`, `` `code` `` and `#123`
(linked to the PR).

```sh
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base $BASE -head origin/<branch> -notes local/<kind>-notes.yaml \
  -o local/<kind>-review.html -json local/<kind>-review.json
open local/<kind>-review.html
```

Annotate sparingly. In vs 0.24, write a summary for each code file with R or
P lines. In vs main, write the synopsis as a reading guide (where to look,
what is expected but flagged) and note only lines with a decision behind
them.
Add line notes only where the diff is hard to read on its own: a behaviour
change from 0.24, a keeper ported into a new shape, a leftover you recommend
keeping. A note that no longer matches its line shows at the top of the file,
so rerun after the branch changes and fix the numbers.

## 6. Report

Lead with the verdict: how close to 0.24, and what blocks merging. It should
match the synopsis in the notes file. Then give
groups A to E as short labelled lists with file:line and the commit for each
item, then the checks. Keep findings precise. Separate a bug in the PR, a
regression the review introduced, and a pre-existing issue. Offer the HTML
report path. Don't post to GitHub unless asked.
