package scripts_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

// Execute the workflow's acceptance commands: an independent worker cannot
// conceal a failed, cancelled, missing-result or unexpectedly skipped check.
func TestE2EAcceptanceGates(t *testing.T) {
	b, err := os.ReadFile("../.github/workflows/ci.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Needs []string
			Steps []struct{ Run string }
		}
	}
	if err := yaml.Unmarshal(b, &workflow); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"build-images", "build-and-test", "e2e", "e2e-multi-namespace", "e2e-uninstall"} {
		gate := workflow.Jobs[name]
		for _, dependency := range gate.Needs {
			for _, result := range []string{"success", "failure", "cancelled", "skipped", ""} {
				t.Run(name+"/"+dependency+"/"+result, func(t *testing.T) {
					results := map[string]map[string]string{}
					for _, prerequisite := range gate.Needs {
						results[prerequisite] = map[string]string{"result": "success"}
					}
					results[dependency]["result"] = result
					payload, err := json.Marshal(results)
					if err != nil {
						t.Fatal(err)
					}
					cmd := exec.Command("bash", "-e", "-c", gate.Steps[0].Run)
					cmd.Env = append(os.Environ(), "RESULTS="+string(payload))
					err = cmd.Run()
					wantSuccess := result == "success" || result == "skipped" && (dependency == "basic-tests" || dependency == "helm")
					if (err == nil) != wantSuccess {
						t.Fatalf("result %q: error=%v, want success=%v", result, err, wantSuccess)
					}
				})
			}
		}
	}
}

