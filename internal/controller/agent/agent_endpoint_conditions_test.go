package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	domainpkg "github.com/ngrok/ngrok-operator/internal/domain"
)

// Helper function to create a test AgentEndpoint
func createTestAgentEndpoint(name, namespace string) *ngrokv1.AgentEndpoint {
	return &ngrokv1.AgentEndpoint{
		Name:       name,
		Namespace:  namespace,
		Generation: 1,
		Status: ngrokv1.AgentEndpointStatus{
			Conditions: []metav1.Condition{},
		},
	}
}

// Helper function to create a test AgentEndpoint with conditions
func createTestAgentEndpointWithConditions(name, namespace string, conditions []metav1.Condition) *ngrokv1.AgentEndpoint {
	endpoint := createTestAgentEndpoint(name, namespace)
	endpoint.Status.Conditions = conditions
	return endpoint
}

// Helper function to create a ready domain result
func createReadyDomainResult() *domainpkg.DomainResult {
	return &domainpkg.DomainResult{
		IsReady:      true,
		ReadyReason:  "DomainActive",
		ReadyMessage: "Domain is ready",
	}
}

// Helper function to create a not-ready domain result
func createNotReadyDomainResult(reason, message string) *domainpkg.DomainResult {
	return &domainpkg.DomainResult{
		IsReady:      false,
		ReadyReason:  reason,
		ReadyMessage: message,
	}
}

func TestCalculateAgentEndpointReadyCondition_AllReady(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:   ngrokv1.AgentEndpointConditionEndpointCreated,
			Status: metav1.ConditionTrue,
			Reason: ngrokv1.AgentEndpointReasonEndpointCreated,
		},
		{
			Type:   ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status: metav1.ConditionTrue,
			Reason: "TrafficPolicyApplied",
		},
	})
	domainResult := createReadyDomainResult()

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionTrue, readyCondition.Status)
	assert.Equal(t, ngrokv1.AgentEndpointReasonActive, readyCondition.Reason)
	assert.Equal(t, "AgentEndpoint is active and ready", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_DomainNotReady(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:   ngrokv1.AgentEndpointConditionEndpointCreated,
			Status: metav1.ConditionTrue,
			Reason: ngrokv1.AgentEndpointReasonEndpointCreated,
		},
		{
			Type:   ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status: metav1.ConditionTrue,
			Reason: "TrafficPolicyApplied",
		},
	})
	domainResult := createNotReadyDomainResult("ProvisioningError", "Certificate provisioning in progress")

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, "ProvisioningError", readyCondition.Reason)
	assert.Equal(t, "Certificate provisioning in progress", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_DomainNotReadyNoReason(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:   ngrokv1.AgentEndpointConditionEndpointCreated,
			Status: metav1.ConditionTrue,
			Reason: ngrokv1.AgentEndpointReasonEndpointCreated,
		},
		{
			Type:   ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status: metav1.ConditionTrue,
			Reason: "TrafficPolicyApplied",
		},
	})
	domainResult := &domainpkg.DomainResult{
		IsReady: false,
		// No ReadyReason or ReadyMessage
	}

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, "DomainNotReady", readyCondition.Reason)
	assert.Equal(t, "Domain is not ready", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_EndpointNotCreated(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:    ngrokv1.AgentEndpointConditionEndpointCreated,
			Status:  metav1.ConditionFalse,
			Reason:  ngrokv1.AgentEndpointReasonNgrokAPIError,
			Message: "Failed to create endpoint",
		},
		{
			Type:   ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status: metav1.ConditionTrue,
			Reason: "TrafficPolicyApplied",
		},
	})
	domainResult := createReadyDomainResult()

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, ngrokv1.AgentEndpointReasonNgrokAPIError, readyCondition.Reason)
	assert.Equal(t, "Failed to create endpoint", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_EndpointNotCreatedNoCondition(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:   ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status: metav1.ConditionTrue,
			Reason: "TrafficPolicyApplied",
		},
		// No EndpointCreated condition
	})
	domainResult := createReadyDomainResult()

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, "Pending", readyCondition.Reason)
	assert.Equal(t, "Waiting for endpoint creation", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_TrafficPolicyNotReady(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:   ngrokv1.AgentEndpointConditionEndpointCreated,
			Status: metav1.ConditionTrue,
			Reason: ngrokv1.AgentEndpointReasonEndpointCreated,
		},
		{
			Type:    ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status:  metav1.ConditionFalse,
			Reason:  ngrokv1.EndpointReasonTrafficPolicyError,
			Message: "Traffic policy validation failed",
		},
	})
	domainResult := createReadyDomainResult()

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, ngrokv1.EndpointReasonTrafficPolicyError, readyCondition.Reason)
	assert.Equal(t, "Traffic policy validation failed", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_TrafficPolicyNotSet(t *testing.T) {
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:   ngrokv1.AgentEndpointConditionEndpointCreated,
			Status: metav1.ConditionTrue,
			Reason: ngrokv1.AgentEndpointReasonEndpointCreated,
		},
		// No TrafficPolicy condition - should be considered ready
	})
	domainResult := createReadyDomainResult()

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionTrue, readyCondition.Status)
	assert.Equal(t, ngrokv1.AgentEndpointReasonActive, readyCondition.Reason)
	assert.Equal(t, "AgentEndpoint is active and ready", readyCondition.Message)
}

func TestCalculateAgentEndpointReadyCondition_MultipleIssues(t *testing.T) {
	// Domain not ready should take precedence over other issues
	endpoint := createTestAgentEndpointWithConditions("test-endpoint", "default", []metav1.Condition{
		{
			Type:    ngrokv1.AgentEndpointConditionEndpointCreated,
			Status:  metav1.ConditionFalse,
			Reason:  ngrokv1.AgentEndpointReasonNgrokAPIError,
			Message: "Failed to create endpoint",
		},
		{
			Type:    ngrokv1.EndpointConditionTrafficPolicyApplied,
			Status:  metav1.ConditionFalse,
			Reason:  ngrokv1.EndpointReasonTrafficPolicyError,
			Message: "Traffic policy validation failed",
		},
	})
	domainResult := createNotReadyDomainResult("ProvisioningError", "Certificate provisioning in progress")

	calculateAgentEndpointReadyCondition(endpoint, domainResult)

	readyCondition := meta.FindStatusCondition(endpoint.Status.Conditions, ngrokv1.AgentEndpointConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, "ProvisioningError", readyCondition.Reason)
	assert.Equal(t, "Certificate provisioning in progress", readyCondition.Message)
}
