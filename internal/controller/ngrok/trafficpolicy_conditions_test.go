package ngrok

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/trafficpolicy"
)

func TestSetTrafficPolicyConditions(t *testing.T) {
	tests := []struct {
		name            string
		policy          string
		expectedStatus  metav1.ConditionStatus
		expectedReason  string
		messageContains string
	}{
		{
			name:            "valid policy",
			policy:          `{"on_http_request":[{"actions":[{"type":"deny"}]}]}`,
			expectedStatus:  metav1.ConditionTrue,
			expectedReason:  ReasonTrafficPolicyValid,
			messageContains: "valid",
		},
		{
			name:            "invalid policy JSON",
			policy:          `{"on_http_request":`,
			expectedStatus:  metav1.ConditionFalse,
			expectedReason:  ReasonTrafficPolicyParseFailed,
			messageContains: "Failed to parse",
		},
		{
			name:            "removed inbound direction",
			policy:          `{"inbound":[{"actions":[{"type":"deny"}]}]}`,
			expectedStatus:  metav1.ConditionFalse,
			expectedReason:  ReasonTrafficPolicyParseFailed,
			messageContains: "unknown keys that would be ignored: inbound",
		},
		{
			name:            "removed enabled field",
			policy:          `{"enabled":true,"on_http_request":[{"actions":[{"type":"deny"}]}]}`,
			expectedStatus:  metav1.ConditionFalse,
			expectedReason:  ReasonTrafficPolicyParseFailed,
			messageContains: "unknown keys that would be ignored: enabled",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tp := &ngrokv1.TrafficPolicy{
				Generation: 3,
				Spec: ngrokv1.TrafficPolicySpec{
					Policy: json.RawMessage(tt.policy),
				},
			}

			_, parseErr := trafficpolicy.NewTrafficPolicyFromJSON(tp.Spec.Policy)
			setTrafficPolicyConditions(tp, parseErr)

			for _, condType := range []string{ConditionTrafficPolicyReady, ConditionTrafficPolicyValid} {
				cond := meta.FindStatusCondition(tp.Status.Conditions, condType)
				require.NotNil(t, cond, "condition %s should be set", condType)
				assert.Equal(t, tt.expectedStatus, cond.Status)
				assert.Equal(t, tt.expectedReason, cond.Reason)
				assert.Contains(t, cond.Message, tt.messageContains)
				assert.Equal(t, int64(3), cond.ObservedGeneration)
			}
		})
	}
}

// TestStatusChangeDetection guards the Reconcile skip-write-if-unchanged logic
// (compare against a DeepCopy taken before mutating). meta.SetStatusCondition
// mutates an existing condition's fields in place, so a shallow copy of
// Status would share the same backing array and always compare equal to the
// post-mutation value, even when something actually changed.
func TestStatusChangeDetection(t *testing.T) {
	tp := &ngrokv1.TrafficPolicy{
		Generation: 1,
		Spec: ngrokv1.TrafficPolicySpec{
			Policy: json.RawMessage(`{"inbound":[{"actions":[{"type":"deny"}]}]}`),
		},
	}

	// First reconcile: conditions don't exist yet, must report changed.
	prevStatus := *tp.Status.DeepCopy()
	_, parseErr := trafficpolicy.NewTrafficPolicyFromJSON(tp.Spec.Policy)
	setTrafficPolicyConditions(tp, parseErr)
	tp.SetObservedGeneration(tp.Generation)
	assert.False(t, reflect.DeepEqual(prevStatus, tp.Status), "initial condition set must be detected as a change")

	// Second reconcile with identical inputs: no real change, must be a no-op.
	prevStatus = *tp.Status.DeepCopy()
	_, parseErr = trafficpolicy.NewTrafficPolicyFromJSON(tp.Spec.Policy)
	setTrafficPolicyConditions(tp, parseErr)
	tp.SetObservedGeneration(tp.Generation)
	assert.True(t, reflect.DeepEqual(prevStatus, tp.Status), "unchanged inputs must not be reported as a change")

	// Third reconcile with a different invalid policy: the message changes
	// while Status stays False — must still be detected (this is the case a
	// LastTransitionTime-based check would miss).
	prevStatus = *tp.Status.DeepCopy()
	tp.Spec.Policy = json.RawMessage(`{"outbound":[{"actions":[{"type":"deny"}]}]}`)
	_, parseErr = trafficpolicy.NewTrafficPolicyFromJSON(tp.Spec.Policy)
	setTrafficPolicyConditions(tp, parseErr)
	tp.SetObservedGeneration(tp.Generation)
	assert.True(t, reflect.DeepEqual(metav1.ConditionFalse, meta.FindStatusCondition(tp.Status.Conditions, ConditionTrafficPolicyReady).Status),
		"Ready should still be false for an invalid policy")
	assert.False(t, reflect.DeepEqual(prevStatus, tp.Status), "message change without a status flip must be detected")
}
