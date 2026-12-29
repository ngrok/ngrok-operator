package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	fakediscovery "k8s.io/client-go/discovery/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/controller-runtime/pkg/cache"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

// byObjectNamespaces returns the namespaces pinned for the first ByObject key
// of obj's type, and whether one exists.
func byObjectNamespaces[T any](opts cache.Options) ([]string, bool) {
	for obj, cfg := range opts.ByObject {
		if _, ok := obj.(T); ok {
			var ns []string
			for n := range cfg.Namespaces {
				ns = append(ns, n)
			}
			return ns, true
		}
	}
	return nil, false
}

// metadataNamespaces returns the namespaces pinned for the
// PartialObjectMetadata ByObject key of gvk, and whether one exists.
func metadataNamespaces(opts cache.Options, gvk schema.GroupVersionKind) ([]string, bool) {
	for obj, cfg := range opts.ByObject {
		if m, ok := obj.(*metav1.PartialObjectMetadata); ok && m.GroupVersionKind() == gvk {
			var ns []string
			for n := range cfg.Namespaces {
				ns = append(ns, n)
			}
			return ns, true
		}
	}
	return nil, false
}

func TestManagerCacheOptions(t *testing.T) {
	tests := []struct {
		name          string
		opts          apiManagerOpts
		wantPE        []string
		wantService   []string
		wantDefaultNS bool
	}{
		{
			name: "private endpoints disabled pins nothing for them",
			opts: apiManagerOpts{namespace: "op"},
		},
		{
			name:   "enabled pins PrivateEndpoints to the operator namespace",
			opts:   apiManagerOpts{namespace: "op", enableFeaturePrivateEndpoints: true},
			wantPE: []string{"op"},
		},
		{
			name:          "enabled with a different watchNamespace also caches Services in the operator namespace",
			opts:          apiManagerOpts{namespace: "op", ingressWatchNamespace: "apps", enableFeaturePrivateEndpoints: true},
			wantPE:        []string{"op"},
			wantService:   []string{"apps", "op"},
			wantDefaultNS: true,
		},
		{
			name:          "enabled with watchNamespace equal to operator namespace needs no Service override",
			opts:          apiManagerOpts{namespace: "op", ingressWatchNamespace: "op", enableFeaturePrivateEndpoints: true},
			wantPE:        []string{"op"},
			wantDefaultNS: true,
		},
		{
			name:          "disabled with a different watchNamespace leaves Services alone",
			opts:          apiManagerOpts{namespace: "op", ingressWatchNamespace: "apps"},
			wantDefaultNS: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := managerCacheOptions(tt.opts, legacyCachePins)

			pe, ok := byObjectNamespaces[*ngrokv1.PrivateEndpoint](got)
			assert.Equal(t, tt.wantPE != nil, ok)
			assert.ElementsMatch(t, tt.wantPE, pe)

			svc, ok := byObjectNamespaces[*corev1.Service](got)
			assert.Equal(t, tt.wantService != nil, ok)
			assert.ElementsMatch(t, tt.wantService, svc)

			assert.Equal(t, tt.wantDefaultNS, got.DefaultNamespaces != nil)

			ko, ok := byObjectNamespaces[*ngrokv1.KubernetesOperator](got)
			assert.True(t, ok)
			assert.Equal(t, []string{"op"}, ko)
			// The finalizer sweeper's legacy entries.
			for _, gvk := range legacyCachePins {
				ns, ok := metadataNamespaces(got, gvk)
				assert.True(t, ok, gvk.String())
				assert.Equal(t, []string{"op"}, ns, gvk.String())
			}
		})
	}
}

func TestManagerCacheOptionsSkipsMissingLegacyKinds(t *testing.T) {
	got := managerCacheOptions(apiManagerOpts{namespace: "op"}, nil)
	for _, gvk := range legacyCachePins {
		_, ok := metadataNamespaces(got, gvk)
		assert.False(t, ok, gvk.String())
	}
}

