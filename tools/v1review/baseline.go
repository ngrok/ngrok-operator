package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// bucket says which kind of commit a difference from 0.24 comes from.
type bucket int

const (
	bucketOther   bucket = iota // post-0.24 work that is not the kind's migration
	bucketPR                    // a commit in this PR
	bucketResidue               // the kind's migration commit: dual-kind code still present
	bucketUnknown               // could not attribute
	bucketMoved                 // a 0.24 line the branch still has, elsewhere in the file
	bucketSibling               // another kind's migration commit
	numBuckets
)

func (b bucket) tag() string {
	return [...]string{"O", "P", "R", "?", "M", "X"}[b]
}

type pairFile struct {
	head string // "" when the 0.24 file has no counterpart on the branch
	base string // "" when the branch file did not exist at 0.24
}

func (p pairFile) path() string {
	if p.head != "" {
		return p.head
	}
	return p.base
}

type bline struct {
	kind   byte // ' ', '-' (0.24 only) or '+' (branch only)
	text   string
	oldN   int
	newN   int
	sha    string
	bucket bucket
	// how says why the line got its commit when blame alone did not decide
	// it: "port" (a branch line re-applying a commit since 0.24), "main"
	// (a branch line the PR base already had, credited to who wrote it
	// there), "copy" (blame -C credited a copied line to its source),
	// "replaced" (a 0.24 line this PR replaced).
	how string
}

type bhunk struct {
	header string
	lines  []bline
}

func (h bhunk) buckets() map[bucket]int {
	m := map[bucket]int{}
	for _, l := range h.lines {
		if l.kind != ' ' && !isTrivial(l.text) {
			m[l.bucket]++
		}
	}
	return m
}

type declDiff struct {
	name   string
	bucket bucket
	sha    string
}

type fileResult struct {
	pair     pairFile
	hunks    []bhunk
	counts   map[bucket]int
	bySHA    map[string]int // changed lines per commit, moved lines excluded
	onlyBase []declDiff
	onlyHead []declDiff
	changed  []string
}

type baselineReport struct {
	cfg        *config
	prBase     string
	head       string
	headSHA    string
	baseSHA    string
	aSHA, bSHA string
	branch     string
	compareURL string
	reverseOK  bool
	migration  map[string]string
	sibling    map[string]string // sha -> kind, for other kinds' migration commits
	classify   func(sha string) bucket
	repoURL    string
	notes      *notes
	main       *mainView // the PR's diff against its base, for the HTML report
	legacy     []legacyHit
	keepers    []keeper
	lineNotes  map[string][]string // notes of the file being written, by lineKey
	subjects   map[string]string
	files      []*fileResult
	showOther  bool
}

