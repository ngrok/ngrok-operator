package domain

import (
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/ngrok/ngrok-api-go/v9"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/conditions"
	"github.com/ngrok/ngrok-operator/internal/ngrokapi"
)

// setReadyCondition sets the Ready condition based on the overall domain state
func setDomainReadyCondition(domain *ngrokv1.Domain, ready bool, reason, message string) {
	conditions.Set(&domain.Status.Conditions, domain.Generation, ngrokv1.DomainConditionReady, ready, reason, message)
}

// setDomainCreatedCondition sets the DomainCreated condition
func setDomainCreatedCondition(domain *ngrokv1.Domain, created bool, reason, message string) {
	conditions.Set(&domain.Status.Conditions, domain.Generation, ngrokv1.DomainConditionCreated, created, reason, message)
}

// setCertificateReadyCondition sets the CertificateReady condition
func setCertificateReadyCondition(domain *ngrokv1.Domain, ready bool, reason, message string) {
	conditions.Set(&domain.Status.Conditions, domain.Generation, ngrokv1.DomainConditionCertificateReady, ready, reason, message)
}

// setDNSConfiguredCondition sets the DNSConfigured condition
func setDNSConfiguredCondition(domain *ngrokv1.Domain, configured bool, reason, message string) {
	conditions.Set(&domain.Status.Conditions, domain.Generation, ngrokv1.DomainConditionDNSConfigured, configured, reason, message)
}

// UpdateConditions updates all domain conditions based on the ngrok domain state and any creation errors
func UpdateConditions(domain *ngrokv1.Domain, ngrokDomain *ngrok.ReservedDomain, createErr error) {
	// Handle creation errors first
	if createErr != nil {
		message := ngrokapi.SanitizeErrorMessage(createErr.Error())
		setDomainCreatedCondition(domain, false, ngrokv1.DomainReasonCreationFailed, message)
		setCertificateReadyCondition(domain, false, ngrokv1.DomainReasonCreationFailed, "Domain creation failed")
		setDNSConfiguredCondition(domain, false, ngrokv1.DomainReasonCreationFailed, "Domain creation failed")
		setDomainReadyCondition(domain, false, ngrokv1.DomainReasonCreationFailed, message)
		return
	}

	// A wildcard-covered domain holds no reservation of its own, so an empty
	// status.id is the expected steady state rather than a failure.
	coveredByWildcard := domain.Status.CoveredByWildcardDomain != nil

	if domain.Status.ID == "" && !coveredByWildcard {
		message := "Domain could not be reserved"
		setDomainCreatedCondition(domain, false, ngrokv1.DomainReasonInvalid, message)
		setCertificateReadyCondition(domain, false, ngrokv1.DomainReasonInvalid, message)
		setDNSConfiguredCondition(domain, false, ngrokv1.DomainReasonInvalid, message)
		setDomainReadyCondition(domain, false, ngrokv1.DomainReasonInvalid, message)
		return
	}

	// The domain is provisioned in the platform either way: via its own
	// reservation, or via the wildcard that covers it.
	readyReason := ngrokv1.DomainReasonActive
	readyMessage := "Domain ready for use"
	if coveredByWildcard {
		readyReason = ngrokv1.DomainReasonCoveredByWildcardDomain
		readyMessage = fmt.Sprintf("Domain ready for use (covered by wildcard domain %s)", domain.Status.CoveredByWildcardDomain.Domain)
		setDomainCreatedCondition(domain, true, ngrokv1.DomainReasonCoveredByWildcardDomain,
			fmt.Sprintf("Reservation skipped: already covered by wildcard domain %s", domain.Status.CoveredByWildcardDomain.Domain))
	} else {
		setDomainCreatedCondition(domain, true, ngrokv1.DomainReasonCreated, "Domain successfully reserved")
	}

	// Check if its an ngrok domain. If so the DNS and certs are managed by ngrok
	// and already setup so the domain is ready.
	if isNgrokManagedDomain(ngrokDomain) {
		setCertificateReadyCondition(domain, true, ngrokv1.DomainReasonNgrokManaged, "Certificate managed by ngrok")
		setDNSConfiguredCondition(domain, true, ngrokv1.DomainReasonNgrokManaged, "DNS managed by ngrok")
		setDomainReadyCondition(domain, true, readyReason, readyMessage)
		return
	}

	// If the certificate is not null, then the certificate is provisioned and the domain is ready.
	if domain.Status.Certificate != nil {
		setCertificateReadyCondition(domain, true, ngrokv1.DomainReasonCertificateReady, "Certificate provisioned successfully")
		setDNSConfiguredCondition(domain, true, ngrokv1.DomainReasonCreated, "DNS records configured")
		setDomainReadyCondition(domain, true, readyReason, readyMessage)
		return
	}

	// Otherwise for custom domains, check the certificate management status
	message := "Certificate provisioning in progress"
	job := currentProvisioningJob(domain.Status.CertificateManagementStatus)
	if job != nil {
		// Check for errors
		if job.ErrorCode != "" {
			message = job.ErrorCode + " " + job.Message
		} else {
			// Otherwise just use the message
			message = job.Message
		}

		if job.StartedAt != nil {
			// Example: "started_at": "2025-09-19T01:19:46Z"
			message = message + " Started at " + job.StartedAt.Format(time.RFC3339)
		}

		if job.RetriesAt != nil {
			// Example: "retries_at": "2025-09-19T22:43:23Z"
			message = message + " Retries at " + job.RetriesAt.Format(time.RFC3339)
		}
	}

	setCertificateReadyCondition(domain, false, ngrokv1.DomainReasonProvisioningError, message)
	setDNSConfiguredCondition(domain, false, ngrokv1.DomainReasonProvisioningError, message)
	setDomainReadyCondition(domain, false, ngrokv1.DomainReasonProvisioningError, message)
}

// Helper functions to determine domain and certificate status

// This uses the fact that the API returns back a null value for the certificate management policy for ngrok managed domains
// VS a custom domain has a policy for provisioning the custom cert.
func isNgrokManagedDomain(ngrokDomain *ngrok.ReservedDomain) bool {
	if ngrokDomain == nil {
		return false
	}
	return ngrokDomain.CertificateManagementPolicy == nil
}

// currentProvisioningJob returns the current provisioning job from the domain status with nil checks
func currentProvisioningJob(status *ngrokv1.DomainStatusCertificateManagementStatus) *ngrokv1.DomainStatusProvisioningJob {
	if status == nil {
		return nil
	}
	return status.ProvisioningJob
}

// IsReady checks if a domain is usable: it must be backed by a reservation
// -- either its own, or a wildcard parent's -- and its Ready condition must be true.
func IsReady(domain *ngrokv1.Domain) bool {
	// A domain is only usable if it is backed by a reservation: its own, or the
	// wildcard parent's when the operator skipped reserving it.
	if domain.Status.ID == "" && domain.Status.CoveredByWildcardDomain == nil {
		return false
	}

	// Then check the Ready condition for more detailed status
	readyCondition := meta.FindStatusCondition(domain.Status.Conditions, ngrokv1.DomainConditionReady)
	if readyCondition == nil {
		// No ready condition set yet, so it's not ready
		return false
	}

	return readyCondition.Status == metav1.ConditionTrue
}
