package main

import (
	"encoding/json"
	"io"
	"sort"
)

// The JSON report is for agents: every line a reviewer has to judge, with
// the numbers a notes file anchors to. Context lines, trivial lines, and
// lines the report folds (other work, other kinds' migrations, moves, and
// expected changes against main) are left out of "lines"; their counts are
// in "counts" and "commits". Lists are always present, empty when there is
// nothing to report.

type jsonLine struct {
	Side    string `json:"side"` // "-" (0.24 or base only) or "+" (branch only)
	Old     int    `json:"old,omitempty"`
	New     int    `json:"new,omitempty"`
	Text    string `json:"text"`
	Tag     string `json:"tag,omitempty"`   // vs 0.24: R, P or ?
	How     string `json:"how,omitempty"`   // vs 0.24: port, main, copy or replaced
	Class   string `json:"class,omitempty"` // vs main: "flagged"
	SHA     string `json:"sha,omitempty"`
	PR      string `json:"pr,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type jsonBaseFile struct {
	Path         string         `json:"path"`
	BasePath     string         `json:"basePath"`
	Counts       map[string]int `json:"counts"`
	PerCommit    map[string]int `json:"perCommit"` // short sha -> changed lines, every bucket
	OnlyBranch   []string       `json:"onlyOnBranch"`
	OnlyBaseline []string       `json:"onlyIn024"`
	Changed      []string       `json:"bodyChanged"`
	Lines        []jsonLine     `json:"lines"`
}

type jsonCommit struct {
	Tag     string `json:"tag"`
	SHA     string `json:"sha"`
	PR      string `json:"pr"`
	Subject string `json:"subject"`
	Lines   int    `json:"lines"`
	Code    int    `json:"code"`
}

type jsonKeeper struct {
	SHA     string   `json:"sha"`
	PR      string   `json:"pr"`
	Subject string   `json:"subject"`
	OnBase  int      `json:"onBase"`
	OnHead  int      `json:"onHead"`
	Missing []string `json:"missing"`
}

type jsonMainFile struct {
	Path         string     `json:"path"`
	Category     string     `json:"category"`
	Status       string     `json:"status"`
	NeedsLook    int        `json:"needsLook"`
	Flagged      int        `json:"flagged"`
	DeletedDecls []string   `json:"deletedDecls"`
	Lines        []jsonLine `json:"lines"`
}

type jsonNote struct {
	Tab   string `json:"tab"` // "vs024" or "main"
	Path  string `json:"path"`
	New   int    `json:"new,omitempty"`
	Old   int    `json:"old,omitempty"`
	Match string `json:"match,omitempty"`
	Why   string `json:"why"` // "no such line" or "file not in report"
}

type jsonOut struct {
	Kind      string         `json:"kind"`
	Head      string         `json:"head"`
	HeadSHA   string         `json:"headSHA"`
	Counts    map[string]int `json:"counts"`
	NeedsLook int            `json:"needsLook"`
	Commits   []jsonCommit   `json:"commits"`
	Keepers   []jsonKeeper   `json:"keepers"`
	Legacy    []legacyHit    `json:"legacyNamesInV1API"`
	Unplaced  []jsonNote     `json:"unplacedNotes"`
	Files     []jsonBaseFile `json:"vs024"`
	Main      struct {
		Base  string         `json:"base"`
		Files []jsonMainFile `json:"files"`
	} `json:"vsMain"`
}

func (r *baselineReport) writeJSON(out io.Writer) error {
	o := jsonOut{Kind: r.cfg.Kind, Head: r.head, HeadSHA: r.headSHA, Counts: map[string]int{}, Legacy: r.legacy,
		Commits: []jsonCommit{}, Keepers: []jsonKeeper{}, Unplaced: r.unplacedNotes(), Files: []jsonBaseFile{}}
	if o.Legacy == nil {
		o.Legacy = []legacyHit{}
	}
	for b := range numBuckets {
		o.Counts[b.tag()] = 0
	}
	for _, f := range r.files {
		jf := jsonBaseFile{Path: f.pair.path(), BasePath: f.pair.base, Counts: map[string]int{}, PerCommit: map[string]int{},
			OnlyBranch: []string{}, OnlyBaseline: []string{}, Changed: f.changed, Lines: []jsonLine{}}
		if jf.Changed == nil {
			jf.Changed = []string{}
		}
		for b := range numBuckets {
			jf.Counts[b.tag()] = f.counts[b]
			o.Counts[b.tag()] += f.counts[b]
		}
		for sha, n := range f.bySHA {
			jf.PerCommit[shortSHA(sha)] += n
		}
		for _, d := range f.onlyHead {
			jf.OnlyBranch = append(jf.OnlyBranch, d.bucket.tag()+" "+d.name)
		}
		for _, d := range f.onlyBase {
			jf.OnlyBaseline = append(jf.OnlyBaseline, d.bucket.tag()+" "+d.name)
		}
		for _, h := range f.hunks {
			for _, l := range h.lines {
				if l.kind == ' ' || isTrivial(l.text) || (l.bucket != bucketResidue && l.bucket != bucketPR && l.bucket != bucketUnknown) {
					continue
				}
				jl := r.jsonLine(l, "")
				jl.Tag, jl.How = l.bucket.tag(), l.how
				jf.Lines = append(jf.Lines, jl)
			}
		}
		o.Files = append(o.Files, jf)
	}
	for _, cg := range r.commitGroups() {
		o.Commits = append(o.Commits, jsonCommit{Tag: cg.bucket.tag(), SHA: shortSHA(cg.sha), PR: r.pr(cg.sha), Subject: r.subjects[cg.sha], Lines: cg.lines, Code: cg.code})
	}
	for _, k := range r.keepers {
		jk := jsonKeeper{SHA: shortSHA(k.sha), PR: r.pr(k.sha), Subject: r.subjects[k.sha], OnBase: k.onBase, OnHead: k.onHead, Missing: k.missing}
		if jk.Missing == nil {
			jk.Missing = []string{}
		}
		o.Keepers = append(o.Keepers, jk)
	}
	o.Main.Files = []jsonMainFile{}
	if r.main != nil {
		o.Main.Base = r.main.base
		for _, f := range r.main.files {
			jf := jsonMainFile{Path: f.path, Category: f.category, Status: string(f.status), NeedsLook: f.needsLook(), Flagged: f.flagged(),
				DeletedDecls: f.deletedDecls, Lines: []jsonLine{}}
			if jf.DeletedDecls == nil {
				jf.DeletedDecls = []string{}
			}
			o.NeedsLook += jf.NeedsLook
			for _, h := range f.hunks {
				for _, l := range h.lines {
					if l.kind != ' ' && f.class[lineKey(l)] == classFlagged {
						l.sha = f.sha[lineKey(l)]
						jl := r.jsonLine(l, "flagged")
						jf.Lines = append(jf.Lines, jl)
					}
				}
			}
			o.Main.Files = append(o.Main.Files, jf)
		}
	}
	sort.SliceStable(o.Files, func(i, j int) bool {
		return o.Files[i].Counts["R"]+o.Files[i].Counts["P"] > o.Files[j].Counts["R"]+o.Files[j].Counts["P"]
	})
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(o)
}

func (r *baselineReport) jsonLine(l bline, class string) jsonLine {
	subj := r.subjects[l.sha]
	if r.main != nil && subj == "" {
		subj = r.main.rep.subjects[l.sha]
		r.subjects[l.sha] = subj
	}
	jl := jsonLine{Side: string(l.kind), Text: l.text, Class: class, SHA: shortSHA(l.sha), PR: r.pr(l.sha), Subject: subj}
	if l.kind == '-' {
		jl.Old = l.oldN
	} else {
		jl.New = l.newN
	}
	return jl
}

// pr is the "#123" a commit's subject ends with, or "".
func (r *baselineReport) pr(sha string) string {
	if m := prNumber.FindStringSubmatch(r.subjects[sha]); m != nil {
		return "#" + m[1]
	}
	return ""
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
