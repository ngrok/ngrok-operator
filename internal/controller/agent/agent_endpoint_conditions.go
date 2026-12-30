package agent

import (
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/conditions"
	domainpkg "github.com/ngrok/ngrok-operator/internal/domain"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// setReadyCondition sets the Ready condition based on the overall endpoint state
func setReadyCondition(endpoint *ngrokv1.AgentEndpoint, ready bool, reason, message string) {
	conditions.Set(&endpoint.Status.Conditions, endpoint.Generation, ngrokv1.AgentEndpointConditionReady, ready, reason, message)
}

// setEndpointCreatedCondition sets the EndpointCreated condition
func setEndpointCreatedCondition(endpoint *ngrokv1.AgentEndpoint, created bool, reason, message string) {
	conditions.Set(&endpoint.Status.Conditions, endpoint.Generation, ngrokv1.AgentEndpointConditionEndpointCreated, created, reason, message)
}

// calculateAgentEndpointReadyCondition calculates the overall Ready condition based on other conditions and domain status
func calculateAgentEndpointReadyCondition(aep *ngrokv1.AgentEndpoint, domainResult *domainpkg.DomainResult) {
	// Check all required conditions
	endpointCreatedCondition := meta.FindStatusCondition(aep.Status.Conditions, ngrokv1.AgentEndpointConditionEndpointCreated)
	endpointCreated := endpointCreatedCondition != nil && endpointCreatedCondition.Status == metav1.ConditionTrue

	trafficPolicyCondition := meta.FindStatusCondition(aep.Status.Conditions, ngrokv1.EndpointConditionTrafficPolicyApplied)
	trafficPolicyReady := true
	// If traffic policy condition exists and is False, it's not ready
	if trafficPolicyCondition != nil && trafficPolicyCondition.Status == metav1.ConditionFalse {
		trafficPolicyReady = false
	}

	// Check if domain is ready (default to false for safety)
	domainReady := false
	if domainResult != nil {
		domainReady = domainResult.IsReady
	}

	// Overall ready status - all conditions must be true
	ready := endpointCreated && trafficPolicyReady && domainReady

	// Determine reason and message based on state
	var reason, message string
	switch {
	case ready:
		reason = ngrokv1.AgentEndpointReasonActive
		message = "AgentEndpoint is active and ready"
	case !domainReady:
		// Use the domain's Ready condition reason/message for better context
		if domainResult != nil && domainResult.ReadyReason != "" {
			reason = domainResult.ReadyReason
			message = domainResult.ReadyMessage
		} else {
			reason = ngrokv1.AgentEndpointReasonDomainNotReady
			message = "Domain is not ready"
		}
	case !trafficPolicyReady:
		// A failed traffic-policy resolution (e.g. TrafficPolicyNotFound) is the
		// actionable root cause and is surfaced before the generic "not yet
		// created" pending state, since policy resolution gates creation.
		reason = trafficPolicyCondition.Reason
		message = trafficPolicyCondition.Message
	case !endpointCreated:
		// If EndpointCreated condition exists and is False, use its reason/message
		if endpointCreatedCondition != nil && endpointCreatedCondition.Status == metav1.ConditionFalse {
			reason = endpointCreatedCondition.Reason
			message = endpointCreatedCondition.Message
		} else {
			reason = ngrokv1.AgentEndpointReasonPending
			message = "Waiting for endpoint creation"
		}
	default:
		reason = ngrokv1.AgentEndpointReasonUnknown
		message = "AgentEndpoint is not ready"
	}

	setReadyCondition(aep, ready, reason, message)
}
