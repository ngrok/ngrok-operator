/*
MIT License

Copyright (c) 2024 ngrok, Inc.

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
	"encoding/json"
	"errors"
	"fmt"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/go-logr/logr"
	"github.com/ngrok/ngrok-api-go/v9"
	commonv1alpha1 "github.com/ngrok/ngrok-operator/api/common/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller"
	"github.com/ngrok/ngrok-operator/internal/drain"
	"github.com/ngrok/ngrok-operator/internal/ngrokapi"
)

var featureMap = map[string]string{
	ngrokv1.KubernetesOperatorFeatureIngress: "ingress",
	ngrokv1.KubernetesOperatorFeatureGateway: "gateway",
}

// KubernetesOperatorReconciler reconciles a KubernetesOperator object
type KubernetesOperatorReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	controller *controller.BaseController[*ngrokv1.KubernetesOperator]

	Log            logr.Logger
	Recorder       events.EventRecorder
	NgrokClientset ngrokapi.Clientset

	// K8sOpNamespace where the ngrok-operator is managing its resources
	K8sOpNamespace string

	// K8sOpName is the name of the KubernetesOperator CR this controller manages.
	// The controller will only reconcile the KubernetesOperator CR with this name.
	K8sOpName string

	// DrainOrchestrator manages the complete drain workflow. It provides:
	// - State() for read-only drain checking (passed to other controllers)
	// - HandleDrain() for executing the drain workflow
	DrainOrchestrator *drain.Orchestrator

	// ComputeMetadata contains the nested Ship settings. The v1 CRD only accepts string values.
	ComputeMetadata json.RawMessage
	// Decommission the runner only after a successful drain.
	DecommissionComputeRunner func(ctx context.Context, kubernetesOperatorID string) error
}

// SetupWithManager sets up the controller with the Manager.
func (r *KubernetesOperatorReconciler) SetupWithManager(mgr ctrl.Manager) error {

	if r.NgrokClientset == nil {
		return errors.New("NgrokClientset is required")
	}

	r.controller = &controller.BaseController[*ngrokv1.KubernetesOperator]{
		Kube:     r.Client,
		Log:      r.Log,
		Recorder: r.Recorder,

		Namespace: &r.K8sOpNamespace,

		StatusID: func(obj *ngrokv1.KubernetesOperator) string { return obj.Status.ID },
		Create:   r.create,
		Update:   r.update,
		Delete:   r.delete,
	}

	// Only reconcile the specific KubernetesOperator CR for this operator instance.
	// This prevents operator-b from reconciling operator-a's KO during multi-operator deployments.
	ownKOPredicate := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		return obj.GetNamespace() == r.K8sOpNamespace && obj.GetName() == r.K8sOpName
	})

	return ctrl.NewControllerManagedBy(mgr).
		For(&ngrokv1.KubernetesOperator{}).
		WithEventFilter(
			predicate.And(
				ownKOPredicate,
				kubernetesOperatorReconcilePredicate(),
			),
		).
		Complete(r)
}

func kubernetesOperatorReconcilePredicate() predicate.Predicate {
	return predicate.Or(
		predicate.AnnotationChangedPredicate{},
		predicate.GenerationChangedPredicate{},
		predicate.NewPredicateFuncs(func(obj client.Object) bool {
			return !obj.GetDeletionTimestamp().IsZero()
		}),
	)
}

// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.18.4/pkg/reconcile
func (r *KubernetesOperatorReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	res, err := r.controller.Reconcile(ctx, req, new(ngrokv1.KubernetesOperator))
	if err != nil || res.RequeueAfter > 0 {
		return res, err
	}

	ko := new(ngrokv1.KubernetesOperator)
	if err := r.Client.Get(ctx, req.NamespacedName, ko); err != nil {
		return res, client.IgnoreNotFound(err)
	}

	return res, nil
}

func (r *KubernetesOperatorReconciler) create(ctx context.Context, ko *ngrokv1.KubernetesOperator) (err error) {
	var k8sOp *ngrok.KubernetesOperator
	k8sOp, err = r.findExisting(ctx, ko)
	if err != nil {
		return r.updateStatus(ctx, ko, nil, err)
	}

	// Already exists, so update the status to match the existing KubernetesOperator
	// and make sure it is up to date
	if k8sOp != nil {
		return r._update(ctx, ko, k8sOp)
	}

	// In our spec, this is possibly nil, so we need to guard against it.
	deployment := ngrok.KubernetesOperatorDeployment{}
	if ko.Spec.Deployment != nil {
		deployment.Name = ko.Spec.Deployment.Name
		deployment.Namespace = ko.Spec.Deployment.Namespace
		deployment.Version = ko.Spec.Deployment.Version
	}

	// Not found, so we'll create the KubernetesOperator
	createParams := &ngrok.KubernetesOperatorCreate{
		Metadata:        r.tryMergeMetadata(ctx, ko),
		Description:     ko.Spec.Description,
		EnabledFeatures: calculateFeaturesEnabled(ko),
		Region:          ko.Spec.Region,
		Deployment:      deployment,
	}

	// Create the KubernetesOperator in the ngrok API
	k8sOp, err = r.NgrokClientset.KubernetesOperators().Create(ctx, createParams)
	return r.updateStatus(ctx, ko, k8sOp, err)
}

func (r *KubernetesOperatorReconciler) update(ctx context.Context, ko *ngrokv1.KubernetesOperator) error {
	log := ctrl.LoggerFrom(ctx).WithValues("id", ko.Status.ID)

	log.V(3).Info("fetching KubernetesOperator from ngrok API")
	ngrokKo, err := r.NgrokClientset.KubernetesOperators().Get(ctx, ko.Status.ID)
	if err != nil {
		return r.updateStatus(ctx, ko, nil, err)
	}

	return r._update(ctx, ko, ngrokKo)
}

func (r *KubernetesOperatorReconciler) delete(ctx context.Context, ko *ngrokv1.KubernetesOperator) error {
	log := ctrl.LoggerFrom(ctx)

	// Step 1: Initiate drain if it is neither in progress nor already complete.
	if !meta.IsStatusConditionTrue(ko.Status.Conditions, ngrokv1.KubernetesOperatorConditionDraining) &&
		!ko.IsDrainComplete() {
		log.Info("KubernetesOperator deletion detected, initiating drain")
		setKubernetesOperatorDrainingCondition(ko, true, ngrokv1.KubernetesOperatorReasonDrainInProgress, "Drain initiated")
		setKubernetesOperatorReadyCondition(ko, false, ngrokv1.KubernetesOperatorReasonDraining, "KubernetesOperator is being deleted")
		ko.SetObservedGeneration(ko.Generation)
		if err := r.Client.Status().Update(ctx, ko); err != nil {
			return err
		}
	}

	// Step 2: Run drain workflow (if not already completed)
	if !ko.IsDrainComplete() {
		outcome, err := r.DrainOrchestrator.HandleDrain(ctx, ko)
		if err != nil {
			return err
		}

		switch outcome {
		case drain.OutcomeRetry:
			return errors.New("drain in progress, will retry")
		case drain.OutcomeFailed:
			return errors.New("drain failed, will retry")
		case drain.OutcomeComplete:
			// Continue to ngrok API deletion
		}
	}

	// Step 3: Drain complete - decommission the compute runner (if this
	// operator is one) and delete from ngrok API. Decommission tells ship the
	// runner's workloads are gone and unassigns its replicas, which is only
	// correct here — on permanent removal after a completed drain — never on
	// ordinary pod restarts, where the workloads keep running.
	if r.DecommissionComputeRunner != nil && ko.Status.ID != "" {
		log.Info("Decommissioning compute runner", "kubernetes_operator_id", ko.Status.ID)
		if err := r.DecommissionComputeRunner(ctx, ko.Status.ID); err != nil {
			return fmt.Errorf("decommissioning compute runner: %w", err)
		}
	}

	// Drain complete - delete from ngrok API
	log.Info("Drain complete, deleting KubernetesOperator from ngrok API")
	if ko.Status.ID != "" {
		err := r.NgrokClientset.KubernetesOperators().Delete(ctx, ko.Status.ID)
		if err != nil && !ngrok.IsNotFound(err) {
			return err
		}
	}
	ko.Status.ID = ""
	ko.Status.URI = ""
	setKubernetesOperatorRegisteredCondition(ko, false, ngrokv1.KubernetesOperatorReasonDeregistered, "Deregistered from the ngrok API")
	ko.SetObservedGeneration(ko.Generation)
	if err := r.Client.Status().Update(ctx, ko); err != nil {
		return err
	}

	// BaseController will now remove the finalizer
	return nil
}

// updateStatus fills in the status fields of the KubernetesOperator CRD based on the current state of the ngrok API and updates the status in k8s
func (r *KubernetesOperatorReconciler) updateStatus(ctx context.Context, ko *ngrokv1.KubernetesOperator, ngrokKo *ngrok.KubernetesOperator, err error) error {
	existsInNgrokAPI := ngrokKo != nil && ngrokKo.ID != ""

	if existsInNgrokAPI {
		ko.Status.ID = ngrokKo.ID
		ko.Status.URI = ngrokKo.URI
		ko.Status.EnabledFeatures = ngrokKo.EnabledFeatures
	}

	errReason := ngrokv1.KubernetesOperatorReasonRegistrationFailed
	errMessage := ""
	if err != nil {
		errMessage = err.Error()

		if ngrokErr, ok := errors.AsType[*ngrok.Error](err); ok {
			if ngrokErr.Msg != "" {
				errMessage = ngrokErr.Msg
			}
			if ngrokErr.ErrorCode != "" {
				errMessage = fmt.Sprintf("%s: %s", ngrokErr.ErrorCode, errMessage)
			}
		}

		// Special case for NotFound errors, we'll clear the ID and URI so we can re-queue the reconciliation
		if ngrok.IsNotFound(err) {
			ko.Status.ID = ""
			ko.Status.URI = ""
		}
	}

	registered := existsInNgrokAPI
	registeredReason := ngrokv1.KubernetesOperatorReasonPending
	registeredMessage := "Waiting to be registered with the ngrok API"
	ready := existsInNgrokAPI
	readyReason := registeredReason
	readyMessage := registeredMessage

	if existsInNgrokAPI {
		registeredReason = ngrokv1.KubernetesOperatorReasonRegistered
		registeredMessage = "Registered with the ngrok API"
		readyReason = ngrokv1.KubernetesOperatorReasonRegistered
		readyMessage = "KubernetesOperator is registered and ready"
	}
	if err != nil {
		if !existsInNgrokAPI {
			registeredReason = errReason
			registeredMessage = errMessage
		}
		ready = false
		readyReason = errReason
		readyMessage = errMessage
		if existsInNgrokAPI {
			readyReason = ngrokv1.KubernetesOperatorReasonConfigurationFailed
		}
	}

	// Registered describes remote existence; Ready also accounts for local
	// configuration failures after registration.
	setKubernetesOperatorRegisteredCondition(ko, registered, registeredReason, registeredMessage)
	setKubernetesOperatorReadyCondition(ko, ready, readyReason, readyMessage)

	return r.controller.ReconcileStatus(ctx, ko, err)
}

func (r *KubernetesOperatorReconciler) _update(ctx context.Context, ko *ngrokv1.KubernetesOperator, ngrokKo *ngrok.KubernetesOperator) (err error) {
	log := ctrl.LoggerFrom(ctx)

	// In our spec, this is possibly nil, so we need to guard against it.
	var deployment *ngrok.KubernetesOperatorDeploymentUpdate
	if ko.Spec.Deployment != nil {
		deployment = &ngrok.KubernetesOperatorDeploymentUpdate{
			Name:    &ko.Spec.Deployment.Name,
			Version: &ko.Spec.Deployment.Version,
		}
	}

	// Update the KubernetesOperator in the ngrok API
	updateParams := &ngrok.KubernetesOperatorUpdate{
		ID:              ngrokKo.ID,
		Description:     new(ko.Spec.Description),
		Metadata:        new(r.tryMergeMetadata(ctx, ko)),
		EnabledFeatures: calculateFeaturesEnabled(ko),
		Region:          new(ko.Spec.Region),
		Deployment:      deployment,
	}

	log.V(1).Info("updating KubernetesOperator in ngrok API", "id", ngrokKo.ID)
	updatedNgrokKo, err := r.NgrokClientset.KubernetesOperators().Update(ctx, updateParams)
	if err != nil {
		log.Error(err, "failed to update KubernetesOperator in ngrok API")
		if ngrok.IsNotFound(err) {
			return r.updateStatus(ctx, ko, nil, err)
		}
		return r.updateStatus(ctx, ko, ngrokKo, err)
	}
	ngrokKo = updatedNgrokKo

	log.V(1).Info("successfully updated KubernetesOperator in ngrok API", "id", ngrokKo.ID)
	return r.updateStatus(ctx, ko, ngrokKo, nil)
}

// fuzzy match against the ngrok API to find an existing KubernetesOperator
func (r *KubernetesOperatorReconciler) findExisting(ctx context.Context, ko *ngrokv1.KubernetesOperator) (*ngrok.KubernetesOperator, error) {
	log := ctrl.LoggerFrom(ctx)

	namespaceUID, err := getNamespaceUID(ctx, r.Client, ko.GetNamespace())
	if err != nil {
		return nil, fmt.Errorf("getting namespace UID: %w", err)
	}

	iter := r.NgrokClientset.KubernetesOperators().List(&ngrok.Paging{})
	for iter.Next(ctx) {
		item := iter.Item()
		iterLogger := log.WithValues(
			"id", item.ID,
			"deployment", item.Deployment.Name,
			"namespace", item.Deployment.Namespace,
			"metadata", item.Metadata,
		)

		iterLogger.V(5).Info("checking if KubernetesOperator matches")

		if ko.Spec.Deployment == nil || item.Deployment.Name != ko.Spec.Deployment.Name {
			continue
		}
		if item.Deployment.Namespace != ko.GetNamespace() {
			continue
		}

		// In case the KubernetesOperator already exists in the ngrok API, check if it's the namespace
		// UID is the same as the one we are trying to create. If it is, use the existing one since we
		// get conflicts if we try to create a new one.
		metadata := item.Metadata
		if metadata != "" {
			uid, err := extractNamespaceUIDFromMetadata(metadata)
			// In case the metadata is not a JSON object or we can't extract it,
			// we'll ignore it and continue our search
			if err != nil || uid == "" {
				continue
			}
			if uid != namespaceUID {
				continue
			}
		}

		iterLogger.V(3).Info("found matching KubernetesOperator")
		return item, nil
	}

	return nil, iter.Err()
}

func calculateFeaturesEnabled(ko *ngrokv1.KubernetesOperator) []string {
	var features []string

	for _, f := range ko.Spec.EnabledFeatures {
		if v, ok := featureMap[f]; ok {
			features = append(features, v)
		}
	}
	return features
}

// Try merging the user-provided metadata in the KubernetesOperator spec with the namespace UID.
// This is done to see if we can adopt an existing KubernetesOperator in the ngrok API going forward.
// If there are any errors, the original metadata is returned.
func (r *KubernetesOperatorReconciler) tryMergeMetadata(ctx context.Context, ko *ngrokv1.KubernetesOperator) string {
	apiMetadata := commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(ko.Spec.Metadata))
	if json.Valid(r.ComputeMetadata) {
		metadata := make(map[string]any, len(ko.Spec.Metadata)+1)
		for k, v := range ko.Spec.Metadata {
			metadata[k] = v
		}
		metadata["compute"] = r.ComputeMetadata
		if data, err := json.Marshal(metadata); err == nil {
			apiMetadata = string(data)
		}
	}
	namespaceUID, err := getNamespaceUID(ctx, r.Client, ko.GetNamespace())
	if err != nil {
		return apiMetadata
	}

	metadata, err := mergeMetadata(apiMetadata, namespaceUID)
	if err != nil {
		return apiMetadata
	}

	return metadata
}

const UIDNamespaceMetadataKey = "namespace.uid"

// mergeMetadata merges the UID of the namespace of the kubernetes operator with the metadata
// provided by the user.
func mergeMetadata(metadata string, namespaceUID string) (string, error) {
	m := map[string]any{}
	if err := json.Unmarshal([]byte(metadata), &m); err != nil {
		return "", err
	}
	m[UIDNamespaceMetadataKey] = namespaceUID
	metadataBytes, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(metadataBytes), nil
}

func extractNamespaceUIDFromMetadata(metadata string) (string, error) {
	m := map[string]any{}
	if err := json.Unmarshal([]byte(metadata), &m); err != nil {
		return "", err
	}
	uid, ok := m[UIDNamespaceMetadataKey].(string)
	if !ok {
		return "", nil
	}
	return uid, nil
}

func getNamespaceUID(ctx context.Context, r client.Reader, namespace string) (string, error) {
	ns := &v1.Namespace{}
	err := r.Get(ctx, client.ObjectKey{Name: namespace}, ns)
	if err != nil {
		return "", err
	}
	return string(ns.UID), nil
}
