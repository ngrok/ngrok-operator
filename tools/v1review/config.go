package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"sigs.k8s.io/yaml"
)

type config struct {
	// Kind names the kind in the report title.
	Kind string `json:"kind"`
	// Baseline is the commit the restored code comes from: the 0.24 cut on
	// main, before any migration commit.
	Baseline string `json:"baseline"`
	// MigrationCommits are the commits that added the dual-kind support. A
	// removed line blamed to one of them is expected.
	MigrationCommits []string `json:"migrationCommits"`
	// MarkerTag is the LEGACY-* tag of the kind. Removed lines containing it
	// are expected, and the report lists commits that introduced marker lines
	// but are missing from MigrationCommits.
	MarkerTag string `json:"markerTag"`
	// Renames maps a baseline path to the path the file has now.
	Renames map[string]string `json:"renames"`
	// Rewrites are applied in order to every baseline line before it is
	// compared with an added line.
	Rewrites []rewrite `json:"rewrites"`
	// Owned lists current paths of files the kind owns outright. The report
	// shows each one's full diff against its renamed baseline.
	Owned []string `json:"owned"`
	// Generated lists path globs of generated files ("*" stays within one
	// path segment, "**" spans segments). They are counted but not
	// classified, since `make generate manifests` checks them.
	Generated []string `json:"generated"`
	// CorpusPrefixes are the baseline directories an added line may have
	// moved from. Defaults to the Go source roots.
	CorpusPrefixes []string `json:"corpusPrefixes"`
	// SharedRewrites rename only this kind's alpha identifiers. revert-shared
	// applies them to shared files, where the broad Rewrites would also
	// rename other kinds that share the alpha group.
	SharedRewrites []rewrite `json:"sharedRewrites"`
	// AlphaNames matches this kind's alpha names (Go identifiers, CRD
	// plural.group, prose like "ingress.k8s.ngrok.com/v1alpha1 Domain").
	// legacyNames reports the lines in api/ngrok/v1 that match it.
	AlphaNames string `json:"alphaNames"`
	// APITypes are the kind's api/ngrok/v1 files. Lines there that name
	// LegacyGroup are reported too, since the group alone is enough there.
	APITypes    []string `json:"apiTypes"`
	LegacyGroup string   `json:"legacyGroup"`
	// KeepAdded lists files a migration commit added that are not twin code
	// (shared fixtures, tests of a bundled fix). restore does not list them
	// as candidates to delete.
	KeepAdded []string `json:"keepAdded"`

	// siblings maps the migration commits of the other kinds, read from the
	// other configs next to this one, to their kind.
	siblings map[string]string
	// siblingTags maps the other kinds' marker tags to their kind.
	siblingTags map[string]string
	alphaRE     *regexp.Regexp
}

type rewrite struct {
	From string `json:"from"`
	To   string `json:"to"`
	re   *regexp.Regexp
}

func loadConfig(p string) (*config, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	cfg := &config{}
	if err := yaml.UnmarshalStrict(b, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	if cfg.Baseline == "" || len(cfg.MigrationCommits) == 0 {
		return nil, fmt.Errorf("%s: baseline and migrationCommits are required", p)
	}
	for _, rws := range [][]rewrite{cfg.Rewrites, cfg.SharedRewrites} {
		for i := range rws {
			re, err := regexp.Compile(rws[i].From)
			if err != nil {
				return nil, fmt.Errorf("%s: rewrite %q: %w", p, rws[i].From, err)
			}
			rws[i].re = re
		}
	}
	if cfg.AlphaNames != "" {
		re, err := regexp.Compile(cfg.AlphaNames)
		if err != nil {
			return nil, fmt.Errorf("%s: alphaNames: %w", p, err)
		}
		cfg.alphaRE = re
	}
	if len(cfg.CorpusPrefixes) == 0 {
		cfg.CorpusPrefixes = []string{"api/", "cmd/", "internal/", "pkg/"}
	}
	cfg.siblings = map[string]string{}
	cfg.siblingTags = map[string]string{}
	others, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*.yaml"))
	for _, o := range others {
		if filepath.Base(o) == filepath.Base(p) {
			continue
		}
		b, err := os.ReadFile(o)
		if err != nil {
			return nil, err
		}
		var sib config
		if err := yaml.Unmarshal(b, &sib); err != nil {
			return nil, fmt.Errorf("parse %s: %w", o, err)
		}
		for _, c := range sib.MigrationCommits {
			cfg.siblings[c] = sib.Kind
		}
		if sib.MarkerTag != "" {
			cfg.siblingTags[sib.MarkerTag] = sib.Kind
		}
	}
	return cfg, nil
}

func (c *config) rewrite(s string) string {
	for _, rw := range c.Rewrites {
		s = rw.re.ReplaceAllString(s, rw.To)
	}
	return s
}

// sharedRewrite applies the kind-scoped rewrites.
func (c *config) sharedRewrite(s string) string {
	for _, rw := range c.SharedRewrites {
		s = rw.re.ReplaceAllString(s, rw.To)
	}
	return s
}

// isAlphaName reports whether s names this kind's alpha version.
func (c *config) isAlphaName(s string) bool {
	if c.alphaRE != nil {
		return c.alphaRE.MatchString(s)
	}
	return c.matchesRewrite(s)
}

// matchesRewrite reports whether s names something a rewrite rule renames,
// that is, the legacy kind.
func (c *config) matchesRewrite(s string) bool {
	for _, rw := range c.Rewrites {
		if rw.re.MatchString(s) {
			return true
		}
	}
	return false
}

// baselinePath returns the baseline path of a current path.
func (c *config) baselinePath(current string) string {
	for old, cur := range c.Renames {
		if cur == current {
			return old
		}
	}
	return current
}

func (c *config) isGenerated(p string) bool {
	for _, g := range c.Generated {
		if globRegexp(g).MatchString(p) {
			return true
		}
	}
	return false
}

func globRegexp(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		switch {
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case glob[i] == '*':
			b.WriteString("[^/]*")
		case glob[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(glob[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}
