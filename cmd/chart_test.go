package cmd

// The tests in this file keep the Helm chart in step with internal/flags. The
// chart names every setting's env var by hand in files/operator-env.yaml and
// holds its key in values.yaml, and nothing else connects those to the flags,
// so these are the tests that fail when a setting is added, renamed or given
// a new default in only one place. See specs/configuration.md.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"

	"github.com/ngrok/ngrok-operator/internal/flags"
	"github.com/ngrok/ngrok-operator/internal/flags/flagstest"
)

var chartDir = filepath.Join("..", "helm", "ngrok-operator")

func TestLegacyCRDInstallation(t *testing.T) {
	helm, err := exec.LookPath("helm")
	require.NoError(t, err)
	for _, chart := range []string{"ngrok-operator", "ngrok-crds"} {
		for _, install := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/legacy=%t", chart, install), func(t *testing.T) {
				key := "legacy.install"
				if chart == "ngrok-operator" {
					key = "ngrok-crds." + key
				}
				args := []string{"template", "t", filepath.Join("..", "helm", chart)}
				// Exercise defaults as well as the explicit opt-out.
				if !install {
					args = append(args, "--set", key+"=false")
				}
				out, err := exec.Command(helm, args...).CombinedOutput()
				require.NoError(t, err, string(out))
				var names []string
				for doc := range strings.SplitSeq(string(out), "\n---") {
					var obj struct {
						Kind     string                `json:"kind"`
						Metadata struct{ Name string } `json:"metadata"`
					}
					require.NoError(t, yaml.Unmarshal([]byte(doc), &obj))
					if obj.Kind == "CustomResourceDefinition" {
						names = append(names, obj.Metadata.Name)
					}
				}
				for _, name := range []string{
					"agentendpoints.ngrok.k8s.ngrok.com", "cloudendpoints.ngrok.k8s.ngrok.com",
					"kubernetesoperators.ngrok.k8s.ngrok.com", "ngroktrafficpolicies.ngrok.k8s.ngrok.com",
					"domains.ingress.k8s.ngrok.com", "ippolicies.ingress.k8s.ngrok.com",
				} {
					if install {
						assert.Contains(t, names, name)
					} else {
						assert.NotContains(t, names, name)
					}
				}
				for _, name := range []string{"agentendpoints", "cloudendpoints", "kubernetesoperators", "trafficpolicies", "domains", "ippolicies", "privateendpoints"} {
					assert.Contains(t, names, name+".ngrok.com")
				}
				assert.Contains(t, names, "boundendpoints.bindings.k8s.ngrok.com")
			})
		}
	}
}

// chartEnv is files/operator-env.yaml: each setting's variable by its path.
func chartEnv(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(chartDir, "files", "operator-env.yaml"))
	require.NoError(t, err)
	var names map[string]string
	require.NoError(t, yaml.Unmarshal(b, &names))
	return names
}

// flagsByEnv is each setting's flag by its variable, from a fresh command
// tree. Settings several commands share appear once.
func flagsByEnv() map[string]*pflag.Flag {
	byEnv := map[string]*pflag.Flag{}
	for f := range flags.Flags(newRoot()) {
		if env := f.Annotations[flags.AnnotationEnv]; env != nil {
			byEnv[env[0]] = f
		}
	}
	return byEnv
}

// envFromPath is the variable the naming rule gives a path under ngrok in the
// values: NGROK_OPERATOR__, then the path with "__" between levels and "_"
// between words.
func envFromPath(path string) string {
	parts := strings.Split(path, ".")
	for i, p := range parts {
		parts[i] = strings.ToUpper(camelWords.ReplaceAllString(p, "${1}_${2}"))
	}
	return "NGROK_OPERATOR__" + strings.Join(parts, "__")
}

var camelWords = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// TestChartEnvNames checks that each variable in the chart's table follows the
// naming rule for its values path.
func TestChartEnvNames(t *testing.T) {
	for path, name := range chartEnv(t) {
		assert.Equal(t, envFromPath(path), name, path)
	}
}

// TestChartEnvMatchesFlags checks that the chart's table and internal/flags
// name the same variables.
func TestChartEnvMatchesFlags(t *testing.T) {
	var inChart, inGo []string
	for _, name := range chartEnv(t) {
		inChart = append(inChart, name)
	}
	for name := range flagsByEnv() {
		inGo = append(inGo, name)
	}
	sort.Strings(inChart)
	sort.Strings(inGo)
	assert.Equal(t, inGo, inChart, "files/operator-env.yaml and internal/flags must list the same variables")
}

