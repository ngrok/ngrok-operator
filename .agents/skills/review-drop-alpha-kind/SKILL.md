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
kind, and keep what landed since. Read the `drop-alpha-kind` skill first: its
**1.0 policy** and **Per kind** sections are what the PR is reviewed against,
and they win over `docs/developer-guide/passivity-shims.md` where the two
disagree.

Two diffs answer two questions.

| Diff | Question | Report tab |
|---|---|---|
| branch vs 0.24 | Did it really go back to the 0.24 shape? What is left, and why? | **vs 0.24** |
| branch vs main | Is the change correct and complete? | **vs main** (the GitHub diff, labelled) |

Below, `<ref>` is `origin/<branch>`, or the local branch when it isn't pushed.

## 0. Before anything else

```sh
git fetch origin
git merge-tree --write-tree --name-only origin/main <ref>   # exit 0, or it lists conflicts
git log --oneline <ref>..origin/main | wc -l                 # how far behind
```

A branch stacked on commits that later merged squashed (the sweeper, #965)
always shows conflicts here. Check the PR's own commits instead:
`git rebase --onto origin/main <parent of first PR commit>` in a scratch
worktree.

If the branch conflicts with main or sits well behind it, ask for a rebase
(or do it, on the user's own branch) before generating reports. A stale base
makes keepers look lost and puts reverts of main's newer work in the diff.

Then start the tests in a worktree on the branch, in the background:

```sh
git worktree add --detach ../ngrok-operator-review-<kind> <ref>
cd ../ngrok-operator-review-<kind>
make test > local/make-test.log 2>&1; echo EXIT=$? >> local/make-test.log   # background; poll for EXIT=
```

`make test` regenerates files, so run step 4's generate and go-fix checks
after it finishes. If the PR is pushed, CI runs the same suite
(`gh pr checks <n> --watch`, `gh run view <id> --log-failed`).

## 1. Run the report

`-base` is the PR's base: commits after it count as this PR. For a branch
stacked on another branch, use the parent of the PR's first commit.

```sh
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base origin/main -head <ref> -o local/<kind>-review.html -json local/<kind>-review.json
```

It prints one line of counts (R, P, O, X, M, vs-main lines that need a look,
keeper lines missing) and the files written. Give the user the HTML path;
read the JSON yourself.

Also check two things the report takes on trust:

- **The config.** `git diff origin/main <ref> -- tools/v1review/kinds/<kind>.yaml`.
  Each change needs a reason; a weaker config makes the report look better.
  Skip this and the restore check for branches made without the tool.
- **The restore commit.** Rerun it and diff:
  ```sh
  git worktree add --detach /tmp/restore-check <restore commit>^
  (cd /tmp/restore-check && go run ./tools/v1review restore -config tools/v1review/kinds/<kind>.yaml >/dev/null && git diff --stat <restore commit>)   # empty
  git worktree remove --force /tmp/restore-check
  ```

### JSON

| Key | What |
|---|---|
| `counts` | lines per bucket, every bucket present |
| `needsLook` | vs-main flagged code lines, total |
| `commits[]` | `tag`, `sha`, `pr`, `subject`, `lines`, `code` (non-test) |
| `keepers[]` | per commit since 0.24: `onBase` lines the PR base has, `onHead` the branch still has, `missing` samples |
| `legacyNamesInV1API[]` | `api/ngrok/v1` lines naming this kind's alpha version |
| `unplacedNotes[]` | notes that matched no line |
| `vs024[]` | per file: `counts`, `perCommit`, `onlyOnBranch`, `onlyIn024`, `bodyChanged` (tag-prefixed names), and `lines` (R, P, ? only) with `old`/`new`, `tag`, `how`, `sha`, `pr` |
| `vsMain.files[]` | `category`, `status`, `needsLook`, `deletedDecls`, and `lines` (flagged only) |

Every list is present, empty when there is nothing.

Buckets, per changed line:

| Tag | Meaning | What to do |
|---|---|---|
| R | this kind's migration commit | Should be gone, unless it is a bundled fix or a v1 type change (map metadata) |
| P | this PR | Should be a keeper port or a build fix |
| O | other work since 0.24 | Keepers. The keeper table says whether they survived |
| X | another kind's migration commit | That kind's cleanup removes it |
| M | 0.24 code, moved | Ignore |

On a `−` line the tag is the commit that changed or removed the 0.24 line. A
line's `how` says why it got its commit when plain blame didn't decide it:
`port` (the branch line re-applies that commit), `main` (the PR base has the
line, credited to whoever wrote it there), `copy` (blame followed a copy, so
it is credited to the file's own commit, such as #930's copy of #929 code),
`replaced` (a 0.24 line this PR replaced).

## 2. Triage, grouped

Present findings in this order, and label every item with its group and the
commit (PR number) it comes from.

**A. Leftover dual-kind code (R).** Start from R entries in `onlyOnBranch` and
the R lines per file. For each item, decide:
- *scaffolding to remove*: wrapper types and interfaces around the v1 type,
  `sync`/`reconcileInternal`/`writeStatus` helpers, legacy lookups, marker
  blocks, alpha-ref fallbacks, alpha reads (late adoption included).
- *bundled fix to keep*: the migration commit's description lists them
  (`git show <sha>`). Say why it is a keeper.
- *v1 type change*: lines the 0.24 text can't express (map metadata). Keep.

R in test files matters less. Report the count and notable helpers.

**B. New in this PR (P).** For each "only on the branch" declaration and each
P hunk in code, decide which it is.
- *keeper port*: name the commit whose intent it carries. Ports that match the
  commit's text are already tagged `port`, so P is what was rewritten.
- *build fix*: adapting to an API that changed since 0.24.
- *carried-over shim*: another kind's marker block brought back after the
  restore. Fine while that kind still serves its alpha version.
- *new abstraction*: a helper 0.24 didn't have and no keeper needs. Flag it.
  A kept migration helper (Domain's `pushSpec`) is acceptable when the PR
  says why; flag it only if it doesn't.

**C. Keepers (O).** Read `keepers`. A commit with `onHead < onBase` lost lines
on the branch; check each `missing` line. Expected losses: marker comments,
code the policy removes, twin-only hunks, and lines a port rewrote (an
accessor call that became a field). Anything else is a lost keeper. On a
stacked base, commits of the parent branch show up here too.

**D. 0.24 code removed.** "Only in 0.24" declarations and big `−` runs
attributed to this PR need a reason (replaced by a keeper, moved). So does
every entry in `vsMain` `deletedDecls`: a fix that lived only in a deleted
file goes with it (CloudEndpoint's `MetadataEqual` lived in `diff.go`).

**E. Other kinds (X).** Mention the total. Flag X lines this PR added.

## 3. Review the diff against main

Go through `vsMain.files` with `needsLook > 0`, then skim the docs. Spend time
on shared code and Helm. Check against the migration skill's policy:

- Each removed marker block is exactly this kind's half. A two-kind marker
  keeps the other kind's half.
- A removed watch, seed or scheme entry for the alpha kind has its v1
  counterpart next to it. The alpha scheme registration itself stays (the Go
  types stay until 1.1).
- The alpha Go types and legacy CRD template are still there. The kind's
  `PROJECT` entry and `.golangci.yml` SA1019 exclusion are gone, and no other
  exclusion comment points at the removed one.
- Drain has no legacy entry for the kind. Nothing reads a legacy object's ID.
- Helm: api-manager keeps one rule on the legacy kind with `get`, `list`,
  `watch`, `patch` and the 1.1 tag, and no `/finalizers` or `/status` rule. Agent, bindings-forwarder and cleanup-hook legacy rules are gone.
  crd-access editor and viewer legacy rules stay.

## 4. Checks

Run these and report pass or fail with output.

```sh
git grep -n 'LEGACY-<kind>-kind' <ref> -- ':!docs' ':!specs' ':!tools/v1review' ':!.agents'
git grep -nE '<alphaNames from the config>' <ref> -- ':!internal/legacy' ':!api' ':!docs' ':!specs' \
  ':!*CHANGELOG*' ':!helm/ngrok-crds' ':!manifest-bundle.yaml' ':!tests/chainsaw-uninstall' \
  ':!tools/v1review' ':!.agents' ':!.github'
git grep -n '+kubebuilder:rbac' <ref> -- $(owned files from the config)
git grep -n 'resource-policy' <ref> -- api/ngrok/v1/<kind>_types.go 'helm/ngrok-crds/templates/ngrok.com_<plural>.yaml'
```

Expected results: the marker grep lists only the 1.1 items (alpha Go types,
the api-manager sweeper rule, crd-access roles). The alpha-name grep is
empty; check anything it lists. The last two are empty.

`legacyNamesInV1API` covers `api/ngrok/v1` doc comments, which become
`kubectl explain` text. Each hit is fixed or deliberate (migration history).
Read the alpha type's `+kubebuilder:deprecatedversion:warning` too: users
see it on 1.0, and it must not promise what 1.0 no longer does.

**Trace every user-facing rejection.** For each place the PR now rejects the
alpha kind or group (ref validation, translators, webhooks), read the caller
and write down what the user gets: a status condition, an event, a skipped
path, a dropped filter. Flag anything that fails open. A rejected HTTPRoute
ExtensionRef filter is logged and skipped, and the route serves without the
policy. Write N/A for kinds nothing references by kind (KubernetesOperator,
AgentEndpoint, IPPolicy, Domain).

**Upgrade guide.** Read the whole legacy section of
`docs/upgrading-to-1.0.md`, not just the new entry. Check its claims against
the code, and that older text doesn't contradict the PR (late adoption, for
example).

After `make test` finishes, in the review worktree:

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
      - new: 196            # branch line number (old: for a − line)
        match: pushSpec     # text the line must contain, guards against stale numbers
        note: |
          Why this line differs and whether it should stay.
main:
  synopsis: |
    A reading guide for the vs main tab.
  files: {}
```

A finding about a line the PR didn't change (a marker it should have removed)
goes in the file's `summary`; line notes attach only to changed lines and
their context. `new` is always the branch file's line number, in both tabs. `old` is the 0.24
line in vs 0.24 and the base line in vs main. Take them from the JSON. Notes
support paragraphs, `- ` lists, `**bold**`, `` `code` `` and `#123` (linked).

```sh
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -base origin/main -head <ref> -notes local/<kind>-notes.yaml \
  -o local/<kind>-review.html -json local/<kind>-review.json
```

The run prints every note that did not attach (and `unplacedNotes` lists
them). Fix those before handing over.

Annotate sparingly. In vs 0.24, write a summary for each code file with R or
P lines. In vs main, write the synopsis as a reading guide (where to look,
what is expected but flagged) and note only lines with a decision behind
them.

## 6. Report

Lead with the verdict: how close to 0.24, and what blocks merging. It should
match the synopsis in the notes file. Then give groups A to E as short
labelled lists with file:line and the commit for each item, then the checks.
Separate a bug in the PR, a regression the review introduced, and a
pre-existing issue. Give the HTML report path. Don't post to GitHub unless
asked.
