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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

func TestPairAuthoritative(t *testing.T) {
	got, err := Pair{}.Authoritative()
	require.NoError(t, err)
	assert.Nil(t, got)

	d := &ngrokv1.Domain{Spec: ngrokv1.DomainSpec{Domain: "a.example.com"}}
	got, err = Pair{V1: d}.Authoritative()
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Same(t, d, got.Object())
}

func TestByHostname(t *testing.T) {
	v1s := []ngrokv1.Domain{
		{Name: "a", Namespace: "one", Spec: ngrokv1.DomainSpec{Domain: "a.example.com"}},
		{Name: "b", Namespace: "one", Spec: ngrokv1.DomainSpec{Domain: "b.example.com"}},
		{Name: "a", Namespace: "two", Spec: ngrokv1.DomainSpec{Domain: "a.example.com"}},
	}

	got, err := ByHostname(v1s)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "two", got["a.example.com"].Object().GetNamespace(), "the last Domain for a hostname wins")
	assert.Equal(t, "one", got["b.example.com"].Object().GetNamespace())
}

func TestGetPair(t *testing.T) {
	v1 := &ngrokv1.Domain{Name: "a-example-com", Namespace: "default", Spec: ngrokv1.DomainSpec{Domain: "a.example.com"}}
	_, c := newTestManager(t, v1)

	p, err := GetPair(t.Context(), c, types.NamespacedName{Name: "a-example-com", Namespace: "default"})
	require.NoError(t, err)
	assert.NotNil(t, p.V1)
	assert.False(t, p.Empty())

	p, err = GetPair(t.Context(), c, types.NamespacedName{Name: "missing", Namespace: "default"})
	require.NoError(t, err)
	assert.True(t, p.Empty())
}
