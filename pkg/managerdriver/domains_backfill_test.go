package managerdriver

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	ingressv1alpha1 "github.com/ngrok/ngrok-operator/api/ingress/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/labels"
)

// An existing Domain without the controller labels gets them backfilled by
// applyDomains. CreateOrPatch's Get overwrites the object initializer, so the
// backfill has to happen inside the mutate function.
func TestApplyDomains_BackfillsControllerLabels(t *testing.T) {
	const (
		controllerNamespace = "ngrok-system"
		controllerName      = "ngrok-operator"
		domainName          = "example-com"
	)

	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, ingressv1alpha1.AddToScheme(scheme)) // LEGACY-domain-kind: delete at cleanup.
	require.NoError(t, ngrokv1.AddToScheme(scheme))

	existing := &ngrokv1.Domain{
		Name:      domainName,
		Namespace: "default",
		Labels:    map[string]string{"custom-label": "custom-value"},
		Spec:      ngrokv1.DomainSpec{Domain: "example.com"},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).Build()

	d := NewDriver(
		logr.Discard(),
		scheme,
		controllerName,
		types.NamespacedName{Namespace: controllerNamespace, Name: controllerName},
	)

	desired := map[string]ngrokv1.Domain{
		"example.com": {
			ObjectMeta: metav1.ObjectMeta{Name: domainName, Namespace: "default"},
			Spec:       ngrokv1.DomainSpec{Domain: "example.com"},
		},
	}

	require.NoError(t, d.applyDomains(context.Background(), c, desired))

	got := &ngrokv1.Domain{}
	require.NoError(t, c.Get(context.Background(), client.ObjectKeyFromObject(existing), got))

	gotLabels := got.GetLabels()
	assert.Equal(t, controllerName, gotLabels[labels.ControllerName], "controller-name label backfilled")
	assert.Equal(t, controllerNamespace, gotLabels[labels.ControllerNamespace], "controller-namespace label backfilled")
	assert.Equal(t, "custom-value", gotLabels["custom-label"], "existing labels kept")
}
