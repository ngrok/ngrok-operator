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

import (
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	common "github.com/ngrok/ngrok-operator/api/common/v1alpha1"
)

type DomainReclaimPolicy string

const (
	DomainReclaimPolicyDelete DomainReclaimPolicy = "Delete"
	DomainReclaimPolicyRetain DomainReclaimPolicy = "Retain"
)

// DomainSpec defines the desired state of Domain
type DomainSpec struct {
	// Description is a human-readable description of the object in the ngrok API/Dashboard
	// +kubebuilder:default:=`Created by ngrok-operator`
	Description string `json:"description,omitempty"`
	// Metadata is arbitrary key/value data associated with the object in the
	// ngrok API/Dashboard.
	// The ngrok.metadata Helm value is not merged into this field.
	//
	// +kubebuilder:default:={"owned-by":"ngrok-operator"}
	// +optional
	Metadata map[string]string `json:"metadata,omitempty"`

	// Domain is the domain name to reserve.
	//
	// Immutable: reserved domains cannot be renamed via the ngrok API, so
	// changing this field would require releasing the existing reservation and
	// reserving a new one. To reserve a different domain, create a new Domain
	// resource for it — this one does not need to be deleted. Deleting it is a
	// separate, optional step; spec.reclaimPolicy controls only what that
	// delete does to the reservation in ngrok.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.domain is immutable. Reserved domains cannot be renamed via the ngrok API; create a new Domain resource instead"
	Domain string `json:"domain"`

	// ResolvesTo is the list of resolving targets for the domain
	ResolvesTo []DomainResolvesToEntry `json:"resolvesTo,omitempty"`

	// DomainReclaimPolicy is the policy to use when the domain is deleted
	// +kubebuilder:validation:Enum=Delete;Retain
	// +kubebuilder:default=Delete
	ReclaimPolicy DomainReclaimPolicy `json:"reclaimPolicy,omitempty"`
}

// GetResolvesTo returns ResolvesTo
func (s *DomainSpec) GetResolvesTo() []DomainResolvesToEntry {
	return s.ResolvesTo
}