func buildBaselineReport(g *git, cfg *config, prBase, head string, push bool) (*baselineReport, error) {
	r := &baselineReport{cfg: cfg, prBase: prBase, head: head, migration: map[string]string{}, sibling: map[string]string{}, subjects: map[string]string{}}
	var err error
	if r.headSHA, err = g.revParse(head); err != nil {
		return nil, err
	}
	if r.baseSHA, err = g.revParse(cfg.Baseline); err != nil {
		return nil, err
	}
	for _, c := range cfg.MigrationCommits {
		sha, err := g.revParse(c)
		if err != nil {
			return nil, err
		}
		r.migration[sha] = g.subject(sha)
	}
	for c, kind := range cfg.siblings {
		sha, err := g.revParse(c)
		if err != nil {
			return nil, err
		}
		if r.migration[sha] == "" {
			r.sibling[sha] = kind
		}
	}
	// Removal attribution walks from the baseline to the head, so it needs
	// the baseline to be an ancestor (the 0.24 cut on main is; the 0.24.x
	// release tags are not).
	_, ancErr := g.run(nil, "merge-base", "--is-ancestor", r.baseSHA, r.headSHA)
	r.reverseOK = ancErr == nil

	prCommits := map[string]bool{}
	out, err := g.run(nil, "rev-list", prBase+".."+r.headSHA)
	if err != nil {
		return nil, err
	}
	for s := range strings.FieldsSeq(string(out)) {
		prCommits[s] = true
	}
	// A line blamed to a commit at or before the baseline is 0.24 code that
	// blame -C -C found in another file.
	preBaseline := map[string]bool{}
	isPreBaseline := func(sha string) bool {
		v, ok := preBaseline[sha]
		if !ok {
			_, err := g.run(nil, "merge-base", "--is-ancestor", sha, r.baseSHA)
			v = err == nil
			preBaseline[sha] = v
		}
		return v
	}
	classify := func(sha string) bucket {
		switch {
		case sha == "":
			return bucketUnknown
		case isPreBaseline(sha):
			return bucketMoved
		case r.migration[sha] != "":
			return bucketResidue
		case r.sibling[sha] != "":
			return bucketSibling
		case prCommits[sha]:
			return bucketPR
		default:
			return bucketOther
		}
	}

	r.classify = classify
	r.repoURL = githubURL(g)
	if r.legacy, err = legacyNames(g, cfg, r.headSHA); err != nil {
		return nil, err
	}

	pairs, err := relevantPairs(g, cfg, r.baseSHA, prBase, r.headSHA)
	if err != nil {
		return nil, err
	}

	prBaseSHA, err := g.revParse(prBase)
	if err != nil {
		return nil, err
	}

	var basePaths, headPaths []string
	for _, p := range pairs {
		if p.base != "" {
			basePaths = append(basePaths, p.base)
		}
		if p.head != "" {
			headPaths = append(headPaths, p.head)
		}
	}
	baseFiles, err := g.readFiles(r.baseSHA, basePaths)
	if err != nil {
		return nil, err
	}
	headFiles, err := g.readFiles(r.headSHA, headPaths)
	if err != nil {
		return nil, err
	}
	rewritten := map[string]string{}
	for p, s := range baseFiles {
		rewritten[p] = rewriteText(cfg, s)
	}
	prBaseFiles, err := g.readFiles(prBaseSHA, headPaths)
	if err != nil {
		return nil, err
	}
	ports, err := keeperCommits(g, cfg, r.baseSHA, prBaseSHA, pairs, func(sha string) bool {
		b := classify(sha)
		return b == bucketOther
	})
	if err != nil {
		return nil, err
	}
	portOf := map[string]string{} // normalized added line -> newest keeper commit
	for _, k := range ports {
		for key := range k.added {
			if _, ok := portOf[key]; !ok {
				portOf[key] = k.sha
			}
		}
	}

	tmp, err := os.MkdirTemp("", "v1review")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	removers := map[string]string{} // last-seen commit -> first later commit touching the file
	for _, p := range pairs {
		fr := &fileResult{pair: p, counts: map[bucket]int{}, bySHA: map[string]int{}}
		baseText, headText := rewritten[p.base], headFiles[p.head]
		// A file that moved packages differs in its package clause, which is
		// part of the move, not a difference to review.
		if pkg := packageClause.FindStringSubmatch(firstPackageLine(headText)); pkg != nil && baseText != "" {
			baseText = setPackage(baseText, pkg[1])
		}
		if fr.hunks, err = diffTexts(tmp, p.path(), baseText, headText); err != nil {
			return nil, err
		}
		if len(fr.hunks) == 0 {
			continue
		}

		var headBlame, lastSeen map[int]string
		if p.head != "" {
			// -C -C follows lines into the file a commit moved them from, so
			// a file move (like Domain's in #923) does not credit every
			// moved line to the commit that moved it.
			if headBlame, err = g.blame(r.headSHA, p.head, "-C", "-C"); err != nil {
				return nil, err
			}
		}
		if p.base != "" && r.reverseOK {
			if lastSeen, err = g.blameReverse(r.baseSHA, r.headSHA, p.base); err != nil {
				return nil, err
			}
		}
		remover := func(last string) string {
			key := last + "\x00" + p.base
			if v, ok := removers[key]; ok {
				return v
			}
			args := []string{"rev-list", "--ancestry-path", "--reverse", last + ".." + r.headSHA, "--", p.base}
			if p.head != "" {
				args = append(args, p.head)
			}
			v := ""
			if out, err := g.run(nil, args...); err == nil {
				if f := strings.Fields(string(out)); len(f) > 0 {
					v = f[0]
				}
			}
			removers[key] = v
			return v
		}

		for hi := range fr.hunks {
			for li := range fr.hunks[hi].lines {
				l := &fr.hunks[hi].lines[li]
				switch l.kind {
				case '+':
					l.sha = headBlame[l.newN]
				case '-':
					if last := lastSeen[l.oldN]; last == r.headSHA {
						l.bucket = bucketMoved
						continue
					} else if last != "" {
						l.sha = remover(last)
					}
				default:
					continue
				}
				l.bucket = classify(l.sha)
			}
		}
		var plainBlame, mainBlame map[int]string
		mainLine := map[string]int{}
		if t, ok := prBaseFiles[p.head]; ok {
			for i, l := range strings.Split(rewriteText(cfg, t), "\n") {
				if k := normalize(l); mainLine[k] == 0 {
					mainLine[k] = i + 1
				}
			}
		}
		for hi := range fr.hunks {
			for li := range fr.hunks[hi].lines {
				l := &fr.hunks[hi].lines[li]
				if l.kind != '+' || isTrivial(l.text) {
					continue
				}
				// blame -C credits a copied line to the line it was copied
				// from: a later kind's copy of this kind's code, or a new
				// boilerplate line that matches one in a deleted twin test.
				if l.bucket == bucketResidue {
					if plainBlame == nil {
						if plainBlame, err = g.blame(r.headSHA, p.head); err != nil {
							return nil, err
						}
					}
					if sha := plainBlame[l.newN]; sha != "" {
						if b := classify(sha); b == bucketSibling || b == bucketPR {
							l.sha, l.bucket, l.how = sha, b, "copy"
						}
					}
				}
				if l.bucket != bucketPR {
					continue
				}
				key := normalize(l.text)
				if len(key) < 16 {
					continue
				}
				// A line this PR typed that a commit since 0.24 added is a
				// port of that commit.
				if sha := portOf[key]; sha != "" {
					l.sha, l.bucket, l.how = sha, classify(sha), "port"
					continue
				}
				// A line the PR base already had keeps the commit that wrote
				// it there.
				if n := mainLine[key]; n > 0 {
					if mainBlame == nil {
						if mainBlame, err = g.blame(prBaseSHA, p.head); err != nil {
							return nil, err
						}
					}
					if sha := mainBlame[n]; sha != "" && !prCommits[sha] {
						l.sha, l.bucket, l.how = sha, classify(sha), "main"
					}
				}
			}
		}
		for hi := range fr.hunks {
			markReplaced(fr.hunks[hi].lines)
		}
		headAt := map[int]*bline{}
		for hi := range fr.hunks {
			for li := range fr.hunks[hi].lines {
				l := &fr.hunks[hi].lines[li]
				if l.kind == ' ' || isTrivial(l.text) {
					continue
				}
				if l.kind == '+' {
					headAt[l.newN] = l
				}
				fr.counts[l.bucket]++
				if l.bucket != bucketMoved {
					fr.bySHA[l.sha]++
				}
				r.noteSubject(g, l.sha)
			}
		}

		if strings.HasSuffix(p.path(), ".go") {
			baseDecls, headDecls := goDecls(baseText), goDecls(headText)
			for name, d := range baseDecls {
				h, ok := headDecls[name]
				switch {
				case !ok:
					sha := ""
					if r.reverseOK && p.base != "" {
						if last := lastSeen[d.line]; last != "" {
							sha = remover(last)
						}
					}
					fr.onlyBase = append(fr.onlyBase, declDiff{name: name, sha: sha, bucket: classify(sha)})
					r.noteSubject(g, sha)
				case h.text != d.text:
					fr.changed = append(fr.changed, name)
				}
			}
			for name, d := range headDecls {
				if _, ok := baseDecls[name]; !ok {
					dd := declDiff{name: name, sha: headBlame[d.line]}
					dd.bucket = classify(dd.sha)
					if l := headAt[d.line]; l != nil {
						dd.sha, dd.bucket = l.sha, l.bucket
					}
					fr.onlyHead = append(fr.onlyHead, dd)
					r.noteSubject(g, dd.sha)
				}
			}
			sortDecls(fr.onlyBase)
			sortDecls(fr.onlyHead)
			sort.Strings(fr.changed)
		}
		r.files = append(r.files, fr)
	}
	if r.keepers, err = keeperSurvival(cfg, ports, prBaseFiles, headFiles); err != nil {
		return nil, err
	}
	for _, k := range r.keepers {
		r.noteSubject(g, k.sha)
	}
	sort.SliceStable(r.files, func(i, j int) bool {
		a, b := r.files[i].counts, r.files[j].counts
		if a[bucketResidue] != b[bucketResidue] {
			return a[bucketResidue] > b[bucketResidue]
		}
		if a[bucketPR] != b[bucketPR] {
			return a[bucketPR] > b[bucketPR]
		}
		return r.files[i].pair.path() < r.files[j].pair.path()
	})

	if err := r.syntheticCommits(g, pairs, rewritten); err != nil {
		return nil, err
	}
	if push {
		if _, err := g.run(nil, "push", "-f", "origin", "refs/heads/"+r.branch+":refs/heads/"+r.branch); err != nil {
			return nil, err
		}
		if repoURL := githubURL(g); repoURL != "" {
			r.compareURL = fmt.Sprintf("%s/compare/%s...%s", repoURL, r.aSHA, r.bSHA)
		}
	}
	return r, nil
}

