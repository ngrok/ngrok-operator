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
//	filter    Classifies the PR's diff against main line by line and lists
//	          only lines that are neither a removal of migration code nor a
//	          restore of renamed 0.24 code.
//
// Usage:
//
//	go run ./tools/v1review baseline -config tools/v1review/kinds/domain.yaml -head origin/<branch> -o local/domain-baseline.html [-push]
//	go run ./tools/v1review baseline -config tools/v1review/kinds/domain.yaml -head origin/<branch> -o local/domain.html -json local/domain.json -notes local/domain-notes.yaml
//	go run ./tools/v1review restore -config tools/v1review/kinds/ippolicy.yaml [-n]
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
	_, _ = fmt.Fprintln(os.Stderr, "usage: v1review baseline|restore|filter [flags] (-h for flags)")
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
	if *configPath == "" {
		fs.Usage()
		os.Exit(2)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	g := &git{dir: *repo}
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