// Exercise the real shell entrypoint against an HTTP API, including pagination.
// No real account credentials or cluster are used by these regression tests.
func TestEndpointOwnership(t *testing.T) {
	const identity = "ci-a0123456789bcdef"
	var deleted []string
	var listStatus = http.StatusOK
	var malformed bool
	var failNext, lists int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodDelete {
			deleted = append(deleted, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		lists++
		if failNext > 0 {
			failNext--
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(listStatus)
		if listStatus != http.StatusOK {
			return
		}
		if malformed {
			_, _ = fmt.Fprint(w, `{}`)
			return
		}
		if r.URL.Path == "/page2" {
			_, _ = fmt.Fprintf(w, `{"endpoints":[{"id":"ep_owned","url":"https://uninstall-%s-cloud.internal"}]}`, identity)
		} else {
			_, _ = fmt.Fprintf(w, `{"endpoints":[{"id":"ep_sibling","url":"https://uninstall-ci-b0123456789bcdef-cloud.internal"},{"id":"ep_prefix","url":"https://uninstall-%sx.internal"}],"next_page_uri":%q}`, identity, "http://"+r.Host+"/page2")
		}
	}))
	defer server.Close()
	retries := "1"
	invoke := func(id string, args ...string) error {
		cmd := exec.Command("../tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh", args...)
		cmd.Env = append(os.Environ(), "NGROK_ACCESS_TOKEN=test", "NGROK_API_URL="+server.URL, "E2E_RUN_ID="+id, "MAX_RETRIES="+retries, "RETRY_DELAY=0")
		out, err := cmd.CombinedOutput()
		t.Log(string(out))
		return err
	}
	if err := invoke(identity, "endpoint", "exists", "cloud.internal"); err != nil {
		t.Fatal(err)
	}
	if err := invoke(identity, "endpoint", "exists", "ci-b0123456789bcdef"); err == nil {
		t.Fatal("sibling endpoint satisfied the existence assertion")
	}
	if err := invoke(identity, "endpoint", "absent", "ci-b0123456789bcdef"); err != nil {
		t.Fatal("sibling endpoint contaminated the absence assertion")
	}
	if err := invoke(identity, "endpoint", "delete-matching", ".*"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(deleted) != 1 || deleted[0] != "/endpoints/ep_owned" {
		t.Fatalf("deleted other run's resources: %v", deleted)
	}
	mu.Unlock()
	for _, id := range []string{"", "ci-.*", "ci-a0123456789bcdef-extra"} {
		if err := invoke(id, "endpoint", "delete-matching", ".*"); err == nil {
			t.Fatalf("accepted invalid identity %q", id)
		}
	}
	for _, status := range []int{403, 429, 500} {
		mu.Lock()
		listStatus = status
		mu.Unlock()
		for _, command := range []string{"absent", "delete-matching"} {
			if err := invoke(identity, "endpoint", command, ".*"); err == nil {
				t.Fatalf("HTTP %d accepted by %s", status, command)
			}
		}
	}
	// Concurrent runs share the account, so one 503 must be retried rather
	// than fail the check, and must never count as absence. A 403 can't be
	// fixed by retrying, so it fails on the first attempt.
	retries = "3"
	for _, command := range []string{"exists", "absent"} {
		pattern := map[string]string{"exists": "cloud.internal", "absent": "ci-b0123456789bcdef"}[command]
		mu.Lock()
		listStatus, failNext = http.StatusOK, 1
		mu.Unlock()
		if err := invoke(identity, "endpoint", command, pattern); err != nil {
			t.Fatalf("endpoint %s did not retry a 503: %v", command, err)
		}
		mu.Lock()
		listStatus, failNext, lists = http.StatusOK, 3, 0
		mu.Unlock()
		if err := invoke(identity, "endpoint", command, pattern); err == nil {
			t.Fatalf("endpoint %s passed while every lookup failed", command)
		}
		mu.Lock()
		listStatus, failNext, lists = http.StatusForbidden, 0, 0
		mu.Unlock()
		err := invoke(identity, "endpoint", command, pattern)
		mu.Lock()
		lookups := lists
		mu.Unlock()
		if err == nil || lookups != 1 {
			t.Fatalf("endpoint %s on HTTP 403: err=%v after %d lookups, want failure after 1", command, err, lookups)
		}
	}
	retries = "1"
	mu.Lock()
	listStatus, failNext = http.StatusOK, 0
	malformed = true
	mu.Unlock()
	for _, command := range []string{"absent", "delete-matching"} {
		if err := invoke(identity, "endpoint", command, ".*"); err == nil {
			t.Fatalf("malformed successful response accepted by %s", command)
		}
	}
}

func TestOperatorAbsenceRequires404(t *testing.T) {
	for _, status := range []int{200, 403, 404, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, `{"error_code":"ERR_NGROK_TEST"}`)
			}))
			defer server.Close()
			cmd := exec.Command("../tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh", "k8sop", "absent", "k8sop_test")
			cmd.Env = append(os.Environ(), "NGROK_ACCESS_TOKEN=test", "NGROK_API_URL="+server.URL, "MAX_RETRIES=1")
			err := cmd.Run()
			if (err == nil) != (status == 404) {
				t.Fatalf("HTTP %d: %v", status, err)
			}
		})
	}
	// A transient error followed by 404 is absence; a lookup error alone never is.
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(map[bool]int{true: http.StatusTooManyRequests, false: http.StatusNotFound}[calls.Add(1) == 1])
	}))
	defer server.Close()
	cmd := exec.Command("../tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh", "k8sop", "absent", "k8sop_test")
	cmd.Env = append(os.Environ(), "NGROK_ACCESS_TOKEN=test", "NGROK_API_URL="+server.URL, "MAX_RETRIES=2", "RETRY_DELAY=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("429 then 404 was not absence: %v: %s", err, out)
	}
	// A 404 whose transfer then fails is not a confirmed absence.
	truncated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"error_code"`)
	}))
	defer truncated.Close()
	cmd = exec.Command("../tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh", "k8sop", "absent", "k8sop_test")
	cmd.Env = append(os.Environ(), "NGROK_ACCESS_TOKEN=test", "NGROK_API_URL="+truncated.URL, "MAX_RETRIES=2", "RETRY_DELAY=0")
	if err := cmd.Run(); err == nil {
		t.Fatal("a truncated 404 counted as absence")
	}
}

// Sweep deletes by identity across every resource kind E2E creates. A wrong
// boundary or field would delete a live sibling run's resources, or leak.
func TestSweep(t *testing.T) {
	const (
		old   = "2026-01-01T00:00:00Z"
		owned = "ci-a0123456789bcdef"
	)
	young := time.Now().UTC().Format(time.RFC3339)
	collections := map[string]string{
		"endpoints": fmt.Sprintf(`[
			{"id":"ep_owned","type":"cloud","url":"https://uninstall-%[1]s-cloud.internal","created_at":%[2]q},
			{"id":"ep_agent","type":"agent","url":"https://uninstall-%[1]s-agent.internal","created_at":%[2]q},
			{"id":"ep_sibling","type":"cloud","url":"https://uninstall-ci-b0123456789bcdef-cloud.internal","created_at":%[3]q},
			{"id":"ep_prefix","type":"cloud","url":"https://uninstall-%[1]sx.internal","created_at":%[2]q}]`, owned, old, young),
		"kubernetes_operators": fmt.Sprintf(`[
			{"id":"k8sop_namespace","deployment":{"namespace":"uninstall-%[1]s"},"created_at":"2026-01-01T00:00:00.123Z"},
			{"id":"k8sop_description","description":"e2e %[1]s","deployment":{"namespace":"ngrok-operator"},"created_at":%[3]q},
			{"id":"k8sop_unrelated","description":"production","deployment":{"namespace":"ngrok-operator"},"created_at":%[2]q}]`, owned, old, young),
		"reserved_domains": fmt.Sprintf(`[
			{"id":"rd_owned","domain":"lb-test-%[1]s.ngrok.app","created_at":%[2]q},
			{"id":"rd_old_sibling","domain":"lb-test-ci-c0123456789bcdef.ngrok.app","created_at":%[2]q},
			{"id":"rd_unrelated","domain":"example.ngrok.app","created_at":%[2]q}]`, owned, old),
		"ip_policies": fmt.Sprintf(`[
			{"id":"ipp_owned","description":"upgrade-%[1]s-finalizers","created_at":%[3]q},
			{"id":"ipp_unrelated","created_at":%[2]q}]`, owned, old, young),
		"reserved_addrs": fmt.Sprintf(`[
			{"id":"ra_owned","metadata":"{\"namespace\":\"e2e-%[1]s\",\"name\":\"test-tcp-lb\"}","created_at":%[2]q},
			{"id":"ra_unowned","metadata":"not JSON","created_at":%[2]q}]`, owned, old),
	}
	var deleted []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		collection := strings.Trim(r.URL.Path, "/")
		switch {
		case r.Method == http.MethodDelete:
			deleted = append(deleted, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		case collection == "reserved_addrs":
			// Owned resources on a second page must still be found.
			_, _ = fmt.Fprintf(w, `{"reserved_addrs":[],"next_page_uri":%q}`, "http://"+r.Host+"/reserved_addrs_page2")
		case collection == "reserved_addrs_page2":
			_, _ = fmt.Fprintf(w, `{"reserved_addrs":%s}`, collections["reserved_addrs"])
		case collection == "kubernetes_operators":
			// The API lists operators under "operators", not the path name.
			_, _ = fmt.Fprintf(w, `{"operators":%s}`, collections[collection])
		default:
			_, _ = fmt.Fprintf(w, `{%q:%s}`, collection, collections[collection])
		}
	}))
	defer server.Close()
	sweep := func(env ...string) []string {
		t.Helper()
		mu.Lock()
		deleted = nil
		mu.Unlock()
		cmd := exec.Command("../tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh", "sweep")
		cmd.Env = append(os.Environ(), append(env, "NGROK_ACCESS_TOKEN=test", "NGROK_API_URL="+server.URL)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		mu.Lock()
		defer mu.Unlock()
		sort.Strings(deleted)
		return deleted
	}
	got := sweep("E2E_RUN_ID=" + owned)
	want := []string{"/endpoints/ep_owned", "/ip_policies/ipp_owned", "/kubernetes_operators/k8sop_description",
		"/kubernetes_operators/k8sop_namespace", "/reserved_addrs/ra_owned", "/reserved_domains/rd_owned"}
	if !slices.Equal(got, want) {
		t.Errorf("run sweep deleted %v, want %v", got, want)
	}
	// Orphan collection: any run's resources, but only once they are old.
	got = sweep("E2E_RUN_ID=", "SWEEP_OLDER_THAN=7200")
	want = []string{"/endpoints/ep_owned", "/kubernetes_operators/k8sop_namespace", "/reserved_addrs/ra_owned",
		"/reserved_domains/rd_old_sibling", "/reserved_domains/rd_owned"}
	if !slices.Equal(got, want) {
		t.Errorf("orphan sweep deleted %v, want %v", got, want)
	}
	for _, env := range [][]string{{"E2E_RUN_ID="}, {"E2E_RUN_ID=ci-.*"}, {"E2E_RUN_ID=", "SWEEP_OLDER_THAN=0"}} {
		cmd := exec.Command("../tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh", "sweep")
		cmd.Env = append(os.Environ(), append(env, "NGROK_ACCESS_TOKEN=test", "NGROK_API_URL="+server.URL)...)
		if err := cmd.Run(); err == nil {
			t.Errorf("sweep accepted %v", env)
		}
	}
}

// The uninstall matrix in ci.yaml must run every scenario exactly once, so a
// new scenario can't silently go untested.
func TestUninstallShards(t *testing.T) {
	b, err := os.ReadFile("../.github/workflows/ci.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix struct {
					Include []struct{ Scenarios string }
				}
			}
		}
	}
	if err := yaml.Unmarshal(b, &workflow); err != nil {
		t.Fatal(err)
	}
	var sharded []string
	for _, shard := range workflow.Jobs["e2e-uninstall-tests"].Strategy.Matrix.Include {
		sharded = append(sharded, strings.Fields(shard.Scenarios)...)
	}
	tests, err := filepath.Glob("../tests/chainsaw-uninstall/*/chainsaw-test.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var scenarios []string
	for _, test := range tests {
		scenarios = append(scenarios, filepath.Base(filepath.Dir(test)))
	}
	sort.Strings(sharded)
	if !slices.Equal(sharded, scenarios) {
		t.Errorf("uninstall shards run %v, want each of %v once", sharded, scenarios)
	}
}

var accountName = regexp.MustCompile(`[a-z0-9][a-z0-9.-]*\.(?:internal|ngrok\.app|ngrok\.io|ngrok-free\.app|ngrok\.dev)\b|kubernetes://[^\s"']+`)