func (r *baselineReport) noteSubject(g *git, sha string) {
	if sha == "" {
		return
	}
	if _, ok := r.subjects[sha]; !ok {
		r.subjects[sha] = g.subject(sha)
	}
}

func sortDecls(d []declDiff) {
	sort.Slice(d, func(i, j int) bool {
		if d[i].bucket != d[j].bucket {
			return d[i].bucket > d[j].bucket
		}
		return d[i].name < d[j].name
	})
}

// relevantPairs lists the branch files the review covers, each paired with
// its 0.24 path: files the kind's migration commits or this PR touched, the
// config's owned files, and the targets of its renames. Go files only, minus
// api/ and generated files.
func relevantPairs(g *git, cfg *config, baseSHA, prBase, headSHA string) ([]pairFile, error) {
	headList, err := g.listFiles(headSHA, nil)
	if err != nil {
		return nil, err
	}
	baseList, err := g.listFiles(baseSHA, nil)
	if err != nil {
		return nil, err
	}
	atHead, atBase := toSet(headList), toSet(baseList)

	relevant := func(p string) bool {
		return strings.HasSuffix(p, ".go") && !strings.HasPrefix(p, "api/") && !cfg.isGenerated(p)
	}

	candidates := map[string]bool{}
	for _, c := range cfg.MigrationCommits {
		out, err := g.run(nil, "show", "--name-only", "--format=", c)
		if err != nil {
			return nil, err
		}
		for p := range strings.FieldsSeq(string(out)) {
			candidates[p] = true
		}
	}
	out, err := g.run(nil, "diff", "--name-only", prBase, headSHA)
	if err != nil {
		return nil, err
	}
	for p := range strings.FieldsSeq(string(out)) {
		candidates[p] = true
	}
	for _, p := range cfg.Owned {
		candidates[p] = true
	}
	for _, p := range cfg.Renames {
		candidates[p] = true
	}

	// Current path -> 0.24 path: the config first, then git's rename
	// detection, then the same path.
	toBase := map[string]string{}
	out, err = g.run(nil, "diff", "-M30%", "--name-status", baseSHA, headSHA)
	if err != nil {
		return nil, err
	}
	for l := range strings.SplitSeq(string(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) == 3 && strings.HasPrefix(f[0], "R") {
			toBase[f[2]] = f[1]
		}
	}
	for old, cur := range cfg.Renames {
		toBase[cur] = old
	}

	var pairs []pairFile
	pairedBase := map[string]bool{}
	for p := range candidates {
		if !atHead[p] || !relevant(p) {
			continue
		}
		pf := pairFile{head: p}
		if b, ok := toBase[p]; ok && atBase[b] {
			pf.base = b
		} else if atBase[p] {
			pf.base = p
		}
		pairedBase[pf.base] = true
		pairs = append(pairs, pf)
	}
	// 0.24 files the branch no longer has, among those the review touches.
	for p := range candidates {
		if !atHead[p] && atBase[p] && !pairedBase[p] && relevant(p) {
			pairs = append(pairs, pairFile{base: p})
		}
	}
	for old := range cfg.Renames {
		if atBase[old] && !pairedBase[old] && !atHead[cfg.Renames[old]] {
			pairs = append(pairs, pairFile{base: old})
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].path() < pairs[j].path() })
	return dedupePairs(pairs), nil
}

