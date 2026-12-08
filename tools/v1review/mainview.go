package main

import (
	"fmt"
	"html"
	"os"
	"sort"
	"strings"
)

// mainFile is one file of the PR's diff against its base, with every
// changed line classified the way filter mode does.
type mainFile struct {
	path, oldPath string
	status        byte // 'A', 'D', 'M' or 'R'
	category      string
	generated     bool
	hunks         []bhunk
	class         map[string]lineClass // by lineKey
	sha           map[string]string    // removed lines: the commit that wrote them
	counts        map[lineClass]int
	added, gone   int
	// deletedDecls are the top-level declarations of a deleted Go file. A
	// fix that lived only there goes with the file, so each one needs a
	// reason (twin scaffolding, or replaced elsewhere).
	deletedDecls []string
}

func (f *mainFile) flagged() int { return f.counts[classFlagged] }

// prose reports whether the file is docs, whose lines are always new text
// and are read rather than counted.
func (f *mainFile) prose() bool { return f.category == "Docs and specs" }

// needsLook is the number of flagged lines that count toward the review:
// code, config and tests, not docs or generated files.
func (f *mainFile) needsLook() int {
	if f.prose() || f.generated || f.category == "Review tooling" {
		return 0
	}
	return f.flagged()
}

// mainView is the PR's diff against its base (the "vs main" tab).
type mainView struct {
	base  string
	files []*mainFile
	rep   *report
}

var mainCategories = []string{
	"Kind-owned code",
	"Shared code",
	"Deleted files",
	"API and CRDs",
	"Helm chart and RBAC",
	"Docs and specs",
	"Tests and fixtures",
	"Generated",
	"Review tooling",
}

func mainCategory(cfg *config, path string, status byte) string {
	owned := map[string]bool{}
	for _, p := range cfg.Owned {
		owned[p] = true
	}
	for _, p := range cfg.Renames {
		owned[p] = true
	}
	switch {
	case strings.HasPrefix(path, "tools/v1review/") || strings.HasPrefix(path, ".agents/skills/"):
		return "Review tooling"
	case cfg.isGenerated(path) || strings.HasSuffix(path, "manifest-bundle.yaml") || strings.Contains(path, "__snapshot__") || strings.HasSuffix(path, "zz_generated.deepcopy.go") || strings.HasPrefix(path, "helm/ngrok-crds/templates/"):
		return "Generated"
	case status == 'D':
		return "Deleted files"
	case strings.HasPrefix(path, "api/"):
		return "API and CRDs"
	case strings.HasSuffix(path, ".md"):
		return "Docs and specs"
	case isTestFile(path) || strings.Contains(path, "/testdata/") || strings.HasPrefix(path, "tests/"):
		return "Tests and fixtures"
	case owned[path]:
		return "Kind-owned code"
	case strings.HasPrefix(path, "helm/"):
		return "Helm chart and RBAC"
	}
	return "Shared code"
}

