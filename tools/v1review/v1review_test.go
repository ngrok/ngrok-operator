package main

import (
	"reflect"
	"regexp"
	"testing"
)

func TestParseDiff(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []fileDiff
	}{
		{
			name: "modified file",
			in: `diff --git a/x.go b/x.go
index 1..2 100644
--- a/x.go
+++ b/x.go
@@ -3,2 +3 @@ func f() {
-	a := 1
-	b := 2
+	c := 3
@@ -10,0 +10,1 @@
+	d := 4
`,
			want: []fileDiff{{
				oldPath: "x.go", newPath: "x.go",
				removed: []diffLine{{3, "\ta := 1"}, {4, "\tb := 2"}},
				added:   []diffLine{{3, "\tc := 3"}, {10, "\td := 4"}},
			}},
		},
		{
			name: "deleted file, then a renamed file whose removed line looks like a header",
			in: `diff --git a/gone.yaml b/gone.yaml
deleted file mode 100644
--- a/gone.yaml
+++ /dev/null
@@ -1 +0,0 @@
-kind: X
diff --git a/old.md b/new.md
similarity index 90%
rename from old.md
rename to new.md
--- a/old.md
+++ b/new.md
@@ -2 +2 @@
--- not a header
+++ not a header either
`,
			want: []fileDiff{
				{oldPath: "gone.yaml", removed: []diffLine{{1, "kind: X"}}},
				{
					oldPath: "old.md", newPath: "new.md",
					removed: []diffLine{{2, "-- not a header"}},
					added:   []diffLine{{2, "++ not a header either"}},
				},
			},
		},
		{
			name: "pure rename has no hunks",
			in: `diff --git a/a.go b/b.go
similarity index 100%
rename from a.go
rename to b.go
`,
			want: []fileDiff{{oldPath: "a.go", newPath: "b.go"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDiff([]byte(tt.in)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseDiff() =\n%#v\nwant\n%#v", got, tt.want)
			}
		})
	}
}

func TestPairReformatted(t *testing.T) {
	tests := []struct {
		name        string
		d           fileDiff
		wantRemoved map[int]bool
		wantAdded   map[int]bool
	}{
		{
			name: "realigned struct fields pair up",
			d: fileDiff{
				removed: []diffLine{{1, "\tA  int"}, {2, "\tBB int"}},
				added:   []diffLine{{1, "\tA   int"}, {2, "\tBB  int"}, {3, "\tCCC int"}},
			},
			wantRemoved: map[int]bool{0: true, 1: true},
			wantAdded:   map[int]bool{0: true, 1: true},
		},
		{
			name: "identical text is a move, not a reformat",
			d: fileDiff{
				removed: []diffLine{{1, "\tx()"}},
				added:   []diffLine{{9, "\tx()"}},
			},
			wantRemoved: map[int]bool{},
			wantAdded:   map[int]bool{},
		},
		{
			name: "each added line pairs at most once",
			d: fileDiff{
				removed: []diffLine{{1, "\tx( )"}, {2, "\tx( )"}},
				added:   []diffLine{{1, "\tx(  )"}},
			},
			wantRemoved: map[int]bool{0: true},
			wantAdded:   map[int]bool{0: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pairReformatted(tt.d)
			if !reflect.DeepEqual(got.removed, tt.wantRemoved) || !reflect.DeepEqual(got.added, tt.wantAdded) {
				t.Errorf("pairReformatted() = %v / %v, want %v / %v", got.removed, got.added, tt.wantRemoved, tt.wantAdded)
			}
		})
	}
}

func TestGlobRegexp(t *testing.T) {
	tests := []struct {
		glob, path string
		want       bool
	}{
		{"manifest-bundle.yaml", "manifest-bundle.yaml", true},
		{"manifest-bundle.yaml", "x/manifest-bundle.yaml", false},
		{"helm/*/tests/*.snap", "helm/op/tests/a.snap", true},
		{"helm/*/tests/*.snap", "helm/op/tests/sub/a.snap", false},
		{"helm/**/__snapshot__/*.snap", "helm/op/tests/agent/__snapshot__/a.snap", true},
		{"**/zz_generated.deepcopy.go", "api/ngrok/v1/zz_generated.deepcopy.go", true},
	}
	for _, tt := range tests {
		if got := globRegexp(tt.glob).MatchString(tt.path); got != tt.want {
			t.Errorf("globRegexp(%q).Match(%q) = %v, want %v", tt.glob, tt.path, got, tt.want)
		}
	}
}