func dedupePairs(ps []pairFile) []pairFile {
	seen := map[pairFile]bool{}
	var out []pairFile
	for _, p := range ps {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func toSet(ss []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range ss {
		m[s] = true
	}
	return m
}

func rewriteText(cfg *config, s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = cfg.rewrite(l)
	}
	return strings.Join(lines, "\n")
}

// diffTexts diffs two texts with git and returns the hunks with context.
func diffTexts(tmp, name, a, b string) ([]bhunk, error) {
	pa := filepath.Join(tmp, "a", name)
	pb := filepath.Join(tmp, "b", name)
	if err := writeFile(pa, a); err != nil {
		return nil, err
	}
	if err := writeFile(pb, b); err != nil {
		return nil, err
	}
	cmd := exec.Command("git", "diff", "--no-index", "--no-color", "-U3", pa, pb)
	out, err := cmd.Output()
	var ee *exec.ExitError
	if err != nil && !(errors.As(err, &ee) && ee.ExitCode() == 1) {
		return nil, fmt.Errorf("diff %s: %w", name, err)
	}
	return parseHunks(out), nil
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// parseHunks reads unified diff output for one file, keeping context lines.
func parseHunks(out []byte) []bhunk {
	var (
		hunks      []bhunk
		oldN, newN int
	)
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		l := sc.Text()
		if m := hunkHeader.FindStringSubmatch(l); m != nil {
			oldN, _ = strconv.Atoi(m[1])
			newN, _ = strconv.Atoi(m[2])
			hunks = append(hunks, bhunk{header: l})
			continue
		}
		if len(hunks) == 0 || l == "" {
			continue
		}
		h := &hunks[len(hunks)-1]
		switch l[0] {
		case ' ':
			h.lines = append(h.lines, bline{kind: ' ', text: l[1:], oldN: oldN, newN: newN})
			oldN++
			newN++
		case '-':
			h.lines = append(h.lines, bline{kind: '-', text: l[1:], oldN: oldN})
			oldN++
		case '+':
			h.lines = append(h.lines, bline{kind: '+', text: l[1:], newN: newN})
			newN++
		}
	}
	return hunks
}

type declInfo struct {
	line int    // 1-based line of the declaration
	text string // whitespace-normalized source
}

// goDecls returns a file's top-level declarations by name: "func Name",
// "func (*Recv).Name", "type Name", "var Name", "const Name".
func goDecls(src string) map[string]declInfo {
	decls := map[string]declInfo{}
	if src == "" {
		return decls
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		return decls
	}
	text := func(n ast.Node) string {
		start, end := fset.Position(n.Pos()).Offset, fset.Position(n.End()).Offset
		return normalize(src[start:end])
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := "func " + d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				name = fmt.Sprintf("func (%s).%s", types.ExprString(d.Recv.List[0].Type), d.Name.Name)
			}
			decls[name] = declInfo{line: fset.Position(d.Pos()).Line, text: text(d)}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					decls["type "+s.Name.Name] = declInfo{line: fset.Position(s.Pos()).Line, text: text(s)}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if n.Name == "_" {
							continue
						}
						decls[d.Tok.String()+" "+n.Name] = declInfo{line: fset.Position(s.Pos()).Line, text: text(s)}
					}
				}
			}
		}
	}
	return decls
}

