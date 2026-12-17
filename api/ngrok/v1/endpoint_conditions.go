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

package v1

// Conditions shared by the endpoint kinds, AgentEndpoint and CloudEndpoint.

const (
	// EndpointConditionDomainReady reports whether the Domain that the
	// endpoint's URL needs is ready. Check its status for readiness, not its
	// reason: when the endpoint uses a Domain, the condition copies the reason
	// and message of the Domain's Ready condition, such as DomainReasonActive,
	// DomainReasonCoveredByWildcardDomain or DomainReasonProvisioningError.
	// The Endpoint reasons below are used only when there is no Domain Ready
	// condition to copy.
	EndpointConditionDomainReady = "DomainReady"

	// EndpointConditionTrafficPolicyApplied reports whether the endpoint's
	// traffic policy, inline or referenced, was applied to the endpoint in
	// ngrok. It is True only after the endpoint was created or updated with the
	// policy. It is False when the policy could not be resolved, such as a
	// missing TrafficPolicy, or when ngrok rejected it. It is absent when the
	// endpoint has no traffic policy, and while a resolved policy waits to be
	// applied.
	EndpointConditionTrafficPolicyApplied = "TrafficPolicyApplied"
)

// Reasons the operator sets on the DomainReady condition itself. When the
// endpoint uses a Domain that has a Ready condition, DomainReady carries that
// condition's DomainReason* reason instead. When the Domain is not ready, the
// endpoint's Ready condition carries the same reason and message.
const (
	// EndpointReasonDomainReady is used when the endpoint's URL needs no
	// Domain, such as a TCP or internal URL, so DomainReady is True without
	// one.
	EndpointReasonDomainReady = "DomainReady"
	// EndpointReasonDomainCreating is used when the operator has just created
	// the Domain, or when the Domain has no Ready condition yet.
	EndpointReasonDomainCreating = "DomainCreating"
	// EndpointReasonNgrokAPIError is used when the endpoint's URL does not
	// parse, or when looking up or creating the Domain failed.
	EndpointReasonNgrokAPIError = "NgrokAPIError"
)

// Reasons for the TrafficPolicyApplied condition.
const (
	// EndpointReasonTrafficPolicyApplied is used when the endpoint was created
	// or updated in ngrok with its traffic policy.
	EndpointReasonTrafficPolicyApplied = "TrafficPolicyApplied"
	// EndpointReasonTrafficPolicyError is used when the traffic policy could
	// not be resolved, or when ngrok rejected it while creating or updating
	// the endpoint. The message says why.
	EndpointReasonTrafficPolicyError = "TrafficPolicyError"
)