// TestChartValuesMatchDefaults checks that every setting in the chart's table
// has a values.yaml key holding empty or its flag's default, and that
// values.yaml has no operator setting the table leaves out.
func TestChartValuesMatchDefaults(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	require.NoError(t, err)
	var chart struct {
		Ngrok map[string]any `json:"ngrok"`
	}
	require.NoError(t, yaml.Unmarshal(b, &chart))
	values := chart.Ngrok
	byEnv := flagsByEnv()
	table := chartEnv(t)

	inTable := map[string]bool{}
	for path, name := range table {
		inTable[path] = true
		v, ok := lookup(values, strings.Split(path, "."))
		if !assert.True(t, ok, "values.yaml has no ngrok.%s", path) || isEmpty(v) {
			continue
		}
		if f, ok := byEnv[name]; ok {
			assert.Equal(t, f.DefValue, encode(v), "values.yaml ngrok.%s differs from the default of %s", path, name)
		}
	}

	var walk func(path []string, v any)
	walk = func(path []string, v any) {
		key := strings.Join(path, ".")
		m, isMap := v.(map[string]any)
		if !isMap || inTable[key] {
			assert.True(t, inTable[key], "values.yaml ngrok.%s is not in files/operator-env.yaml", key)
			return
		}
		for k, child := range m {
			walk(append(append([]string{}, path...), k), child)
		}
	}
	// Values only the chart reads: the credentials Secret, the IngressClass
	// it renders and the cleanup hook it runs.
	delete(values, "credentials")
	features := values["features"].(map[string]any)
	delete(features["ingress"].(map[string]any), "ingressClass")
	delete(features["cleanup"].(map[string]any), "enabled")
	delete(features["cleanup"].(map[string]any), "timeout")
	for key, v := range values {
		walk([]string{key}, v)
	}
}

// TestChartComponentOverrides checks that every components.common key is
// documented, commented out, under each component that takes it, and that no
// component sets one in values.yaml: a set key would always override the
// common value.
func TestChartComponentOverrides(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	require.NoError(t, err)
	var chart struct {
		Components map[string]map[string]any `json:"components"`
	}
	require.NoError(t, yaml.Unmarshal(b, &chart))
	// The common keys, set or commented out, from their documentation.
	common := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^## @(?:param|extra) components\.common\.(\w+)`).FindAllStringSubmatch(string(b), -1) {
		common[m[1]] = true
	}
	require.NotEmpty(t, common)
	for _, component := range []string{"apiManager", "agent", "bindingsForwarder"} {
		for key := range common {
			path := "components." + component + "." + key
			assert.Contains(t, string(b), "## @extra "+path+" ", "values.yaml does not document %s", path)
			assert.NotContains(t, chart.Components[component], key, "values.yaml sets %s, so it always overrides components.common.%s", path, key)
		}
	}
}

// TestChartSchemaClosed checks that values.schema.json rejects a values path
// the chart does not read. readme-generator leaves every object open, so
// `make close-schema` closes the ones with a known key set and puts back the
// keys documented with "@extra", which have no value for it to read: a schema
// regenerated without it fails here instead of letting a typo render cleanly
// with the setting dropped. See helm/ngrok-operator/close-schema.jq.
func TestChartSchemaClosed(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(chartDir, "values.schema.json"))
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, json.Unmarshal(b, &schema))

	// The root takes the subchart values Helm keeps there, and
	// templates/_legacy-values.tpl reports a pre-0.25 top-level key itself,
	// naming the path it moved to.
	assert.Nil(t, schema["additionalProperties"], "the root must stay open")

	// close-schema.jq's "opened" list, which must stay in step with this one.
	// values.yaml gives these a default with keys in it, so they have a known
	// key set, but the template hands the whole map to toYaml: every field
	// Kubernetes accepts is valid, not only the ones with a chart default.
	open := map[string]bool{"components.cleanupHook.resources": true}
	seen := map[string]bool{}

	var walk func(path string, node map[string]any)
	walk = func(path string, node map[string]any) {
		props, ok := node["properties"].(map[string]any)
		if !ok {
			return // A free-form map: labels, annotations, extraEnv, resources.
		}
		switch {
		case path == "": // The root, checked above.
		case open[path]:
			seen[path] = true
			assert.Nil(t, node["additionalProperties"], "%s takes any field Kubernetes does, so it must stay open", path)
		default:
			assert.Equal(t, false, node["additionalProperties"], "%s has a known key set but takes unknown keys", path)
		}
		for key, child := range props {
			m, _ := child.(map[string]any)
			walk(strings.TrimPrefix(path+"."+key, "."), m)
		}
	}
	walk("", schema)
	for path := range open {
		assert.True(t, seen[path], "%s is no longer in values.schema.json, so this list is stale", path)
	}

	b, err = os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	require.NoError(t, err)
	for _, m := range regexp.MustCompile(`(?m)^## @(?:param|extra) ([\w.]+) `).FindAllStringSubmatch(string(b), -1) {
		node := schema
		for key := range strings.SplitSeq(m[1], ".") {
			props, _ := node["properties"].(map[string]any)
			child, ok := props[key].(map[string]any)
			if !assert.True(t, ok, "values.yaml documents %s, but values.schema.json has no such key, so the chart rejects it", m[1]) {
				break
			}
			node = child
		}
	}
}