// DomainStatus defines the observed state of Domain
//
// +kubebuilder:validation:XValidation:rule="!(has(self.id) && has(self.coveredByWildcardDomain))", message="status.id and status.coveredByWildcardDomain cannot both be set"
type DomainStatus struct {

	// ObservedGeneration is the most recent metadata.generation observed by the
	// controller. When it matches metadata.generation, the status reflects the
	// latest spec.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// ID is the unique identifier of the domain
	ID string `json:"id,omitempty"`

	// Domain is the hostname this Domain represents. It is the reserved domain
	// when the operator holds a reservation for it, and this Domain's own
	// hostname (never the wildcard's) when it is covered by a wildcard
	// reservation; see coveredByWildcardDomain.
	Domain string `json:"domain,omitempty"`

	// CoveredByWildcardDomain is the wildcard reservation that already serves
	// this hostname, e.g. "*.example.com" for "a.example.com". When set, the
	// operator intentionally did not reserve this domain in the ngrok API
	// because the wildcard's DNS record and certificate already cover it. It is
	// unset when this Domain is not covered by a wildcard.
	//
	// status.id stays empty in this case: it is the handle the operator would
	// delete, and the wildcard reservation is shared with every other subdomain
	// under it. The wildcard's own ID is recorded here instead.
	// +optional
	CoveredByWildcardDomain *DomainStatusWildcardDomain `json:"coveredByWildcardDomain,omitempty"`

	// ResolvesTo is the list of resolving targets for the domain
	ResolvesTo []DomainResolvesToEntry `json:"resolvesTo,omitempty"`

	// CNAMETarget is the CNAME target for the domain
	CNAMETarget *string `json:"cnameTarget,omitempty"`

	// ACMEChallengeCNAMETarget is the CNAME target for ACME challenge (wildcards only)
	ACMEChallengeCNAMETarget *string `json:"acmeChallengeCNAMETarget,omitempty"`

	// Certificate contains information about the TLS certificate
	Certificate *DomainStatusCertificateInfo `json:"certificate,omitempty"`

	// CertificateManagementPolicy contains the certificate management configuration
	CertificateManagementPolicy *DomainStatusCertificateManagementPolicy `json:"certificateManagementPolicy,omitempty"`

	// CertificateManagementStatus contains the certificate management status
	CertificateManagementStatus *DomainStatusCertificateManagementStatus `json:"certificateManagementStatus,omitempty"`

	// Conditions represent the latest available observations of the domain's state
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=8
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// DomainStatusWildcardDomain identifies the wildcard reservation covering a Domain
type DomainStatusWildcardDomain struct {
	// ID is the unique identifier of the wildcard reservation
	ID string `json:"id"`
	// Domain is the wildcard domain name, e.g. "*.example.com"
	Domain string `json:"domain"`
}

// DomainStatusCertificateInfo contains information about the TLS certificate for the domain
type DomainStatusCertificateInfo struct {
	// ID is the certificate ID
	ID string `json:"id"`
}

// DomainStatusCertificateManagementPolicy contains the certificate management configuration
type DomainStatusCertificateManagementPolicy struct {
	// Authority is the certificate authority (e.g., "letsencrypt")
	Authority string `json:"authority"`
	// PrivateKeyType is the private key type (e.g., "ecdsa")
	PrivateKeyType string `json:"privateKeyType"`
}

// DomainStatusCertificateManagementStatus contains the certificate management status
type DomainStatusCertificateManagementStatus struct {
	// RenewsAt is when the certificate will be renewed
	RenewsAt *metav1.Time `json:"renewsAt,omitempty"`
	// ProvisioningJob contains information about the current provisioning job
	ProvisioningJob *DomainStatusProvisioningJob `json:"provisioningJob,omitempty"`
}

// DomainResolvesToEntry contains a resolving target for this domain
type DomainResolvesToEntry struct {
	// Value is a point-of-presence alias, an IP address (coming soon), or an IP group alias (coming soon)
	Value string `json:"value"`
}

// DomainStatusProvisioningJob contains information about a certificate provisioning job
type DomainStatusProvisioningJob struct {
	// ErrorCode indicates the type of error (e.g., "DNS_ERROR")
	ErrorCode string `json:"errorCode,omitempty"`
	// Message is a human-readable description of the current status
	Message string `json:"message,omitempty"`
	// StartedAt is when the provisioning job started
	StartedAt *metav1.Time `json:"startedAt,omitempty"`
	// RetriesAt is when the provisioning job will be retried
	RetriesAt *metav1.Time `json:"retriesAt,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:categories=ngrok
// The v1 CRD must survive a rollback to 0.24 (whose chart doesn't have it):
// deleting it would cascade-delete every v1 Domain, and their deletes could
// release reservations the rolled-back operator still serves through the
// legacy kind.
// +kubebuilder:metadata:annotations="helm.sh/resource-policy=keep"
// +kubebuilder:printcolumn:name="ID",type=string,JSONPath=`.status.id`,description="Domain ID"
// +kubebuilder:printcolumn:name="Domain",type=string,JSONPath=`.status.domain`,description="Domain"
// +kubebuilder:printcolumn:name="Reclaim Policy",type=string,JSONPath=`.spec.reclaimPolicy`,description="Reclaim Policy"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=='Ready')].status`,description="Domain Ready"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`,description="Age"
// +kubebuilder:printcolumn:name="CNAME Target",type=string,JSONPath=`.status.cnameTarget`,description="CNAME Target",priority=2
// +kubebuilder:printcolumn:name="Wildcard",type=string,JSONPath=`.status.coveredByWildcardDomain.domain`,description="Wildcard domain covering this domain",priority=1
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=='Ready')].reason`,description="Ready Reason",priority=1
// +kubebuilder:printcolumn:name="Message",type=string,JSONPath=`.status.conditions[?(@.type=='Ready')].message`,description="Ready Message",priority=1

// Domain is the Schema for the domains API
type Domain struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   DomainSpec   `json:"spec,omitempty"`
	Status DomainStatus `json:"status,omitempty"`
}

// SetObservedGeneration records the generation the controller reconciled.
func (d *Domain) SetObservedGeneration(generation int64) {
	d.Status.ObservedGeneration = generation
}

// GetMetadataAPIString returns the spec metadata encoded as the string the
// ngrok API stores.
func (d *Domain) GetMetadataAPIString() string {
	return common.MetadataAPIString(common.MetadataFromMap(d.Spec.Metadata))
}

// +kubebuilder:object:root=true

// DomainList contains a list of Domain
type DomainList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Domain `json:"items"`
}

var domainNameForResourceNameReplacer = strings.NewReplacer(
	".", "-", // replace dots with dashes
	"*", "wildcard", // replace wildcard with the literal "wildcard"
)

// HyphenatedDomainNameFromURL returns the Kubernetes object name the operator
// uses for the Domain it creates for a hostname, e.g. "a-example-com" for
// "a.example.com" and "wildcard-example-com" for "*.example.com".
func HyphenatedDomainNameFromURL(domain string) string {
	return domainNameForResourceNameReplacer.Replace(domain)
}