func TestInstalledKinds(t *testing.T) {
	legacyKO := schema.GroupVersionKind{Group: "ngrok.k8s.ngrok.com", Version: "v1alpha1", Kind: "KubernetesOperator"}
	boundEndpoint := schema.GroupVersionKind{Group: "bindings.k8s.ngrok.com", Version: "v1alpha1", Kind: "BoundEndpoint"}
	gvks := []schema.GroupVersionKind{legacyKO, boundEndpoint}

	tests := []struct {
		name      string
		resources []*metav1.APIResourceList
		want      []schema.GroupVersionKind
	}{
		{
			name: "both installed",
			resources: []*metav1.APIResourceList{
				{GroupVersion: "ngrok.k8s.ngrok.com/v1alpha1", APIResources: []metav1.APIResource{{Name: "kubernetesoperators", Kind: "KubernetesOperator"}}},
				{GroupVersion: "bindings.k8s.ngrok.com/v1alpha1", APIResources: []metav1.APIResource{{Name: "boundendpoints", Kind: "BoundEndpoint"}}},
			},
			want: gvks,
		},
		{
			name: "group served without the kind",
			resources: []*metav1.APIResourceList{
				{GroupVersion: "ngrok.k8s.ngrok.com/v1alpha1", APIResources: []metav1.APIResource{{Name: "agentendpoints", Kind: "AgentEndpoint"}}},
				{GroupVersion: "bindings.k8s.ngrok.com/v1alpha1", APIResources: []metav1.APIResource{{Name: "boundendpoints", Kind: "BoundEndpoint"}}},
			},
			want: []schema.GroupVersionKind{boundEndpoint},
		},
		{
			name: "no legacy CRDs",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dc := &fakediscovery.FakeDiscovery{Fake: &k8stesting.Fake{Resources: tt.resources}}
			got, err := installedKinds(dc, gvks)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestResolveComputeMode(t *testing.T) {
	t.Run("new poller setting enables polling", func(t *testing.T) {
		mode := resolveComputeMode(`{"poller":{"enabled":true}}`, false)
		require.True(t, mode.pollerEnabled)
		require.False(t, mode.legacyEnabledConfigured)
		require.False(t, mode.remoteAccessOverridesPoller)
	})

	t.Run("new poller setting disables polling", func(t *testing.T) {
		require.False(t, resolveComputeMode(`{"poller":{"enabled":false}}`, false).pollerEnabled)
	})

	t.Run("remote access overrides new poller setting", func(t *testing.T) {
		mode := resolveComputeMode(`{"poller":{"enabled":true},"remoteAccess":{"enabled":true}}`, true)
		require.False(t, mode.pollerEnabled)
		require.True(t, mode.remoteAccessOverridesPoller)
	})

	t.Run("remote access overrides deprecated enabled setting", func(t *testing.T) {
		mode := resolveComputeMode(`{"enabled":true,"remoteAccess":{"enabled":true}}`, true)
		require.False(t, mode.pollerEnabled)
		require.True(t, mode.legacyEnabledConfigured)
		require.True(t, mode.remoteAccessOverridesPoller)
	})

	t.Run("new poller setting takes precedence over deprecated setting", func(t *testing.T) {
		mode := resolveComputeMode(`{"enabled":false,"poller":{"enabled":true}}`, false)
		require.True(t, mode.pollerEnabled)
		require.True(t, mode.legacyEnabledConfigured)
	})

	t.Run("legacy metadata defaults to polling", func(t *testing.T) {
		require.True(t, resolveComputeMode(`{"pool_join_key":"cp_example"}`, false).pollerEnabled)
	})

	t.Run("missing or invalid metadata disables polling", func(t *testing.T) {
		require.False(t, resolveComputeMode("", false).pollerEnabled)
		require.False(t, resolveComputeMode("{", false).pollerEnabled)
	})
}