// buildMainView diffs base..head file by file and classifies each line:
// a removal of migration code, a restore of renamed 0.24 code, a rename,
// a reformat, or flagged for a human.
func buildMainView(g *git, cfg *config, base, head string) (*mainView, error) {
	r := &report{cfg: cfg, base: base, head: head, migration: map[string]string{}, unlistedMarker: map[string]string{}, subjects: map[string]string{}}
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

	out, err := g.run(nil, "diff", "-M", "--name-status", base, head)
	if err != nil {
		return nil, err
	}
	var files []*mainFile
	var olds, news []string
	for l := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 2 {
			continue
		}
		mf := &mainFile{status: f[0][0], class: map[string]lineClass{}, sha: map[string]string{}, counts: map[lineClass]int{}}
		switch mf.status {
		case 'A':
			mf.path = f[1]
		case 'D':
			mf.path, mf.oldPath = f[1], f[1]
		case 'R', 'C':
			mf.oldPath, mf.path = f[1], f[2]
		default:
			mf.path, mf.oldPath = f[1], f[1]
		}
		mf.category = mainCategory(cfg, mf.path, mf.status)
		mf.generated = mf.category == "Generated"
		if mf.oldPath != "" {
			olds = append(olds, mf.oldPath)
		}
		if mf.status != 'D' {
			news = append(news, mf.path)
		}
		files = append(files, mf)
	}
	oldTexts, err := g.readFiles(base, olds)
	if err != nil {
		return nil, err
	}
	newTexts, err := g.readFiles(head, news)
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "v1review-main-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	diffs := map[*mainFile]fileDiff{}
	var all []fileDiff
	for _, mf := range files {
		var newText string
		if mf.status != 'D' {
			newText = newTexts[mf.path]
		}
		if mf.hunks, err = diffTexts(tmp, mf.path, oldTexts[mf.oldPath], newText); err != nil {
			return nil, err
		}
		d := fileDiff{oldPath: mf.oldPath}
		if mf.status != 'D' {
			d.newPath = mf.path
		}
		for _, h := range mf.hunks {
			for _, l := range h.lines {
				switch l.kind {
				case '-':
					d.removed = append(d.removed, diffLine{n: l.oldN, text: l.text})
				case '+':
					d.added = append(d.added, diffLine{n: l.newN, text: l.text})
				}
			}
		}
		mf.gone, mf.added = len(d.removed), len(d.added)
		if mf.status == 'D' && strings.HasSuffix(mf.path, ".go") && !isTestFile(mf.path) {
			for name := range goDecls(oldTexts[mf.oldPath]) {
				mf.deletedDecls = append(mf.deletedDecls, name)
			}
			sort.Strings(mf.deletedDecls)
		}
		diffs[mf] = d
		all = append(all, d)
	}
	corpus, err := loadBaselineCorpus(g, cfg, all)
	if err != nil {
		return nil, err
	}

	for _, mf := range files {
		if mf.generated {
			continue
		}
		fr, err := r.classifyFile(g, cfg, corpus, blameAt, diffs[mf])
		if err != nil {
			return nil, err
		}
		for _, cl := range fr.lines {
			key := fmt.Sprintf("+%d", cl.n)
			if cl.removed {
				key = fmt.Sprintf("-%d", cl.n)
				mf.sha[key] = cl.sha
			}
			mf.class[key] = cl.class
			if cl.class != classTrivial {
				mf.counts[cl.class]++
			}
		}
		// The baseline report's folding works on buckets: mark flagged lines
		// as this PR's and everything expected as other work.
		for hi := range mf.hunks {
			for li := range mf.hunks[hi].lines {
				l := &mf.hunks[hi].lines[li]
				if l.kind == ' ' {
					continue
				}
				l.bucket = bucketOther
				if mf.class[lineKey(*l)] == classFlagged {
					l.bucket = bucketPR
				}
			}
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		ci, cj := indexOf(mainCategories, files[i].category), indexOf(mainCategories, files[j].category)
		if ci != cj {
			return ci < cj
		}
		if files[i].needsLook() != files[j].needsLook() {
			return files[i].needsLook() > files[j].needsLook()
		}
		return files[i].path < files[j].path
	})
	return &mainView{base: base, files: files, rep: r}, nil
}

func indexOf(ss []string, s string) int {
	for i, x := range ss {
		if x == s {
			return i
		}
	}
	return len(ss)
}

// mainClassName is the short label a chip shows for a line's class.
func (r *baselineReport) mainChip(mf *mainFile, l bline) (cls, text, title string) {
	c := mf.class[lineKey(l)]
	sha := mf.sha[lineKey(l)]
	switch c {
	case classMigration:
		return "o", "migration " + r.labelLink(sha, r.labelFor(sha)), "removes code the kind's migration added: " + r.main.rep.subjects[sha]
	case classRestored:
		return "o", "0.24", "restores a line the renamed 0.24 file had"
	case classMoved:
		return "o", "0.24 elsewhere", "a line 0.24 had in another file"
	case classRenamed:
		return "o", "rename", "same line with the kind renamed"
	case classReformatted:
		return "o", "gofmt", "same line, whitespace only"
	case classLegacyRef:
		return "o", "alpha ref", "removes a reference to the alpha kind"
	case classTrivial:
		return "o", "", ""
	}
	if l.kind == '-' {
		return "r", "removes " + r.labelLink(sha, r.labelFor(sha)), "removes code that is not the kind's migration: " + r.main.rep.subjects[sha]
	}
	return "r", "new", "a line neither 0.24 nor the migration explains"
}

