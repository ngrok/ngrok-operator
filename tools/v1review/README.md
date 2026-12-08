# v1review

Tooling for the 1.0 cleanup that removes each kind's v1alpha1 support. The
target for every kind is its 0.24 controller, renamed to the `ngrok.com/v1`
kind, plus the features and fixes that landed since. The
`drop-alpha-kind` and `review-drop-alpha-kind` skills
(`.agents/skills/`) walk through the process and use this tool at each step.

```sh
go run ./tools/v1review restore  -config tools/v1review/kinds/<kind>.yaml [-n]
go run ./tools/v1review patch    -config tools/v1review/kinds/<kind>.yaml [-apply] <sha>...
go run ./tools/v1review revert-shared -config tools/v1review/kinds/<kind>.yaml [-n]
go run ./tools/v1review baseline -config tools/v1review/kinds/<kind>.yaml \
  -head origin/<branch> [-base origin/main] -o local/<kind>.html [-push]
```

## Kind configs

`kinds/<kind>.yaml` holds what is specific to a kind.

- `baseline` is the 0.24 cut on main, `2f557153`. The `0.24.x` tags sit on a
  release branch and are not ancestors of main, so removals can't be traced
  from them.
- `migrationCommits` are the 0.25 PRs that added the kind's dual-kind code.
  The tool also reads the other configs' lists, so another kind's migration
  shows up as X rather than as ordinary work.
- `renames` map a 0.24 path to the path the file has now.
- `rewrites` are regexes applied to each 0.24 line. They cover alpha types to
  `ngrokv1`, `NgrokTrafficPolicy` to `TrafficPolicy`, ngrok-api-go v7 to v9.
  They are the only edits a restore makes for free, so review them like code.
- `owned` lists files the kind owns at the same path as in 0.24, tests
  included.
- `sharedRewrites` rename only this kind's alpha identifiers. `revert-shared`
  uses them on shared files, where the broad `rewrites` would also rename a
  kind that shares the alpha group (Domain and IPPolicy).
- `alphaNames` is a regex for the kind's alpha names; `apiTypes` and
  `legacyGroup` add the group name in the kind's own v1 types file. They
  drive the legacy-names list.
- `keepAdded` lists files a migration commit added that are not twin code, so
  `restore` doesn't list them for deletion.
- `generated` globs are skipped.

## `restore`

Writes every kind-owned 0.24 file to its current path with the rewrites
applied, the destination's package clause, and duplicate imports dropped.
Then it lists the files the migration commits added (candidates to delete)
and every commit since 0.24 that touched the kind's files, labelled
**re-apply** or skip. `-n` lists without writing. The output is the
mechanical first commit of a cleanup PR, and a reviewer can rerun it to check
that commit.

It also lists other kinds' `LEGACY-*` marker lines in the files it is about
to overwrite. The 0.24 text has none of them, and the broad rewrites turn
0.24's references to another kind into v1 ones, so a kind that still serves
its alpha version needs its marked block carried back.

## `patch`

Prints a commit's diff of the kind-owned files rewritten the way `restore`
rewrote the files: paths through `renames`, every hunk line through
`rewrites`, package clauses set to the destination's, index lines dropped.
`-apply` applies it file by file with `git apply --reject`, so hunks that
don't apply land in `<file>.rej` and the rest still apply. Use it to re-apply
the commits `restore` lists.

## `revert-shared`

For each shared Go file a migration commit changed (not kind-owned, not
added by the migration, not `api/`), reverse-applies the migration commits
newest first with `git apply -R -3`, applies `sharedRewrites`, and adds the
`ngrokv1` import where the file uses it (goimports can't, the package is
named `v1`). It reports per file: reverted, conflicts, `AddToScheme` lines
that changed, and other kinds' marker lines that went away. A revert also
undoes fixes the migration bundled into a file, so every file's diff needs
reading. `-n` lists the files.

## `baseline`

Answers "how close did the branch get back to 0.24?". `-o *.html` writes a
browsable report. Rows read like any diff, red for 0.24-only and green for
branch-only. The left edge and a chip beside each run name the commit that
made the line differ, coloured by bucket and linked to its PR. Files are
collapsible with tests collapsed, and folded runs expand on click. Any other
path writes Markdown.

