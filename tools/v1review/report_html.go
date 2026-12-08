package main

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"regexp"
	"sort"
	"strings"
)

var prNumber = regexp.MustCompile(`\(#(\d+)\)\s*$`)

// label is the short commit name shown beside a line: the PR number from
// the subject when there is one, else the short sha.
func (r *baselineReport) label(sha string) string {
	if sha == "" {
		return ""
	}
	if m := prNumber.FindStringSubmatch(r.subjects[sha]); m != nil {
		return "#" + m[1]
	}
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func isTestFile(p string) bool {
	return strings.HasSuffix(p, "_test.go") || strings.Contains(p, "/testutils/") || strings.Contains(p, "/mocks/")
}

func (b bucket) class() string {
	return [...]string{"o", "p", "r", "u", "m", "x"}[b]
}

func (b bucket) name() string {
	return [...]string{"other work", "this PR", "migration leftover", "unattributed", "moved in file", "another kind's migration"}[b]
}

const htmlHead = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
:root{--link:#0969da;--bg:#fff;--fg:#1f2328;--muted:#656d76;--border:#d0d7de;--panel:#f6f8fa;
--r:#ffe2d6;--r-strong:#c4432b;--p:#ddf4ff;--p-strong:#0969da;--o:#f6f8fa;--o-strong:#8c959f;--m:#f6f8fa;--del:#cf222e;--add:#1a7f37;
--delbg:#ffebe9;--addbg:#dafbe1;--note:#fff8c5;--note-border:#d4a72c}
@media (prefers-color-scheme: dark){:root:not([data-theme="light"]){--link:#58a6ff;--bg:#0d1117;--fg:#e6edf3;--muted:#8d96a0;--border:#30363d;--panel:#161b22;
--r:#4a2318;--r-strong:#ff8f6b;--p:#0c2d4d;--p-strong:#58a6ff;--o:#161b22;--o-strong:#6e7681;--m:#161b22;--del:#ff7b72;--add:#3fb950;
--delbg:#3c1618;--addbg:#12261e;--note:#2e2a14;--note-border:#9e7c1c}}
body{background:var(--bg);color:var(--fg);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:0 auto;max-width:1400px;padding:16px}
h1{font-size:22px;margin:0 0 4px} h2{font-size:17px;margin:24px 0 8px}
a{color:var(--link);text-decoration:none} a:hover{text-decoration:underline}
details.inline>summary{cursor:pointer;color:var(--muted);margin:6px 0}
.muted{color:var(--muted)} code,.code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px}
.legend span,.chip{display:inline-block;border-radius:4px;padding:1px 7px;margin:2px 4px 2px 0;font-size:12px}
.chip.r,.legend .r{background:var(--r);color:var(--r-strong);border:1px solid var(--r-strong)}
.chip.p,.legend .p{background:var(--p);color:var(--p-strong);border:1px solid var(--p-strong)}
.chip.o,.chip.m,.chip.u,.chip.x,.legend .o{background:var(--o);color:var(--o-strong);border:1px solid var(--border)}
table.files{border-collapse:collapse;width:100%%;font-size:13px} table.files td,table.files th{border-bottom:1px solid var(--border);padding:3px 8px;text-align:left}
table.files td.n{text-align:right;font-variant-numeric:tabular-nums}
details.file{border:1px solid var(--border);border-radius:6px;margin:10px 0;background:var(--bg)}
details.file>summary{cursor:pointer;padding:8px 12px;background:var(--panel);border-radius:6px;list-style:none;display:flex;gap:10px;align-items:center;flex-wrap:wrap}
details.file[open]>summary{border-bottom:1px solid var(--border);border-radius:6px 6px 0 0}
details.file>summary::before{content:"▸";color:var(--muted)} details.file[open]>summary::before{content:"▾"}
.path{font-weight:600} .body{padding:8px 12px}
.decls{margin:4px 0 10px} .decls div{margin:2px 0}
.diffwrap{overflow-x:auto;border:1px solid var(--border);border-radius:6px;margin:8px 0}
table.diff{border-collapse:collapse;width:100%%}
table.diff td{padding:0 6px;white-space:pre;vertical-align:top}
td.ln{color:var(--muted);text-align:right;user-select:none;width:1%%;font-size:11px}
td.sg{width:1%%;user-select:none} td.who{width:1%%;color:var(--muted);font-size:11px;text-align:right;user-select:none}
tr.hh td{background:var(--panel);color:var(--muted)}
tr.del td{background:var(--delbg)} tr.add td{background:var(--addbg)}
td.sg{font-weight:700}
tr.del td.sg{color:var(--del)} tr.add td.sg{color:var(--add)}
tr.r td:first-child{box-shadow:inset 5px 0 var(--r-strong)} tr.p td:first-child{box-shadow:inset 5px 0 var(--p-strong)}
tr.o td:first-child,tr.x td:first-child,tr.m td:first-child,tr.u td:first-child{box-shadow:inset 5px 0 var(--o-strong)}
td.who .chip{margin:0;padding:0 5px;font-size:11px}
.chip a{color:inherit}
tr.note td{background:var(--note);white-space:normal;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;font-size:13px;border-left:3px solid var(--note-border);padding:4px 10px}
tr.note td p{margin:2px 0}
.notes{background:var(--note);border:1px solid var(--note-border);border-radius:6px;padding:4px 14px;margin:10px 0}
.notes p,.notes ul{margin:6px 0}
td.who{text-align:left!important;min-width:48px}
tr.fold td{background:var(--panel);color:var(--muted);cursor:pointer;font-style:italic} tr.fold:hover td{color:var(--fg)}
tbody.folded{display:none} tbody.folded.show{display:table-row-group}
.toolbar{position:sticky;top:0;background:var(--bg);padding:8px 0;border-bottom:1px solid var(--border);z-index:1;display:flex;gap:8px;flex-wrap:wrap}
button{font:inherit;font-size:12px;padding:3px 10px;border:1px solid var(--border);border-radius:6px;background:var(--panel);color:var(--fg);cursor:pointer}
.group{margin-top:20px;font-weight:600;color:var(--muted);text-transform:uppercase;font-size:12px;letter-spacing:.04em}
.subj{font-size:12px;margin:4px 0}
.tabs{display:flex;gap:4px;border-bottom:1px solid var(--border);margin:12px 0 4px}
.tabs .tab{border:1px solid var(--border);border-bottom:none;border-radius:6px 6px 0 0;background:var(--bg);color:var(--muted);font-size:14px;padding:6px 16px;margin-bottom:-1px}
.tabs .tab.on{color:var(--fg);font-weight:600;background:var(--bg);border-bottom:1px solid var(--bg)}
</style></head><body>
`

const htmlScript = `<script>
document.addEventListener('click',function(e){var t=e.target.closest('tr.fold');if(!t)return;var b=t.parentNode.nextElementSibling;if(b)b.classList.toggle('show');});
function setAll(sel,open){document.querySelectorAll('.pane:not([hidden]) '+sel).forEach(function(d){d.open=open;});}
function show(t){document.querySelectorAll('.pane').forEach(function(p){p.hidden=p.id!=='pane-'+t;});document.querySelectorAll('.tabs .tab').forEach(function(b){b.classList.toggle('on',b.dataset.tab===t);});try{history.replaceState(null,'','#'+t);}catch(e){}}
document.querySelectorAll('.tabs .tab').forEach(function(b){b.addEventListener('click',function(){show(b.dataset.tab);});});
var h=location.hash.slice(1);if(h==='main'||h.indexOf('m-')===0){show('main');if(h!=='main'){var el=document.getElementById(h);if(el){el.open=true;el.scrollIntoView();}}}
</script></body></html>`

func (r *baselineReport) writeHTML(out io.Writer) error {
	w := bufio.NewWriter(out)
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	e := html.EscapeString
	short := func(sha string) string {
		if len(sha) > 8 {
			return sha[:8]
		}
		return sha
	}

	p(htmlHead, e(r.cfg.Kind+" review"))
	p("<h1>%s: <code>%s</code></h1>\n", e(r.cfg.Kind), e(r.head))
	if r.main != nil {
		p(`<div class="tabs"><button class="tab on" data-tab="base">vs 0.24</button><button class="tab" data-tab="main">vs main</button></div>` + "\n")
	}
	p("<div class=\"pane\" id=\"pane-base\">\n")
	p(`<div class="muted"><code>%s</code> (<code>%s</code>) compared with 0.24 (<code>%s</code>) after the kind's rename rules. Side by side: <code>git difftool -d %s %s</code>.</div>`+"\n",
		e(r.head), short(r.headSHA), e(r.cfg.Baseline), short(r.aSHA), short(r.bSHA))
	p(`<p class="legend">Rows read like any diff: <b style="color:var(--del)">−</b> red = only in 0.24 (gone on the branch), <b style="color:var(--add)">+</b> green = only on the branch. The left edge and the chip say which commit made the line differ: <span class="r">migration leftover</span> (%s) · <span class="p">this PR</span> · <span class="o">other work since 0.24</span> (folded). Chips link to the PR. Hover a line for the commit subject.</p>`+"\n",
		e(strings.Join(sortedValues(r.migration), ", ")))
	if r.notes != nil && strings.TrimSpace(r.notes.Synopsis) != "" {
		p("<h2>Reviewer synopsis</h2>\n<div class=\"notes\">%s</div>\n", renderText(r.notes.Synopsis, r.repoURL))
	}

	var tot [numBuckets]int
	for _, f := range r.files {
		for b, n := range f.counts {
			tot[b] += n
		}
	}
	p("<p><b>%d migration-leftover lines</b>, %d from this PR, %d from other work since 0.24, %d from other kinds' migrations, %d moved within a file, across %d files.</p>\n",
		tot[bucketResidue], tot[bucketPR], tot[bucketOther], tot[bucketSibling], tot[bucketMoved], len(r.files))

	if len(r.legacy) > 0 {
		p("<h2>Legacy names left in <code>api/ngrok/v1</code></h2>\n<p class=\"muted\">The diffs skip <code>api/</code>, and these lines become CRD descriptions that <code>kubectl explain</code> shows. Fix each one or confirm it is meant, such as migration history.</p><div class=\"decls\">\n")
		for _, h := range r.legacy {
			p("<div><code>%s:%d</code> <span class=\"chip r code\">%s</span></div>\n", e(h.Path), h.Line, e(h.Text))
		}
		p("</div>\n")
	}
	p("<h2>Where the differences come from</h2>\n")
	p(`<p class="muted">Every changed line (moved lines aside) grouped by the commit that last touched it. Leftover and this-PR rows need review. Other-work rows are features and fixes since 0.24 that the branch should keep. Other-kind rows are another kind's dual-kind code that its own cleanup removes.</p>` + "\n")
	p("<table class=\"files\"><tr><th>group</th><th>commit</th><th>lines</th><th>in code</th><th>files</th></tr>\n")
	for _, cg := range r.commitGroups() {
		subj := r.subjects[cg.sha]
		if cg.bucket == bucketSibling {
			subj += " (" + r.sibling[cg.sha] + ")"
		}
		if cg.sha == "" {
			subj = "unattributed"
		}
		p("<tr><td><span class=\"chip %s\">%s</span></td><td>%s</td><td class=\"n\">%d</td><td class=\"n\">%d</td><td class=\"n\" title=\"%s\">%d</td></tr>\n",
			cg.bucket.class(), e(cg.bucket.name()), renderInline(subj, r.repoURL), cg.lines, cg.code, e(strings.Join(cg.files, "\n")), len(cg.files))
	}
	p("</table>\n")

	if len(r.keepers) > 0 {
		p("<h2>Did the work since 0.24 survive?</h2>\n")
		p(`<p class="muted">For each commit since 0.24 that touched these files (not a migration, not this PR): how many of the lines it added are on the PR base, and how many of those the branch still has, anywhere in the reviewed files. Files the branch deletes are left out. A drop means code was lost in the restore or the cleanup, or rewritten on purpose; check the missing lines.</p>` + "\n")
		p("<table class=\"files\"><tr><th>commit</th><th>on base</th><th>on branch</th><th>missing (first few)</th></tr>\n")
		for _, k := range r.keepers {
			miss := ""
			if len(k.missing) > 0 {
				var items []string
				for _, m := range k.missing {
					items = append(items, "<div><code>"+e(m)+"</code></div>")
				}
				miss = fmt.Sprintf("<details class=\"inline\"><summary>%d lines</summary>%s</details>", k.onBase-k.onHead, strings.Join(items, ""))
			}
			cell := fmt.Sprint(k.onHead)
			if k.onHead < k.onBase {
				cell = fmt.Sprintf(`<span class="chip r">%d</span>`, k.onHead)
			}
			p("<tr><td>%s</td><td class=\"n\">%d</td><td class=\"n\">%s</td><td>%s</td></tr>\n", renderInline(r.subjects[k.sha], r.repoURL), k.onBase, cell, miss)
		}
		p("</table>\n")
	}

	byFile := map[string][]declDiff{}
	for _, f := range r.files {
		for _, d := range f.onlyHead {
			if d.bucket == bucketResidue {
				byFile[f.pair.path()] = append(byFile[f.pair.path()], d)
			}
		}
	}
	if len(byFile) > 0 {
		p("<h2>Declarations the migration commit added that are still on the branch</h2>\n")
		var codePaths, testPaths []string
		for k := range byFile {
			if isTestFile(k) {
				testPaths = append(testPaths, k)
			} else {
				codePaths = append(codePaths, k)
			}
		}
		sort.Strings(codePaths)
		sort.Strings(testPaths)
		list := func(paths []string) {
			p("<div class=\"decls\">\n")
			for _, path := range paths {
				var names []string
				for _, d := range byFile[path] {
					names = append(names, `<span class="chip r code">`+e(d.name)+`</span>`)
				}
				p("<div><a href=\"#%s\"><code>%s</code></a> %s</div>\n", anchorID(path), e(path), strings.Join(names, " "))
			}
			p("</div>\n")
		}
		list(codePaths)
		if len(testPaths) > 0 {
			p("<details class=\"inline\"><summary>In tests (%d files)</summary>\n", len(testPaths))
			list(testPaths)
			p("</details>\n")
		}
	}

	var code, tests []*fileResult
	for _, f := range r.files {
		if isTestFile(f.pair.path()) {
			tests = append(tests, f)
		} else {
			code = append(code, f)
		}
	}

	p("<h2>Files</h2>\n<table class=\"files\"><tr><th>file</th><th>0.24 file</th><th>leftover</th><th>this PR</th><th>other</th></tr>\n")
	for _, f := range append(append([]*fileResult{}, code...), tests...) {
		p("<tr><td><a href=\"#%s\"><code>%s</code></a></td><td>%s</td><td class=\"n\">%s</td><td class=\"n\">%d</td><td class=\"n\">%d</td></tr>\n",
			anchorID(f.pair.path()), e(f.pair.path()), e(basePathLabel(f.pair)), countCell(f.counts[bucketResidue]), f.counts[bucketPR], f.counts[bucketOther]+f.counts[bucketSibling]+f.counts[bucketMoved])
	}
	p("</table>\n")

	p(`<div class="toolbar"><button onclick="setAll('details.file',true)">Expand all</button><button onclick="setAll('details.file',false)">Collapse all</button><button onclick="setAll('details.test',false)">Collapse tests</button><button onclick="setAll('details.test',true)">Expand tests</button></div>` + "\n")

	p("<div class=\"group\">Code</div>\n")
	for _, f := range code {
		r.writeHTMLFile(p, f, false)
	}
	if len(tests) > 0 {
		p("<div class=\"group\">Tests (collapsed)</div>\n")
		for _, f := range tests {
			r.writeHTMLFile(p, f, true)
		}
	}
	p("</div>\n")
	if r.main != nil {
		p("<div class=\"pane\" id=\"pane-main\" hidden>\n")
		r.writeMainTab(p)
		p("</div>\n")
	}
	p("%s", htmlScript)
	return w.Flush()
}

func countCell(n int) string {
	if n == 0 {
		return "0"
	}
	return fmt.Sprintf(`<span class="chip r">%d</span>`, n)
}

func basePathLabel(p pairFile) string {
	switch {
	case p.base == "":
		return "new since 0.24"
	case p.head == "":
		return p.base + " (gone on branch)"
	case p.base == p.head:
		return "same path"
	}
	return p.base
}

func anchorID(path string) string {
	return "f-" + strings.NewReplacer("/", "-", ".", "-", "_", "-").Replace(path)
}

func (r *baselineReport) writeHTMLFile(p func(string, ...any), f *fileResult, test bool) {
	e := html.EscapeString
	open := !test && (f.counts[bucketResidue] > 0 || f.counts[bucketPR] > 0) || len(r.notes.file(f.pair.path()).Lines) > 0
	cls := "file"
	if test {
		cls += " test"
	}
	attr := ""
	if open {
		attr = " open"
	}
	p("<details class=\"%s\" id=\"%s\"%s><summary><span class=\"path code\">%s</span><span class=\"muted\">%s</span>",
		cls, anchorID(f.pair.path()), attr, e(f.pair.path()), e(basePathLabel(f.pair)))
	if fn := r.notes.file(f.pair.path()); fn.Summary != "" || len(fn.Lines) > 0 {
		p(`<span class="chip" style="background:var(--note);border:1px solid var(--note-border)">%d notes</span>`, len(fn.Lines)+min(1, len(fn.Summary)))
	}
	if n := f.counts[bucketResidue]; n > 0 {
		p(`<span class="chip r">%d leftover</span>`, n)
	}
	if n := f.counts[bucketPR]; n > 0 {
		p(`<span class="chip p">%d this PR</span>`, n)
	}
	if n := f.counts[bucketOther] + f.counts[bucketSibling] + f.counts[bucketMoved]; n > 0 {
		p(`<span class="chip o">%d other</span>`, n)
	}
	p("</summary><div class=\"body\">\n")
	fn := r.notes.file(f.pair.path())
	var unplaced []lineNote
	r.lineNotes, unplaced = placeLineNotes(fn, f.hunks)
	if strings.TrimSpace(fn.Summary) != "" || len(unplaced) > 0 {
		p("<div class=\"notes\">%s", renderText(fn.Summary, r.repoURL))
		for _, ln := range unplaced {
			p("<p><i>Line note that no longer matches its line (%s):</i></p>%s", e(fmt.Sprintf("new %d, old %d, %q", ln.New, ln.Old, ln.Match)), renderText(ln.Note, r.repoURL))
		}
		p("</div>\n")
	}

	decls := func(title string, ds []declDiff) {
		if len(ds) == 0 {
			return
		}
		var chips []string
		for _, d := range ds {
			t := e(d.bucket.name())
			if s := r.subjects[d.sha]; s != "" {
				t += ": " + e(s)
			}
			chips = append(chips, fmt.Sprintf(`<span class="chip %s code" title="%s">%s</span>`, d.bucket.class(), t, e(d.name)))
		}
		p("<div><span class=\"muted\">%s:</span> %s</div>\n", title, strings.Join(chips, " "))
	}
	p("<div class=\"decls\">\n")
	decls("Only on the branch", f.onlyHead)
	decls("Only in 0.24", f.onlyBase)
	if len(f.changed) > 0 {
		p("<div><span class=\"muted\">In both, body changed:</span> <code>%s</code></div>\n", e(strings.Join(f.changed, ", ")))
	}
	p("</div>\n")

	if len(f.hunks) == 0 {
		p("<div class=\"muted\">Identical to the renamed 0.24 file.</div></div></details>\n")
		return
	}

	p("<div class=\"diffwrap\"><table class=\"diff code\">\n")
	shas := map[string]bool{}
	for _, h := range f.hunks {
		bs := h.buckets()
		otherOnly := bs[bucketResidue] == 0 && bs[bucketPR] == 0 && bs[bucketUnknown] == 0
		if otherOnly && !r.hasNotes(h.lines) {
			n := 0
			for _, l := range h.lines {
				if l.kind != ' ' {
					n++
				}
			}
			p("<tbody><tr class=\"fold\"><td colspan=\"5\">⋯ %d changed lines from other work since 0.24 (%s), click to show</td></tr></tbody><tbody class=\"folded\">\n",
				n, e(r.hunkCommits(h)))
			r.writeHTMLRows(p, h.lines, shas)
			p("</tbody>\n")
			continue
		}
		p("<tbody><tr class=\"hh\"><td colspan=\"5\">%s</td></tr>\n", e(h.header))
		last := ""
		for _, seg := range collapseRunsKeep(h.lines) {
			if len(seg.folded) > 0 && r.hasNotes(seg.folded) {
				r.writeHTMLRows(p, seg.folded, shas)
				last = ""
				continue
			}
			if len(seg.folded) > 0 {
				p("</tbody><tbody><tr class=\"fold\"><td colspan=\"5\">⋯ %d lines of context or other work, click to show</td></tr></tbody><tbody class=\"folded\">\n", len(seg.folded))
				r.writeHTMLRows(p, seg.folded, shas)
				p("</tbody><tbody>\n")
				last = ""
				continue
			}
			last = r.writeHTMLRow(p, seg.line, last, shas)
		}
		p("</tbody>\n")
	}
	p("</table></div>\n")

	var subs []string
	for sha := range shas {
		if s := r.subjects[sha]; s != "" {
			subs = append(subs, s)
		}
	}
	sort.Strings(subs)
	if len(subs) > 0 {
		p("<div class=\"subj muted\">Commits: %s</div>\n", e(strings.Join(subs, " · ")))
	}
	p("</div></details>\n")
}

func (r *baselineReport) hunkCommits(h bhunk) string {
	seen := map[string]bool{}
	var out []string
	for _, l := range h.lines {
		if l.kind == ' ' || seen[l.sha] {
			continue
		}
		seen[l.sha] = true
		if lb := r.label(l.sha); lb != "" {
			out = append(out, lb)
		} else if l.bucket == bucketMoved {
			out = append(out, "moved")
		}
	}
	return strings.Join(out, ", ")
}

func (r *baselineReport) writeHTMLRows(p func(string, ...any), lines []bline, shas map[string]bool) {
	last := ""
	for _, l := range lines {
		last = r.writeHTMLRow(p, l, last, shas)
	}
}

// writeHTMLRow writes one diff row and returns the commit label shown, so
// a run of lines from one commit names it only once.
func (r *baselineReport) writeHTMLRow(p func(string, ...any), l bline, last string, shas map[string]bool) string {
	e := html.EscapeString
	if l.kind == ' ' {
		p("<tr><td class=\"ln\">%d</td><td class=\"ln\">%d</td><td class=\"who\"></td><td class=\"sg\"> </td><td class=\"code\">%s</td></tr>\n", l.oldN, l.newN, e(l.text))
		for _, n := range r.lineNotes[lineKey(l)] {
			p("<tr class=\"note\"><td colspan=\"3\"></td><td colspan=\"2\">%s</td></tr>\n", renderText(n, r.repoURL))
		}
		return ""
	}
	if l.sha != "" {
		shas[l.sha] = true
	}
	cls := l.bucket.class() + " add"
	if l.kind == '-' {
		cls = l.bucket.class() + " del"
	}
	oldN, newN := "", ""
	if l.kind == '-' {
		oldN = fmt.Sprint(l.oldN)
	} else {
		newN = fmt.Sprint(l.newN)
	}
	lb := r.label(l.sha)
	if l.bucket == bucketMoved {
		lb = "moved"
	}
	if l.how != "" && lb != "" {
		lb += " " + l.how
	}
	who := ""
	if lb != last {
		who = fmt.Sprintf(`<span class="chip %s">%s</span>`, l.bucket.class(), r.labelLink(l.sha, lb))
	}
	title := l.bucket.name()
	if s := r.subjects[l.sha]; s != "" {
		title += ": " + s
	}
	if h := howText[l.how]; h != "" {
		title += " (" + h + ")"
	}
	sign := "+"
	if l.kind == '-' {
		sign = "−"
	}
	p("<tr class=\"%s\" title=\"%s\"><td class=\"ln\">%s</td><td class=\"ln\">%s</td><td class=\"who\">%s</td><td class=\"sg\">%s</td><td class=\"code\">%s</td></tr>\n",
		cls, e(title), oldN, newN, who, sign, e(l.text))
	for _, n := range r.lineNotes[lineKey(l)] {
		p("<tr class=\"note\"><td colspan=\"3\"></td><td colspan=\"2\">%s</td></tr>\n", renderText(n, r.repoURL))
	}
	return lb
}

type keptSegment struct {
	line   bline
	folded []bline
}

// collapseRunsKeep is collapseRuns that keeps the folded lines, so the HTML
// report can expand them on click.
func collapseRunsKeep(lines []bline) []keptSegment {
	var out []keptSegment
	i := 0
	for _, seg := range collapseRuns(lines) {
		if seg.folded > 0 {
			out = append(out, keptSegment{folded: lines[i : i+seg.folded]})
			i += seg.folded
			continue
		}
		out = append(out, keptSegment{line: seg.line})
		i++
	}
	return out
}

// labelLink links a line's commit label to its PR, or to the commit when
// the subject names no PR.
// howText explains a line's how in its tooltip.
var howText = map[string]string{
	"port":     "the branch re-applies this commit's line",
	"main":     "the PR base has this line, written by this commit",
	"copy":     "blame followed a copy; credited to the commit that wrote this file's line",
	"replaced": "this PR replaced the 0.24 line",
}

func (r *baselineReport) labelLink(sha, lb string) string {
	e := html.EscapeString
	if r.repoURL == "" || sha == "" || lb == "moved" {
		return e(lb)
	}
	lb, how, _ := strings.Cut(lb, " ")
	if how != "" {
		how = " " + how
	}
	if n, ok := strings.CutPrefix(lb, "#"); ok {
		return fmt.Sprintf(`<a href="%s/pull/%s" target="_blank">%s</a>%s`, r.repoURL, n, e(lb), e(how))
	}
	return fmt.Sprintf(`<a href="%s/commit/%s" target="_blank">%s</a>%s`, r.repoURL, sha, e(lb), e(how))
}

func (r *baselineReport) hasNotes(lines []bline) bool {
	for _, l := range lines {
		if len(r.lineNotes[lineKey(l)]) > 0 {
			return true
		}
	}
	return false
}

// renderInline escapes s and links its PR references.
func renderInline(s, repoURL string) string {
	t := html.EscapeString(s)
	if repoURL != "" {
		t = prRef.ReplaceAllString(t, `$1<a href="`+repoURL+`/pull/$2" target="_blank">#$2</a>`)
	}
	return t
}
