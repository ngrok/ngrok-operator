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

// AgentEndpoint condition types. An AgentEndpoint also carries the shared
// EndpointConditionDomainReady and EndpointConditionTrafficPolicyApplied
// conditions.
const (
	// AgentEndpointConditionReady reports whether the AgentEndpoint is active:
	// the endpoint is created, its traffic policy is applied and its Domain is
	// ready.
	AgentEndpointConditionReady = "Ready"
	// AgentEndpointConditionEndpointCreated reports whether the agent created
	// the endpoint.
	AgentEndpointConditionEndpointCreated = "EndpointCreated"
)

// Reasons for the Ready condition. When Ready is False because another
// condition failed, Ready carries that condition's reason and message instead.
const (
	// AgentEndpointReasonActive is used when the AgentEndpoint is active.
	AgentEndpointReasonActive = "EndpointActive"
	// AgentEndpointReasonDomainNotReady is used when the Domain is not ready
	// and the DomainReady condition has no reason to report.
	AgentEndpointReasonDomainNotReady = "DomainNotReady"
	// AgentEndpointReasonPending is used while the endpoint waits to be created.
	AgentEndpointReasonPending = "Pending"
	// AgentEndpointReasonUnknown is used when the AgentEndpoint is not ready
	// for a reason the other conditions do not explain.
	AgentEndpointReasonUnknown = "Unknown"
)

// Reasons for the EndpointCreated condition.
const (
	// AgentEndpointReasonEndpointCreated is used when the endpoint was created.
	AgentEndpointReasonEndpointCreated = "EndpointCreated"
	// AgentEndpointReasonNgrokAPIError is used when the agent failed to create
	// the endpoint.
	AgentEndpointReasonNgrokAPIError = "NgrokAPIError"
	// AgentEndpointReasonConfigError is used when the endpoint's configuration
	// is invalid, such as a client certificate or TLS termination setting that
	// cannot be loaded.
	AgentEndpointReasonConfigError = "ConfigurationError"
)
