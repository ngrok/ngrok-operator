package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type lineClass int

const (
	classTrivial     lineClass = iota // blank or punctuation only; never flagged
	classMigration                    // removed, blamed to a migration commit or a marker line
	classRestored                     // added, present in the renamed baseline of the same file
	classMoved                        // added, present in the renamed baseline of another file
	classReformatted                  // removed and re-added in the same file, differing only in whitespace
	classRenamed                      // removed and re-added in the same file, differing only by the rewrite rules
	classLegacyRef                    // removed, unpaired, and names the legacy kind (matches a rewrite rule)
	classFlagged                      // needs a human
)

type classifiedLine struct {
	diffLine
	removed bool
	class   lineClass
	sha     string // blame commit of a flagged removed line
}

type fileReport struct {
	path      string
	generated bool
	lines     []classifiedLine
}

func (f *fileReport) count(removed bool, c lineClass) int {
	n := 0
	for _, l := range f.lines {
		if l.removed == removed && l.class == c {
			n++
		}
	}
	return n
}

type ownedDiff struct {
	path string
	diff string
}

type report struct {
	cfg            *config
	base, head     string
	migration      map[string]string // sha -> subject
	unlistedMarker map[string]string // marker-introducing commits missing from cfg
	migrationAdded map[string]bool   // files a migration commit added
	files          []*fileReport
	owned          []ownedDiff
	subjects       map[string]string
}

func buildReport(g *git, cfg *config, base, head string) (*report, error) {
	r := &report{
		cfg:            cfg,
		base:           base,
		head:           head,
		migration:      map[string]string{},
		unlistedMarker: map[string]string{},
		subjects:       map[string]string{},
	}
	if err := r.loadMigration(g); err != nil {
		return nil, err
	}

	blames := map[string]map[int]string{}
	blameAt := func(p string) (map[int]string, error) {
		if b, ok := blames[p]; ok {
			return b, nil
		}
		b, err := g.blame(base, p)
		if err != nil {
			return nil, err
		}
		blames[p] = b
		return b, nil
	}

	if cfg.MarkerTag != "" {
		hits, err := g.grepLines(base, cfg.MarkerTag)
		if err != nil {
			return nil, err
		}
		for p, ns := range hits {
			b, err := blameAt(p)
			if err != nil {
				return nil, err
			}
			for _, n := range ns {
				if sha := b[n]; sha != "" && r.migration[sha] == "" {
					r.unlistedMarker[sha] = g.subject(sha)
				}
			}
		}
	}

	diffs, err := g.diff(base, head)
	if err != nil {
		return nil, err
	}

	corpus, err := loadBaselineCorpus(g, cfg, diffs)
	if err != nil {
		return nil, err
	}

	for _, d := range diffs {
		fr, err := r.classifyFile(g, cfg, corpus, blameAt, d)
		if err != nil {
			return nil, err
		}
		r.files = append(r.files, fr)
	}

	if r.owned, err = ownedDiffs(g, cfg, head); err != nil {
		return nil, err
	}
	return r, nil
}

// loadMigration resolves the migration commits and the files they added.
func (r *report) loadMigration(g *git) error {
	r.migrationAdded = map[string]bool{}
	for _, c := range r.cfg.MigrationCommits {
		sha, err := g.revParse(c)
		if err != nil {
			return err
		}
		r.migration[sha] = g.subject(sha)
		out, err := g.run(nil, "show", "--name-only", "--no-renames", "--diff-filter=A", "--format=", sha)
		if err != nil {
			return err
		}
		for p := range strings.FieldsSeq(string(out)) {
			r.migrationAdded[p] = true
		}
	}
	return nil
}

