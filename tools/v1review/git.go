package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type git struct {
	dir string
}

func (g *git) run(stdin io.Reader, args ...string) ([]byte, error) {
	return g.runEnv(nil, stdin, args...)
}

// runEnv runs git with extra environment variables, such as GIT_INDEX_FILE.
func (g *git) runEnv(env []string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	cmd.Stdin = stdin
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (g *git) revParse(ref string) (string, error) {
	out, err := g.run(nil, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (g *git) subject(sha string) string {
	out, err := g.run(nil, "log", "-1", "--format=%h %s", sha)
	if err != nil {
		return sha
	}
	return strings.TrimSpace(string(out))
}

func (g *git) diff(base, head string) ([]fileDiff, error) {
	out, err := g.run(nil, "diff", "--no-color", "--no-ext-diff", "-U0", "-M", base, head)
	if err != nil {
		return nil, err
	}
	return parseDiff(out), nil
}

// blame returns the commit of every line of path at rev, indexed by line
// number. Whitespace-only changes are looked through. Moves are not (-M would
// credit a duplicated line, like a repeated Expect, to an older commit).
func (g *git) blame(rev, path string, extra ...string) (map[int]string, error) {
	args := append([]string{"blame", "-w"}, extra...)
	out, err := g.run(nil, append(args, "--porcelain", rev, "--", path)...)
	if err != nil {
		return nil, err
	}
	return parseBlame(out), nil
}

// parseBlame reads `git blame --porcelain`. Each line group starts with
// "<sha> <orig-line> <final-line> [<count>]"; content lines start with a tab.
func parseBlame(out []byte) map[int]string {
	lines := map[int]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || len(f[0]) != 40 {
			continue
		}
		n, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		lines[n] = f[0]
	}
	return lines
}

// grepLines returns path -> line numbers of lines containing s at rev.
func (g *git) grepLines(rev, s string) (map[string][]int, error) {
	out, err := g.run(nil, "grep", "-n", "-F", s, rev)
	if err != nil {
		// git grep exits 1 when nothing matches.
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return nil, nil
		}
		return nil, err
	}
	hits := map[string][]int{}
	for l := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		// <rev>:<path>:<line>:<text>
		parts := strings.SplitN(strings.TrimPrefix(l, rev+":"), ":", 3)
		if len(parts) < 2 {
			continue
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		hits[parts[0]] = append(hits[parts[0]], n)
	}
	return hits, nil
}

func (g *git) listFiles(rev string, prefixes []string) ([]string, error) {
	out, err := g.run(nil, append([]string{"ls-tree", "-r", "--name-only", rev, "--"}, prefixes...)...)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// readFiles returns the contents of paths at rev; missing paths are omitted.
func (g *git) readFiles(rev string, paths []string) (map[string]string, error) {
	var in bytes.Buffer
	for _, p := range paths {
		fmt.Fprintf(&in, "%s:%s\n", rev, p)
	}
	out, err := g.run(&in, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	r := bufio.NewReader(bytes.NewReader(out))
	for _, p := range paths {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("cat-file: %w", err)
		}
		f := strings.Fields(header)
		if len(f) == 2 && f[1] == "missing" {
			continue
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("cat-file: unexpected header %q", header)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			return nil, fmt.Errorf("cat-file: header %q: %w", header, err)
		}
		buf := make([]byte, size+1) // content plus trailing newline
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, fmt.Errorf("cat-file %s: %w", p, err)
		}
		files[p] = string(buf[:size])
	}
	return files, nil
}

type fileDiff struct {
	oldPath, newPath string // "" when the file is added or deleted
	removed          []diffLine
	added            []diffLine
}

func (f fileDiff) path() string {
	if f.newPath != "" {
		return f.newPath
	}
	return f.oldPath
}

type diffLine struct {
	n    int // line number in the old file (removed) or new file (added)
	text string
}

// parseDiff reads `git diff -U0` output.
func parseDiff(out []byte) []fileDiff {
	var (
		files            []fileDiff
		cur              *fileDiff
		inHunk           bool
		oldLine, newLine int
	)
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "diff --git "):
			files = append(files, fileDiff{})
			cur = &files[len(files)-1]
			inHunk = false
		case cur == nil:
		case strings.HasPrefix(l, "@@ "):
			oldLine, newLine = parseHunkHeader(l)
			inHunk = true
		case inHunk && strings.HasPrefix(l, "-"):
			cur.removed = append(cur.removed, diffLine{n: oldLine, text: l[1:]})
			oldLine++
		case inHunk && strings.HasPrefix(l, "+"):
			cur.added = append(cur.added, diffLine{n: newLine, text: l[1:]})
			newLine++
		case inHunk:
		// Headers. A pure rename has no ---/+++ lines, only rename lines.
		case strings.HasPrefix(l, "rename from "):
			cur.oldPath = strings.TrimPrefix(l, "rename from ")
		case strings.HasPrefix(l, "rename to "):
			cur.newPath = strings.TrimPrefix(l, "rename to ")
		case strings.HasPrefix(l, "--- "):
			cur.oldPath = diffPath(strings.TrimPrefix(l, "--- "), "a/")
		case strings.HasPrefix(l, "+++ "):
			cur.newPath = diffPath(strings.TrimPrefix(l, "+++ "), "b/")
		}
	}
	return files
}

func diffPath(s, prefix string) string {
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}

// parseHunkHeader returns the first old and new line numbers of
// "@@ -a[,b] +c[,d] @@".
func parseHunkHeader(l string) (oldStart, newStart int) {
	f := strings.Fields(l)
	if len(f) < 3 {
		return 0, 0
	}
	start := func(s string) int {
		s = strings.TrimLeft(s, "-+")
		s, _, _ = strings.Cut(s, ",")
		n, _ := strconv.Atoi(s)
		return n
	}
	return start(f[1]), start(f[2])
}

// blameReverse returns, for each line of path at from, the last commit on
// the way to to that still had the line.
func (g *git) blameReverse(from, to, path string) (map[int]string, error) {
	out, err := g.run(nil, "blame", "-w", "--reverse", "--porcelain", from+".."+to, "--", path)
	if err != nil {
		return nil, err
	}
	return parseBlame(out), nil
}
