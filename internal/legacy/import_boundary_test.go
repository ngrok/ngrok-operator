package legacy

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/ngrok/ngrok-operator"

// legacyAPIPackages are the Go packages of the kinds that 1.1 deletes.
var legacyAPIPackages = []string{
	module + "/api/ingress/v1alpha1",
	module + "/api/ngrok/v1alpha1",
}

// mayImportLegacyAPI reports whether pkg is allowed to import the legacy API
// packages: this package and the API packages themselves.
func mayImportLegacyAPI(pkg string) bool {
	return pkg == module+"/internal/legacy" ||
		strings.HasPrefix(pkg, module+"/api/")
}

// TestLegacyImportBoundary checks that only internal/legacy uses the v1alpha1
// Go packages, so they can be deleted. It stays skipped until the last of the
// K8SOP-359..364 removal PRs; until then it logs what still imports them, so
// the list visibly shrinks.
func TestLegacyImportBoundary(t *testing.T) {
	offenders := legacyImporters(t)
	for _, o := range offenders {
		t.Log(o)
	}
	t.Skipf("enabled by the last K8SOP-359..364 PR; %d packages still import the v1alpha1 API", len(offenders))

	if len(offenders) > 0 {
		t.Fatalf("%d packages outside internal/legacy import the v1alpha1 API", len(offenders))
	}
}

// legacyImporters lists the packages, test files included, that import a
// legacy API package without being allowed to.
func legacyImporters(t *testing.T) []string {
	t.Helper()

	cmd := exec.Command("go", "list", "-json=ImportPath,Imports,TestImports,XTestImports", module+"/...")
	cmd.Dir = "../.."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}

	var offenders []string
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p struct {
			ImportPath   string
			Imports      []string
			TestImports  []string
			XTestImports []string
		}
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("decoding go list output: %v", err)
		}
		if mayImportLegacyAPI(p.ImportPath) {
			continue
		}
		imports := slices.Concat(p.Imports, p.TestImports, p.XTestImports)
		for _, legacyPkg := range legacyAPIPackages {
			if slices.Contains(imports, legacyPkg) {
				offenders = append(offenders, p.ImportPath+" imports "+legacyPkg)
			}
		}
	}
	return offenders
}
