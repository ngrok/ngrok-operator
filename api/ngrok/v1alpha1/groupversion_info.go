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

// Package v1alpha1 contains API Schema definitions for the ngrok v1alpha1 API group
// +kubebuilder:object:generate=true
// +groupName=ngrok.k8s.ngrok.com
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var (
	// GroupVersion is group version used to register these objects
	GroupVersion = schema.GroupVersion{Group: "ngrok.k8s.ngrok.com", Version: "v1alpha1"}

	// SchemeBuilder is used to add go types to the GroupVersionKind scheme
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)

	// AddToScheme adds the types in this group-version to the given scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

func addKnownTypes(s *runtime.Scheme) error {
	s.AddKnownTypes(GroupVersion,
		&AgentEndpoint{},
		&AgentEndpointList{},
		// LEGACY-cloudendpoint-kind: BEGIN — drop the two CloudEndpoint entries in 1.1.
		&CloudEndpoint{},
		&CloudEndpointList{},
		// LEGACY-cloudendpoint-kind: END
		// LEGACY-kubernetesoperator-kind: BEGIN — drop the two KubernetesOperator
		// registrations at cleanup; the canonical replacement lives in
		// api/ngrok/v1.
		&KubernetesOperator{},
		&KubernetesOperatorList{},
		// LEGACY-kubernetesoperator-kind: END
		// LEGACY-trafficpolicy-kind: BEGIN — drop the two NgrokTrafficPolicy
		// registrations at cleanup; the canonical replacement lives in
		// api/ngrok/v1.
		&NgrokTrafficPolicy{},
		&NgrokTrafficPolicyList{},
		// LEGACY-trafficpolicy-kind: END
	)
	metav1.AddToGroupVersion(s, GroupVersion)
	return nil
}
