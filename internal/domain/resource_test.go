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
	"errors"
	"testing"

	"github.com/ngrok/ngrok-api-go/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

func TestFromV1_SpecAccessors(t *testing.T) {
	d := &ngrokv1.Domain{Spec: ngrokv1.DomainSpec{
		Domain:        "a.example.com",
		Description:   "mine",
		ResolvesTo:    []ngrokv1.DomainResolvesToEntry{{Value: "us"}},
		ReclaimPolicy: ngrokv1.DomainReclaimPolicyRetain,
	}}
	r := FromV1(d)
	assert.Same(t, d, r.Object())
	assert.Equal(t, "a.example.com", r.Hostname())
	assert.Equal(t, "mine", r.Description())
	assert.Equal(t, []ngrokv1.DomainResolvesToEntry{{Value: "us"}}, r.ResolvesTo())
	assert.Equal(t, ngrokv1.DomainReclaimPolicyRetain, r.ReclaimPolicy())
}

func TestUpdateConditions(t *testing.T) {
	cases := []struct {
		name        string
		hostname    string
		id          string
		ngrokDomain *ngrok.ReservedDomain
		err         error
		wantReady   bool
		wantReason  string
	}{
		{"ngrok managed", "a.ngrok.app", "rd_1", &ngrok.ReservedDomain{ID: "rd_1"}, nil, true, ReasonDomainActive},
		{"custom provisioning", "a.example.com", "rd_1", &ngrok.ReservedDomain{ID: "rd_1", CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{}}, nil, false, ReasonProvisioningError},
		{"no id", "a.example.com", "", nil, nil, false, ReasonDomainInvalid},
		{"create error", "a.example.com", "", nil, errors.New("boom"), false, ReasonDomainCreationFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := FromV1(&ngrokv1.Domain{
				Name: "d", Generation: 1,
				Spec:   ngrokv1.DomainSpec{Domain: tc.hostname},
				Status: ngrokv1.DomainStatus{ID: tc.id},
			})
			UpdateConditions(r, tc.ngrokDomain, tc.err)

			cond := meta.FindStatusCondition(r.Status().Conditions, ConditionReady)
			require.NotNil(t, cond)
			assert.Equal(t, tc.wantReason, cond.Reason)
			assert.Equal(t, tc.wantReady, IsReady(r))
		})
	}
}