// labelFor is label, using the main view's subjects as well.
func (r *baselineReport) labelFor(sha string) string {
	if _, ok := r.subjects[sha]; !ok && r.main != nil {
		if s, ok := r.main.rep.subjects[sha]; ok {
			r.subjects[sha] = s
		}
	}
	return r.label(sha)
}

func (r *baselineReport) writeMainTab(p func(string, ...any)) {
	e := html.EscapeString
	m := r.main
	p(`<p class="muted">The PR's diff against <code>%s</code>, the same diff GitHub shows, with every changed line labelled. Expected lines are grey: code the migration added being removed, 0.24 lines coming back, renames and gofmt. <span class="chip r">orange</span> lines are what neither explains and need a reviewer. Fully expected hunks are folded.</p>`+"\n", e(m.base))
	if r.notes != nil && strings.TrimSpace(r.notes.Main.Synopsis) != "" {
		p("<h2>Reviewer synopsis</h2>\n<div class=\"notes\">%s</div>\n", renderText(r.notes.Main.Synopsis, r.repoURL))
	}

	var tot [classFlagged + 1]int
	added, gone, look, prose := 0, 0, 0, 0
	for _, f := range m.files {
		for c, n := range f.counts {
			tot[c] += n
		}
		added += f.added
		gone += f.gone
		look += f.needsLook()
		if f.prose() {
			prose += f.flagged()
		}
	}
	p("<p><b>%d code lines need a look</b>, plus %d changed doc lines to read. Of %d removed and %d added lines across %d files: %d remove migration code, %d alpha refs, %d restore 0.24 (%d more from other 0.24 files), %d renames, %d gofmt.</p>\n",
		look, prose, gone, added, len(m.files), tot[classMigration], tot[classLegacyRef], tot[classRestored], tot[classMoved], tot[classRenamed], tot[classReformatted])

	bySHA := map[string]int{}
	for _, f := range m.files {
		for k, sha := range f.sha {
			if f.class[k] != classTrivial {
				bySHA[sha]++
			}
		}
	}
	// Group the removed lines by where the code came from, using the
	// baseline report's buckets: the kind's migration, other kinds'
	// migrations, 0.24 code, or other work since 0.24.
	groups := []struct {
		b     bucket
		title string
	}{
		{bucketResidue, "This kind's migration (expected)"},
		{bucketSibling, "Other kinds' migrations"},
		{bucketOther, "Other work since 0.24"},
		{bucketMoved, "0.24 code"},
		{bucketPR, "This PR"},
		{bucketUnknown, "Unattributed"},
	}
	byBucket := map[bucket][]string{}
	sum := map[bucket]int{}
	for sha, n := range bySHA {
		b := bucketUnknown
		if sha != "" {
			b = r.classify(sha)
		}
		byBucket[b] = append(byBucket[b], sha)
		sum[b] += n
	}
	p("<h2>Removed code, by where it came from</h2>\n<table class=\"files\"><tr><th>origin</th><th>lines removed</th></tr>\n")
	for _, gr := range groups {
		shas := byBucket[gr.b]
		if len(shas) == 0 {
			continue
		}
		sort.Slice(shas, func(i, j int) bool {
			return bySHA[shas[i]] > bySHA[shas[j]] || bySHA[shas[i]] == bySHA[shas[j]] && shas[i] < shas[j]
		})
		var items []string
		for _, sha := range shas {
			subj := m.rep.subjects[sha]
			if sha == "" {
				subj = "unattributed"
			}
			items = append(items, fmt.Sprintf("<div>%s <span class=\"muted\">%d</span></div>", renderInline(subj, r.repoURL), bySHA[sha]))
		}
		p("<tr><td><details class=\"inline\"><summary><span class=\"chip %s\">%s</span> %d commits</summary>%s</details></td><td class=\"n\">%d</td></tr>\n",
			gr.b.class(), e(gr.title), len(shas), strings.Join(items, ""), sum[gr.b])
	}
	p("</table>\n")

	p("<h2>Files</h2>\n<table class=\"files\"><tr><th>file</th><th>group</th><th>code lines to check</th><th>removed</th><th>added</th></tr>\n")
	for _, f := range m.files {
		p("<tr><td><a href=\"#m-%s\"><code>%s</code></a></td><td>%s</td><td class=\"n\">%s</td><td class=\"n\">%d</td><td class=\"n\">%d</td></tr>\n",
			anchorID(f.path), e(f.path), e(f.category), countCellP(f.needsLook()), f.gone, f.added)
	}
	p("</table>\n")

	p(`<div class="toolbar"><button onclick="setAll('details.file',true)">Expand all</button><button onclick="setAll('details.file',false)">Collapse all</button><button onclick="setAll('details.test',false)">Collapse tests, docs and generated</button><button onclick="setAll('details.test',true)">Expand tests, docs and generated</button></div>` + "\n")
	group := ""
	for _, f := range m.files {
		if f.category != group {
			group = f.category
			p("<div class=\"group\">%s</div>\n", e(group))
		}
		r.writeMainFile(p, f)
	}
}