// classifyFile sorts every removed and added line of one file's diff into
// a lineClass. Removed lines also get the commit that wrote them.
func (r *report) classifyFile(g *git, cfg *config, corpus *baselineCorpus, blameAt func(string) (map[int]string, error), d fileDiff) (*fileReport, error) {
	fr := &fileReport{path: d.path(), generated: cfg.isGenerated(d.path())}
	if fr.generated {
		return fr, nil
	}
	reformatted := pairReformatted(d)
	renamed := pairRenamed(d, cfg, reformatted)
	var blame map[int]string
	if d.oldPath != "" && len(d.removed) > 0 {
		var err error
		if blame, err = blameAt(d.oldPath); err != nil {
			return nil, err
		}
	}
	// Lines between a removed "<tag>: BEGIN" and "<tag>: END" are the marked
	// block itself, whoever last touched them. So is the run of removed
	// lines right after a one-line marker ("<tag>: delete at cleanup" above
	// a function or a YAML block), and all of a deleted file a migration
	// commit added or that is marked for deletion as a whole.
	whole := d.newPath == "" && r.migrationAdded[d.oldPath]
	if d.newPath == "" && cfg.MarkerTag != "" {
		for _, l := range d.removed {
			if strings.Contains(l.text, cfg.MarkerTag) && strings.Contains(l.text, "whole file") {
				whole = true
			}
		}
	}
	inBlock, follow := false, false
	for i, l := range d.removed {
		cl := classifiedLine{diffLine: l, removed: true, sha: blame[l.n]}
		marker := cfg.MarkerTag != "" && strings.Contains(l.text, cfg.MarkerTag)
		if follow && i > 0 && d.removed[i-1].n+1 != l.n {
			follow = false
		}
		if marker && strings.Contains(l.text, "BEGIN") {
			inBlock = true
		}
		block := inBlock || follow || whole
		if marker && strings.Contains(l.text, "END") {
			inBlock = false
		}
		if marker && !strings.Contains(l.text, "BEGIN") && !strings.Contains(l.text, "END") {
			follow = true
		}
		switch {
		case isTrivial(l.text):
			cl.class = classTrivial
		case reformatted.removed[i]:
			cl.class = classReformatted
		case renamed.removed[i]:
			cl.class = classRenamed
		case marker, block:
			cl.class = classMigration
		case r.migration[blame[l.n]] != "":
			cl.class = classMigration
		case cfg.matchesRewrite(l.text):
			cl.class = classLegacyRef
		default:
			cl.class = classFlagged
		}
		if _, ok := r.subjects[cl.sha]; !ok && cl.sha != "" {
			r.subjects[cl.sha] = g.subject(cl.sha)
		}
		fr.lines = append(fr.lines, cl)
	}
	legacyRuns(fr.lines[:len(d.removed)])
	same := corpus.files[cfg.baselinePath(d.newPath)]
	for i, l := range d.added {
		cl := classifiedLine{diffLine: l}
		key := normalize(l.text)
		switch {
		case isTrivial(l.text):
			cl.class = classTrivial
		case reformatted.added[i]:
			cl.class = classReformatted
		case renamed.added[i]:
			cl.class = classRenamed
		case same[key]:
			cl.class = classRestored
		case corpus.all[key]:
			cl.class = classMoved
		default:
			cl.class = classFlagged
		}
		fr.lines = append(fr.lines, cl)
	}
	return fr, nil
}

// maxLegacyRun bounds the removed runs legacyRuns relabels, so one alpha
// reference cannot vouch for a large deletion.
const maxLegacyRun = 12

// legacyRuns relabels flagged lines in a short run of consecutive removed
// lines that also removes an alpha reference. A removed watch, seed or
// scheme entry for the alpha kind spans several lines, and only one of them
// names the kind, e.g.
//
//	Watches(
//		&ngrokv1alpha1.NgrokTrafficPolicy{},
//		handler.EnqueueRequestsFromMapFunc(r.findServicesForTrafficPolicy),
//	).
func legacyRuns(removed []classifiedLine) {
	for start := 0; start < len(removed); {
		end := start + 1
		for end < len(removed) && removed[end].n == removed[end-1].n+1 {
			end++
		}
		run := removed[start:end]
		hasRef := false
		for _, l := range run {
			if l.class == classLegacyRef {
				hasRef = true
			}
		}
		if hasRef && len(run) <= maxLegacyRun {
			for i := range run {
				if run[i].class == classFlagged {
					run[i].class = classLegacyRef
				}
			}
		}
		start = end
	}
}

type reformattedLines struct {
	removed, added map[int]bool // indexes into fileDiff.removed / .added
}

// pairReformatted matches removed and added lines of one file whose text is
// equal once whitespace is normalized, such as struct fields gofmt realigned.
func pairReformatted(d fileDiff) reformattedLines {
	r := reformattedLines{removed: map[int]bool{}, added: map[int]bool{}}
	pending := map[string][]int{}
	for i, l := range d.added {
		if !isTrivial(l.text) {
			key := normalize(l.text)
			pending[key] = append(pending[key], i)
		}
	}
	for i, l := range d.removed {
		key := normalize(l.text)
		if idx := pending[key]; len(idx) > 0 && l.text != d.added[idx[0]].text {
			r.removed[i] = true
			r.added[idx[0]] = true
			pending[key] = idx[1:]
		}
	}
	return r
}

