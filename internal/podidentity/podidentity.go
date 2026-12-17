// Package podidentity finds the Pod behind a connection's source IP, so a
// forwarder can tell ngrok which Pod made the call.
package podidentity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	parser "github.com/ngrok/ngrok-operator/internal/annotations/parser"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// IPIndex is the Pod field index that Lookup reads. It is not "status.podIP"
// because it leaves some Pods out.
const IPIndex = "podidentity.callerIP"

// Identity is the calling Pod as ngrok sees it. The zero value means no
// Pod matched.
type Identity struct {
	UID         string
	Name        string
	Namespace   string
	Annotations map[string]string
}

// RegisterIndex adds the Pod IP index that Lookup needs. The cache must hold
// Pods in every namespace a caller can run in.
func RegisterIndex(ctx context.Context, indexer client.FieldIndexer) error {
	if err := indexer.IndexField(ctx, &corev1.Pod{}, IPIndex, podIP); err != nil {
		return fmt.Errorf("unable to create pod IP index: %w", err)
	}
	return nil
}

// podIP leaves out Pods whose IP does not name one caller. A host-network Pod
// shares the node's IP with the node and every other host-network Pod on it.
// A finished Pod keeps its IP after a new Pod reuses it.
func podIP(obj client.Object) []string {
	pod := obj.(*corev1.Pod)
	if pod.Status.PodIP == "" || pod.Spec.HostNetwork {
		return nil
	}
	if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
		return nil
	}
	return []string{pod.Status.PodIP}
}

// Lookup returns the identity of the Pod with IP ip and how many Pods have
// that IP. Unless exactly one Pod matches, it returns the zero Identity: a
// wrong identity could pass a policy that no identity fails.
func Lookup(ctx context.Context, r client.Reader, ip string) (Identity, int, error) {
	var pods corev1.PodList
	if err := r.List(ctx, &pods, client.MatchingFields{IPIndex: ip}); err != nil {
		return Identity{}, 0, err
	}
	if len(pods.Items) != 1 {
		return Identity{}, len(pods.Items), nil
	}
	return FromPod(&pods.Items[0]), 1, nil
}

// FromPod builds pod's identity. It keeps only ngrok annotations, so other
// annotations on the Pod are never sent to ngrok.
func FromPod(pod *corev1.Pod) Identity {
	return Identity{
		UID:         string(pod.UID),
		Name:        pod.Name,
		Namespace:   pod.Namespace,
		Annotations: ngrokAnnotations(pod),
	}
}

func ngrokAnnotations(pod *corev1.Pod) map[string]string {
	anns := make(map[string]string)
	for key, value := range pod.Annotations {
		// LEGACY-PREFIX-MIGRATION (read-side cleanup): drop the legacy prefix match
		if strings.HasPrefix(key, parser.CanonicalAnnotationsPrefix+"/") ||
			strings.HasPrefix(key, "k8s.ngrok.com/") {
			anns[key] = value
		}
	}
	return anns
}

// Trim is a cache transform that keeps only the Pod fields the IP index and
// FromPod read. The cache holds every Pod in the cluster, so dropping specs,
// managed fields, and other annotations keeps it small.
func Trim(obj any) (any, error) {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return obj, nil
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            pod.Name,
			Namespace:       pod.Namespace,
			UID:             pod.UID,
			ResourceVersion: pod.ResourceVersion,
			Annotations:     ngrokAnnotations(pod),
		},
		Spec:   corev1.PodSpec{HostNetwork: pod.Spec.HostNetwork},
		Status: corev1.PodStatus{PodIP: pod.Status.PodIP, Phase: pod.Status.Phase},
	}, nil
}

// Metadata gives id as the private dial metadata keys that ngrok reserves
// for a pod identity. It always sets every key: the zero Identity sends empty
// values, which tell ngrok that no Pod matched.
func (id Identity) Metadata() map[string]string {
	anns := id.Annotations
	if anns == nil {
		anns = map[string]string{}
	}
	// A map[string]string always marshals.
	annsJSON, _ := json.Marshal(anns)
	return map[string]string{
		"ngrok.k8s.pod.uid":         id.UID,
		"ngrok.k8s.pod.name":        id.Name,
		"ngrok.k8s.pod.namespace":   id.Namespace,
		"ngrok.k8s.pod.annotations": string(annsJSON),
	}
}
