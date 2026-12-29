package ngrok

import (
	"context"
	"errors"
	"testing"

	"github.com/go-logr/logr"
	"github.com/ngrok/ngrok-api-go/v9"
	commonv1alpha1 "github.com/ngrok/ngrok-operator/api/common/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/compute"
	"github.com/ngrok/ngrok-operator/internal/controller"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

// TestCalculateFeaturesEnabled is a pure unit test for the calculateFeaturesEnabled function.
func TestCalculateFeaturesEnabled(t *testing.T) {
	tc := []struct {
		name     string
		in       *ngrokv1.KubernetesOperator
		expected []string
	}{
		{
			name: "no features enabled",
			in: &ngrokv1.KubernetesOperator{
				Spec: ngrokv1.KubernetesOperatorSpec{},
			},
			expected: nil,
		},
		{
			name: "all features enabled",
			in: &ngrokv1.KubernetesOperator{
				Spec: ngrokv1.KubernetesOperatorSpec{
					EnabledFeatures: []string{
						ngrokv1.KubernetesOperatorFeatureIngress,
						ngrokv1.KubernetesOperatorFeatureGateway,
					},
				},
			},
			expected: []string{"ingress", "gateway"},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.expected, calculateFeaturesEnabled(tt.in))
		})
	}
}

func TestUpdateStatus_Conditions(t *testing.T) {
	registeredKO := &ngrok.KubernetesOperator{
		ID:              "k8sop_123",
		URI:             "https://api.ngrok.com/kubernetes_operators/k8sop_123",
		EnabledFeatures: []string{"ingress", "gateway"},
	}

	tests := []struct {
		name            string
		ngrokKo         *ngrok.KubernetesOperator
		err             error
		wantRegistered  metav1.ConditionStatus
		wantRegReason   string
		wantReady       metav1.ConditionStatus
		wantReadyReason string
		wantMessage     string
	}{
		{
			name:            "registered",
			ngrokKo:         registeredKO,
			wantRegistered:  metav1.ConditionTrue,
			wantRegReason:   ngrokv1.KubernetesOperatorReasonRegistered,
			wantReady:       metav1.ConditionTrue,
			wantReadyReason: ngrokv1.KubernetesOperatorReasonRegistered,
		},
		{
			name:            "pending",
			wantRegistered:  metav1.ConditionFalse,
			wantRegReason:   ngrokv1.KubernetesOperatorReasonPending,
			wantReady:       metav1.ConditionFalse,
			wantReadyReason: ngrokv1.KubernetesOperatorReasonPending,
		},
		{
			name:            "ngrok api error uses stable failure reason",
			err:             &ngrok.Error{ErrorCode: "ERR_NGROK_123", Msg: "something broke"},
			wantRegistered:  metav1.ConditionFalse,
			wantRegReason:   ngrokv1.KubernetesOperatorReasonRegistrationFailed,
			wantReady:       metav1.ConditionFalse,
			wantReadyReason: ngrokv1.KubernetesOperatorReasonRegistrationFailed,
		},
		{
			name:            "ngrok api error with empty message preserves fallback",
			err:             &ngrok.Error{ErrorCode: "ERR_NGROK_123"},
			wantRegistered:  metav1.ConditionFalse,
			wantRegReason:   ngrokv1.KubernetesOperatorReasonRegistrationFailed,
			wantReady:       metav1.ConditionFalse,
			wantReadyReason: ngrokv1.KubernetesOperatorReasonRegistrationFailed,
			wantMessage:     "HTTP 0",
		},
		{
			name:            "generic error",
			err:             errors.New("boom"),
			wantRegistered:  metav1.ConditionFalse,
			wantRegReason:   ngrokv1.KubernetesOperatorReasonRegistrationFailed,
			wantReady:       metav1.ConditionFalse,
			wantReadyReason: ngrokv1.KubernetesOperatorReasonRegistrationFailed,
		},
		{
			name:            "registered but later step failed",
			ngrokKo:         registeredKO,
			err:             errors.New("failed to update KubernetesOperator"),
			wantRegistered:  metav1.ConditionTrue,
			wantRegReason:   ngrokv1.KubernetesOperatorReasonRegistered,
			wantReady:       metav1.ConditionFalse,
			wantReadyReason: ngrokv1.KubernetesOperatorReasonConfigurationFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			require.NoError(t, ngrokv1.AddToScheme(scheme))

			ko := &ngrokv1.KubernetesOperator{
				Name:       "ko",
				Namespace:  "test-ns",
				Generation: 2,
			}

			fakeClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(ko).
				WithStatusSubresource(ko).
				Build()

			reconciler := &KubernetesOperatorReconciler{
				Client: fakeClient,
				controller: &controller.BaseController[*ngrokv1.KubernetesOperator]{
					Kube:     fakeClient,
					Log:      logr.Discard(),
					Recorder: events.NewFakeRecorder(10),
				},
			}

			err := reconciler.updateStatus(context.Background(), ko, tt.ngrokKo, tt.err)
			assert.Equal(t, tt.err, err, "updateStatus passes the original error through")

			persisted := &ngrokv1.KubernetesOperator{}
			require.NoError(t, fakeClient.Get(context.Background(), client.ObjectKeyFromObject(ko), persisted))
			ko = persisted

			registered := meta.FindStatusCondition(ko.Status.Conditions, ngrokv1.KubernetesOperatorConditionRegistered)
			require.NotNil(t, registered)
			assert.Equal(t, tt.wantRegistered, registered.Status)
			assert.Equal(t, tt.wantRegReason, registered.Reason)
			assert.Equal(t, int64(2), registered.ObservedGeneration)

			ready := meta.FindStatusCondition(ko.Status.Conditions, ngrokv1.KubernetesOperatorConditionReady)
			require.NotNil(t, ready)
			assert.Equal(t, tt.wantReady, ready.Status)
			assert.Equal(t, tt.wantReadyReason, ready.Reason)
			assert.Equal(t, int64(2), ko.Status.ObservedGeneration)
			if ngrokErr, ok := tt.err.(*ngrok.Error); ok && ngrokErr.ErrorCode != "" {
				assert.Contains(t, ready.Message, ngrokErr.ErrorCode)
			}
			if tt.wantMessage != "" {
				assert.Contains(t, ready.Message, tt.wantMessage)
			}

			if tt.ngrokKo != nil {
				assert.Equal(t, tt.ngrokKo.ID, ko.Status.ID)
				assert.Equal(t, tt.ngrokKo.EnabledFeatures, ko.Status.EnabledFeatures)
			}
		})
	}
}

