package main

import (
	"sort"
	"strings"
)

// legacyHit is a line in the v1 API that still names the legacy kind.
type legacyHit struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// legacyNames scans the v1 API types on the branch for lines that name the
// kind's alpha version (alphaNames, or the rewrite rules when it is unset),
// carry its marker tag, or, in the kind's own types files, name its legacy
// group. The diffs skip api/, and these lines become CRD descriptions that
// kubectl explain shows.
func legacyNames(g *git, cfg *config, head string) ([]legacyHit, error) {
	paths, err := g.listFiles(head, []string{"api/ngrok/v1/"})
	if err != nil {
		return nil, err
	}
	var goPaths []string
	for _, p := range paths {
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !cfg.isGenerated(p) {
			goPaths = append(goPaths, p)
		}
	}
	texts, err := g.readFiles(head, goPaths)
	if err != nil {
		return nil, err
	}
	own := toSet(cfg.APITypes)
	hits := []legacyHit{}
	for _, p := range goPaths {
		for i, l := range strings.Split(texts[p], "\n") {
			group := own[p] && cfg.LegacyGroup != "" && strings.Contains(l, cfg.LegacyGroup)
			if group || cfg.isAlphaName(l) || (cfg.MarkerTag != "" && strings.Contains(l, cfg.MarkerTag)) {
				hits = append(hits, legacyHit{Path: p, Line: i + 1, Text: strings.TrimSpace(l)})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Path != hits[j].Path {
			return hits[i].Path < hits[j].Path
		}
		return hits[i].Line < hits[j].Line
	})
	return hits, nil
}