// pairRenamed matches removed and added lines of one file where the removed
// line, after the rewrite rules, equals the added one: a line that predates
// the migration and only switched to the v1 names. Lines already paired as
// reformatted are skipped.
func pairRenamed(d fileDiff, cfg *config, skip reformattedLines) reformattedLines {
	r := reformattedLines{removed: map[int]bool{}, added: map[int]bool{}}
	pending := map[string][]int{}
	for i, l := range d.added {
		if !skip.added[i] && !isTrivial(l.text) {
			key := normalize(l.text)
			pending[key] = append(pending[key], i)
		}
	}
	for i, l := range d.removed {
		if skip.removed[i] {
			continue
		}
		rw := cfg.rewrite(l.text)
		if rw == l.text {
			continue
		}
		key := normalize(rw)
		if idx := pending[key]; len(idx) > 0 {
			r.removed[i] = true
			r.added[idx[0]] = true
			pending[key] = idx[1:]
		}
	}
	return r
}

type baselineCorpus struct {
	files map[string]map[string]bool // baseline path -> normalized lines
	all   map[string]bool
}

func loadBaselineCorpus(g *git, cfg *config, diffs []fileDiff) (*baselineCorpus, error) {
	paths, err := g.listFiles(cfg.Baseline, cfg.CorpusPrefixes)
	if err != nil {
		return nil, err
	}
	for _, d := range diffs {
		if d.newPath != "" {
			paths = append(paths, cfg.baselinePath(d.newPath))
		}
	}
	contents, err := g.readFiles(cfg.Baseline, dedupe(paths))
	if err != nil {
		return nil, err
	}
	c := &baselineCorpus{files: map[string]map[string]bool{}, all: map[string]bool{}}
	for p, s := range contents {
		set := map[string]bool{}
		for l := range strings.SplitSeq(s, "\n") {
			key := normalize(cfg.rewrite(l))
			set[key] = true
			c.all[key] = true
		}
		c.files[p] = set
	}
	return c, nil
}

func ownedDiffs(g *git, cfg *config, head string) ([]ownedDiff, error) {
	if len(cfg.Owned) == 0 {
		return nil, nil
	}
	var basePaths []string
	for _, p := range cfg.Owned {
		basePaths = append(basePaths, cfg.baselinePath(p))
	}
	baseFiles, err := g.readFiles(cfg.Baseline, basePaths)
	if err != nil {
		return nil, err
	}
	headFiles, err := g.readFiles(head, cfg.Owned)
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "v1review")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	var out []ownedDiff
	for i, p := range cfg.Owned {
		var rewritten []string
		if s, ok := baseFiles[basePaths[i]]; ok {
			for l := range strings.SplitSeq(s, "\n") {
				rewritten = append(rewritten, cfg.rewrite(l))
			}
		}
		// Name both sides after the current path so the diff header reads
		// "a/<path> b/<path>".
		a := filepath.Join(tmp, "a", p)
		b := filepath.Join(tmp, "b", p)
		if err := writeFile(a, strings.Join(rewritten, "\n")); err != nil {
			return nil, err
		}
		if err := writeFile(b, headFiles[p]); err != nil {
			return nil, err
		}
		cmd := exec.Command("git", "diff", "--no-index", "--no-color", "-U3", "a/"+p, "b/"+p)
		cmd.Dir = tmp
		d, err := cmd.Output()
		var ee *exec.ExitError
		if err != nil && !(errors.As(err, &ee) && ee.ExitCode() == 1) {
			return nil, fmt.Errorf("diff %s: %w", p, err)
		}
		out = append(out, ownedDiff{path: p, diff: string(d)})
	}
	return out, nil
}

func writeFile(p, s string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(s), 0o644)
}

