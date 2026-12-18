package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/ngrok/ngrok-api-go/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

// Helper function to create a test domain
func createTestDomain(name, domainName, id string) *ngrokv1.Domain {
	return &ngrokv1.Domain{
		Name:       name,
		Generation: 1,
		Spec: ngrokv1.DomainSpec{
			Domain: domainName,
		},
		Status: ngrokv1.DomainStatus{
			ID: id,
		},
	}
}

// Helper function to create a test domain with certificate
func createTestDomainWithCertificate(name, domainName, id string) *ngrokv1.Domain {
	domain := createTestDomain(name, domainName, id)
	domain.Status.Certificate = &ngrokv1.DomainStatusCertificateInfo{
		ID: "cert_123",
	}
	return domain
}

// Helper function to create a test domain with certificate management status
func createTestDomainWithCertManagement(name, domainName, id string, job *ngrokv1.DomainStatusProvisioningJob) *ngrokv1.Domain {
	domain := createTestDomain(name, domainName, id)
	domain.Status.CertificateManagementStatus = &ngrokv1.DomainStatusCertificateManagementStatus{
		ProvisioningJob: job,
	}
	return domain
}

// Helper function to create a test domain whose reservation was skipped because
// a wildcard parent already covers it. status.ID stays empty on purpose.
func createTestDomainCoveredByWildcard(name, domainName, wildcard string) *ngrokv1.Domain {
	domain := createTestDomain(name, domainName, "")
	domain.Status.Domain = domainName
	domain.Status.CoveredByWildcardDomain = &ngrokv1.DomainStatusWildcardDomain{ID: "rd_wildcard", Domain: wildcard}
	return domain
}

func TestUpdateDomainConditions_CreationError(t *testing.T) {
	domain := createTestDomain("test-domain", "test.example.com", "rd_123")
	createErr := errors.New("domain creation failed")

	UpdateConditions(domain, nil, createErr)

	// All conditions should be false with creation failed reason
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreationFailed, readyCondition.Reason)

	createdCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCreated)
	assert.NotNil(t, createdCondition)
	assert.Equal(t, metav1.ConditionFalse, createdCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreationFailed, createdCondition.Reason)

	certCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCertificateReady)
	assert.NotNil(t, certCondition)
	assert.Equal(t, metav1.ConditionFalse, certCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreationFailed, certCondition.Reason)

	dnsCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionDNSConfigured)
	assert.NotNil(t, dnsCondition)
	assert.Equal(t, metav1.ConditionFalse, dnsCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreationFailed, dnsCondition.Reason)
}

func TestUpdateDomainConditions_NoID(t *testing.T) {
	domain := createTestDomain("test-domain", "test.example.com", "")

	UpdateConditions(domain, nil, nil)

	// All conditions should be false with invalid reason
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonInvalid, readyCondition.Reason)
}

func TestUpdateDomainConditions_NgrokManagedDomain(t *testing.T) {
	domain := createTestDomain("test-domain", "test.ngrok.app", "rd_123")
	ngrokDomain := &ngrok.ReservedDomain{
		ID:     "rd_123",
		Domain: "test.ngrok.app",
		// No CertificateManagementPolicy = ngrok managed
	}

	UpdateConditions(domain, ngrokDomain, nil)

	// All conditions should be true for ngrok managed domains
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionTrue, readyCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonActive, readyCondition.Reason)

	createdCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCreated)
	assert.NotNil(t, createdCondition)
	assert.Equal(t, metav1.ConditionTrue, createdCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreated, createdCondition.Reason)

	certCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCertificateReady)
	assert.NotNil(t, certCondition)
	assert.Equal(t, metav1.ConditionTrue, certCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonNgrokManaged, certCondition.Reason)

	dnsCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionDNSConfigured)
	assert.NotNil(t, dnsCondition)
	assert.Equal(t, metav1.ConditionTrue, dnsCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonNgrokManaged, dnsCondition.Reason)
}

func TestUpdateDomainConditions_CustomDomainWithCertificate(t *testing.T) {
	domain := createTestDomainWithCertificate("test-domain", "test.example.com", "rd_123")
	ngrokDomain := &ngrok.ReservedDomain{
		ID:                          "rd_123",
		Domain:                      "test.example.com",
		CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{Authority: "letsencrypt"},
	}

	UpdateConditions(domain, ngrokDomain, nil)

	// All conditions should be true when certificate is provisioned
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionTrue, readyCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonActive, readyCondition.Reason)

	certCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCertificateReady)
	assert.NotNil(t, certCondition)
	assert.Equal(t, metav1.ConditionTrue, certCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCertificateReady, certCondition.Reason)

	dnsCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionDNSConfigured)
	assert.NotNil(t, dnsCondition)
	assert.Equal(t, metav1.ConditionTrue, dnsCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreated, dnsCondition.Reason)
}