// syntheticCommits writes commit A (the branch tree with each reviewed file
// replaced by its renamed 0.24 version) and commit B (the branch tree, child
// of A), and points a local branch at B. `git diff A B`, or GitHub's compare
// view of A...B, is then exactly "renamed 0.24 vs branch" for the reviewed
// files, with moves already resolved.
func (r *baselineReport) syntheticCommits(g *git, pairs []pairFile, rewritten map[string]string) error {
	idx, err := os.CreateTemp("", "v1review-index")
	if err != nil {
		return err
	}
	if err := idx.Close(); err != nil {
		return err
	}
	defer os.Remove(idx.Name())
	env := []string{"GIT_INDEX_FILE=" + idx.Name()}

	if _, err := g.runEnv(env, nil, "read-tree", r.headSHA); err != nil {
		return err
	}
	for _, p := range pairs {
		switch {
		case p.base == "":
			if _, err := g.runEnv(env, nil, "update-index", "--force-remove", p.head); err != nil {
				return err
			}
		default:
			out, err := g.run(strings.NewReader(rewritten[p.base]), "hash-object", "-w", "--stdin")
			if err != nil {
				return err
			}
			info := fmt.Sprintf("100644,%s,%s", strings.TrimSpace(string(out)), p.path())
			if _, err := g.runEnv(env, nil, "update-index", "--add", "--cacheinfo", info); err != nil {
				return err
			}
		}
	}
	out, err := g.runEnv(env, nil, "write-tree")
	if err != nil {
		return err
	}
	tree := strings.TrimSpace(string(out))

	msgA := fmt.Sprintf("v1review: %s files at %s, renamed to v1\n\nSynthetic commit for review only.", r.cfg.Kind, r.cfg.Baseline)
	if out, err = g.run(nil, "commit-tree", tree, "-p", r.headSHA, "-m", msgA); err != nil {
		return err
	}
	r.aSHA = strings.TrimSpace(string(out))
	msgB := fmt.Sprintf("v1review: %s at %s\n\nSynthetic commit for review only.", r.cfg.Kind, r.head)
	if out, err = g.run(nil, "commit-tree", r.headSHA+"^{tree}", "-p", r.aSHA, "-m", msgB); err != nil {
		return err
	}
	r.bSHA = strings.TrimSpace(string(out))
	r.branch = "review/" + strings.ToLower(r.cfg.Kind) + "-vs-0.24"
	_, err = g.run(nil, "update-ref", "refs/heads/"+r.branch, r.bSHA)
	return err
}

