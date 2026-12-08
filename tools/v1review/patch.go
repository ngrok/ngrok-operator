package main

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// patchSection is one file's part of a commit's diff.
type patchSection struct {
	path string // current path, after the renames
	text string
}

// keeperPatch returns a commit's diff of the kind-owned files, rewritten to
// match restored files: paths moved by the renames, every hunk line run
// through the kind's rewrites, and package clauses set to the destination's.
// Index lines are dropped, since the blobs no longer match and a three-way
// merge against the original blobs would conflict on every renamed line.
func keeperPatch(g *git, cfg *config, root, sha string) ([]patchSection, error) {
	files, err := restoreFiles(g, cfg)
	if err != nil {
		return nil, err
	}
	toCur := map[string]string{}
	var paths []string
	for _, f := range files {
		toCur[f.base] = f.cur
		toCur[f.cur] = f.cur
		paths = append(paths, f.base, f.cur)
	}
	out, err := g.run(nil, append([]string{"show", "--no-color", "--no-ext-diff", "--no-renames", "--format=", sha, "--"}, dedupe(paths)...)...)
	if err != nil {
		return nil, err
	}

	var sections []patchSection
	var cur *strings.Builder
	var curPath, pkg string
	flush := func() {
		if cur != nil {
			sections = append(sections, patchSection{path: curPath, text: cur.String()})
		}
	}
	for l := range strings.SplitSeq(strings.TrimSuffix(string(out), "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			flush()
			cur = &strings.Builder{}
			f := strings.Fields(l)
			src := strings.TrimPrefix(f[len(f)-1], "b/")
			curPath = toCur[src]
			if curPath == "" {
				curPath = src
			}
			pkg = destPackage(root, curPath)
			fmt.Fprintf(cur, "diff --git a/%s b/%s\n", curPath, curPath)
			continue
		case cur == nil, strings.HasPrefix(l, "index "):
			continue
		case strings.HasPrefix(l, "--- a/"):
			fmt.Fprintf(cur, "--- a/%s\n", curPath)
			continue
		case strings.HasPrefix(l, "+++ b/"):
			fmt.Fprintf(cur, "+++ b/%s\n", curPath)
			continue
		case strings.HasPrefix(l, "--- "), strings.HasPrefix(l, "+++ "), strings.HasPrefix(l, "@@"),
			strings.HasPrefix(l, "new file"), strings.HasPrefix(l, "deleted file"), strings.HasPrefix(l, `\`):
		case len(l) > 0 && (l[0] == ' ' || l[0] == '+' || l[0] == '-'):
			body := cfg.rewrite(l[1:])
			if pkg != "" && packageClause.MatchString(body) {
				body = packageClause.ReplaceAllString(body, "package "+pkg)
			}
			l = l[:1] + body
		}
		cur.WriteString(l + "\n")
	}
	flush()
	return sections, nil
}

// runPatchCmd prints or applies the rewritten diff of each commit. Applying
// goes file by file with --reject, so one file that does not apply leaves
// the others applied and its failed hunks in <file>.rej.
func runPatchCmd(g *git, cfg *config, root string, shas []string, apply bool, out io.Writer) error {
	for _, sha := range shas {
		sections, err := keeperPatch(g, cfg, root, sha)
		if err != nil {
			return err
		}
		if !apply {
			for _, s := range sections {
				_, _ = io.WriteString(out, s.text)
			}
			continue
		}
		_, _ = fmt.Fprintf(out, "## %s\n\n", g.subject(sha))
		if len(sections) == 0 {
			_, _ = fmt.Fprintf(out, "- touches none of the kind-owned files\n\n")
		}
		for _, s := range sections {
			cmd := exec.Command("git", "apply", "--recount", "--reject", "--whitespace=nowarn")
			cmd.Dir = root
			cmd.Stdin = strings.NewReader(s.text)
			var msg bytes.Buffer
			cmd.Stdout, cmd.Stderr = &msg, &msg
			status := "applied"
			if err := cmd.Run(); err != nil {
				status = "REJECTED hunks, see " + s.path + ".rej"
				if !strings.Contains(msg.String(), "Rejected hunk") {
					status = "FAILED: " + strings.TrimSpace(msg.String())
				}
			}
			_, _ = fmt.Fprintf(out, "- %s: %s\n", s.path, status)
		}
		_, _ = fmt.Fprintln(out)
	}
	return nil
}
