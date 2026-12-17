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
	// endpoint's URL needs is reserved and ready. It is True for URLs that need
	// no Domain, such as internal or TCP endpoints.
	EndpointConditionDomainReady = "DomainReady"

	// EndpointConditionTrafficPolicyApplied reports whether the endpoint's
	// traffic policy, inline or referenced, was resolved. It is False when a
	// referenced TrafficPolicy is missing or the policy is invalid.
	EndpointConditionTrafficPolicyApplied = "TrafficPolicyApplied"
)

// Reasons for the DomainReady condition. When the Domain is not ready, the
// endpoint's Ready condition carries the DomainReady reason and message.
const (
	// EndpointReasonDomainReady is used when the Domain is ready, or when the
	// URL needs no Domain.
	EndpointReasonDomainReady = "DomainReady"
	// EndpointReasonDomainCreating is used while the operator creates the
	// Domain or waits for it to become ready.
	EndpointReasonDomainCreating = "DomainCreating"
	// EndpointReasonNgrokAPIError is used when the endpoint's URL does not
	// parse, or when looking up or creating the Domain failed.
	EndpointReasonNgrokAPIError = "NgrokAPIError"
)

// Reasons for the TrafficPolicyApplied condition.
const (
	// EndpointReasonTrafficPolicyApplied is used when the traffic policy was
	// resolved.
	EndpointReasonTrafficPolicyApplied = "TrafficPolicyApplied"
	// EndpointReasonTrafficPolicyError is used when the traffic policy could
	// not be resolved. The message says why.
	EndpointReasonTrafficPolicyError = "TrafficPolicyError"
)