var remoteRE = regexp.MustCompile(`github\.com[:/]([^/]+/[^/.]+?)(?:\.git)?$`)

func githubURL(g *git) string {
	out, err := g.run(nil, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	m := remoteRE.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return ""
	}
	return "https://github.com/" + m[1]
}

func diffAnchor(path string) string {
	sum := sha256.Sum256([]byte(path))
	return "diff-" + hex.EncodeToString(sum[:])
}

func (r *baselineReport) write(out io.Writer) error {
	w := bufio.NewWriter(out)
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	short := func(sha string) string {
		if len(sha) > 8 {
			return sha[:8]
		}
		return sha
	}

	p("# v1review baseline: %s\n\n", r.cfg.Kind)
	p("How far `%s` (`%s`) still is from 0.24 (`%s`, with the kind's rename rules applied). PR commits are those after `%s`.\n\n", r.head, short(r.headSHA), r.cfg.Baseline, r.prBase)
	if r.compareURL != "" {
		p("**GitHub view of the same diff:** [%s...%s](%s). It shows only the %d reviewed files, with moves resolved.\n\n", short(r.aSHA), short(r.bSHA), r.compareURL, len(r.files))
	}
	p("Local view: `git diff %s %s` (branch `%s`; `git difftool -d %s %s` for side by side).\n\n", short(r.aSHA), short(r.bSHA), r.branch, short(r.aSHA), short(r.bSHA))
	p("Every changed line is tagged with the commit that made it differ from 0.24:\n\n")
	p("- **R**: the kind's migration commit. Dual-kind code still present on the branch, or 0.24 code it removed that was not restored. Expected to be close to zero.\n")
	p("- **P**: a commit in this PR.\n")
	p("- **M**: a 0.24 line the branch still has, at another spot in the same file. Folded with O.\n")
	p("- **O**: other post-0.24 work (features, fixes, other kinds' moves). Usually kept. Hunks made only of O lines are folded%s.\n", map[bool]string{true: " unless `-show-other`", false: ""}[!r.showOther])
	if !r.reverseOK {
		p("- **?**: unattributed. The baseline is not an ancestor of the head, so removed 0.24 lines cannot be traced.\n")
	}
	p("\nMigration commits:\n\n")
	for _, s := range sortedValues(r.migration) {
		p("- %s\n", s)
	}

	var tot [numBuckets]int
	for _, f := range r.files {
		for b, n := range f.counts {
			tot[b] += n
		}
	}
	if r.notes != nil && strings.TrimSpace(r.notes.Synopsis) != "" {
		p("\n## Reviewer synopsis\n\n%s\n", strings.TrimSpace(r.notes.Synopsis))
	}
	p("\n## Summary\n\n")
	all := 0
	for _, n := range tot {
		all += n
	}
	p("%d lines differ from 0.24 across %d files: **%d R**, %d P, %d O, %d X, %d M", all, len(r.files), tot[bucketResidue], tot[bucketPR], tot[bucketOther], tot[bucketSibling], tot[bucketMoved])
	if tot[bucketUnknown] > 0 {
		p(", %d ?", tot[bucketUnknown])
	}
	p(".\n\n")

	if len(r.legacy) > 0 {
		p("### Legacy names left in api/ngrok/v1\n\nThese become CRD descriptions. Fix each one or confirm it is meant (migration history, say).\n\n")
		for _, h := range r.legacy {
			p("- `%s:%d` %s\n", h.Path, h.Line, h.Text)
		}
		p("\n")
	}

	p("### By commit\n\n| bucket | commit | lines | in code | files |\n|---|---|---:|---:|---:|\n")
	for _, cg := range r.commitGroups() {
		subj := r.subjects[cg.sha]
		if cg.bucket == bucketSibling {
			subj += " (" + r.sibling[cg.sha] + ")"
		}
		if cg.sha == "" {
			subj = "unattributed"
		}
		p("| %s | %s | %d | %d | %d |\n", cg.bucket.tag(), subj, cg.lines, cg.code, len(cg.files))
	}
	p("\n")

	if len(r.keepers) > 0 {
		p("### Did the work since 0.24 survive?\n\nLines each commit added that the PR base has, and how many the branch still has.\n\n| commit | on base | on branch | missing |\n|---|---:|---:|---|\n")
		for _, k := range r.keepers {
			p("| %s | %d | %s | %s |\n", r.subjects[k.sha], k.onBase, bold0(k.onHead, k.onHead < k.onBase), strings.Join(k.missing, "<br>"))
		}
		p("\n")
	}

	var residueDecls []string
	for _, f := range r.files {
		for _, d := range f.onlyHead {
			if d.bucket == bucketResidue {
				residueDecls = append(residueDecls, fmt.Sprintf("`%s` (%s)", d.name, f.pair.path()))
			}
		}
	}
	if len(residueDecls) > 0 {
		p("**Declarations the migration commit added that are still on the branch:** %s.\n\n", strings.Join(residueDecls, ", "))
	}

	p("| file | 0.24 file | R | P | O | only in 0.24 | only on branch |\n|---|---|---:|---:|---:|---:|---:|\n")
	for _, f := range r.files {
		base := "new"
		if f.pair.base != "" {
			base = "`" + f.pair.base + "`"
			if f.pair.base == f.pair.head {
				base = "same"
			}
		}
		name := "`" + f.pair.path() + "`"
		if f.pair.head == "" {
			name += " (deleted)"
		}
		if r.compareURL != "" {
			name = fmt.Sprintf("[%s](%s#%s)", name, r.compareURL, diffAnchor(f.pair.path()))
		}
		p("| %s | %s | %s | %d | %d | %d | %d |\n", name, base, bold(f.counts[bucketResidue]), f.counts[bucketPR], f.counts[bucketOther], len(f.onlyBase), len(f.onlyHead))
	}

	for _, f := range r.files {
		p("\n## `%s`\n\n", f.pair.path())
		if fn := r.notes.file(f.pair.path()); fn.Summary != "" {
			p("> %s\n\n", strings.ReplaceAll(strings.TrimSpace(fn.Summary), "\n", "\n> "))
		}
		switch {
		case f.pair.base == "":
			p("New since 0.24.\n\n")
		case f.pair.head == "":
			p("0.24 file with no counterpart on the branch.\n\n")
		case f.pair.base != f.pair.head:
			p("0.24 path: `%s`.\n\n", f.pair.base)
		}
		declList := func(title string, ds []declDiff) {
			if len(ds) == 0 {
				return
			}
			p("%s:\n\n", title)
			for _, d := range ds {
				p("- %s `%s`", d.bucket.tag(), d.name)
				if s := r.subjects[d.sha]; s != "" {
					p(" (%s)", s)
				}
				p("\n")
			}
			p("\n")
		}
		declList("Only on the branch", f.onlyHead)
		declList("Only in 0.24 (tagged with the commit that removed it)", f.onlyBase)
		if len(f.changed) > 0 {
			p("In both, body changed: %s.\n\n", "`"+strings.Join(f.changed, "`, `")+"`")
		}

		folded := map[string]int{}
		var shown []bhunk
		for _, h := range f.hunks {
			bs := h.buckets()
			if !r.showOther && bs[bucketResidue] == 0 && bs[bucketPR] == 0 && bs[bucketUnknown] == 0 {
				for _, l := range h.lines {
					if l.kind != ' ' && !isTrivial(l.text) {
						folded[l.sha]++
					}
				}
				continue
			}
			shown = append(shown, h)
		}
		if len(shown) > 0 {
			p("```diff\n")
			for _, h := range shown {
				p("%s\n", h.header)
				for _, seg := range collapseRuns(h.lines) {
					if seg.folded > 0 {
						p(" ⋯ %d lines from other post-0.24 commits or moved (O/M) ⋯\n", seg.folded)
						continue
					}
					l := seg.line
					if l.kind == ' ' {
						p(" %s\n", l.text)
						continue
					}
					how := ""
					if l.how != "" {
						how = " (" + l.how + ")"
					}
					p("%c%s\t« %s %s%s\n", l.kind, l.text, l.bucket.tag(), short(l.sha), how)
				}
			}
			p("```\n")
		}
		if len(folded) > 0 {
			var parts []string
			for sha, n := range folded {
				s := r.subjects[sha]
				if s == "" {
					s = "unattributed"
				}
				parts = append(parts, fmt.Sprintf("%d from %s", n, s))
			}
			sort.Strings(parts)
			p("\nFolded O-only hunks: %s.\n", strings.Join(parts, "; "))
		}
		shas := map[string]bool{}
		for _, h := range shown {
			for _, l := range h.lines {
				if l.sha != "" {
					shas[l.sha] = true
				}
			}
		}
		var subs []string
		for sha := range shas {
			subs = append(subs, r.subjects[sha])
		}
		sort.Strings(subs)
		for _, s := range subs {
			p("\n- %s", s)
		}
		if len(subs) > 0 {
			p("\n")
		}
	}
	return w.Flush()
}