func TestUpdateDomainConditions_CustomDomainProvisioning(t *testing.T) {
	domain := createTestDomain("test-domain", "test.example.com", "rd_123")
	ngrokDomain := &ngrok.ReservedDomain{
		ID:                          "rd_123",
		Domain:                      "test.example.com",
		CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{Authority: "letsencrypt"},
	}

	UpdateConditions(domain, ngrokDomain, nil)

	// Domain should be created but not ready
	createdCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCreated)
	assert.NotNil(t, createdCondition)
	assert.Equal(t, metav1.ConditionTrue, createdCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreated, createdCondition.Reason)

	// But not ready due to provisioning
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Equal(t, metav1.ConditionFalse, readyCondition.Status)
	assert.Equal(t, ngrokv1.DomainReasonProvisioningError, readyCondition.Reason)
}

func TestUpdateDomainConditions_CustomDomainWithProvisioningJob(t *testing.T) {
	startTime := metav1.NewTime(time.Now())
	retryTime := metav1.NewTime(time.Now().Add(time.Hour))
	job := &ngrokv1.DomainStatusProvisioningJob{
		ErrorCode: "DNS_ERROR",
		Message:   "DNS records not configured",
		StartedAt: &startTime,
		RetriesAt: &retryTime,
	}
	domain := createTestDomainWithCertManagement("test-domain", "test.example.com", "rd_123", job)
	ngrokDomain := &ngrok.ReservedDomain{
		ID:                          "rd_123",
		Domain:                      "test.example.com",
		CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{Authority: "letsencrypt"},
	}

	UpdateConditions(domain, ngrokDomain, nil)

	// Should include job details in message
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	assert.NotNil(t, readyCondition)
	assert.Contains(t, readyCondition.Message, "DNS_ERROR")
	assert.Contains(t, readyCondition.Message, "DNS records not configured")
	assert.Contains(t, readyCondition.Message, "Started at")
	assert.Contains(t, readyCondition.Message, "Retries at")
}

func TestIsNgrokManagedDomain(t *testing.T) {
	tests := []struct {
		name        string
		ngrokDomain *ngrok.ReservedDomain
		expected    bool
	}{
		{
			name: "ngrok managed domain (no certificate management policy)",
			ngrokDomain: &ngrok.ReservedDomain{
				ID:     "rd_123",
				Domain: "test.ngrok.app",
				// No CertificateManagementPolicy
			},
			expected: true,
		},
		{
			name: "custom domain (has certificate management policy)",
			ngrokDomain: &ngrok.ReservedDomain{
				ID:                          "rd_456",
				Domain:                      "test.example.com",
				CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{Authority: "letsencrypt"},
			},
			expected: false,
		},
		{
			name:        "nil domain",
			ngrokDomain: nil,
			expected:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isNgrokManagedDomain(tt.ngrokDomain)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCurrentProvisioningJob(t *testing.T) {
	tests := []struct {
		name     string
		status   *ngrokv1.DomainStatusCertificateManagementStatus
		expected *ngrokv1.DomainStatusProvisioningJob
	}{
		{
			name:     "nil status",
			status:   nil,
			expected: nil,
		},
		{
			name:     "status with nil job",
			status:   &ngrokv1.DomainStatusCertificateManagementStatus{},
			expected: nil,
		},
		{
			name: "status with job",
			status: &ngrokv1.DomainStatusCertificateManagementStatus{
				ProvisioningJob: &ngrokv1.DomainStatusProvisioningJob{
					ErrorCode: "DNS_ERROR",
					Message:   "DNS not configured",
				},
			},
			expected: &ngrokv1.DomainStatusProvisioningJob{
				ErrorCode: "DNS_ERROR",
				Message:   "DNS not configured",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := currentProvisioningJob(tt.status)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestIsDomainReady(t *testing.T) {
	tests := []struct {
		name     string
		domain   *ngrokv1.Domain
		expected bool
	}{
		{
			name: "domain with no ID",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID: "",
				},
			},
			expected: false,
		},
		{
			name: "domain with ID but no Ready condition",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID:         "rd_123",
					Conditions: []metav1.Condition{},
				},
			},
			expected: false,
		},
		{
			// A wildcard-covered domain holds no reservation of its own, so an
			// empty ID is its steady state rather than a failure.
			name: "wildcard-covered domain with no ID but Ready=True",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID:                      "",
					CoveredByWildcardDomain: &ngrokv1.DomainStatusWildcardDomain{ID: "rd_wildcard", Domain: "*.example.com"},
					Conditions: []metav1.Condition{{
						Type:   ngrokv1.DomainConditionReady,
						Status: metav1.ConditionTrue,
					}},
				},
			},
			expected: true,
		},
		{
			name: "wildcard-covered domain with Ready=False",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID:                      "",
					CoveredByWildcardDomain: &ngrokv1.DomainStatusWildcardDomain{ID: "rd_wildcard", Domain: "*.example.com"},
					Conditions: []metav1.Condition{{
						Type:   ngrokv1.DomainConditionReady,
						Status: metav1.ConditionFalse,
					}},
				},
			},
			expected: false,
		},
		{
			name: "wildcard-covered domain with no Ready condition",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID:                      "",
					CoveredByWildcardDomain: &ngrokv1.DomainStatusWildcardDomain{ID: "rd_wildcard", Domain: "*.example.com"},
				},
			},
			expected: false,
		},
		{
			name: "domain with ID and Ready condition false",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID: "rd_123",
					Conditions: []metav1.Condition{
						{
							Type:   ngrokv1.DomainConditionReady,
							Status: metav1.ConditionFalse,
							Reason: ngrokv1.DomainReasonProvisioningError,
						},
					},
				},
			},
			expected: false,
		},
		{
			name: "domain with ID and Ready condition true",
			domain: &ngrokv1.Domain{
				Status: ngrokv1.DomainStatus{
					ID: "rd_123",
					Conditions: []metav1.Condition{
						{
							Type:   ngrokv1.DomainConditionReady,
							Status: metav1.ConditionTrue,
							Reason: ngrokv1.DomainReasonActive,
						},
					},
				},
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsReady(tt.domain)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestUpdateDomainConditions_CoveredByWildcard_NgrokManaged(t *testing.T) {
	domain := createTestDomainCoveredByWildcard("test-domain", "a.example.ngrok.app", "*.example.ngrok.app")
	// An ngrok-managed wildcard: nil CertificateManagementPolicy means ngrok
	// handles DNS and certificates.
	wildcard := &ngrok.ReservedDomain{ID: "rd_wildcard", Domain: "*.example.ngrok.app"}

	UpdateConditions(domain, wildcard, nil)

	// The empty status.ID must not be mistaken for "could not be reserved".
	created := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionCreated)
	require.NotNil(t, created)
	assert.Equal(t, metav1.ConditionTrue, created.Status)
	assert.Equal(t, ngrokv1.DomainReasonCoveredByWildcardDomain, created.Reason)
	assert.Contains(t, created.Message, "*.example.ngrok.app")

	ready := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, metav1.ConditionTrue, ready.Status)
	assert.Equal(t, ngrokv1.DomainReasonCoveredByWildcardDomain, ready.Reason)
	assert.Contains(t, ready.Message, "*.example.ngrok.app")

	assert.True(t, IsReady(domain))
}