func countCellP(n int) string {
	if n == 0 {
		return "0"
	}
	return fmt.Sprintf(`<span class="chip r">%d</span>`, n)
}

func (r *baselineReport) writeMainFile(p func(string, ...any), f *mainFile) {
	e := html.EscapeString
	fn := r.notes.mainFile(f.path)
	test := f.category == "Tests and fixtures" || f.generated || f.prose()
	open := !test && f.needsLook() > 0 || len(fn.Lines) > 0
	cls := "file"
	if test {
		cls += " test"
	}
	attr := ""
	if open {
		attr = " open"
	}
	label := map[byte]string{'A': "added", 'D': "deleted", 'R': "renamed from " + f.oldPath}[f.status]
	p("<details class=\"%s\" id=\"m-%s\"%s><summary><span class=\"path code\">%s</span><span class=\"muted\">%s</span>",
		cls, anchorID(f.path), attr, e(f.path), e(label))
	if fn.Summary != "" || len(fn.Lines) > 0 {
		p(`<span class="chip" style="background:var(--note);border:1px solid var(--note-border)">%d notes</span>`, len(fn.Lines)+min(1, len(fn.Summary)))
	}
	if n := f.needsLook(); n > 0 {
		p(`<span class="chip r">%d need a look</span>`, n)
	} else if f.prose() && f.flagged() > 0 {
		p(`<span class="chip o">%d lines to read</span>`, f.flagged())
	}
	p(`<span class="muted">−%d +%d</span>`, f.gone, f.added)
	p("</summary><div class=\"body\">\n")

	var unplaced []lineNote
	r.lineNotes, unplaced = placeLineNotes(fn, f.hunks)
	if strings.TrimSpace(fn.Summary) != "" || len(unplaced) > 0 {
		p("<div class=\"notes\">%s", renderText(fn.Summary, r.repoURL))
		for _, ln := range unplaced {
			p("<p><i>Line note that no longer matches its line (%s):</i></p>%s", e(fmt.Sprintf("new %d, old %d, %q", ln.New, ln.Old, ln.Match)), renderText(ln.Note, r.repoURL))
		}
		p("</div>\n")
	}
	if len(f.deletedDecls) > 0 {
		p("<div class=\"decls\"><span class=\"muted\">Declarations deleted with this file (each needs a reason, a fix that lived only here is lost with it):</span> <code>%s</code></div>\n", e(strings.Join(f.deletedDecls, ", ")))
	}
	if f.generated {
		p("<div class=\"muted\">Generated. Check with <code>make generate manifests manifest-bundle helm-update-snapshots</code> and a clean diff.</div></div></details>\n")
		return
	}
	if len(f.hunks) == 0 {
		p("<div class=\"muted\">No text changes.</div></div></details>\n")
		return
	}

	p("<div class=\"diffwrap\"><table class=\"diff code\">\n")
	row := func(l bline, last string) string {
		if l.kind == ' ' {
			p("<tr><td class=\"ln\">%d</td><td class=\"ln\">%d</td><td class=\"who\"></td><td class=\"sg\"> </td><td class=\"code\">%s</td></tr>\n", l.oldN, l.newN, e(l.text))
			r.writeNotes(p, l)
			return ""
		}
		c, text, title := r.mainChip(f, l)
		who := ""
		if text != last && text != "" {
			who = fmt.Sprintf(`<span class="chip %s">%s</span>`, c, text)
		}
		sign, kind, oldN, newN := "+", "add", "", fmt.Sprint(l.newN)
		if l.kind == '-' {
			sign, kind, oldN, newN = "−", "del", fmt.Sprint(l.oldN), ""
		}
		p("<tr class=\"%s %s\" title=\"%s\"><td class=\"ln\">%s</td><td class=\"ln\">%s</td><td class=\"who\">%s</td><td class=\"sg\">%s</td><td class=\"code\">%s</td></tr>\n",
			c, kind, e(title), oldN, newN, who, sign, e(l.text))
		r.writeNotes(p, l)
		return text
	}
	rows := func(lines []bline) {
		last := ""
		for _, l := range lines {
			last = row(l, last)
		}
	}
	for _, h := range f.hunks {
		bs := h.buckets()
		if bs[bucketPR] == 0 && !r.hasNotes(h.lines) {
			n := 0
			for _, l := range h.lines {
				if l.kind != ' ' {
					n++
				}
			}
			p("<tbody><tr class=\"fold\"><td colspan=\"5\">⋯ %d expected changed lines (%s), click to show</td></tr></tbody><tbody class=\"folded\">\n", n, e(r.mainHunkSummary(f, h)))
			rows(h.lines)
			p("</tbody>\n")
			continue
		}
		p("<tbody><tr class=\"hh\"><td colspan=\"5\">%s</td></tr>\n", e(h.header))
		last := ""
		for _, seg := range collapseRunsKeep(h.lines) {
			if len(seg.folded) > 0 && !r.hasNotes(seg.folded) {
				p("</tbody><tbody><tr class=\"fold\"><td colspan=\"5\">⋯ %d lines of context or expected changes, click to show</td></tr></tbody><tbody class=\"folded\">\n", len(seg.folded))
				rows(seg.folded)
				p("</tbody><tbody>\n")
				last = ""
				continue
			}
			if len(seg.folded) > 0 {
				rows(seg.folded)
				last = ""
				continue
			}
			last = row(seg.line, last)
		}
		p("</tbody>\n")
	}
	p("</table></div></div></details>\n")
}

func (r *baselineReport) writeNotes(p func(string, ...any), l bline) {
	for _, n := range r.lineNotes[lineKey(l)] {
		p("<tr class=\"note\"><td colspan=\"3\"></td><td colspan=\"2\">%s</td></tr>\n", renderText(n, r.repoURL))
	}
}

func (r *baselineReport) mainHunkSummary(f *mainFile, h bhunk) string {
	seen := map[string]bool{}
	var out []string
	for _, l := range h.lines {
		if l.kind == ' ' {
			continue
		}
		var s string
		switch f.class[lineKey(l)] {
		case classMigration:
			s = "removes migration code"
		case classRestored, classMoved:
			s = "restores 0.24"
		case classRenamed:
			s = "rename"
		case classReformatted:
			s = "gofmt"
		case classLegacyRef:
			s = "alpha refs"
		default:
			continue
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}
