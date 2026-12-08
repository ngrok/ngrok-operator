package main

import (
	"sort"
	"strings"
)

// keeperCommit is a commit since 0.24 (before the PR) that touched the
// reviewed files and is neither a migration commit nor this PR: work the
// branch should keep.
type keeperCommit struct {
	sha   string
	added map[string]string // normalized added line -> path it was added to
}

// keeperCommits lists the commits between the baseline and the PR base that
// touched the reviewed files and that keep reports true for, newest first,
// with the lines each one added (after the kind's rewrites).
func keeperCommits(g *git, cfg *config, baseSHA, prBaseSHA string, pairs []pairFile, keep func(sha string) bool) ([]keeperCommit, error) {
	var paths []string
	for _, p := range pairs {
		if p.base != "" {
			paths = append(paths, p.base)
		}
		if p.head != "" {
			paths = append(paths, p.head)
		}
	}
	paths = dedupe(paths)
	if len(paths) == 0 {
		return nil, nil
	}
	out, err := g.run(nil, append([]string{"log", "--no-merges", "--format=%H", baseSHA + ".." + prBaseSHA, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	var commits []keeperCommit
	for sha := range strings.FieldsSeq(string(out)) {
		if !keep(sha) {
			continue
		}
		d, err := g.run(nil, append([]string{"show", "--no-color", "--no-ext-diff", "-U0", "--format=", sha, "--"}, paths...)...)
		if err != nil {
			return nil, err
		}
		kc := keeperCommit{sha: sha, added: map[string]string{}}
		for _, f := range parseDiff(d) {
			for _, l := range f.added {
				if isTrivial(l.text) {
					continue
				}
				kc.added[normalize(cfg.rewrite(l.text))] = f.path()
			}
		}
		if len(kc.added) > 0 {
			commits = append(commits, kc)
		}
	}
	return commits, nil
}

// keeper says how much of a keeper commit's code the branch still has,
// compared with the PR base.
type keeper struct {
	sha     string
	onBase  int      // the commit's added lines the PR base still has
	onHead  int      // of those, the ones the branch has
	missing []string // "path: line" for up to maxMissing lost lines
}

const maxMissing = 8

// keeperSurvival compares, for each keeper commit, its added lines present
// in the reviewed files at the PR base with those present on the branch.
// A drop means the restore or the cleanup lost some of that commit's code.
// Lines are matched as text anywhere in the reviewed files, so code that
// moved between them still counts. Files the branch deletes are left out:
// their lines go on purpose.
func keeperSurvival(cfg *config, commits []keeperCommit, baseFiles, headFiles map[string]string) ([]keeper, error) {
	lineSet := func(files map[string]string, only map[string]string) map[string]bool {
		set := map[string]bool{}
		for p, t := range files {
			if only != nil {
				if _, ok := only[p]; !ok {
					continue
				}
			}
			for l := range strings.SplitSeq(t, "\n") {
				set[normalize(cfg.rewrite(l))] = true
			}
		}
		return set
	}
	onHead := lineSet(headFiles, nil)
	onBase := lineSet(baseFiles, headFiles)

	var out []keeper
	for _, c := range commits {
		k := keeper{sha: c.sha}
		keys := make([]string, 0, len(c.added))
		for key := range c.added {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if !onBase[key] {
				continue
			}
			k.onBase++
			if onHead[key] {
				k.onHead++
				continue
			}
			if len(k.missing) < maxMissing {
				k.missing = append(k.missing, c.added[key]+": "+key)
			}
		}
		if k.onBase > 0 {
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := out[i].onBase-out[i].onHead, out[j].onBase-out[j].onHead
		if li != lj {
			return li > lj
		}
		return out[i].onBase > out[j].onBase
	})
	return out, nil
}
