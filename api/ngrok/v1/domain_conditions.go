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

// Domain condition types.
const (
	// DomainConditionReady reports whether the Domain can be used: it is
	// reserved, or covered by a reserved wildcard Domain, and its certificate
	// and DNS are in place. An ngrok-managed domain is ready once reserved.
	DomainConditionReady = "Ready"
	// DomainConditionCreated reports whether the domain is reserved in the
	// ngrok API.
	DomainConditionCreated = "DomainCreated"
	// DomainConditionCertificateReady reports whether the domain's TLS
	// certificate is provisioned. It is always True for ngrok-managed domains.
	DomainConditionCertificateReady = "CertificateReady"
	// DomainConditionDNSConfigured reports whether the domain's DNS records
	// point at ngrok. It is always True for ngrok-managed domains.
	DomainConditionDNSConfigured = "DNSConfigured"
)

// Domain condition reasons. The operator sets the same reason on several
// conditions at once, so these are not grouped by condition.
const (
	// DomainReasonActive is used on Ready when the domain is ready.
	DomainReasonActive = "DomainActive"
	// DomainReasonCoveredByWildcardDomain is used on Ready and DomainCreated
	// when the operator skipped reserving the domain because a reserved
	// wildcard Domain covers it.
	DomainReasonCoveredByWildcardDomain = "CoveredByWildcardDomain"
	// DomainReasonCreated is used on DomainCreated when the domain is reserved,
	// and on DNSConfigured once its certificate is provisioned.
	DomainReasonCreated = "DomainCreated"
	// DomainReasonCreationFailed is used on every condition when the ngrok API
	// refused to reserve the domain. The message says why.
	DomainReasonCreationFailed = "DomainCreationFailed"
	// DomainReasonInvalid is used on every condition when the domain could not
	// be reserved and no error explains why.
	DomainReasonInvalid = "DomainInvalid"
	// DomainReasonNgrokManaged is used on CertificateReady and DNSConfigured
	// for domains whose certificate and DNS ngrok manages.
	DomainReasonNgrokManaged = "NgrokManaged"
	// DomainReasonCertificateReady is used on CertificateReady when the
	// certificate of a custom domain is provisioned.
	DomainReasonCertificateReady = "CertificateReady"
	// DomainReasonProvisioningError is used on CertificateReady, DNSConfigured
	// and Ready while a custom domain's certificate is being provisioned, or
	// when provisioning failed. The message carries the provisioning job's
	// status.
	DomainReasonProvisioningError = "ProvisioningError"
)