// TestChartEnvParses renders the chart with every setting set and checks the
// api-manager gets every variable, each read back by the commands as the
// value that was set.
func TestChartEnvParses(t *testing.T) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm not installed")
	}
	flagstest.ClearEnv(t)
	byEnv := flagsByEnv()
	table := chartEnv(t)

	values := map[string]any{"credentials": map[string]any{"accessToken": "x"}} // under ngrok
	want := map[string]string{}
	for path, name := range table {
		f := byEnv[name]
		require.NotNil(t, f, "%s is not a setting", name)
		v := sample(name, f.DefValue)
		set(values, strings.Split(path, "."), v)
		want[name] = encode(v)
	}
	input, err := json.Marshal(map[string]any{"ngrok": values})
	require.NoError(t, err)

	cmd := exec.Command(helm, "template", "t", chartDir, "-f", "-", "--show-only", "templates/api-manager/deployment.yaml")
	cmd.Stdin = strings.NewReader(string(input))
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	var d struct {
		Spec struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Env []struct{ Name, Value string } `json:"env"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	}
	require.NoError(t, yaml.Unmarshal(out, &d))
	for _, e := range d.Spec.Template.Spec.Containers[0].Env {
		if strings.HasPrefix(e.Name, "NGROK_OPERATOR__") {
			t.Setenv(e.Name, e.Value)
		}
	}

	root := newRoot()
	require.NoError(t, flags.Validate(root))
	assert.Empty(t, flags.Unknown(root), "the chart renders variables no command reads")
	got := map[string]string{}
	for f := range flags.Flags(root) {
		if env := f.Annotations[flags.AnnotationEnv]; env != nil {
			got[env[0]] = f.Value.String()
		}
	}
	for name, value := range want {
		assert.Equal(t, value, got[name], name)
	}
}

// sample is a value unlike the default, of the setting's type.
func sample(name, def string) any {
	switch {
	case def == "true":
		return false
	case def == "false":
		return true
	case strings.HasPrefix(def, "["):
		return []any{"a == 'x,y'", "true"}
	case strings.HasPrefix(def, "{"):
		return map[string]any{"env": "dev", "example.com/team": "k8s", "empty": ""}
	case name == "NGROK_OPERATOR__LOG__LEVEL":
		return "debug"
	case name == "NGROK_OPERATOR__LOG__FORMAT":
		return "console"
	case name == "NGROK_OPERATOR__LOG__STACKTRACE_LEVEL":
		return "info"
	}
	return "sample"
}

func lookup(m map[string]any, path []string) (any, bool) {
	var v any = m
	for _, k := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = mm[k]; !ok {
			return nil, false
		}
	}
	return v, true
}

func set(m map[string]any, path []string, v any) {
	for _, k := range path[:len(path)-1] {
		next, ok := m[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[k] = next
		}
		m = next
	}
	m[path[len(path)-1]] = v
}

func isEmpty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

// encode writes a values.yaml value the way its flag prints it.
func encode(v any) string {
	switch v.(type) {
	case []any, map[string]any:
		b, _ := json.Marshal(v)
		return string(b)
	}
	return fmt.Sprint(v)
}
