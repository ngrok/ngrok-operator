package ngrok

import (
	"fmt"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/conditions"
	"github.com/ngrok/ngrok-operator/internal/util"
)

// setTrafficPolicyConditions sets the Valid and Ready conditions from the
// result of parsing spec.policy. Both conditions share the same reason so
// deprecation warnings surface in the Ready-based printer columns.
func setTrafficPolicyConditions(tp *ngrokv1.TrafficPolicy, parsed util.TrafficPolicy, parseErr error) {
	valid := parseErr == nil
	reason := ngrokv1.TrafficPolicyReasonValid
	message := "Traffic policy is valid"

	switch {
	case parseErr != nil:
		reason = ngrokv1.TrafficPolicyReasonParseFailed
		message = fmt.Sprintf("Failed to parse traffic policy: %v", parseErr)
	case parsed.IsLegacyPolicy():
		reason = ngrokv1.TrafficPolicyReasonLegacyPolicyFormat
		message = "Traffic policy is using legacy directions: ['inbound', 'outbound']. Update to new phases: ['on_tcp_connect', 'on_http_request', 'on_http_response']"
	case parsed.Enabled() != nil:
		reason = ngrokv1.TrafficPolicyReasonEnabledDeprecated
		message = "Traffic policy has 'enabled' set. This is a legacy option that will stop being supported soon."
	}

	conditions.Set(&tp.Status.Conditions, tp.Generation, ngrokv1.TrafficPolicyConditionValid, valid, reason, message)
	conditions.Set(&tp.Status.Conditions, tp.Generation, ngrokv1.TrafficPolicyConditionReady, valid, reason, message)
}
