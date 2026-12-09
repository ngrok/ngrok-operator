// Package legacy holds the operator's remaining access to the deprecated
// v1alpha1 kinds in ngrok.k8s.ngrok.com, ingress.k8s.ngrok.com and
// bindings.k8s.ngrok.com.
//
// It names those kinds only by GroupVersionKind and reads only their metadata,
// so it never imports the v1alpha1 Go packages. That lets 1.0 delete those
// packages while the legacy CRDs stay installed. The whole package is deleted
// in 1.1 together with the legacy CRDs. See R2 in specs/crd-group-migration.md.
package legacy

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

// The two finalizer keys the operator has written. They are copied here rather
// than taken from internal/util, which drops the older key in 1.0, while
// legacy objects may still carry either one.
const (
	ngrokFinalizer       = "ngrok.com/finalizer"
	ngrokLegacyFinalizer = "k8s.ngrok.com/finalizer"
)

var (
	ngrokLegacyGV    = schema.GroupVersion{Group: "ngrok.k8s.ngrok.com", Version: "v1alpha1"}
	ingressLegacyGV  = schema.GroupVersion{Group: "ingress.k8s.ngrok.com", Version: "v1alpha1"}
	bindingsLegacyGV = schema.GroupVersion{Group: "bindings.k8s.ngrok.com", Version: "v1alpha1"}
)

// BoundEndpointGVK is listed in Kinds. BoundEndpoints live in the release
// namespace, so api-manager pins its cache scope there.
var BoundEndpointGVK = bindingsLegacyGV.WithKind("BoundEndpoint")

// Kinds are the legacy kinds that 1.1 deletes. BoundEndpoint has no v1
// version: 1.0 removed the bindings feature that reconciled it.
//
// Only the legacy kind is listed, not its v1 twin or whether it holds a
// remote ID. Under the 1.0 migration assumption (decide.go) the sweeper never
// reads the twin, so it doesn't need to know either.
var Kinds = []schema.GroupVersionKind{
	ngrokLegacyGV.WithKind("AgentEndpoint"),
	ngrokLegacyGV.WithKind("CloudEndpoint"), // LEGACY-cloudendpoint-kind: drop in 1.1.
	ngrokLegacyGV.WithKind("KubernetesOperator"),
	ngrokLegacyGV.WithKind("NgrokTrafficPolicy"),
	ingressLegacyGV.WithKind("Domain"),   // LEGACY-domain-kind: drop in 1.1.
	ingressLegacyGV.WithKind("IPPolicy"), // LEGACY-ippolicy-kind: drop in 1.1.
	BoundEndpointGVK,                     // LEGACY-boundendpoint-kind: drop in 1.1.
}

// The sweeper only watches metadata and patches metadata.finalizers. It reads
// no status and no v1 objects (see the 1.0 migration assumption in decide.go).
// +kubebuilder:rbac:groups=ngrok.k8s.ngrok.com,resources=agentendpoints;cloudendpoints;kubernetesoperators;ngroktrafficpolicies,verbs=list;watch;patch
// +kubebuilder:rbac:groups=ingress.k8s.ngrok.com,resources=domains;ippolicies,verbs=list;watch;patch

// FinalizerSweeper removes the ngrok operator's finalizers from legacy
// v1alpha1 objects, so that deleting the legacy CRDs in 1.1 never leaves
// objects stuck Terminating. It never calls the ngrok API and never changes or
// deletes a remote resource. It keeps running for the life of the process, so
// finalizers that 0.25 pods re-add during a rollout are removed again.
type FinalizerSweeper struct {
	// Client reads legacy object metadata from the manager's cache and patches
	// the finalizers.
	Client client.Client
	Log    logr.Logger
	// Kinds overrides the package-level Kinds. It is only for injection in
	// tests, which add a kind with no CRD to check it is skipped. Production
	// leaves it nil.
	Kinds []schema.GroupVersionKind
}

// SetupWithManager registers one controller per legacy kind. A kind whose CRD
// is not installed is skipped, so the manager starts without the legacy CRDs.
func (s *FinalizerSweeper) SetupWithManager(mgr ctrl.Manager) error {
	kinds := s.Kinds
	if kinds == nil {
		kinds = Kinds
	}
	for _, gvk := range kinds {
		if _, err := mgr.GetRESTMapper().RESTMapping(gvk.GroupKind(), gvk.Version); err != nil {
			if meta.IsNoMatchError(err) {
				s.Log.Info("legacy CRD not installed, not sweeping its finalizers", "gvk", gvk.String())
				continue
			}
			return fmt.Errorf("looking up %s: %w", gvk, err)
		}

		r := &kindSweeper{
			gvk:    gvk,
			client: s.Client,
			log:    s.Log.WithValues("gvk", gvk.String()),
		}
		err := ctrl.NewControllerManagedBy(mgr).
			Named("legacy-finalizer-"+strings.ToLower(gvk.Kind)).
			For(newMetadata(gvk), builder.OnlyMetadata, builder.WithPredicates(
				predicate.NewPredicateFuncs(hasNgrokFinalizer),
			)).
			Complete(r)
		if err != nil {
			return fmt.Errorf("setting up the finalizer sweeper for %s: %w", gvk, err)
		}
	}
	return nil
}

// kindSweeper reconciles the objects of one legacy kind.
type kindSweeper struct {
	gvk    schema.GroupVersionKind
	client client.Client
	log    logr.Logger
}

func (r *kindSweeper) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := r.log.WithValues("namespace", req.Namespace, "name", req.Name)

	obj := newMetadata(r.gvk)
	if err := r.client.Get(ctx, req.NamespacedName, obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// A deleting object is released straight away, without checking that its
	// v1 twin holds the remote ID: the 1.0 migration assumption in decide.go
	// guarantees it does. Releasing lets the deleting object disappear.
	if decide(obj) == actionNone {
		return ctrl.Result{}, nil
	}

	if err := r.release(ctx, obj); err != nil {
		if apierrors.IsConflict(err) {
			// Someone else changed the object; look again with fresh data.
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
	log.Info("removed ngrok finalizers from legacy object", "deleting", !obj.GetDeletionTimestamp().IsZero())
	return ctrl.Result{}, nil
}

// release patches both ngrok finalizers off obj. The optimistic lock makes the
// patch fail instead of overwriting a finalizer another controller added in the
// meantime: a merge patch replaces the whole finalizers list.
func (r *kindSweeper) release(ctx context.Context, obj *metav1.PartialObjectMetadata) error {
	orig := obj.DeepCopy()
	if !removeNgrokFinalizers(obj) {
		return nil
	}
	err := r.client.Patch(ctx, obj, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	return client.IgnoreNotFound(err)
}

func hasNgrokFinalizer(obj client.Object) bool {
	return controllerutil.ContainsFinalizer(obj, ngrokFinalizer) ||
		controllerutil.ContainsFinalizer(obj, ngrokLegacyFinalizer)
}

func removeNgrokFinalizers(obj client.Object) bool {
	removed := controllerutil.RemoveFinalizer(obj, ngrokFinalizer)
	removedLegacy := controllerutil.RemoveFinalizer(obj, ngrokLegacyFinalizer)
	return removed || removedLegacy
}

func newMetadata(gvk schema.GroupVersionKind) *metav1.PartialObjectMetadata {
	obj := &metav1.PartialObjectMetadata{}
	obj.SetGroupVersionKind(gvk)
	return obj
}
