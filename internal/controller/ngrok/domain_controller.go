/*
MIT License

Copyright (c) 2022 ngrok, Inc.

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

package ngrok

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/go-logr/logr"
	"github.com/ngrok/ngrok-api-go/v9"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	basecontroller "github.com/ngrok/ngrok-operator/internal/controller"
	domainpkg "github.com/ngrok/ngrok-operator/internal/domain"
	"github.com/ngrok/ngrok-operator/internal/ngrokapi"
	"github.com/ngrok/ngrok-operator/internal/util"
)

// wildcardCoverageRecheckInterval is how often a Domain whose reservation was
// skipped in favor of a wildcard re-verifies that the wildcard still exists.
// One List request per covered Domain per hour: 500 subdomains under a single
// wildcard works out to well under one request per second.
const wildcardCoverageRecheckInterval = time.Hour

// DomainReconciler reconciles ngrok.com/v1 Domains.
type DomainReconciler struct {
	client.Client

	Log           logr.Logger
	Scheme        *runtime.Scheme
	Recorder      events.EventRecorder
	DomainsClient ngrokapi.DomainClient
	DrainState    basecontroller.DrainState
}

// +kubebuilder:rbac:groups=ngrok.com,resources=domains,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=ngrok.com,resources=domains/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=ngrok.com,resources=domains/finalizers,verbs=update;patch

// SetupWithManager sets up the controller with the Manager.
func (r *DomainReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.DomainsClient == nil {
		return errors.New("DomainsClient must be set")
	}
	changed := predicate.Or(
		predicate.AnnotationChangedPredicate{},
		predicate.GenerationChangedPredicate{},
	)

	return ctrl.NewControllerManagedBy(mgr).
		// The pre-migration controller's default name, so metrics and logs
		// keep their names across the upgrade.
		Named("domain").
		For(&ngrokv1.Domain{}, builder.WithPredicates(changed)).
		WithOptions(controller.Options{
			// Use a custom rate limiter to exponentially backoff while certificates for domains provision
			RateLimiter: workqueue.NewTypedItemExponentialFailureRateLimiter[reconcile.Request](
				30*time.Second, // baseDelay
				10*time.Minute, // maxDelay
			),
		}).
		Complete(r)
}

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.13.1/pkg/reconcile
func (r *DomainReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := r.Log.WithValues("domain", req.NamespacedName)
	ctx = ctrl.LoggerInto(ctx, log)

	obj := &ngrokv1.Domain{}
	if err := r.Get(ctx, req.NamespacedName, obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	domain := domainpkg.FromV1(obj)

	// Internal domains cannot be reserved via the ngrok API.
	if util.IsInternalDomain(domain.Hostname()) {
		return ctrl.Result{}, r.reconcileInternal(ctx, domain)
	}

	if isDeleting(domain) {
		if err := r.finalizeDelete(ctx, domain); err != nil {
			return r.errResult(err)
		}
		return ctrl.Result{}, nil
	}

	// Skip non-delete work during drain to prevent adding new finalizers.
	if basecontroller.IsDraining(ctx, r.DrainState) {
		log.V(1).Info("Draining, skipping non-delete reconcile")
		return ctrl.Result{}, nil
	}

	return r.sync(ctx, domain)
}

// sync creates or updates the Domain's reservation and writes its status.
func (r *DomainReconciler) sync(ctx context.Context, domain domainpkg.Resource) (ctrl.Result, error) {
	obj := domain.Object()
	objName := util.ObjToHumanName(obj)

	if err := util.RegisterAndSyncFinalizer(ctx, r.Client, obj); err != nil {
		return ctrl.Result{}, err
	}

	if domain.Status().ID == "" {
		r.Recorder.Eventf(obj, nil, v1.EventTypeNormal, "Creating", "Create", fmt.Sprintf("Creating %s", objName))
		if err := r.create(ctx, domain); err != nil {
			r.Recorder.Eventf(obj, nil, v1.EventTypeWarning, "CreateError", "Create", fmt.Sprintf("Failed to Create %s: %s", objName, err.Error()))
			return r.errResult(err)
		}
		r.Recorder.Eventf(obj, nil, v1.EventTypeNormal, "Created", "Create", fmt.Sprintf("Created %s", objName))
	} else {
		r.Recorder.Eventf(obj, nil, v1.EventTypeNormal, "Updating", "Update", fmt.Sprintf("Updating %s", objName))
		if err := r.update(ctx, domain); err != nil {
			r.Recorder.Eventf(obj, nil, v1.EventTypeWarning, "UpdateError", "Update", fmt.Sprintf("Failed to update %s: %s", objName, err.Error()))
			return r.errResult(err)
		}
		r.Recorder.Eventf(obj, nil, v1.EventTypeNormal, "Updated", "Update", fmt.Sprintf("Updated %s", objName))
	}

	// Requeue the event relying on the controllers custom RateLimiter for exponential backoff
	if !domainpkg.IsReady(domain) {
		return ctrl.Result{Requeue: true}, nil //nolint:staticcheck
	}

	// A wildcard-covered Domain holds no reservation of its own, so nothing in
	// Kubernetes changes if the wildcard reservation disappears from the account,
	// and the watch predicate only fires on annotation/generation changes.
	// Re-check on an interval: status.id is empty, so the recheck goes back
	// through create(), which reserves the domain itself once the wildcard is gone.
	if domain.Status().CoveredByWildcardDomain != nil {
		return ctrl.Result{RequeueAfter: wildcardCoverageRecheckInterval}, nil
	}

	return ctrl.Result{}, nil
}

// finalizeDelete handles a Domain that is being deleted: it releases the
// reservation, if the Domain holds one and its reclaim policy says to, then
// removes the finalizer.
func (r *DomainReconciler) finalizeDelete(ctx context.Context, domain domainpkg.Resource) error {
	obj := domain.Object()
	if !util.HasFinalizer(obj) {
		return nil
	}
	log := ctrl.LoggerFrom(ctx)
	objName := util.ObjToHumanName(obj)

	if releasesReservation(domain) {
		r.Recorder.Eventf(obj, nil, v1.EventTypeNormal, "Deleting", "Delete", fmt.Sprintf("Deleting %s", objName))
		if err := r.deleteRemote(ctx, domain); err != nil {
			if !ngrok.IsNotFound(err) {
				r.Recorder.Eventf(obj, nil, v1.EventTypeWarning, "DeleteError", "Delete", fmt.Sprintf("Failed to delete %s: %s", objName, err.Error()))
				return err
			}
			log.Info("Domain reservation not found, assuming it was already deleted", "ID", domain.Status().ID)
		}
		r.Recorder.Eventf(obj, nil, v1.EventTypeNormal, "Deleted", "Delete", fmt.Sprintf("Deleted %s", objName))
	}

	return util.RemoveAndSyncFinalizer(ctx, r.Client, obj)
}

// releasesReservation reports whether deleting domain would release a
// reservation in ngrok.
func releasesReservation(domain domainpkg.Resource) bool {
	// A wildcard-covered Domain holds no reservation of its own. Deleting here
	// would tear down a reservation shared with every other subdomain under the
	// wildcard.
	s := domain.Status()
	return s.ID != "" && s.CoveredByWildcardDomain == nil && domain.ReclaimPolicy() == ngrokv1.DomainReclaimPolicyDelete
}

// reconcileInternal handles a Domain for an internal hostname. Internal
// domains cannot be reserved via the ngrok API: skip reconciliation, but
// ensure the finalizer is removed so deletion can proceed.
func (r *DomainReconciler) reconcileInternal(ctx context.Context, domain domainpkg.Resource) error {
	log := ctrl.LoggerFrom(ctx)
	log.Info("Skipping Domain with internal TLD - internal domains cannot be reserved via ngrok API", "hostname", domain.Hostname())

	obj := domain.Object()
	if util.HasFinalizer(obj) {
		if err := util.RemoveAndSyncFinalizer(ctx, r.Client, obj); err != nil {
			return err
		}
	}
	if isDeleting(domain) {
		return nil
	}
	domainpkg.UpdateConditions(domain, nil, errors.New(".internal domains do not need to be reserved. You can safely delete this Domain CR if you wish"))
	return r.writeStatus(ctx, domain, nil)
}

// errResult maps a reconcile error to a result, keeping the Domain-specific
// retryable ngrok errors.
func (r *DomainReconciler) errResult(err error) (reconcile.Result, error) {
	retryableErrors := []int{
		// Domain still attached to an edge, probably a race condition.
		// Schedule for retry, and hopefully the edge will be gone
		// eventually.
		446,
		// Domain has a dangling CNAME record. Other controllers or operators, such as external-dns, might
		// be managing the DNS records for the domain and in the process of deleting the CNAME record.
		511,
	}
	if ngrok.IsErrorCode(err, retryableErrors...) {
		return ctrl.Result{}, err
	}
	return basecontroller.CtrlResultForErr(err)
}

// writeStatus writes domain's status with BaseController's retry-on-conflict
// logic, and returns origErr (or a StatusError if the write failed).
func (r *DomainReconciler) writeStatus(ctx context.Context, domain domainpkg.Resource, origErr error) error {
	obj, ok := domain.Object().(*ngrokv1.Domain)
	if !ok {
		return fmt.Errorf("unsupported Domain type %T", domain.Object())
	}
	return (&basecontroller.BaseController[*ngrokv1.Domain]{Kube: r.Client, Recorder: r.Recorder}).ReconcileStatus(ctx, obj, origErr)
}

func (r *DomainReconciler) create(ctx context.Context, domain domainpkg.Resource) error {
	log := ctrl.LoggerFrom(ctx)

	// First check if the reserved domain already exists. The API is sometimes returning dangling CNAME records
	// errors right now, so we'll check if the domain already exists before trying to create it.
	lookup, err := r.findReservedDomainForHostname(ctx, domain.Hostname())
	if err != nil {
		// Set conditions before returning error
		return r.updateStatus(ctx, domain, nil, err)
	}

	// An exact reservation always wins over a covering wildcard: adopt it, and
	// push this Domain's spec to it now rather than on some later update pass.
	// Nothing else would trigger that pass: the status write doesn't bump the
	// generation, and an adopted domain is often Ready.
	if lookup.Exact != nil {
		domain.Status().ID = lookup.Exact.ID
		return r.pushSpec(ctx, domain, lookup.Exact)
	}

	// A wildcard parent reservation already resolves this hostname via DNS and
	// already covers it with the wildcard's certificate, so reserving it
	// individually would only add clutter to the account.
	if lookup.Wildcard != nil && canSkipWildcardCoveredReservation(domain) {
		// Announce only on transition. A covered Domain keeps an empty status.id,
		// so it re-enters create() on every hourly recheck; logging and recording
		// an event each time would be pure noise at the scale this feature exists
		// to serve. Compare by ID so a wildcard that was released and reserved
		// again under the same name still counts as a transition.
		if prev := domain.Status().CoveredByWildcardDomain; prev == nil || prev.ID != lookup.Wildcard.ID {
			log.Info("Skipping domain reservation, already covered by a wildcard reservation",
				"hostname", domain.Hostname(), "wildcard", lookup.Wildcard.Domain)
			r.Recorder.Eventf(domain.Object(), nil, v1.EventTypeNormal, "CoveredByWildcardDomain", "Create",
				fmt.Sprintf("Skipped reserving %s: already covered by wildcard reservation %s",
					domain.Hostname(), lookup.Wildcard.Domain))
		}
		return r.updateStatusForWildcardCoverage(ctx, domain, lookup.Wildcard)
	}

	// Reaching here means the lookup succeeded and the wildcard no longer covers
	// this Domain. Drop the status mirrored from it now, before the Create below,
	// so a failed Create does not leave the Domain claiming coverage (and the
	// wildcard's CNAME target) it no longer has. This is deliberately not done on
	// lookup errors: a transient API failure says nothing about coverage.
	if domain.Status().CoveredByWildcardDomain != nil {
		*domain.Status() = ngrokv1.DomainStatus{Conditions: domain.Status().Conditions}
	}

	// Not found, so we'll create it
	req := &ngrok.ReservedDomainCreate{
		Domain:      domain.Hostname(),
		Description: domain.Description(),
		Metadata:    domain.MetadataAPIString(),
		ResolvesTo:  buildResolvesToRequest(domain.ResolvesTo()),
	}
	resp, err := r.DomainsClient.Create(ctx, req)
	if ngrok.IsErrorCode(err, 413) {
		// Reserved since the lookup above, usually by ngrok itself: creating
		// an endpoint on a hostname that isn't reserved yet reserves it. The
		// 413 is terminal, so adopt the reservation now or the Domain would
		// stay without an ID.
		if lookup, lookupErr := r.findReservedDomainForHostname(ctx, domain.Hostname()); lookupErr == nil && lookup.Exact != nil {
			log.Info("Adopting a reservation made since the lookup", "hostname", domain.Hostname(), "id", lookup.Exact.ID)
			domain.Status().ID = lookup.Exact.ID
			return r.pushSpec(ctx, domain, lookup.Exact)
		}
	}
	return r.updateStatus(ctx, domain, resp, err)
}

// canSkipWildcardCoveredReservation reports whether a hostname covered by a
// wildcard reservation can go without a reservation of its own.
func canSkipWildcardCoveredReservation(domain domainpkg.Resource) bool {
	// A Domain with explicit resolvesTo targets needs its own reservation:
	// resolvesTo is a property of the reservation, so there is nowhere to record
	// it when we skip the create, and the wildcard's targets may differ.
	return len(domain.ResolvesTo()) == 0
}

func (r *DomainReconciler) update(ctx context.Context, domain domainpkg.Resource) error {
	resp, err := r.DomainsClient.Get(ctx, domain.Status().ID)
	if err != nil {
		// If the domain is gone, clear the status and trigger a re-reconcile
		if ngrok.IsNotFound(err) {
			*domain.Status() = ngrokv1.DomainStatus{}
			return r.writeStatus(ctx, domain, err)
		}

		// Set conditions for other Get errors
		return r.updateStatus(ctx, domain, nil, err)
	}

	return r.pushSpec(ctx, domain, resp)
}

// pushSpec updates the reservation to match domain's spec, if it differs, and
// records the result in domain's status. current is the reservation as the
// ngrok API last returned it (from a Get, or from the List when adopting).
func (r *DomainReconciler) pushSpec(ctx context.Context, domain domainpkg.Resource, current *ngrok.ReservedDomain) error {
	// Only update the domain if updatable fields have changed
	specResolvesTo := buildResolvesToRequest(domain.ResolvesTo())
	specMetadata := domain.MetadataAPIString()
	specDescription := domain.Description()
	if specDescription == current.Description &&
		specMetadata == current.Metadata &&
		reflect.DeepEqual(specResolvesTo, current.ResolvesTo) {
		// No changes needed, still update status to ensure conditions are current
		return r.updateStatus(ctx, domain, current, nil)
	}

	req := &ngrok.ReservedDomainUpdate{
		ID:          domain.Status().ID,
		Description: &specDescription,
		Metadata:    &specMetadata,
		ResolvesTo:  specResolvesTo,
	}
	updated, err := r.DomainsClient.Update(ctx, req)
	if err != nil {
		// Record the reservation as it is, not an empty one: on adoption this is
		// the first status this Domain gets, and readers need its CNAME target
		// and certificate state, not just an ID.
		return r.updateStatus(ctx, domain, current, err)
	}
	return r.updateStatus(ctx, domain, updated, nil)
}

// deleteRemote releases domain's reservation, honoring its reclaim policy.
func (r *DomainReconciler) deleteRemote(ctx context.Context, domain domainpkg.Resource) error {
	// finalizeDelete already checks this; this is the belt-and-braces guard at
	// the one place that could destroy shared state.
	if !releasesReservation(domain) {
		return nil
	}

	err := r.DomainsClient.Delete(ctx, domain.Status().ID)
	if err == nil || ngrok.IsNotFound(err) {
		domain.Status().ID = ""
	}
	return err
}

// reservedDomainLookup is the outcome of searching the account's reserved
// domains for something that can serve a hostname.
type reservedDomainLookup struct {
	// Exact is the reservation for the hostname itself, if the account holds one.
	Exact *ngrok.ReservedDomain
	// Wildcard is the reservation for the hostname's wildcard parent
	// (e.g. *.example.com for a.example.com), if the account holds one.
	Wildcard *ngrok.ReservedDomain
}

// findReservedDomainForHostname looks up the reservations that could serve
// hostname: the exact reservation and, when hostname has one, its wildcard
// parent. Both candidates ride in a single filtered List request.
func (r *DomainReconciler) findReservedDomainForHostname(ctx context.Context, hostname string) (reservedDomainLookup, error) {
	var result reservedDomainLookup

	exact := util.NormalizeHostname(hostname)
	candidates := []string{exact}
	wildcard, hasWildcard := util.WildcardParentDomain(hostname)
	if hasWildcard {
		candidates = append(candidates, wildcard)
	}

	// Filter server-side via ngrok's API filtering (https://ngrok.com/docs/api/api-filtering)
	// instead of paging through every reserved domain on the account. `in` keeps
	// this to a single request even with two candidates.
	iter := r.DomainsClient.List(&ngrok.FilteredPaging{
		Filter: new(domainInFilter(candidates)),
	})

	// Sort every returned item rather than taking the first hit: the API makes no
	// ordering guarantee, so we must be able to prefer the exact match over the
	// wildcard regardless of which one arrives first.
	for iter.Next(ctx) {
		item := iter.Item()
		switch {
		case strings.EqualFold(item.Domain, exact):
			result.Exact = item
		case hasWildcard && strings.EqualFold(item.Domain, wildcard):
			result.Wildcard = item
		}
	}

	return result, iter.Err()
}

// domainInFilter builds a CEL filter matching any of the given domain names,
// e.g. `obj.domain in ["a.example.com","*.example.com"]`.
func domainInFilter(domains []string) string {
	quoted := make([]string, len(domains))
	for i, d := range domains {
		quoted[i] = fmt.Sprintf("%q", d)
	}
	return fmt.Sprintf("obj.domain in [%s]", strings.Join(quoted, ","))
}

// updateStatus updates the status fields of the domain resource only if any values have changed
func (r *DomainReconciler) updateStatus(ctx context.Context, domain domainpkg.Resource, ngrokDomain *ngrok.ReservedDomain, createErr error) error {
	if ngrokDomain != nil {
		status := domain.Status()
		status.ID = ngrokDomain.ID
		status.Domain = ngrokDomain.Domain

		// This Domain now holds a reservation of its own, so any previously
		// recorded wildcard coverage no longer applies. Leaving it set would both
		// misreport the domain and, via the deleteRemote() guard, orphan this
		// reservation in the account when the CR goes away.
		status.CoveredByWildcardDomain = nil

		status.CNAMETarget = ngrokDomain.CNAMETarget
		status.ACMEChallengeCNAMETarget = ngrokDomain.ACMEChallengeCNAMETarget
		status.ResolvesTo = buildResolvesToStatus(ngrokDomain.ResolvesTo)

		status.Certificate = buildCertificateInfo(ngrokDomain.Certificate)
		status.CertificateManagementPolicy = buildCertificateManagementPolicy(ngrokDomain.CertificateManagementPolicy)
		status.CertificateManagementStatus = buildCertificateManagementStatus(ngrokDomain.CertificateManagementStatus)
	}

	domainpkg.UpdateConditions(domain, ngrokDomain, createErr)
	return r.writeStatus(ctx, domain, createErr)
}

// updateStatusForWildcardCoverage records that an existing wildcard reservation
// already serves this hostname, instead of reserving it.
//
// This deliberately does not go through updateStatus: that copies the API
// object's own hostname into status.domain, which for a wildcard would publish
// "*.example.com" as this Domain's hostname. Ingress LB status and Gateway
// addresses fall back to status.domain with the "*." prefix trimmed, so doing
// that would advertise the apex.
func (r *DomainReconciler) updateStatusForWildcardCoverage(ctx context.Context, domain domainpkg.Resource, wildcard *ngrok.ReservedDomain) error {
	status := domain.Status()

	// status.id stays empty on purpose. It is the handle deleteRemote() passes to
	// DomainsClient.Delete, and this reservation belongs to the wildcard, which is
	// shared with every other subdomain under it.
	status.ID = ""
	status.CoveredByWildcardDomain = &ngrokv1.DomainStatusWildcardDomain{
		ID:     wildcard.ID,
		Domain: wildcard.Domain,
	}

	// This Domain's own hostname, never the wildcard's.
	status.Domain = domain.Hostname()

	// The wildcard's CNAME target is the record that actually resolves this
	// hostname, so it is the right value for Service and Ingress LB status.
	status.CNAMETarget = wildcard.CNAMETarget

	// Certificate state is genuinely shared: a custom wildcard whose certificate
	// has not provisioned yet cannot serve this hostname either. Mirroring it lets
	// UpdateConditions gate readiness on the wildcard using the same logic
	// it applies to a domain's own reservation.
	status.Certificate = buildCertificateInfo(wildcard.Certificate)
	status.CertificateManagementPolicy = buildCertificateManagementPolicy(wildcard.CertificateManagementPolicy)
	status.CertificateManagementStatus = buildCertificateManagementStatus(wildcard.CertificateManagementStatus)

	// Not mirrored, on purpose:
	//   acmeChallengeCNAMETarget - the ACME challenge record is created once, on
	//     the wildcard. Publishing it here would imply the user must add a second
	//     _acme-challenge record per subdomain.
	//   resolvesTo - describes the wildcard's own routing targets, and create()
	//     declines to skip the reservation when this Domain's spec sets its own.
	status.ACMEChallengeCNAMETarget = nil
	status.ResolvesTo = nil

	domainpkg.UpdateConditions(domain, wildcard, nil)
	return r.writeStatus(ctx, domain, nil)
}

// isDeleting reports whether domain is non-nil and being deleted.
func isDeleting(domain domainpkg.Resource) bool {
	return domain != nil && !domain.Object().GetDeletionTimestamp().IsZero()
}

func buildResolvesToStatus(resolvesTo []ngrok.ReservedDomainResolvesToEntry) []ngrokv1.DomainResolvesToEntry {
	if len(resolvesTo) == 0 {
		return nil
	}

	result := make([]ngrokv1.DomainResolvesToEntry, len(resolvesTo))
	for i, entry := range resolvesTo {
		result[i] = ngrokv1.DomainResolvesToEntry{
			Value: entry.Value,
		}
	}
	return result
}

func buildResolvesToRequest(resolvesTo []ngrokv1.DomainResolvesToEntry) []ngrok.ReservedDomainResolvesToEntry {
	if len(resolvesTo) == 0 {
		return nil
	}

	result := make([]ngrok.ReservedDomainResolvesToEntry, len(resolvesTo))
	for i, entry := range resolvesTo {
		result[i] = ngrok.ReservedDomainResolvesToEntry{
			Value: entry.Value,
		}
	}
	return result
}

func buildCertificateInfo(certificate *ngrok.Ref) *ngrokv1.DomainStatusCertificateInfo {
	if certificate == nil || certificate.ID == "" {
		return nil
	}

	return &ngrokv1.DomainStatusCertificateInfo{
		ID: certificate.ID,
	}
}

func buildCertificateManagementPolicy(policy *ngrok.ReservedDomainCertPolicy) *ngrokv1.DomainStatusCertificateManagementPolicy {
	if policy == nil {
		return nil
	}

	return &ngrokv1.DomainStatusCertificateManagementPolicy{
		Authority:      policy.Authority,
		PrivateKeyType: policy.PrivateKeyType,
	}
}

func buildCertificateManagementStatus(status *ngrok.ReservedDomainCertStatus) *ngrokv1.DomainStatusCertificateManagementStatus {
	if status == nil {
		return nil
	}

	result := &ngrokv1.DomainStatusCertificateManagementStatus{}
	result.RenewsAt = parseRFC3339Pointer(status.RenewsAt)
	result.ProvisioningJob = buildProvisioningJob(status.ProvisioningJob)
	return result
}

func buildProvisioningJob(job *ngrok.ReservedDomainCertJob) *ngrokv1.DomainStatusProvisioningJob {
	if job == nil {
		return nil
	}

	result := &ngrokv1.DomainStatusProvisioningJob{
		Message: job.Msg,
	}

	if job.ErrorCode != nil {
		result.ErrorCode = *job.ErrorCode
	}

	result.StartedAt = parseRFC3339String(job.StartedAt)
	result.RetriesAt = parseRFC3339Pointer(job.RetriesAt)
	return result
}

func parseRFC3339Pointer(value *string) *metav1.Time {
	if value == nil {
		return nil
	}
	return parseRFC3339String(*value)
}

func parseRFC3339String(value string) *metav1.Time {
	if value == "" {
		return nil
	}

	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil
	}
	return &metav1.Time{Time: t}
}
