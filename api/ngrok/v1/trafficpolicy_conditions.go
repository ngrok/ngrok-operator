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

// TrafficPolicy condition types. Both conditions always have the same status,
// reason and message; Ready exists so that tools that read Ready work.
const (
	// TrafficPolicyConditionReady reports whether spec.policy is valid.
	TrafficPolicyConditionReady = "Ready"
	// TrafficPolicyConditionValid reports whether spec.policy is valid.
	TrafficPolicyConditionValid = "Valid"
)

// TrafficPolicy condition reasons.
const (
	// TrafficPolicyReasonValid is used when spec.policy parses.
	TrafficPolicyReasonValid = "TrafficPolicyValid"
	// TrafficPolicyReasonParseFailed is used when spec.policy does not parse.
	TrafficPolicyReasonParseFailed = "TrafficPolicyParseFailed"
	// TrafficPolicyReasonLegacyPolicyFormat is used when spec.policy is valid
	// but uses the legacy inbound and outbound directions instead of phases.
	TrafficPolicyReasonLegacyPolicyFormat = "LegacyPolicyFormat"
	// TrafficPolicyReasonEnabledDeprecated is used when spec.policy is valid
	// but sets the deprecated enabled field.
	TrafficPolicyReasonEnabledDeprecated = "EnabledFieldDeprecated"
)
