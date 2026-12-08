// Command v1review helps review a PR that removes a kind's v1alpha1 support
// (the 1.0 cleanup of the 0.25 dual-kind controllers).
//
// Two modes:
//
//	baseline  How close did the branch get back to 0.24? Builds two synthetic
//	          commits (renamed 0.24 versions of the relevant files, then the
//	          branch) so GitHub can show that diff with file moves resolved,
//	          and writes a report attributing every remaining difference to
//	          the commit that introduced it: the kind's migration commit
//	          (leftover dual-kind code), this PR, or other post-0.24 work.
//
//	restore   Writes the kind-owned files back from 0.24 (renamed, with the
//	          kind's rewrites and the destination package clause), then lists
//	          the files the migration commits added and the commits since
//	          0.24 to re-apply. The first, mechanical commit of a cleanup PR.
//
//	patch     Prints or applies a commit's diff of the kind-owned files,
//	          rewritten like restore does (paths, rewrites, package clause),
//	          to re-apply work since 0.24 onto the restored files.
//
//	revert-shared
//	          Reverse-applies the migration commits to the shared Go files
//	          they changed, then renames the kind's alpha identifiers with
//	          the kind-scoped sharedRewrites, and lists what to check.
//
//	filter    Classifies the PR's diff against main line by line and lists
//	          only lines that are neither a removal of migration code nor a
//	          restore of renamed 0.24 code.
//
// Usage:
//
//	go run ./tools/v1review baseline -config tools/v1review/kinds/domain.yaml -head origin/<branch> -o local/domain-baseline.html [-push]
//	go run ./tools/v1review baseline -config tools/v1review/kinds/domain.yaml -head origin/<branch> -o local/domain.html -json local/domain.json -notes local/domain-notes.yaml
//	go run ./tools/v1review restore -config tools/v1review/kinds/ippolicy.yaml [-n]
//	go run ./tools/v1review patch -config tools/v1review/kinds/domain.yaml -apply 55a7ebb6
//	go run ./tools/v1review revert-shared -config tools/v1review/kinds/domain.yaml [-n]
//	go run ./tools/v1review filter -config tools/v1review/kinds/trafficpolicy.yaml -base origin/main -head HEAD -o local/tp-review.md
//
// A baseline -o path ending in .html writes a browsable report (colored
// lines, collapsible files, tests collapsed); anything else writes Markdown.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "baseline":
		err = runBaseline(os.Args[2:])
	case "restore":
		err = runRestore(os.Args[2:])
	case "patch":
		err = runPatch(os.Args[2:])
	case "revert-shared":
		err = runRevertShared(os.Args[2:])
	case "filter":
		err = runFilter(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "v1review:", err)
		os.Exit(1)
	}
}

func usage() {
	_, _ = fmt.Fprintln(os.Stderr, "usage: v1review baseline|restore|patch|revert-shared|filter [flags] (-h for flags)")
	os.Exit(2)
}

