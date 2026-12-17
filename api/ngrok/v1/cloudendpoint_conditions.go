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

// CloudEndpoint condition types. A CloudEndpoint also carries the shared
// EndpointConditionDomainReady and EndpointConditionTrafficPolicyApplied
// conditions.
const (
	// CloudEndpointConditionReady reports whether the CloudEndpoint is active:
	// the endpoint is created, its traffic policy is applied and its Domain is
	// ready.
	CloudEndpointConditionReady = "Ready"
	// CloudEndpointConditionCreated reports whether the endpoint was created in
	// the ngrok API.
	CloudEndpointConditionCreated = "CloudEndpointCreated"
)

// Reasons for the Ready condition. When Ready is False because another
// condition failed, Ready carries that condition's reason and message instead.
const (
	// CloudEndpointReasonActive is used when the CloudEndpoint is active.
	CloudEndpointReasonActive = "CloudEndpointActive"
	// CloudEndpointReasonDomainNotReady is used when the Domain is not ready
	// and the DomainReady condition has no reason to report.
	CloudEndpointReasonDomainNotReady = "DomainNotReady"
	// CloudEndpointReasonPending is used while the endpoint waits to be created.
	CloudEndpointReasonPending = "Pending"
	// CloudEndpointReasonUnknown is used when the CloudEndpoint is not ready
	// for a reason the other conditions do not explain.
	CloudEndpointReasonUnknown = "Unknown"
)

// Reasons for the CloudEndpointCreated condition.
const (
	// CloudEndpointReasonCreated is used when the endpoint was created in the
	// ngrok API.
	CloudEndpointReasonCreated = "CloudEndpointCreated"
	// CloudEndpointReasonCreationFailed is used when the ngrok API refused to
	// create or update the endpoint.
	CloudEndpointReasonCreationFailed = "CloudEndpointCreationFailed"
)
