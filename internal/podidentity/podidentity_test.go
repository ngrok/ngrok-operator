package podidentity

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func pod(ns, name, ip string) *corev1.Pod {
	return &corev1.Pod{
		UID:       types.UID("uid-" + name),
		Name:      name,
		Namespace: ns,
		Status:    corev1.PodStatus{PodIP: ip},
	}
}

func hostNetworkPod(ns, name, ip string) *corev1.Pod {
	p := pod(ns, name, ip)
	p.Spec.HostNetwork = true
	return p
}

func finishedPod(ns, name, ip string, phase corev1.PodPhase) *corev1.Pod {
	p := pod(ns, name, ip)
	p.Status.Phase = phase
	return p
}

func newClient(t *testing.T, objs ...client.Object) *fake.ClientBuilder {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	return fake.NewClientBuilder().WithScheme(scheme).WithIndex(&corev1.Pod{}, IPIndex, podIP).WithObjects(objs...)
}

func TestLookup(t *testing.T) {
	tests := []struct {
		name        string
		pods        []client.Object
		ip          string
		wantID      Identity
		wantMatches int
	}{
		{
			name:        "one pod has the IP",
			pods:        []client.Object{pod("app", "web", "10.0.0.1"), pod("app", "other", "10.0.0.2")},
			ip:          "10.0.0.1",
			wantID:      Identity{UID: "uid-web", Name: "web", Namespace: "app", Annotations: map[string]string{}},
			wantMatches: 1,
		},
		{
			name:        "several pods have the IP",
			pods:        []client.Object{pod("b", "second", "10.0.0.1"), pod("a", "first", "10.0.0.1")},
			ip:          "10.0.0.1",
			wantID:      Identity{},
			wantMatches: 2,
		},
		{
			name:        "host-network pod is not a match",
			pods:        []client.Object{hostNetworkPod("kube-system", "kube-proxy", "10.0.0.1")},
			ip:          "10.0.0.1",
			wantID:      Identity{},
			wantMatches: 0,
		},
		{
			name:        "succeeded pod does not shadow the pod that reused its IP",
			pods:        []client.Object{finishedPod("app", "job", "10.0.0.1", corev1.PodSucceeded), pod("app", "web", "10.0.0.1")},
			ip:          "10.0.0.1",
			wantID:      Identity{UID: "uid-web", Name: "web", Namespace: "app", Annotations: map[string]string{}},
			wantMatches: 1,
		},
		{
			name:        "failed pod is not a match",
			pods:        []client.Object{finishedPod("app", "job", "10.0.0.1", corev1.PodFailed)},
			ip:          "10.0.0.1",
			wantID:      Identity{},
			wantMatches: 0,
		},
		{
			name:        "no pod has the IP",
			pods:        []client.Object{pod("app", "web", "10.0.0.1")},
			ip:          "10.0.0.9",
			wantID:      Identity{},
			wantMatches: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newClient(t, tt.pods...).Build()
			id, matches, err := Lookup(context.Background(), c, tt.ip)
			require.NoError(t, err)
			assert.Equal(t, tt.wantID, id)
			assert.Equal(t, tt.wantMatches, matches)
		})
	}
}

func TestLookupListError(t *testing.T) {
	listErr := errors.New("cache not synced")
	c := newClient(t, pod("app", "web", "10.0.0.1")).WithInterceptorFuncs(interceptor.Funcs{
		List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error { return listErr },
	}).Build()

	id, _, err := Lookup(context.Background(), c, "10.0.0.1")
	assert.ErrorIs(t, err, listErr)
	assert.Equal(t, Identity{}, id)
}

func TestFromPodKeepsOnlyNgrokAnnotations(t *testing.T) {
	p := pod("app", "web", "10.0.0.1")
	p.Annotations = map[string]string{
		"ngrok.com/foo":     "new",
		"k8s.ngrok.com/bar": "old",
		"unrelated.io/baz":  "skip",
		"ngrok.com.evil/x":  "skip",
		"ngrok.com":         "skip",
	}

	assert.Equal(t, map[string]string{
		"ngrok.com/foo":     "new",
		"k8s.ngrok.com/bar": "old",
	}, FromPod(p).Annotations)
}

func TestIdentityMetadata(t *testing.T) {
	tests := []struct {
		name string
		id   Identity
		want map[string]string
	}{
		{
			name: "pod found",
			id:   Identity{UID: "6f0c", Name: "client", Namespace: "team-a", Annotations: map[string]string{"k8s.ngrok.com/team": "a"}},
			want: map[string]string{
				"ngrok.k8s.pod.uid":         "6f0c",
				"ngrok.k8s.pod.name":        "client",
				"ngrok.k8s.pod.namespace":   "team-a",
				"ngrok.k8s.pod.annotations": `{"k8s.ngrok.com/team":"a"}`,
			},
		},
		{
			name: "no pod matched",
			id:   Identity{},
			want: map[string]string{
				"ngrok.k8s.pod.uid":         "",
				"ngrok.k8s.pod.name":        "",
				"ngrok.k8s.pod.namespace":   "",
				"ngrok.k8s.pod.annotations": "{}",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.id.Metadata())
		})
	}
}

func TestTrimKeepsWhatLookupReads(t *testing.T) {
	full := func() *corev1.Pod {
		p := pod("app", "web", "10.0.0.1")
		p.Annotations = map[string]string{"ngrok.com/team": "a", "kubectl.kubernetes.io/last-applied-configuration": "{...}"}
		p.ManagedFields = []metav1.ManagedFieldsEntry{{Manager: "kubectl"}}
		p.Spec.Containers = []corev1.Container{{Name: "app", Image: "app"}}
		return p
	}
	tests := []struct {
		name string
		edit func(*corev1.Pod)
	}{
		{name: "running pod", edit: func(*corev1.Pod) {}},
		{name: "host-network pod", edit: func(p *corev1.Pod) { p.Spec.HostNetwork = true }},
		{name: "succeeded pod", edit: func(p *corev1.Pod) { p.Status.Phase = corev1.PodSucceeded }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := full()
			tt.edit(p)
			obj, err := Trim(p)
			require.NoError(t, err)
			trimmed := obj.(*corev1.Pod)

			assert.Equal(t, FromPod(p), FromPod(trimmed))
			assert.Equal(t, podIP(p), podIP(trimmed))
			assert.Empty(t, trimmed.ManagedFields)
			assert.Empty(t, trimmed.Spec.Containers)
			assert.Equal(t, map[string]string{"ngrok.com/team": "a"}, trimmed.Annotations)
		})
	}
}