func TestRenderIsolation(t *testing.T) {
	for _, suite := range []string{"chainsaw", "chainsaw-multi-ns", "chainsaw-uninstall"} {
		t.Run(suite, func(t *testing.T) {
			for _, id := range []string{"ci-a0123456789bcdef", "ci-b0123456789bcdef"} {
				destination := filepath.Join(t.TempDir(), "suite")
				cmd := exec.Command("./e2e-render.sh", "../tests/"+suite, destination)
				cmd.Env = append(os.Environ(), "E2E_RUN_ID="+id)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				err := filepath.WalkDir(destination, func(path string, entry os.DirEntry, err error) error {
					if err != nil || entry.IsDir() {
						return err
					}
					if ext := filepath.Ext(path); ext != ".yaml" && ext != ".sh" {
						return nil
					}
					b, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					for _, old := range []string{"uninstall-test", "namespace-a", "namespace-b", "upgrade-legacy-", "aep-ns-a", "aep-ns-b", "app.example.com", "foo.bar.com", "foo.internal", "service.namespace.internal", "ing-test-unwatched.ngrok.app"} {
						if strings.Contains(string(b), old) {
							t.Errorf("%s contains unscoped %q", path, old)
						}
					}
					// Any other account-visible hostname literal must carry the
					// run identity too, or two runs would claim the same name.
					for n, line := range strings.Split(string(b), "\n") {
						if strings.HasPrefix(strings.TrimSpace(line), "#") {
							continue
						}
						for _, name := range accountName.FindAllString(line, -1) {
							if !strings.Contains(name, id) {
								t.Errorf("%s:%d: %q does not contain the run identity; scope it in e2e-render.sh", path, n+1, name)
							}
						}
					}
					if filepath.Ext(path) == ".yaml" {
						var obj struct {
							Kind     string
							Metadata struct{ Name string }
						}
						if err := yaml.Unmarshal(b, &obj); err != nil {
							return err
						}
						if suite == "chainsaw-uninstall" && obj.Kind == "Service" {
							// The translator composes a DNS label from Service UID,
							// Service name, namespace and port. Scope the namespace
							// without duplicating the full identity in the backend name.
							label := "abcde-" + obj.Metadata.Name + "-uninstall-" + id + "-65535"
							if len(label) > 63 {
								t.Errorf("generated internal DNS label too long (%d): %s", len(label), label)
							}
						}
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