func runBaseline(args []string) error {
	fs := flag.NewFlagSet("baseline", flag.ExitOnError)
	var (
		configPath = fs.String("config", "", "path to the kind's config file (required)")
		prBase     = fs.String("base", "origin/main", "ref the PR is based on; commits after it count as this PR")
		head       = fs.String("head", "HEAD", "ref of the PR head")
		repo       = fs.String("repo", ".", "path to the git repository")
		out        = fs.String("o", "", "write the report here instead of stdout")
		push       = fs.Bool("push", false, "push the synthetic review branch to origin and link the GitHub compare view")
		showOther  = fs.Bool("show-other", false, "also print hunks whose differences all come from other post-0.24 commits")
		notesPath  = fs.String("notes", "", "reviewer notes (synopsis, file summaries, line comments) to show in the report")
		jsonPath   = fs.String("json", "", "also write the lines to review, for agents, as JSON to this path")
	)
	_ = fs.Parse(args)
	if *configPath == "" || *prBase == "" || *head == "" {
		fs.Usage()
		os.Exit(2)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	g := &git{dir: *repo}
	for _, ref := range []string{*prBase, *head} {
		if _, err := g.revParse(ref); err != nil {
			return fmt.Errorf("%q is not a commit", ref)
		}
	}
	r, err := buildBaselineReport(g, cfg, *prBase, *head, *push)
	if err != nil {
		return err
	}
	r.showOther = *showOther
	if *notesPath != "" {
		if r.notes, err = loadNotes(*notesPath); err != nil {
			return err
		}
	}
	html := strings.HasSuffix(*out, ".html")
	if html || *jsonPath != "" {
		mb, err := g.run(nil, "merge-base", *prBase, *head)
		if err != nil {
			return err
		}
		if r.main, err = buildMainView(g, cfg, strings.TrimSpace(string(mb)), *head); err != nil {
			return err
		}
	}
	defer r.printSummary(os.Stderr, *out, *jsonPath)
	if *jsonPath != "" {
		if err := writeOut(*jsonPath, r.writeJSON); err != nil {
			return err
		}
		if *out == "" {
			return nil
		}
	}
	if html {
		return writeOut(*out, r.writeHTML)
	}
	return writeOut(*out, r.write)
}

// printSummary prints one line of counts, the files written and any notes
// that did not attach, so a run is checkable without opening the report.
func (r *baselineReport) printSummary(w io.Writer, paths ...string) {
	var tot [numBuckets]int
	for _, f := range r.files {
		for b, n := range f.counts {
			tot[b] += n
		}
	}
	look := 0
	if r.main != nil {
		for _, f := range r.main.files {
			look += f.needsLook()
		}
	}
	lost := 0
	for _, k := range r.keepers {
		lost += k.onBase - k.onHead
	}
	_, _ = fmt.Fprintf(w, "v1review: %s vs 0.24: R=%d P=%d O=%d X=%d M=%d ?=%d; vs main: %d need a look; keeper lines missing: %d\n",
		r.cfg.Kind, tot[bucketResidue], tot[bucketPR], tot[bucketOther], tot[bucketSibling], tot[bucketMoved], tot[bucketUnknown], look, lost)
	for _, p := range paths {
		if p != "" {
			_, _ = fmt.Fprintf(w, "v1review: wrote %s\n", p)
		}
	}
	for _, n := range r.unplacedNotes() {
		_, _ = fmt.Fprintf(w, "v1review: note not placed (%s) %s %s new=%d old=%d match=%q\n", n.Why, n.Tab, n.Path, n.New, n.Old, n.Match)
	}
}

func runRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	var (
		configPath = fs.String("config", "", "path to the kind's config file (required)")
		repo       = fs.String("repo", ".", "path to the work tree to write into")
		dryRun     = fs.Bool("n", false, "list what would be restored without writing")
	)
	_ = fs.Parse(args)
	if *configPath == "" {
		fs.Usage()
		os.Exit(2)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	return runRestoreCmd(&git{dir: *repo}, cfg, *repo, *dryRun, os.Stdout)
}

func runPatch(args []string) error {
	fs := flag.NewFlagSet("patch", flag.ExitOnError)
	var (
		configPath = fs.String("config", "", "path to the kind's config file (required)")
		repo       = fs.String("repo", ".", "path to the work tree")
		apply      = fs.Bool("apply", false, "apply each file's patch to the work tree (rejected hunks go to <file>.rej) instead of printing")
	)
	_ = fs.Parse(args)
	if *configPath == "" || fs.NArg() == 0 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: v1review patch -config <kind.yaml> [-apply] <commit>...")
		fs.PrintDefaults()
		os.Exit(2)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	return runPatchCmd(&git{dir: *repo}, cfg, *repo, fs.Args(), *apply, os.Stdout)
}

func runRevertShared(args []string) error {
	fs := flag.NewFlagSet("revert-shared", flag.ExitOnError)
	var (
		configPath = fs.String("config", "", "path to the kind's config file (required)")
		repo       = fs.String("repo", ".", "path to the work tree to write into")
		dryRun     = fs.Bool("n", false, "list the shared files without changing them")
	)
	_ = fs.Parse(args)
	if *configPath == "" {
		fs.Usage()
		os.Exit(2)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	return runRevertSharedCmd(&git{dir: *repo}, cfg, *repo, *dryRun, os.Stdout)
}

func runFilter(args []string) error {
	fs := flag.NewFlagSet("filter", flag.ExitOnError)
	var (
		configPath = fs.String("config", "", "path to the kind's config file (required)")
		base       = fs.String("base", "origin/main", "ref the PR is based on")
		head       = fs.String("head", "HEAD", "ref of the PR head")
		repo       = fs.String("repo", ".", "path to the git repository")
		out        = fs.String("o", "", "write the report here instead of stdout")
	)
	_ = fs.Parse(args)
	if *configPath == "" {
		fs.Usage()
		os.Exit(2)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	g := &git{dir: *repo}
	r, err := buildReport(g, cfg, *base, *head)
	if err != nil {
		return err
	}
	return writeOut(*out, r.write)
}

func writeOut(out string, write func(io.Writer) error) error {
	if out == "" {
		return write(os.Stdout)
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	return write(f)
}
