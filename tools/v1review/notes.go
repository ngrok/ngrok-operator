package main

import (
	"fmt"
	"html"
	"os"
	"regexp"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

// notes are a reviewer's annotations for the baseline report, written by
// the review skill after reading the report: an overall synopsis, a summary
// per file and comments on single lines.
type notes struct {
	Synopsis string               `json:"synopsis"`
	Files    map[string]fileNotes `json:"files"`
	// Main holds the notes for the "vs main" tab, in the same shape. Line
	// numbers there are those of the PR's diff against its base.
	Main notesSection `json:"main"`
}

type notesSection struct {
	Synopsis string               `json:"synopsis"`
	Files    map[string]fileNotes `json:"files"`
}

type fileNotes struct {
	Summary string     `json:"summary"`
	Lines   []lineNote `json:"lines"`
}

// lineNote anchors to a branch line (New) or a 0.24 line (Old), numbered as
// in the report. Match, when set, must appear in that line's text; if it
// does not (the branch moved on since the notes were written), the note is
// shown at the top of the file instead of on a wrong line.
type lineNote struct {
	New   int    `json:"new"`
	Old   int    `json:"old"`
	Match string `json:"match"`
	Note  string `json:"note"`
}

func loadNotes(p string) (*notes, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	n := &notes{}
	if err := yaml.UnmarshalStrict(b, n); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	return n, nil
}

func (n *notes) file(path string) fileNotes {
	if n == nil {
		return fileNotes{}
	}
	return n.Files[path]
}

func (n *notes) mainFile(path string) fileNotes {
	if n == nil {
		return fileNotes{}
	}
	return n.Main.Files[path]
}

// placeLineNotes matches each note to a line of the file's hunks. It
// returns the notes keyed by line ("+184" or "-164") and the notes that
// found no line.
func placeLineNotes(fn fileNotes, hunks []bhunk) (map[string][]string, []lineNote) {
	byKey := map[string][]string{}
	var unplaced []lineNote
	for _, ln := range fn.Lines {
		placed := false
		for _, h := range hunks {
			for _, l := range h.lines {
				hit := (ln.New != 0 && l.kind != '-' && l.newN == ln.New) || (ln.Old != 0 && l.kind == '-' && l.oldN == ln.Old)
				if !hit || (ln.Match != "" && !strings.Contains(l.text, ln.Match)) {
					continue
				}
				byKey[lineKey(l)] = append(byKey[lineKey(l)], ln.Note)
				placed = true
				break
			}
			if placed {
				break
			}
		}
		if !placed {
			unplaced = append(unplaced, ln)
		}
	}
	return byKey, unplaced
}

func lineKey(l bline) string {
	if l.kind == '-' {
		return fmt.Sprintf("-%d", l.oldN)
	}
	return fmt.Sprintf("+%d", l.newN)
}

var (
	inlineCode = regexp.MustCompile("`([^`]+)`")
	boldText   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	prRef      = regexp.MustCompile(`(^|[\s(])#(\d+)\b`)
)

// renderText turns a note's plain text into HTML: blank lines split
// paragraphs, "- " lines become a list, `code` and #123 PR references are
// marked up.
func renderText(s, repoURL string) string {
	inline := func(t string) string {
		t = html.EscapeString(t)
		t = inlineCode.ReplaceAllString(t, "<code>$1</code>")
		t = boldText.ReplaceAllString(t, "<b>$1</b>")
		if repoURL != "" {
			t = prRef.ReplaceAllString(t, `$1<a href="`+repoURL+`/pull/$2">#$2</a>`)
		}
		return t
	}
	var b strings.Builder
	for para := range strings.SplitSeq(strings.TrimSpace(s), "\n\n") {
		// A paragraph is either text or a list. In a list, a line that does
		// not start with "- " continues the item above it.
		var text, items []string
		for l := range strings.SplitSeq(para, "\n") {
			l = strings.TrimSpace(l)
			switch item, ok := strings.CutPrefix(l, "- "); {
			case ok:
				items = append(items, item)
			case len(items) > 0:
				items[len(items)-1] += " " + l
			default:
				text = append(text, l)
			}
		}
		if len(text) > 0 {
			b.WriteString("<p>" + inline(strings.Join(text, " ")) + "</p>")
		}
		if len(items) > 0 {
			b.WriteString("<ul>")
			for _, it := range items {
				b.WriteString("<li>" + inline(it) + "</li>")
			}
			b.WriteString("</ul>")
		}
	}
	return b.String()
}

// unplacedNotes lists the line notes that match no line of the report, and
// the noted files the report does not have, for both tabs.
func (r *baselineReport) unplacedNotes() []jsonNote {
	out := []jsonNote{}
	if r.notes == nil {
		return out
	}
	check := func(tab string, files map[string]fileNotes, hunksOf map[string][]bhunk) {
		paths := make([]string, 0, len(files))
		for p := range files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			hunks, ok := hunksOf[p]
			if !ok {
				out = append(out, jsonNote{Tab: tab, Path: p, Why: "file not in report"})
				continue
			}
			_, unplaced := placeLineNotes(files[p], hunks)
			for _, ln := range unplaced {
				out = append(out, jsonNote{Tab: tab, Path: p, New: ln.New, Old: ln.Old, Match: ln.Match, Why: "no such line"})
			}
		}
	}
	base := map[string][]bhunk{}
	for _, f := range r.files {
		base[f.pair.path()] = f.hunks
	}
	check("vs024", r.notes.Files, base)
	if r.main != nil {
		main := map[string][]bhunk{}
		for _, f := range r.main.files {
			main[f.path] = f.hunks
		}
		check("main", r.notes.Main.Files, main)
	}
	return out
}