The HTML report has two tabs. **vs 0.24** is described below. **vs main** is
the PR's diff against its merge base, the one GitHub shows, with each line
labelled as removing the kind's migration code (including whole
`LEGACY ... BEGIN`/`END` blocks and short removed runs around an alpha
reference), restoring 0.24, a rename, gofmt, or needing a look. Docs and
generated files are listed but don't count toward "need a look".

`-json <file>` writes the same findings for agents, in the same run. It holds
the lines to review with their line numbers and commits, the declaration
diffs, the per-commit table, the vs main flagged lines, and
`legacyNamesInV1API` (lines in `api/ngrok/v1` that still name the alpha
kind, which the diffs skip).

`-notes <file>.yaml` adds a reviewer's synopsis at the top, a summary per
file and comments under single lines. The review skill writes this file
after reading the report. See the skill for the format.

1. Picks the relevant Go files and pairs each with its 0.24 path. Relevant
   means touched by the kind's migration commits or by the PR, plus `owned`
   and `renames` targets, minus `api/` and generated files. The pairing uses
   `renames` first, then git rename detection, then the same path.
2. Builds two synthetic commits. A is the branch tree with those files
   replaced by their rewritten 0.24 versions. B is the branch tree. Branch
   `review/<kind>-vs-0.24` points at B, so `git diff A B` (or GitHub's compare
   with `-push`) is "renamed 0.24 vs branch" with moves resolved.
3. Tags every differing line with the commit that made it differ. Branch-side
   lines use `git blame -w -C -C`, which follows lines across file moves.
   0.24-side lines use `git blame --reverse` from the cut, then the first later
   commit that touched the file.

   | Tag | Meaning |
   |---|---|
   | R | this kind's migration commit. Leftover dual-kind code, or 0.24 code it removed and the branch did not restore |
   | P | this PR (commits after `-base`) |
   | O | other work since 0.24, usually keepers. Folded |
   | X | another kind's migration commit. Folded |
   | M | 0.24 code that moved, within the file or from another file. Folded |

   Plain blame is not always the right answer, so each line also carries a
   `how` when something else decided it. `port`: a branch line this PR typed
   that a commit since 0.24 added (a re-applied keeper), credited to that
   commit. `main`: a branch line the PR base already had, credited to whoever
   wrote it there. `copy`: blame `-C` credited the line to code it was copied
   from (CloudEndpoint's copy of AgentEndpoint code, or a new test line that
   matches one in a deleted twin test); plain blame wins when it names
   another kind's migration or this PR. `replaced`: a 0.24 line that a run of
   this PR's lines replaced. Package clauses of moved files are ignored.
4. A "By commit" table groups every changed line by its commit, so each
   difference is attributed to a PR.
5. Per file, it lists top-level declarations found only on the branch or only
   in 0.24, plus the ones whose bodies changed. The summary lists every
   declaration still attributed to the migration commit. That list is the
   quickest read on whether a controller went back to its 0.24 shape.

6. A keeper table: for each commit since 0.24 that touched the reviewed
   files (not a migration commit, not this PR), how many of its added lines
   the PR base has and how many of those the branch still has, matched as
   text across the reviewed files. Files the branch deletes are left out. A
   drop means code was lost in the restore or cleanup.

The vs main tab lists the declarations of every deleted Go file, since a fix
that lived only there goes with it. It counts lines after a one-line
`LEGACY-<kind>-kind` marker, all of a deleted file the migration added, and
all of a file marked for deletion as a whole as migration removals.

The run prints a one-line summary and every reviewer note that did not
attach to its line.

For a branch stacked on another (for example the sweeper), set `-base` to the
parent of the PR's first commit.

## `filter`

The first mode. It classifies the PR's diff against main line by line and
lists the lines that are neither a removal of migration code nor a restore of
renamed 0.24 code. GitHub already shows that diff well, so `baseline` is
usually the better read.

## Limits

- A restored line proves the text existed at 0.24, not that it sits in the
  right place. The per-file diff shows placement.
- Blame attributes a line to the last commit that touched it. A migration
  commit that reformatted a 0.24 line owns it afterwards, so R can include
  0.24 behaviour with new whitespace or names. Read R hunks, don't just count
  them.
- Blame in `filter` mode runs without `-M`, because `-M` credits a duplicated
  line, such as a repeated `Expect(err)`, to an older commit.