func normalize(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func isTrivial(s string) bool {
	t := strings.TrimSpace(s)
	return t == "//" || strings.Trim(t, "{}()[],;") == ""
}

func dedupe(ss []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range ss {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (r *report) write(out io.Writer) error {
	w := bufio.NewWriter(out)
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }

	p("# v1review: %s\n\n", r.cfg.Kind)
	p("Diff `%s..%s`. Baseline `%s` (renamed with %d rewrite rules).\n\n", r.base, r.head, r.cfg.Baseline, len(r.cfg.Rewrites))
	p("Migration commits (removed lines blamed here are expected):\n\n")
	for _, s := range sortedValues(r.migration) {
		p("- %s\n", s)
	}
	if len(r.unlistedMarker) > 0 {
		p("\nThese commits added `%s` marker lines but are not in `migrationCommits`. Add them to the config only if they are migration commits:\n\n", r.cfg.MarkerTag)
		for _, s := range sortedValues(r.unlistedMarker) {
			p("- %s\n", s)
		}
	}

	var rmTotal, rmMig, rmLegacy, rmFlag, addTotal, addRest, addMoved, addFlag, reformat, renamed, trivial, generated int
	for _, f := range r.files {
		if f.generated {
			generated++
			continue
		}
		for _, l := range f.lines {
			switch {
			case l.class == classTrivial:
				trivial++
			case l.class == classReformatted:
				reformat++
			case l.class == classRenamed:
				renamed++
			case l.removed:
				rmTotal++
				switch l.class {
				case classMigration:
					rmMig++
				case classLegacyRef:
					rmLegacy++
				default:
					rmFlag++
				}
			default:
				addTotal++
				switch l.class {
				case classRestored:
					addRest++
				case classMoved:
					addMoved++
				default:
					addFlag++
				}
			}
		}
	}
	flagged := rmFlag + addFlag
	p("\n## Summary\n\n")
	p("| | lines | expected | flagged |\n|---|---:|---:|---:|\n")
	p("| removed | %d | %d migration, %d legacy-ref | %d |\n", rmTotal, rmMig, rmLegacy, rmFlag)
	p("| added | %d | %d restored, %d moved | %d |\n", addTotal, addRest, addMoved, addFlag)
	p("\n**Lines to review: %d of %d (%s).** Not counted: %d lines renamed by the rewrite rules, %d whitespace-only reformatted lines, %d blank/punctuation lines, and %d generated files (checked by `make generate manifests`).\n",
		flagged, rmTotal+addTotal, pct(flagged, rmTotal+addTotal), renamed, reformat, trivial, generated)

	p("\n## Files\n\n| file | −migration | −legacy-ref | −flagged | +restored | +moved | +flagged |\n|---|---:|---:|---:|---:|---:|---:|\n")
	for _, f := range r.files {
		if f.generated {
			p("| `%s` | generated | | | | | |\n", f.path)
			continue
		}
		p("| `%s` | %d | %d | %s | %d | %d | %s |\n", f.path,
			f.count(true, classMigration), f.count(true, classLegacyRef), bold(f.count(true, classFlagged)),
			f.count(false, classRestored), f.count(false, classMoved), bold(f.count(false, classFlagged)))
	}

	p("\n## Flagged lines\n\nRemoved lines show the commit `git blame` attributes them to. Added lines matched nothing in the renamed baseline.\n")
	for _, f := range r.files {
		var fl []classifiedLine
		for _, l := range f.lines {
			if l.class == classFlagged {
				fl = append(fl, l)
			}
		}
		if len(fl) == 0 {
			continue
		}
		p("\n### `%s`\n\n```diff\n", f.path)
		shas := map[string]bool{}
		for _, l := range fl {
			if l.removed {
				sha := l.sha
				if sha == "" {
					sha = "unknown"
				}
				p("-%s\t# L%d %.8s\n", l.text, l.n, sha)
				shas[l.sha] = true
			} else {
				p("+%s\t# L%d\n", l.text, l.n)
			}
		}
		p("```\n")
		var subs []string
		for sha := range shas {
			if s := r.subjects[sha]; s != "" {
				subs = append(subs, s)
			}
		}
		sort.Strings(subs)
		for _, s := range subs {
			p("\n- %s", s)
		}
		if len(subs) > 0 {
			p("\n")
		}
	}

	if len(r.owned) > 0 {
		p("\n## Owned files against the renamed baseline\n\nThe whole file compared with its 0.24 version after the rewrite rules. What remains should be only 0.25 changes kept on purpose.\n")
		for _, o := range r.owned {
			if o.diff == "" {
				p("\n### `%s`\n\nIdentical to the renamed baseline.\n", o.path)
				continue
			}
			p("\n### `%s`\n\n```diff\n%s```\n", o.path, o.diff)
		}
	}
	return w.Flush()
}

func sortedValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func pct(n, d int) string {
	if d == 0 {
		return "0%"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(n)/float64(d))
}

func bold(n int) string {
	if n == 0 {
		return "0"
	}
	return fmt.Sprintf("**%d**", n)
}
