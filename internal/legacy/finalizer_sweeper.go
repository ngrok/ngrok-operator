// Package legacy holds the operator's remaining access to the deprecated
// v1alpha1 kinds in ngrok.k8s.ngrok.com and ingress.k8s.ngrok.com.
//
// It names those kinds only by GroupVersionKind and reads them as metadata or
// unstructured objects, so it never imports the v1alpha1 Go packages. That
// lets 1.0 delete those packages while the legacy CRDs stay installed. The
// whole package is deleted in 1.1 together with the legacy CRDs. See R2 in
// specs/crd-group-migration.md.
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
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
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

// twinWaitRetry is how often a deleting legacy object is checked again while
// its v1 twin has not adopted the remote ID yet. There is no upper bound: a v1
// twin with no ID is a state its own controller resolves.
const twinWaitRetry = 5 * time.Second

// Kind is one legacy kind the sweeper strips finalizers from.
type Kind struct {
	// Legacy is the deprecated v1alpha1 kind.
	Legacy schema.GroupVersionKind
	// V1 is the ngrok.com/v1 kind that replaces it.
	V1 schema.GroupVersionKind
	// HasRemoteID is true when the kind stores the ID of an ngrok resource in
	// status.id. A deleting object of such a kind is released only once its
	// v1 twin holds an ID, or when it has no v1 twin.
	HasRemoteID bool
}

var (
	ngrokLegacyGV   = schema.GroupVersion{Group: "ngrok.k8s.ngrok.com", Version: "v1alpha1"}
	ingressLegacyGV = schema.GroupVersion{Group: "ingress.k8s.ngrok.com", Version: "v1alpha1"}
	ngrokV1GV       = schema.GroupVersion{Group: "ngrok.com", Version: "v1"}
)

// Kinds are the legacy kinds that 1.1 deletes. BoundEndpoint and
// BindingConfiguration (bindings.k8s.ngrok.com) are not here: they have no v1
// version and stay until bindings is removed.
var Kinds = []Kind{
	{Legacy: ngrokLegacyGV.WithKind("AgentEndpoint"), V1: ngrokV1GV.WithKind("AgentEndpoint")},
	{Legacy: ngrokLegacyGV.WithKind("CloudEndpoint"), V1: ngrokV1GV.WithKind("CloudEndpoint"), HasRemoteID: true},
	{Legacy: ngrokLegacyGV.WithKind("KubernetesOperator"), V1: ngrokV1GV.WithKind("KubernetesOperator"), HasRemoteID: true},
	{Legacy: ngrokLegacyGV.WithKind("NgrokTrafficPolicy"), V1: ngrokV1GV.WithKind("TrafficPolicy")},
	// Re-reserving a domain finds the existing reservation, so a lost Domain
	// ID is harmless. The twin check still applies, for consistency.
	{Legacy: ingressLegacyGV.WithKind("Domain"), V1: ngrokV1GV.WithKind("Domain"), HasRemoteID: true},
	{Legacy: ingressLegacyGV.WithKind("IPPolicy"), V1: ngrokV1GV.WithKind("IPPolicy"), HasRemoteID: true},
}

// The sweeper patches only metadata.finalizers, and reads status.id of deleting
// IPPolicy, CloudEndpoint, Domain and KubernetesOperator objects.
// +kubebuilder:rbac:groups=ngrok.k8s.ngrok.com,resources=agentendpoints;cloudendpoints;kubernetesoperators;ngroktrafficpolicies,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=ingress.k8s.ngrok.com,resources=domains;ippolicies,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=ngrok.com,resources=cloudendpoints;kubernetesoperators;domains;ippolicies,verbs=get

// FinalizerSweeper removes the ngrok operator's finalizers from legacy
// v1alpha1 objects, so that deleting the legacy CRDs in 1.1 never leaves
// objects stuck Terminating. It never calls the ngrok API and never changes or
// deletes a remote resource. It keeps running for the life of the process, so
// finalizers that 0.25 pods re-add during a rollout are removed again.
type FinalizerSweeper struct {
	// Client reads legacy object metadata from the manager's cache and patches
	// the finalizers.
	Client client.Client
	// APIReader reads status.id of deleting objects and their v1 twins
	// uncached, so a stale cache cannot release an object too early.
	APIReader client.Reader
	Log       logr.Logger
	// Kinds defaults to the package-level Kinds.
	Kinds []Kind
}

