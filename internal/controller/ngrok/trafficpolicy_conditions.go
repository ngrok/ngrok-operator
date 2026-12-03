package ngrok

import (
	"fmt"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/conditions"
)

const (
	// condition types for TrafficPolicy
	ConditionTrafficPolicyReady = "Ready"
	ConditionTrafficPolicyValid = "Valid"

	// condition reasons for TrafficPolicy
	ReasonTrafficPolicyValid       = "TrafficPolicyValid"
	ReasonTrafficPolicyParseFailed = "TrafficPolicyParseFailed"
)

// setTrafficPolicyConditions sets the Valid and Ready conditions from the
// result of parsing spec.policy. Both conditions share the same reason so
// parse failures surface in the Ready-based printer columns.
func setTrafficPolicyConditions(tp *ngrokv1.TrafficPolicy, parseErr error) {
	valid := parseErr == nil
	reason := ReasonTrafficPolicyValid
	message := "Traffic policy is valid"

	if parseErr != nil {
		reason = ReasonTrafficPolicyParseFailed
		message = fmt.Sprintf("Failed to parse traffic policy: %v", parseErr)
	}

	conditions.Set(&tp.Status.Conditions, tp.Generation, ConditionTrafficPolicyValid, valid, reason, message)
	conditions.Set(&tp.Status.Conditions, tp.Generation, ConditionTrafficPolicyReady, valid, reason, message)
}
