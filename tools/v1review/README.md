# v1review

Tooling for the 1.0 cleanup that removes each kind's v1alpha1 support. The
target for every kind is its 0.24 controller, renamed to the `ngrok.com/v1`
kind, plus the features and fixes that landed since. The
`drop-alpha-kind` and `review-drop-alpha-kind` skills
(`.agents/skills/`) walk through the process and use this tool at each step.

```sh
go run ./tools/v1review restore  -config tools/v1review/kinds/<kind>.yaml [-n]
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
- `owned` lists files the kind owns at the same path as in 0.24.
- `generated` globs are skipped.

## `restore`

Writes every kind-owned 0.24 file to its current path with the rewrites
applied, the destination's package clause, and duplicate imports dropped.
Then it lists the files the migration commits added (candidates to delete)
and every commit since 0.24 that touched the kind's files, labelled
**re-apply** or skip. `-n` lists without writing. The output is the
mechanical first commit of a cleanup PR, and a reviewer can rerun it to check
that commit.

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

4. A "By commit" table groups every changed line by its commit, so each
   difference is attributed to a PR.
5. Per file, it lists top-level declarations found only on the branch or only
   in 0.24, plus the ones whose bodies changed. The summary lists every
   declaration still attributed to the migration commit. That list is the
   quickest read on whether a controller went back to its 0.24 shape.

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