// SetupWithManager registers one controller per legacy kind. A kind whose CRD
// is not installed is skipped, so the manager starts without the legacy CRDs.
func (s *FinalizerSweeper) SetupWithManager(mgr ctrl.Manager) error {
	kinds := s.Kinds
	if kinds == nil {
		kinds = Kinds
	}
	for _, k := range kinds {
		if _, err := mgr.GetRESTMapper().RESTMapping(k.Legacy.GroupKind(), k.Legacy.Version); err != nil {
			if meta.IsNoMatchError(err) {
				s.Log.Info("legacy CRD not installed, not sweeping its finalizers", "gvk", k.Legacy.String())
				continue
			}
			return fmt.Errorf("looking up %s: %w", k.Legacy, err)
		}

		r := &kindSweeper{
			kind:      k,
			client:    s.Client,
			apiReader: s.APIReader,
			log:       s.Log.WithValues("gvk", k.Legacy.String()),
		}
		err := ctrl.NewControllerManagedBy(mgr).
			Named("legacy-finalizer-"+strings.ToLower(k.Legacy.Kind)).
			For(newMetadata(k.Legacy), builder.OnlyMetadata, builder.WithPredicates(
				predicate.NewPredicateFuncs(hasNgrokFinalizer),
			)).
			Complete(r)
		if err != nil {
			return fmt.Errorf("setting up the finalizer sweeper for %s: %w", k.Legacy, err)
		}
	}
	return nil
}

// kindSweeper reconciles the objects of one legacy kind.
type kindSweeper struct {
	kind      Kind
	client    client.Client
	apiReader client.Reader
	log       logr.Logger
}

func (r *kindSweeper) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := r.log.WithValues("namespace", req.Namespace, "name", req.Name)

	obj := newMetadata(r.kind.Legacy)
	if err := r.client.Get(ctx, req.NamespacedName, obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	state := objectState{
		hasNgrokFinalizer: hasNgrokFinalizer(obj),
		deleting:          !obj.GetDeletionTimestamp().IsZero(),
		hasRemoteIDKind:   r.kind.HasRemoteID,
	}
	if state.hasNgrokFinalizer && state.deleting && state.hasRemoteIDKind {
		found, err := r.readIDs(ctx, req.NamespacedName, &state)
		if err != nil {
			return ctrl.Result{}, err
		}
		if !found {
			return ctrl.Result{}, nil
		}
	}

	switch decide(state) {
	case actionNone:
		return ctrl.Result{}, nil
	case actionRelease:
	case actionWaitForTwin:
		log.Info("waiting for the v1 twin to adopt the remote ID before releasing the legacy finalizer",
			"id", state.legacyID, "twin", r.kind.V1.String())
		return ctrl.Result{RequeueAfter: twinWaitRetry}, nil
	case actionReleaseOrphan:
		log.Info("releasing the legacy finalizer; no v1 twin holds the remote resource, which is left in place",
			"id", state.legacyID)
	}

	if err := r.release(ctx, obj); err != nil {
		if apierrors.IsConflict(err) {
			// Someone else changed the object; look again with fresh data.
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
	log.Info("removed ngrok finalizers from legacy object", "id", state.legacyID)
	return ctrl.Result{}, nil
}

// readIDs fills in the legacy object's status.id and its v1 twin's from the
// API server. It returns false when the legacy object is gone.
func (r *kindSweeper) readIDs(ctx context.Context, key client.ObjectKey, state *objectState) (bool, error) {
	legacyObj := newUnstructured(r.kind.Legacy)
	if err := r.apiReader.Get(ctx, key, legacyObj); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("reading legacy %s: %w", r.kind.Legacy.Kind, err)
	}
	state.legacyID = statusID(legacyObj)

	twin := newUnstructured(r.kind.V1)
	err := r.apiReader.Get(ctx, key, twin)
	exists, err := interpretTwinRead(err)
	if err != nil {
		return false, fmt.Errorf("reading v1 %s: %w", r.kind.V1.Kind, err)
	}
	state.twinExists = exists
	if exists {
		state.twinID = statusID(twin)
	}
	return true, nil
}

// interpretTwinRead reads the result of getting the v1 twin, failing closed:
// a twin that cannot be read because access is forbidden counts as present
// (with no ID known, so the release waits); a twin that is absent or whose
// kind is not served is absent; any other error is returned.
func interpretTwinRead(err error) (bool, error) {
	switch {
	case err == nil, apierrors.IsForbidden(err):
		return true, nil
	case apierrors.IsNotFound(err), meta.IsNoMatchError(err):
		return false, nil
	default:
		return false, err
	}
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

func statusID(obj *unstructured.Unstructured) string {
	id, _, _ := unstructured.NestedString(obj.Object, "status", "id")
	return id
}

func newMetadata(gvk schema.GroupVersionKind) *metav1.PartialObjectMetadata {
	obj := &metav1.PartialObjectMetadata{}
	obj.SetGroupVersionKind(gvk)
	return obj
}

func newUnstructured(gvk schema.GroupVersionKind) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(gvk)
	return obj
}