func TestUpdateDomainConditions_CoveredByWildcard_CustomWithCertificate(t *testing.T) {
	domain := createTestDomainCoveredByWildcard("test-domain", "a.custom.xyz", "*.custom.xyz")
	domain.Status.Certificate = &ngrokv1.DomainStatusCertificateInfo{ID: "cert_123"}
	wildcard := &ngrok.ReservedDomain{
		ID:                          "rd_wildcard",
		Domain:                      "*.custom.xyz",
		CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{Authority: "letsencrypt"},
	}

	UpdateConditions(domain, wildcard, nil)

	ready := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, metav1.ConditionTrue, ready.Status)
	assert.True(t, IsReady(domain))
}

// A custom wildcard whose certificate has not provisioned cannot actually serve
// its children, so a covered child must not report Ready. This is what stops
// endpoints from coming up and failing TLS at request time.
func TestUpdateDomainConditions_CoveredByWildcard_CustomStillProvisioning(t *testing.T) {
	domain := createTestDomainCoveredByWildcard("test-domain", "a.custom.xyz", "*.custom.xyz")
	domain.Status.CertificateManagementStatus = &ngrokv1.DomainStatusCertificateManagementStatus{
		ProvisioningJob: &ngrokv1.DomainStatusProvisioningJob{
			Message: "provisioning certificate",
		},
	}
	wildcard := &ngrok.ReservedDomain{
		ID:                          "rd_wildcard",
		Domain:                      "*.custom.xyz",
		CertificateManagementPolicy: &ngrok.ReservedDomainCertPolicy{Authority: "letsencrypt"},
	}

	UpdateConditions(domain, wildcard, nil)

	ready := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, metav1.ConditionFalse, ready.Status)
	assert.Equal(t, ngrokv1.DomainReasonProvisioningError, ready.Reason)
	assert.Contains(t, ready.Message, "provisioning certificate")

	assert.False(t, IsReady(domain))
}

// Guards against relaxing the empty-ID check too far: without wildcard
// coverage, an empty status.ID still means the domain could not be reserved.
func TestUpdateDomainConditions_EmptyIDWithoutWildcardStillInvalid(t *testing.T) {
	domain := createTestDomain("test-domain", "a.example.com", "")

	UpdateConditions(domain, nil, nil)

	ready := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, metav1.ConditionFalse, ready.Status)
	assert.Equal(t, ngrokv1.DomainReasonInvalid, ready.Reason)
	assert.False(t, IsReady(domain))
}

// Creation errors keep precedence over wildcard coverage.
func TestUpdateDomainConditions_CreateErrorWinsOverWildcard(t *testing.T) {
	domain := createTestDomainCoveredByWildcard("test-domain", "a.custom.xyz", "*.custom.xyz")

	UpdateConditions(domain, nil, errors.New("boom"))

	ready := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, metav1.ConditionFalse, ready.Status)
	assert.Equal(t, ngrokv1.DomainReasonCreationFailed, ready.Reason)
}