func TestParseBlame(t *testing.T) {
	sha1 := "1111111111111111111111111111111111111111"
	sha2 := "2222222222222222222222222222222222222222"
	in := sha1 + " 1 1 2\nauthor x\nfilename f\n\tline one\n" +
		sha1 + " 2 2\n\tline two\n" +
		sha2 + " 5 3 1\nauthor y\nfilename f\n\tline three\n"
	want := map[int]string{1: sha1, 2: sha1, 3: sha2}
	if got := parseBlame([]byte(in)); !reflect.DeepEqual(got, want) {
		t.Errorf("parseBlame() = %v, want %v", got, want)
	}
}

func TestParseHunks(t *testing.T) {
	in := `diff --git a/x b/x
--- a/x
+++ b/x
@@ -3,3 +3,3 @@ func f() {
 a
-b
+c
 d
`
	got := parseHunks([]byte(in))
	want := []bhunk{{
		header: "@@ -3,3 +3,3 @@ func f() {",
		lines: []bline{
			{kind: ' ', text: "a", oldN: 3, newN: 3},
			{kind: '-', text: "b", oldN: 4},
			{kind: '+', text: "c", newN: 4},
			{kind: ' ', text: "d", oldN: 5, newN: 5},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseHunks() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestGoDecls(t *testing.T) {
	src := `package p

type R struct{}

const (
	A = 1
	_ = 2
)

func (r *R) Sync() {}

func (r R) Name() string { return "" }

func Free() {}
`
	got := goDecls(src)
	want := map[string]int{
		"type R":         3,
		"const A":        6,
		"func (*R).Sync": 10,
		"func (R).Name":  12,
		"func Free":      14,
	}
	if len(got) != len(want) {
		t.Fatalf("goDecls() = %v, want names %v", got, want)
	}
	for name, line := range want {
		if got[name].line != line {
			t.Errorf("goDecls()[%q].line = %d, want %d", name, got[name].line, line)
		}
	}
	if goDecls("not go")["x"].line != 0 || len(goDecls("not go")) != 0 {
		t.Errorf("goDecls on invalid source should be empty")
	}
}

func TestRestoreText(t *testing.T) {
	cfg := &config{Rewrites: []rewrite{
		{From: `(ingress|ngrok)v1alpha1 "github.com/ngrok/ngrok-operator/api/(ingress|ngrok)/v1alpha1"`, To: `ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"`},
		{From: `\b(ingress|ngrok)v1alpha1\.`, To: `ngrokv1.`},
	}}
	for i := range cfg.Rewrites {
		cfg.Rewrites[i].re = regexp.MustCompile(cfg.Rewrites[i].From)
	}
	tests := []struct {
		name string
		src  string
		pkg  string
		want string
	}{
		{
			name: "rewrites, sets the package, drops imports the rewrites made identical",
			src: `package ingress

import (
	ingressv1alpha1 "github.com/ngrok/ngrok-operator/api/ingress/v1alpha1"
	ngrokv1alpha1 "github.com/ngrok/ngrok-operator/api/ngrok/v1alpha1"
)

var _ = ingressv1alpha1.Domain{}
var _ = ngrokv1alpha1.AgentEndpoint{}
`,
			pkg: "ngrok",
			want: `package ngrok

import (
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

var _ = ngrokv1.Domain{}
var _ = ngrokv1.AgentEndpoint{}
`,
		},
		{
			name: "keeps the package when none is given",
			src:  "package ingress\n",
			want: "package ingress\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := restoreText(cfg, tt.src, tt.pkg); got != tt.want {
				t.Errorf("restoreText() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestRenderText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "paragraphs, code and PR links",
			in:   "Restores `sync` from #923.\n\n**Second**.",
			want: `<p>Restores <code>sync</code> from <a href="https://github.com/o/r/pull/923">#923</a>.</p><p><b>Second</b>.</p>`,
		},
		{
			name: "list items wrap onto the next line",
			in:   "Look at:\n- one\n  continued\n- two",
			want: `<p>Look at:</p><ul><li>one continued</li><li>two</li></ul>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := renderText(tt.in, "https://github.com/o/r"); got != tt.want {
				t.Errorf("renderText() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPlaceLineNotes(t *testing.T) {
	hunks := []bhunk{{lines: []bline{
		{kind: '-', oldN: 164, text: "resp, err := r.find()"},
		{kind: '+', newN: 184, text: "lookup, err := r.find()"},
		{kind: ' ', oldN: 165, newN: 185, text: "if err != nil {"},
	}}}
	fn := fileNotes{Lines: []lineNote{
		{New: 184, Match: "lookup", Note: "a"},
		{Old: 164, Note: "b"},
		{New: 185, Note: "c"},
		{New: 184, Match: "gone", Note: "d"},
	}}
	got, unplaced := placeLineNotes(fn, hunks)
	want := map[string][]string{"+184": {"a"}, "-164": {"b"}, "+185": {"c"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("placed = %v, want %v", got, want)
	}
	if len(unplaced) != 1 || unplaced[0].Note != "d" {
		t.Errorf("unplaced = %v, want the note whose match failed", unplaced)
	}
}

func TestClassifyFileMarkerBlock(t *testing.T) {
	cfg := &config{MarkerTag: "LEGACY-x-kind"}
	r := &report{migration: map[string]string{}, subjects: map[string]string{}}
	d := fileDiff{oldPath: "a.go", newPath: "a.go", removed: []diffLine{
		{1, "\t// LEGACY-x-kind: BEGIN"},
		{2, "\tlegacySetup()"},
		{3, "\t// LEGACY-x-kind: END"},
		{5, "\tunrelated()"},
	}}
	blameAt := func(string) (map[int]string, error) { return map[int]string{}, nil }
	fr, err := r.classifyFile(&git{}, cfg, &baselineCorpus{files: map[string]map[string]bool{}, all: map[string]bool{}}, blameAt, d)
	if err != nil {
		t.Fatal(err)
	}
	var got []lineClass
	for _, l := range fr.lines {
		got = append(got, l.class)
	}
	want := []lineClass{classMigration, classMigration, classMigration, classFlagged}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("classes = %v, want %v", got, want)
	}
}

func TestLegacyRuns(t *testing.T) {
	line := func(n int, c lineClass) classifiedLine {
		return classifiedLine{n: n, removed: true, class: c}
	}
	tests := []struct {
		name string
		in   []classifiedLine
		want []lineClass
	}{
		{
			name: "a removed watch block around an alpha reference",
			in:   []classifiedLine{line(10, classFlagged), line(11, classLegacyRef), line(12, classFlagged), line(13, classFlagged), line(20, classFlagged)},
			want: []lineClass{classLegacyRef, classLegacyRef, classLegacyRef, classLegacyRef, classFlagged},
		},
		{
			name: "a run longer than the cap stays flagged",
			in: func() []classifiedLine {
				var ls []classifiedLine
				for n := 1; n <= maxLegacyRun+1; n++ {
					c := classFlagged
					if n == 1 {
						c = classLegacyRef
					}
					ls = append(ls, line(n, c))
				}
				return ls
			}(),
			want: func() []lineClass {
				cs := []lineClass{classLegacyRef}
				for n := 2; n <= maxLegacyRun+1; n++ {
					cs = append(cs, classFlagged)
				}
				return cs
			}(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			legacyRuns(tt.in)
			var got []lineClass
			for _, l := range tt.in {
				got = append(got, l.class)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("classes = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClassifyFileMarkerScopes(t *testing.T) {
	cfg := &config{MarkerTag: "LEGACY-x-kind"}
	tests := []struct {
		name  string
		added map[string]bool
		d     fileDiff
		want  []lineClass
	}{
		{
			name: "a one-line marker covers the removed run under it",
			d: fileDiff{oldPath: "a.go", newPath: "a.go", removed: []diffLine{
				{1, "// LEGACY-x-kind: delete at cleanup."},
				{2, "func listLegacy() error {"},
				{3, "\treturn list()"},
				{9, "\tunrelated()"},
			}},
			want: []lineClass{classMigration, classMigration, classMigration, classFlagged},
		},
		{
			name:  "a deleted file the migration added",
			added: map[string]bool{"twin.go": true},
			d:     fileDiff{oldPath: "twin.go", removed: []diffLine{{1, "func pair() {"}, {2, "\tsync()"}}},
			want:  []lineClass{classMigration, classMigration},
		},
		{
			name: "a deleted file marked for deletion as a whole",
			d: fileDiff{oldPath: "types.go", removed: []diffLine{
				{1, "// LEGACY-x-kind: delete this whole file at cleanup."},
				{3, "type Old struct{}"},
			}},
			want: []lineClass{classMigration, classMigration},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &report{migration: map[string]string{}, subjects: map[string]string{}, migrationAdded: tt.added}
			blameAt := func(string) (map[int]string, error) { return map[int]string{}, nil }
			fr, err := r.classifyFile(&git{}, cfg, &baselineCorpus{files: map[string]map[string]bool{}, all: map[string]bool{}}, blameAt, tt.d)
			if err != nil {
				t.Fatal(err)
			}
			var got []lineClass
			for _, l := range fr.lines {
				got = append(got, l.class)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("classes = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMarkReplaced(t *testing.T) {
	l := func(kind byte, b bucket, sha string) bline {
		return bline{kind: kind, text: "x := compute()", bucket: b, sha: sha}
	}
	tests := []struct {
		name string
		in   []bline
		want []bucket
	}{
		{
			name: "a migration line this PR replaced",
			in:   []bline{l('-', bucketResidue, "m"), l('+', bucketPR, "p"), l(' ', 0, "")},
			want: []bucket{bucketPR, bucketPR, 0},
		},
		{
			name: "a run that still has migration code on the branch",
			in:   []bline{l('-', bucketResidue, "m"), l('+', bucketPR, "p"), l('+', bucketResidue, "m")},
			want: []bucket{bucketResidue, bucketPR, bucketResidue},
		},
		{
			name: "runs are separate",
			in:   []bline{l('-', bucketResidue, "m"), l(' ', 0, ""), l('+', bucketPR, "p")},
			want: []bucket{bucketResidue, 0, bucketPR},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			markReplaced(tt.in)
			var got []bucket
			for _, x := range tt.in {
				got = append(got, x.bucket)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buckets = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAddImport(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{
			name: "after the last operator import",
			in:   "package x\n\nimport (\n\t\"fmt\"\n\n\tfoo \"github.com/ngrok/ngrok-operator/internal/foo\"\n\tbar \"other/bar\"\n)\n\nvar _ = ngrokv1.Domain{}\n",
			want: "package x\n\nimport (\n\t\"fmt\"\n\n\tfoo \"github.com/ngrok/ngrok-operator/internal/foo\"\n\t" + ngrokv1Import + "\n\tbar \"other/bar\"\n)\n\nvar _ = ngrokv1.Domain{}\n",
		},
		{
			name: "at the end of the block without one",
			in:   "package x\n\nimport (\n\t\"fmt\"\n)\n\nvar _ = ngrokv1.Domain{}\n",
			want: "package x\n\nimport (\n\t\"fmt\"\n\t" + ngrokv1Import + "\n)\n\nvar _ = ngrokv1.Domain{}\n",
		},
		{
			name: "already imported",
			in:   "import (\n\t" + ngrokv1Import + "\n)\nvar _ = ngrokv1.Domain{}\n",
			want: "import (\n\t" + ngrokv1Import + "\n)\nvar _ = ngrokv1.Domain{}\n",
		},
		{
			name: "not used",
			in:   "import (\n\t\"fmt\"\n)\n",
			want: "import (\n\t\"fmt\"\n)\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := addImport(tt.in); got != tt.want {
				t.Errorf("addImport =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestRevertWarnings(t *testing.T) {
	cfg := &config{siblingTags: map[string]string{"LEGACY-y-kind": "Y"}}
	tests := []struct {
		name, before, after string
		want                []string
	}{
		{
			name:   "scheme registration reverted",
			before: "_ = ngrokv1.AddToScheme(s)\n",
			after:  "_ = ingressv1alpha1.AddToScheme(s)\n",
			want:   []string{"AddToScheme lines changed, check the scheme still registers ngrokv1"},
		},
		{
			name:   "another kind's marker lost",
			before: "// LEGACY-y-kind: BEGIN\nwatch()\n// LEGACY-y-kind: END\n",
			after:  "watch()\n",
			want:   []string{"lost 2 LEGACY-y-kind marker lines (Y), port them back if that kind still serves its alpha version"},
		},
		{
			name:   "clean",
			before: "a\n",
			after:  "b\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := revertWarnings(cfg, tt.before, tt.after); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("revertWarnings = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKeeperSurvival(t *testing.T) {
	cfg := &config{}
	commits := []keeperCommit{
		{sha: "kept", added: map[string]string{"wildcard := true": "a.go"}},
		{sha: "lost", added: map[string]string{"retry()": "a.go", "gone()": "a.go"}},
		{sha: "deleted", added: map[string]string{"twin()": "twin.go"}},
	}
	base := map[string]string{"a.go": "wildcard := true\nretry()\ngone()\n", "twin.go": "twin()\n"}
	head := map[string]string{"a.go": "wildcard := true\nretry()\n"}
	got, err := keeperSurvival(cfg, commits, base, head)
	if err != nil {
		t.Fatal(err)
	}
	want := []keeper{
		{sha: "lost", onBase: 2, onHead: 1, missing: []string{"a.go: gone()"}},
		{sha: "kept", onBase: 1, onHead: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("keeperSurvival = %+v, want %+v", got, want)
	}
}
