package main

import (
	"encoding/json"
	"io"
	"sort"
)

// The JSON report is for agents: every line a reviewer has to judge, with
// the numbers a notes file anchors to. Context lines, trivial lines, and
// lines the report folds (other work, other kinds' migrations, moves, and
// expected changes against main) are left out.

type jsonLine struct {
	Side    string `json:"side"` // "-" (0.24 or base only) or "+" (branch only)
	Old     int    `json:"old,omitempty"`
	New     int    `json:"new,omitempty"`
	Text    string `json:"text"`
	Tag     string `json:"tag,omitempty"`   // vs 0.24: R, P or ?
	Class   string `json:"class,omitempty"` // vs main: "flagged"
	Commit  string `json:"commit,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type jsonBaseFile struct {
	Path         string         `json:"path"`
	BasePath     string         `json:"basePath,omitempty"`
	Counts       map[string]int `json:"counts"`
	OnlyBranch   []string       `json:"onlyOnBranch,omitempty"`
	OnlyBaseline []string       `json:"onlyIn024,omitempty"`
	Changed      []string       `json:"bodyChanged,omitempty"`
	Lines        []jsonLine     `json:"lines,omitempty"`
}

type jsonCommit struct {
	Tag     string `json:"tag"`
	Subject string `json:"subject"`
	Lines   int    `json:"lines"`
	Code    int    `json:"code"`
}

type jsonMainFile struct {
	Path      string     `json:"path"`
	Category  string     `json:"category"`
	Status    string     `json:"status"`
	NeedsLook int        `json:"needsLook"`
	Flagged   int        `json:"flagged"`
	Lines     []jsonLine `json:"lines,omitempty"`
}

type jsonOut struct {
	Kind    string         `json:"kind"`
	Head    string         `json:"head"`
	HeadSHA string         `json:"headSHA"`
	Counts  map[string]int `json:"counts"`
	Commits []jsonCommit   `json:"commits"`
	Legacy  []legacyHit    `json:"legacyNamesInV1API,omitempty"`
	Files   []jsonBaseFile `json:"vs024"`
	Main    struct {
		Base  string         `json:"base"`
		Files []jsonMainFile `json:"files"`
	} `json:"vsMain"`
}

func (r *baselineReport) writeJSON(out io.Writer) error {
	o := jsonOut{Kind: r.cfg.Kind, Head: r.head, HeadSHA: r.headSHA, Counts: map[string]int{}, Legacy: r.legacy}
	for _, f := range r.files {
		jf := jsonBaseFile{Path: f.pair.path(), BasePath: f.pair.base, Counts: map[string]int{}, Changed: f.changed}
		for b, n := range f.counts {
			jf.Counts[b.tag()] += n
			o.Counts[b.tag()] += n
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
				jf.Lines = append(jf.Lines, r.jsonLine(l, l.bucket.tag(), ""))
			}
		}
		o.Files = append(o.Files, jf)
	}
	for _, cg := range r.commitGroups() {
		o.Commits = append(o.Commits, jsonCommit{Tag: cg.bucket.tag(), Subject: r.subjects[cg.sha], Lines: cg.lines, Code: cg.code})
	}
	if r.main != nil {
		o.Main.Base = r.main.base
		for _, f := range r.main.files {
			jf := jsonMainFile{Path: f.path, Category: f.category, Status: string(f.status), NeedsLook: f.needsLook(), Flagged: f.flagged()}
			for _, h := range f.hunks {
				for _, l := range h.lines {
					if l.kind != ' ' && f.class[lineKey(l)] == classFlagged {
						l.sha = f.sha[lineKey(l)]
						jf.Lines = append(jf.Lines, r.jsonLine(l, "", "flagged"))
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

func (r *baselineReport) jsonLine(l bline, tag, class string) jsonLine {
	jl := jsonLine{Side: string(l.kind), Text: l.text, Tag: tag, Class: class, Commit: r.label(l.sha), Subject: r.subjects[l.sha]}
	if r.main != nil && jl.Subject == "" {
		jl.Subject = r.main.rep.subjects[l.sha]
	}
	if l.kind == '-' {
		jl.Old = l.oldN
	} else {
		jl.New = l.newN
	}
	return jl
}
