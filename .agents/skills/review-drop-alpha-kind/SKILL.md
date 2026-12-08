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

| Diff | Question | Tool |
|---|---|---|
| branch vs main | Is the change correct and complete? | GitHub, `git diff origin/main...HEAD` |
| branch vs 0.24 | Did it really go back to the 0.24 shape? What is left, and why? | `tools/v1review baseline` |

GitHub can't do the second one. Files moved folders (Domain and IPPolicy
moved from `internal/controller/ingress` to `internal/controller/ngrok`, and
conditions moved into `internal/<kind>`), and the kind renamed its types.

## 1. Run the report

Find the PR's base. Commits after `-base` count as "this PR". For a branch
stacked on another branch (the sweeper, say), use the parent of the PR's first
commit.

```sh
git fetch origin
BASE=origin/main   # or <first PR commit>^ when stacked
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base $BASE -head origin/<branch> -o local/<kind>-review.html
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base $BASE -head origin/<branch> -o local/<kind>-review.md
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base origin/main -head origin/main -o local/<kind>-main.md
open local/<kind>-review.html
```

The HTML is for the user. It has collapsible files with tests collapsed,
colour per bucket and the commit on each line. Read the Markdown yourself. The
`main` report is the "before" picture for comparing keepers.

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

**A. Leftover dual-kind code (R).** Start from "Declarations the migration
commit added that are still on the branch" and the R count per file. For each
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

**C. Keepers (O).** Compare the "By commit" O rows of the review report with
the `main` report. A keeper commit that has lines on main but none (or far
fewer) on the branch may have been lost when the file was restored. Check each
drop with `git show <sha>` and confirm the behaviour still exists. Keepers
known per kind are in the `drop-alpha-kind` skill's inventory step.

**D. 0.24 code removed.** "Only in 0.24" declarations and big `−` runs
attributed to this PR mean 0.24 behaviour the branch dropped. Each one needs
a reason (replaced by a keeper, or moved to a shared package).

**E. Other kinds (X).** Mention the total only. Flag it if the PR *added* X
lines, which would mean it touched another kind's twin code.

## 3. Review the diff against main

```sh
git diff --stat origin/main...origin/<branch>
```

Group the files. Use the same labels when you post review notes.

1. kind-owned files restored from 0.24 (controller, conditions, kind package)
2. shared files swept for `LEGACY-<kind>-kind` (driver, store, translators, cmd)
3. deleted migration files (`*_legacy.go`, twin and migration tests)
4. API and CRD (`api/ngrok/v1/<kind>_types.go`, `helm/ngrok-crds/templates`)
5. generated (deepcopy, manifest-bundle, helm snapshots)
6. docs (`docs/upgrading-to-1.0.md`) and tests

Group 1 was reviewed through the baseline report, so skim it here. Spend time
on group 2. Each removed marker block should be exactly the alpha half, with
nothing the v1 path still needs.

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

Check the branch still merges into main, and that user-facing breaks are in
the 1.0 upgrade guide:

```sh
git merge-tree --write-tree --name-only origin/main origin/<branch>   # exit 0, or list conflicts
git show origin/<branch>:docs/upgrading-to-1.0.md | grep -n <Kind>
```

In a worktree on the branch:

```sh
make generate manifests manifest-bundle helm-update-snapshots && git status --short   # clean
make lint
make go-fix && git status --short   # clean
make test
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

Notes support paragraphs, `- ` lists, `` `code` `` and `#123` (linked to the PR).

```sh
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base $BASE -head origin/<branch> -notes local/<kind>-notes.yaml -o local/<kind>-review.html
open local/<kind>-review.html
```

Annotate sparingly. Write a summary for each code file with R or P lines.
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