func TestKubernetesOperatorReconcilePredicate(t *testing.T) {
	now := metav1.Now()
	base := &ngrokv1.KubernetesOperator{
		Name:       "ko",
		Namespace:  "test-ns",
		Generation: 1,
	}

	tests := []struct {
		name string
		old  *ngrokv1.KubernetesOperator
		new  *ngrokv1.KubernetesOperator
		want bool
	}{
		{
			name: "deletion starts",
			old:  base.DeepCopy(),
			new: func() *ngrokv1.KubernetesOperator {
				obj := base.DeepCopy()
				obj.DeletionTimestamp = &now
				return obj
			}(),
			want: true,
		},
		{
			name: "status-only update",
			old:  base.DeepCopy(),
			new: func() *ngrokv1.KubernetesOperator {
				obj := base.DeepCopy()
				obj.Status.ID = "k8sop_123"
				return obj
			}(),
			want: false,
		},
		{
			name: "status-only update while deleting",
			old: func() *ngrokv1.KubernetesOperator {
				obj := base.DeepCopy()
				obj.DeletionTimestamp = &now
				return obj
			}(),
			new: func() *ngrokv1.KubernetesOperator {
				obj := base.DeepCopy()
				obj.DeletionTimestamp = &now
				obj.Status.ID = "k8sop_123"
				return obj
			}(),
			want: true,
		},
		{
			name: "generation changes",
			old:  base.DeepCopy(),
			new: func() *ngrokv1.KubernetesOperator {
				obj := base.DeepCopy()
				obj.Generation++
				return obj
			}(),
			want: true,
		},
		{
			name: "annotations change",
			old:  base.DeepCopy(),
			new: func() *ngrokv1.KubernetesOperator {
				obj := base.DeepCopy()
				obj.Annotations = map[string]string{"example": "changed"}
				return obj
			}(),
			want: true,
		},
	}

	p := kubernetesOperatorReconcilePredicate()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, p.Update(event.UpdateEvent{
				ObjectOld: tt.old,
				ObjectNew: tt.new,
			}))
		})
	}
}

func TestMergeMetadataAddsNamespaceUID(t *testing.T) {
	apiMetadata := commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(map[string]string{"owned-by": "ngrok-operator"}))
	merged, err := mergeMetadata(apiMetadata, "ns-uid")
	require.NoError(t, err)
	assert.JSONEq(t, `{"owned-by":"ngrok-operator","namespace.uid":"ns-uid"}`, merged)
}

func TestComputeRegistrationKeepsNestedMetadata(t *testing.T) {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "operator", UID: "ns-uid"}}
	r := KubernetesOperatorReconciler{
		Client:          fake.NewClientBuilder().WithObjects(ns).Build(),
		ComputeMetadata: compute.Config{Mode: compute.RemoteAccess, PoolJoinKey: "jk", ReplicaNamespace: "private", BaseURL: "https://compute.example"}.RegistrationMetadata(),
	}
	ko := &ngrokv1.KubernetesOperator{Namespace: ns.Name, Spec: ngrokv1.KubernetesOperatorSpec{Metadata: map[string]string{"owner": "test"}}}
	require.JSONEq(t, `{"owner":"test","namespace.uid":"ns-uid","compute":{"remoteAccess":{"enabled":true},"pool_join_key":"jk"}}`, r.tryMergeMetadata(t.Context(), ko))
}
