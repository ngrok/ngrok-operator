package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const ngrokv1Import = `ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"`

// sharedFiles lists the Go files outside the kind-owned set that the
// migration commits changed and the work tree still has, with the commits
// that touched each, newest first.
func sharedFiles(g *git, cfg *config, root string) ([]string, map[string][]string, error) {
	files, err := restoreFiles(g, cfg)
	if err != nil {
		return nil, nil, err
	}
	owned := map[string]bool{}
	for _, f := range files {
		owned[f.cur] = true
		owned[f.base] = true
	}
	added := map[string]bool{}
	byFile := map[string][]string{}
	var order []string
	for i := len(cfg.MigrationCommits) - 1; i >= 0; i-- {
		c := cfg.MigrationCommits[i]
		out, err := g.run(nil, "show", "--name-only", "--no-renames", "--diff-filter=A", "--format=", c)
		if err != nil {
			return nil, nil, err
		}
		for p := range strings.FieldsSeq(string(out)) {
			added[p] = true
		}
		out, err = g.run(nil, "show", "--name-only", "--format=", c)
		if err != nil {
			return nil, nil, err
		}
		for p := range strings.FieldsSeq(string(out)) {
			if owned[p] || added[p] || !strings.HasSuffix(p, ".go") || strings.HasPrefix(p, "api/") || cfg.isGenerated(p) {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, p)); err != nil {
				continue
			}
			if _, ok := byFile[p]; !ok {
				order = append(order, p)
			}
			byFile[p] = append(byFile[p], c)
		}
	}
	slices.Sort(order)
	return order, byFile, nil
}

var schemeLine = regexp.MustCompile(`AddToScheme`)

// runRevertSharedCmd reverse-applies the migration commits to each shared
// file, newest commit first, then renames this kind's alpha identifiers with
// the kind-scoped sharedRewrites and adds the ngrokv1 import where the file
// now needs it. It reports per file whether the revert applied, and what to
// check by hand: reverted scheme registrations, other kinds' marker lines
// that went away, and conflicts.
func runRevertSharedCmd(g *git, cfg *config, root string, dryRun bool, out io.Writer) error {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) }
	if len(cfg.SharedRewrites) == 0 {
		return fmt.Errorf("the config has no sharedRewrites; add rewrites that rename only this kind's alpha identifiers")
	}
	files, byFile, err := sharedFiles(g, cfg, root)
	if err != nil {
		return err
	}
	p("## Shared files the migration changed\n\n")
	if dryRun {
		for _, f := range files {
			p("- %s (%s)\n", f, strings.Join(byFile[f], ", "))
		}
		return nil
	}
	p("Each file had the migration commits reverse-applied, then the kind-scoped rewrites. Review every file's diff: a revert also undoes fixes the migration bundled into that file.\n\n")
	for _, f := range files {
		path := filepath.Join(root, f)
		before, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var notes []string
		for _, c := range byFile[f] {
			d, err := g.run(nil, "show", "--no-color", "--no-ext-diff", "--format=", c, "--", f)
			if err != nil {
				return err
			}
			cmd := exec.Command("git", "apply", "-R", "-3", "--whitespace=nowarn")
			cmd.Dir = root
			cmd.Stdin = bytes.NewReader(d)
			var msg bytes.Buffer
			cmd.Stdout, cmd.Stderr = &msg, &msg
			if err := cmd.Run(); err != nil {
				if strings.Contains(msg.String(), "with conflicts") {
					notes = append(notes, "CONFLICT reverting "+c+", resolve the markers")
				} else {
					notes = append(notes, "did not revert "+c+": "+firstLine(msg.String()))
				}
			}
		}
		// git apply -3 stages what it applies; leave the work tree as the
		// only record so the user's next `git add` decides.
		_, _ = g.run(nil, "reset", "-q", "--", f)

		afterB, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		after := addImport(cfg.sharedRewriteText(string(afterB)))
		if err := os.WriteFile(path, []byte(after), 0o644); err != nil {
			return err
		}
		notes = append(notes, revertWarnings(cfg, string(before), after)...)
		if string(before) == after {
			notes = append(notes, "unchanged")
		} else if len(notes) == 0 {
			notes = append(notes, "reverted")
		}
		p("- %s: %s\n", f, strings.Join(notes, "; "))
	}
	p("\nThen run goimports on these files (unused alpha imports), and `go vet ./...`.\n")
	return nil
}

func (c *config) sharedRewriteText(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = c.sharedRewrite(l)
	}
	return strings.Join(lines, "\n")
}

// revertWarnings compares a shared file before and after the revert.
func revertWarnings(cfg *config, before, after string) []string {
	var out []string
	count := func(s string, match func(string) bool) int {
		n := 0
		for l := range strings.SplitSeq(s, "\n") {
			if match(l) {
				n++
			}
		}
		return n
	}
	scheme := func(s string) []string {
		var ls []string
		for l := range strings.SplitSeq(s, "\n") {
			if schemeLine.MatchString(l) {
				ls = append(ls, strings.TrimSpace(l))
			}
		}
		return ls
	}
	if !slices.Equal(scheme(before), scheme(after)) {
		out = append(out, "AddToScheme lines changed, check the scheme still registers ngrokv1")
	}
	for tag, kind := range cfg.siblingTags {
		has := func(l string) bool { return strings.Contains(l, tag) }
		if b, a := count(before, has), count(after, has); a < b {
			out = append(out, fmt.Sprintf("lost %d %s marker lines (%s), port them back if that kind still serves its alpha version", b-a, tag, kind))
		}
	}
	if strings.Contains(after, "<<<<<<<") {
		out = append(out, "conflict markers present")
	}
	return out
}

// addImport adds the ngrokv1 import to a Go file that uses ngrokv1 but does
// not import it. goimports cannot, since the package is named v1.
func addImport(src string) string {
	if !strings.Contains(src, "ngrokv1.") || strings.Contains(src, ngrokv1Import) {
		return src
	}
	lines := strings.SplitAfter(src, "\n")
	in, at := false, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case t == "import (":
			in = true
		case in && t == ")":
			if at < 0 {
				at = i
			}
			in = false
		case in && strings.Contains(t, `"github.com/ngrok/ngrok-operator/`):
			at = i + 1
		}
		if !in && at >= 0 {
			break
		}
	}
	if at < 0 {
		return src
	}
	ins := "\t" + ngrokv1Import + "\n"
	return strings.Join(lines[:at], "") + ins + strings.Join(lines[at:], "")
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}