type segment struct {
	line   bline
	folded int // > 0: this many O/M/context lines folded into one marker
}

// collapseRuns folds runs of more than foldMin lines that are context or
// O/M changes, keeping two lines of context on each side, so hunks that
// mix migration leftovers with long stretches of unrelated work stay short.
func collapseRuns(lines []bline) []segment {
	const keep, foldMin = 2, 6
	quiet := func(l bline) bool {
		return l.kind == ' ' || l.bucket == bucketOther || l.bucket == bucketSibling || l.bucket == bucketMoved || isTrivial(l.text)
	}
	var out []segment
	for i := 0; i < len(lines); {
		if !quiet(lines[i]) {
			out = append(out, segment{line: lines[i]})
			i++
			continue
		}
		j := i
		for j < len(lines) && quiet(lines[j]) {
			j++
		}
		run := lines[i:j]
		if len(run) <= foldMin+2*keep {
			for _, l := range run {
				out = append(out, segment{line: l})
			}
		} else {
			lead, tail := keep, keep
			if i == 0 {
				lead = 0
			}
			if j == len(lines) {
				tail = 0
			}
			for _, l := range run[:lead] {
				out = append(out, segment{line: l})
			}
			out = append(out, segment{folded: len(run) - lead - tail})
			for _, l := range run[len(run)-tail:] {
				out = append(out, segment{line: l})
			}
		}
		i = j
	}
	return out
}

