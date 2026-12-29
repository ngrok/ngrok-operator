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

// IPPolicy condition types.
const (
	// IPPolicyConditionReady reports whether the IP policy and all its rules
	// exist in the ngrok API.
	IPPolicyConditionReady = "Ready"
	// IPPolicyConditionCreated reports whether the IP policy was created in the
	// ngrok API.
	IPPolicyConditionCreated = "IPPolicyCreated"
	// IPPolicyConditionRulesConfigured reports whether every rule of the IP
	// policy was created in the ngrok API.
	IPPolicyConditionRulesConfigured = "IPPolicyRulesConfigured"
)

// IPPolicy condition reasons.
const (
	// IPPolicyReasonActive is used on Ready when the IP policy is ready.
	IPPolicyReasonActive = "IPPolicyActive"
	// IPPolicyReasonCreated is used on IPPolicyCreated when the IP policy was
	// created.
	IPPolicyReasonCreated = "IPPolicyCreated"
	// IPPolicyReasonCreationFailed is used on IPPolicyCreated, and on
	// IPPolicyRulesConfigured and Ready, when the ngrok API refused to create or
	// update the IP policy. Ready also uses it while the policy is not created.
	IPPolicyReasonCreationFailed = "IPPolicyCreationFailed"
	// IPPolicyReasonRulesConfigured is used on IPPolicyRulesConfigured when
	// every rule was created.
	IPPolicyReasonRulesConfigured = "IPPolicyRulesConfigured"
	// IPPolicyReasonRulesConfigurationError is used on IPPolicyRulesConfigured
	// and Ready when the policy has no rules or the ngrok API refused a rule.
	IPPolicyReasonRulesConfigurationError = "IPPolicyRulesConfigurationError"
	// IPPolicyReasonInvalidCIDR is used on IPPolicyRulesConfigured and Ready
	// when a rule's CIDR is invalid.
	IPPolicyReasonInvalidCIDR = "IPPolicyInvalidCIDR"
)
