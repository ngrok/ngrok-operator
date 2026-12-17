package ngrok

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

// Tests that ipPolicy condition ready is set correctly
func TestSetIPPolicyReadyCondition(t *testing.T) {
	ipPolicy := &ngrokv1.IPPolicy{
		Name:       "test-ip-policy",
		Generation: 1,
	}

	setIPPolicyReadyCondition(ipPolicy, true, ngrokv1.IPPolicyReasonActive, "IP Policy is active")

	condition := meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionReady)
	if condition == nil {
		t.Fatal("Expected Ready condition to be set")
	}
	assert.Equal(t, metav1.ConditionTrue, condition.Status)
	assert.Equal(t, ngrokv1.IPPolicyReasonActive, condition.Reason)
	assert.Equal(t, "IP Policy is active", condition.Message)
	assert.Equal(t, int64(1), condition.ObservedGeneration)

	setIPPolicyReadyCondition(ipPolicy, false, ngrokv1.IPPolicyReasonCreationFailed, "Failed to create IP Policy")

	condition = meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionReady)
	if condition == nil {
		t.Fatal("Expected Ready condition to be set")
	}
	assert.Equal(t, metav1.ConditionFalse, condition.Status)
	assert.Equal(t, ngrokv1.IPPolicyReasonCreationFailed, condition.Reason)
	assert.Equal(t, "Failed to create IP Policy", condition.Message)
	assert.Equal(t, int64(1), condition.ObservedGeneration)
}

// Tests that ipPolicy condition created is set correctly
func TestSetIPPolicyCreatedCondition(t *testing.T) {
	ipPolicy := &ngrokv1.IPPolicy{
		Name:       "test-ip-policy",
		Generation: 1,
	}

	setIPPolicyCreatedCondition(ipPolicy, true, ngrokv1.IPPolicyReasonCreated, "IP Policy has been created")

	condition := meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionCreated)
	if condition == nil {
		t.Fatal("Expected Created condition to be set")
	}
	assert.Equal(t, metav1.ConditionTrue, condition.Status)
	assert.Equal(t, ngrokv1.IPPolicyReasonCreated, condition.Reason)
	assert.Equal(t, "IP Policy has been created", condition.Message)
	assert.Equal(t, int64(1), condition.ObservedGeneration)

	setIPPolicyCreatedCondition(ipPolicy, false, ngrokv1.IPPolicyReasonCreationFailed, "Failed to create IP Policy")

	condition = meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionCreated)
	if condition == nil {
		t.Fatal("Expected Created condition to be set")
	}
	assert.Equal(t, metav1.ConditionFalse, condition.Status)
	assert.Equal(t, ngrokv1.IPPolicyReasonCreationFailed, condition.Reason)
	assert.Equal(t, "Failed to create IP Policy", condition.Message)
	assert.Equal(t, int64(1), condition.ObservedGeneration)
}

// Tests that ipPolicy condition rules configured is set correctly
func TestSetIPPolicyRulesConfiguredCondition(t *testing.T) {
	ipPolicy := &ngrokv1.IPPolicy{
		Name:       "test-ip-policy",
		Generation: 1,
	}

	setIPPolicyRulesConfiguredCondition(ipPolicy, true, ngrokv1.IPPolicyReasonRulesConfigured, "IP Policy rules have been configured")

	condition := meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionRulesConfigured)
	if condition == nil {
		t.Fatal("Expected RulesConfigured condition to be set")
	}
	assert.Equal(t, metav1.ConditionTrue, condition.Status)
	assert.Equal(t, ngrokv1.IPPolicyReasonRulesConfigured, condition.Reason)
	assert.Equal(t, "IP Policy rules have been configured", condition.Message)
	assert.Equal(t, int64(1), condition.ObservedGeneration)

	setIPPolicyRulesConfiguredCondition(ipPolicy, false, ngrokv1.IPPolicyReasonRulesConfigurationError, "Failed to configure IP Policy rules")

	condition = meta.FindStatusCondition(ipPolicy.Status.Conditions, ngrokv1.IPPolicyConditionRulesConfigured)
	if condition == nil {
		t.Fatal("Expected RulesConfigured condition to be set")
	}
	assert.Equal(t, metav1.ConditionFalse, condition.Status)
	assert.Equal(t, ngrokv1.IPPolicyReasonRulesConfigurationError, condition.Reason)
	assert.Equal(t, "Failed to configure IP Policy rules", condition.Message)
	assert.Equal(t, int64(1), condition.ObservedGeneration)
}
