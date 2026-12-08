package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var packageClause = regexp.MustCompile(`^package (\w+)`)

// restoreFile is one kind-owned file to write back from the baseline.
type restoreFile struct {
	base, cur string
}

// restoreFiles lists the kind-owned files: every rename, plus every owned
// path that existed at the baseline.
func restoreFiles(g *git, cfg *config) ([]restoreFile, error) {
	baseList, err := g.listFiles(cfg.Baseline, nil)
	if err != nil {
		return nil, err
	}
	atBase := toSet(baseList)
	seen := map[string]bool{}
	var out []restoreFile
	for old, cur := range cfg.Renames {
		out = append(out, restoreFile{base: old, cur: cur})
		seen[cur] = true
	}
	for _, cur := range cfg.Owned {
		if seen[cur] {
			continue
		}
		if b := cfg.baselinePath(cur); atBase[b] {
			out = append(out, restoreFile{base: b, cur: cur})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].cur < out[j].cur })
	return out, nil
}

// restoreText applies the kind's rewrites to a baseline file, sets the
// package clause to pkg when it is not empty, and drops import lines the
// rewrites made identical (two alpha imports that both became ngrokv1).
func restoreText(cfg *config, src, pkg string) string {
	var b strings.Builder
	inImports := false
	seenImports := map[string]bool{}
	for _, l := range strings.SplitAfter(src, "\n") {
		l = cfg.rewrite(l)
		if pkg != "" && packageClause.MatchString(l) {
			l = packageClause.ReplaceAllString(l, "package "+pkg)
		}
		switch t := strings.TrimSpace(l); {
		case t == "import (":
			inImports = true
		case inImports && t == ")":
			inImports = false
		case inImports && t != "":
			if seenImports[t] {
				continue
			}
			seenImports[t] = true
		}
		b.WriteString(l)
	}
	return b.String()
}

// destPackage returns the package name the file at path should use: the
// name in the file if it exists, else the name used by its neighbours (test
// files prefer test neighbours, since those may be an external _test
// package).
func destPackage(root, path string) string {
	if name := filePackage(filepath.Join(root, path)); name != "" {
		return name
	}
	test := strings.HasSuffix(path, "_test.go")
	matches, _ := filepath.Glob(filepath.Join(root, filepath.Dir(path), "*.go"))
	var fallback string
	for _, m := range matches {
		if strings.HasSuffix(m, "_test.go") != test {
			if fallback == "" && !strings.HasSuffix(m, "_test.go") {
				fallback = filePackage(m)
			}
			continue
		}
		if name := filePackage(m); name != "" {
			return name
		}
	}
	return fallback
}

func filePackage(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if m := packageClause.FindStringSubmatch(s.Text()); m != nil {
			return m[1]
		}
	}
	return ""
}

// runRestoreCmd writes the kind-owned files back from the baseline into the
// work tree at root, then prints what is left to do by hand: files the
// migration commits added, and the post-baseline commits that touched the
// kind's files and must be re-applied.
func runRestoreCmd(g *git, cfg *config, root string, dryRun bool, out io.Writer) error {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) }
	files, err := restoreFiles(g, cfg)
	if err != nil {
		return err
	}
	var basePaths []string
	for _, f := range files {
		basePaths = append(basePaths, f.base)
	}
	texts, err := g.readFiles(cfg.Baseline, basePaths)
	if err != nil {
		return err
	}

	// Other kinds' marker blocks in the files about to be overwritten. The
	// 0.24 text has none of them, and the rewrites turn 0.24's references to
	// a kind that still serves its alpha version into v1 ones.
	var otherMarkers []string
	for _, f := range files {
		cur, err := os.ReadFile(filepath.Join(root, f.cur))
		if err != nil {
			continue
		}
		for i, l := range strings.Split(string(cur), "\n") {
			for tag, kind := range cfg.siblingTags {
				if strings.Contains(l, tag) {
					otherMarkers = append(otherMarkers, fmt.Sprintf("- %s:%d (%s) %s", f.cur, i+1, kind, strings.TrimSpace(l)))
				}
			}
		}
	}

	p("## Restored from %s\n\n", cfg.Baseline)
	for _, f := range files {
		text := restoreText(cfg, texts[f.base], destPackage(root, f.cur))
		note := ""
		if f.base != f.cur {
			note = " (was " + f.base + ")"
		}
		p("- %s%s\n", f.cur, note)
		if dryRun {
			continue
		}
		dst := filepath.Join(root, f.cur)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(text), 0o644); err != nil {
			return err
		}
	}
	for old, cur := range cfg.Renames {
		if old == cur {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, old)); err == nil {
			p("- note: %s still exists; delete it if %s replaces it\n", old, cur)
		}
	}

	if len(otherMarkers) > 0 {
		p("\n## Other kinds' marker lines the restore overwrote\n\nFor a kind whose own cleanup has not merged yet, port its marked block back from the PR base (`git show <base>:<path>`), marker included. For a kind already cleaned up, the line is gone on purpose.\n\n%s\n", strings.Join(otherMarkers, "\n"))
	}

	restored := map[string]bool{}
	for _, f := range files {
		restored[f.cur] = true
	}
	keep := toSet(cfg.KeepAdded)
	p("\n## Added by the migration commits and still present\n\nDelete each one unless it holds a fix to keep.\n\n")
	for _, c := range cfg.MigrationCommits {
		o, err := g.run(nil, "show", "--name-only", "--no-renames", "--diff-filter=A", "--format=", c)
		if err != nil {
			return err
		}
		for path := range strings.FieldsSeq(string(o)) {
			if restored[path] || keep[path] || cfg.isGenerated(path) || strings.HasPrefix(path, "api/") || strings.HasPrefix(path, "helm/") {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, path)); err == nil {
				p("- %s (%s)\n", path, c)
			}
		}
	}

	p("\n## Commits since %s that touched these files\n\nRe-apply the features and fixes with `v1review patch`. A commit whose hunk here only touched twin code ports to nothing. Skip the migration commits. For another kind's migration, see the marker lines above.\n\n", cfg.Baseline)
	paths := map[string]bool{}
	for _, f := range files {
		paths[f.base] = true
		paths[f.cur] = true
	}
	args := []string{"log", "--no-merges", "--format=%H %h %s", cfg.Baseline + "..HEAD", "--"}
	for path := range paths {
		args = append(args, path)
	}
	o, err := g.run(nil, args...)
	if err != nil {
		return err
	}
	migration := map[string]bool{}
	for _, c := range cfg.MigrationCommits {
		if sha, err := g.revParse(c); err == nil {
			migration[sha] = true
		}
	}
	siblings := map[string]string{}
	for c, kind := range cfg.siblings {
		if sha, err := g.revParse(c); err == nil {
			siblings[sha] = kind
		}
	}
	for l := range strings.SplitSeq(strings.TrimSpace(string(o)), "\n") {
		full, rest, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		switch {
		case migration[full]:
			p("- skip (this kind's migration): %s\n", rest)
		case siblings[full] != "":
			p("- skip (%s migration): %s\n", siblings[full], rest)
		default:
			p("- **re-apply**: %s\n", rest)
		}
	}
	return nil
}
