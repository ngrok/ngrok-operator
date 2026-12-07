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

	"sigs.k8s.io/controller-runtime/pkg/client"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

// Pair holds the Domain at one namespace/name, or nil if there is none.
type Pair struct {
	V1 *ngrokv1.Domain
}

// GetPair reads the Domain at key. A Domain that doesn't exist is left nil.
func GetPair(ctx context.Context, c client.Reader, key client.ObjectKey) (Pair, error) {
	var p Pair

	v1 := &ngrokv1.Domain{}
	if err := c.Get(ctx, key, v1); err == nil {
		p.V1 = v1
	} else if client.IgnoreNotFound(err) != nil {
		return p, err
	}

	return p, nil
}

// Empty reports whether there is no Domain.
func (p Pair) Empty() bool {
	return p.V1 == nil
}

// Authoritative returns the Domain readers should use for this key, or nil if
// there is none.
func (p Pair) Authoritative() (Resource, error) {
	if p.V1 != nil {
		return FromV1(p.V1), nil
	}
	return nil, nil
}

// ByHostname indexes Domains by spec.domain. Duplicates of a hostname
// (Domains in different namespaces) keep the last-one-wins behavior.
func ByHostname(v1 []ngrokv1.Domain) (map[string]Resource, error) {
	out := make(map[string]Resource, len(v1))
	for i := range v1 {
		out[v1[i].Spec.Domain] = FromV1(&v1[i])
	}
	return out, nil
}

// IsAlive reports whether obj is not being deleted. obj must be non-nil: a
// typed nil pointer (e.g. a nil Pair.V1) is not detected here.
func IsAlive(obj client.Object) bool {
	return obj.GetDeletionTimestamp().IsZero()
}

// HostnameOf returns spec.domain of a Domain. ok is false for any other
// object.
func HostnameOf(obj client.Object) (hostname string, ok bool) {
	d, ok := obj.(*ngrokv1.Domain)
	if !ok {
		return "", false
	}
	return d.Spec.Domain, true
}
