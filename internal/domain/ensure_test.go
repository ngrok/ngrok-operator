/*
MIT License

Copyright (c) 2026 ngrok, Inc.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package domain

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

var ensureKey = types.NamespacedName{Name: "a-example-com", Namespace: "default"}

func ensureDefaults(d *ngrokv1.Domain) {
	d.Spec.Domain = "a.example.com"
	d.Spec.ReclaimPolicy = ngrokv1.DomainReclaimPolicyDelete
}

func TestEnsureV1_CreatesFromDefaults(t *testing.T) {
	_, c := newTestManager(t)

	got, created, err := EnsureV1(t.Context(), c, nil, ensureKey, ensureDefaults)
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, "a.example.com", got.Spec.Domain)

	stored := &ngrokv1.Domain{}
	require.NoError(t, c.Get(t.Context(), ensureKey, stored))
	assert.Equal(t, ngrokv1.DomainReclaimPolicyDelete, stored.Spec.ReclaimPolicy)
}

func TestEnsureV1_ReturnsExisting(t *testing.T) {
	existing := &ngrokv1.Domain{
		Name: ensureKey.Name, Namespace: ensureKey.Namespace,
		Spec: ngrokv1.DomainSpec{Domain: "a.example.com", Description: "already here"},
	}
	_, c := newTestManager(t, existing)

	got, created, err := EnsureV1(t.Context(), c, nil, ensureKey, func(*ngrokv1.Domain) {
		t.Fatal("defaults must not run for an existing object")
	})
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, "already here", got.Spec.Description)
}

// The driver and an endpoint reconcile can both decide to create the same v1
// Domain; the loser must return the winner's object, not an error.
func TestEnsureV1_ConcurrentCreate(t *testing.T) {
	winner := &ngrokv1.Domain{
		Name: ensureKey.Name, Namespace: ensureKey.Namespace,
		Spec: ngrokv1.DomainSpec{Domain: "a.example.com", Description: "winner"},
	}
	c := fake.NewClientBuilder().WithScheme(setupScheme()).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, _ ...client.CreateOption) error {
			// Someone else creates it between our Get and Create.
			require.NoError(t, cl.Create(ctx, winner.DeepCopy()))
			return apierrors.NewAlreadyExists(schema.GroupResource{Group: "ngrok.com", Resource: "domains"}, obj.GetName())
		},
	}).Build()

	got, created, err := EnsureV1(t.Context(), c, nil, ensureKey, ensureDefaults)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, "winner", got.Spec.Description)
}