// commitGroup is one commit's share of the differences from 0.24.
type commitGroup struct {
	sha    string
	bucket bucket
	lines  int
	code   int // lines outside test files
	files  []string
}

// commitGroups returns the commits the differences come from, the kind's
// migration commits and this PR first, then by size.
func (r *baselineReport) commitGroups() []commitGroup {
	m := map[string]*commitGroup{}
	for _, f := range r.files {
		for sha, n := range f.bySHA {
			cg := m[sha]
			if cg == nil {
				cg = &commitGroup{sha: sha, bucket: r.classify(sha)}
				m[sha] = cg
			}
			cg.lines += n
			if !isTestFile(f.pair.path()) {
				cg.code += n
			}
			cg.files = append(cg.files, f.pair.path())
		}
	}
	rank := map[bucket]int{bucketResidue: 0, bucketPR: 1, bucketOther: 2, bucketSibling: 3, bucketUnknown: 4, bucketMoved: 5}
	var out []commitGroup
	for _, cg := range m {
		sort.Strings(cg.files)
		out = append(out, *cg)
	}
	sort.Slice(out, func(i, j int) bool {
		if rank[out[i].bucket] != rank[out[j].bucket] {
			return rank[out[i].bucket] < rank[out[j].bucket]
		}
		if out[i].lines != out[j].lines {
			return out[i].lines > out[j].lines
		}
		return out[i].sha < out[j].sha
	})
	return out
}

// markReplaced retags the 0.24 side of a change this PR made. In a run of
// changed lines whose branch side is this PR's (and none of it migration
// leftover), the removed migration lines are lines the PR replaced, so they
// are the PR's to explain rather than leftovers.
func markReplaced(lines []bline) {
	for start := 0; start < len(lines); {
		if lines[start].kind == ' ' {
			start++
			continue
		}
		end := start
		for end < len(lines) && lines[end].kind != ' ' {
			end++
		}
		run := lines[start:end]
		pr, residue := "", false
		for _, l := range run {
			if l.kind != '+' || isTrivial(l.text) {
				continue
			}
			switch l.bucket {
			case bucketPR:
				if pr == "" {
					pr = l.sha
				}
			case bucketResidue:
				residue = true
			}
		}
		if pr != "" && !residue {
			for i := range run {
				if run[i].kind == '-' && run[i].bucket == bucketResidue {
					run[i].sha, run[i].bucket, run[i].how = pr, bucketPR, "replaced"
				}
			}
		}
		start = end
	}
}

func firstPackageLine(src string) string {
	for l := range strings.SplitSeq(src, "\n") {
		if packageClause.MatchString(l) {
			return l
		}
	}
	return ""
}

// setPackage rewrites the first package clause of src to pkg.
func setPackage(src, pkg string) string {
	lines := strings.SplitAfter(src, "\n")
	for i, l := range lines {
		if packageClause.MatchString(l) {
			lines[i] = packageClause.ReplaceAllString(l, "package "+pkg)
			break
		}
	}
	return strings.Join(lines, "")
}

func bold0(n int, b bool) string {
	if b {
		return fmt.Sprintf("**%d**", n)
	}
	return fmt.Sprint(n)
}
