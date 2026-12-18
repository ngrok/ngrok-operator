package ngrok

import (
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/conditions"
)

// setIPPolicyReadyCondition sets the Ready condition based on the overall IP policy state
func setIPPolicyReadyCondition(ipPolicy *ngrokv1.IPPolicy, ready bool, reason, message string) {
	conditions.Set(&ipPolicy.Status.Conditions, ipPolicy.Generation, ngrokv1.IPPolicyConditionReady, ready, reason, message)
}

// setIPPolicyCreatedCondition sets the IPPolicyCreated condition
func setIPPolicyCreatedCondition(ipPolicy *ngrokv1.IPPolicy, created bool, reason, message string) {
	conditions.Set(&ipPolicy.Status.Conditions, ipPolicy.Generation, ngrokv1.IPPolicyConditionCreated, created, reason, message)
}

// setIPPolicyRulesConfiguredCondition sets the RulesConfigured condition
func setIPPolicyRulesConfiguredCondition(ipPolicy *ngrokv1.IPPolicy, configured bool, reason, message string) {
	conditions.Set(&ipPolicy.Status.Conditions, ipPolicy.Generation, ngrokv1.IPPolicyConditionRulesConfigured, configured, reason, message)
}

// sets the Ready condition based on the other conditions
func calculateIPPolicyReadyCondition(ipPolicy *ngrokv1.IPPolicy) {
	// check IP Policy created condition
	ipPolicyCreated := hasIPPolicyCreatedCondition(ipPolicy)

	// check IP Policy rules configured condition
	ipPolicyRulesConfigured := false
	rulesConfiguredCondition := meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionRulesConfigured)
	if rulesConfiguredCondition != nil && rulesConfiguredCondition.Status == metav1.ConditionTrue {
		ipPolicyRulesConfigured = true
	}

	switch {
	case ipPolicyCreated && ipPolicyRulesConfigured:
		setIPPolicyReadyCondition(ipPolicy, true, ngrokv1.IPPolicyReasonActive, "IP Policy is active")
	case ipPolicyCreated && !ipPolicyRulesConfigured:
		setIPPolicyReadyCondition(ipPolicy, false, ngrokv1.IPPolicyReasonRulesConfigurationError, "IP Policy rules are not configured")
	default:
		setIPPolicyReadyCondition(ipPolicy, false, ngrokv1.IPPolicyReasonCreationFailed, "IP Policy is not ready")
	}
}

func hasIPPolicyCreatedCondition(ipPolicy *ngrokv1.IPPolicy) bool {
	if ipPolicy == nil {
		return false
	}
	createdCondition := meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionCreated)
	return createdCondition != nil && createdCondition.Status == metav1.ConditionTrue
}
