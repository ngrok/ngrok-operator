package legacy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDecide(t *testing.T) {
	t.Parallel()

	deleted := metav1.Now()
	tests := []struct {
		name       string
		finalizers []string
		deleting   bool
		want       action
	}{
		{name: "no finalizers", want: actionNone},
		{name: "foreign finalizer only", finalizers: []string{"example.com/keep"}, want: actionNone},
		{name: "ngrok.com key", finalizers: []string{ngrokFinalizer}, want: actionRelease},
		{name: "k8s.ngrok.com key", finalizers: []string{ngrokLegacyFinalizer}, want: actionRelease},
		{name: "both keys and a foreign one", finalizers: []string{"example.com/keep", ngrokFinalizer, ngrokLegacyFinalizer}, want: actionRelease},
		// The 1.0 migration assumption (decide.go): the v1 twin already holds
		// the ID, so a deleting object is released without waiting for it.
		{name: "deleting, ngrok key", finalizers: []string{ngrokFinalizer}, deleting: true, want: actionRelease},
		{name: "deleting, foreign finalizer only", finalizers: []string{"example.com/keep"}, deleting: true, want: actionNone},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			obj := &metav1.PartialObjectMetadata{}
			obj.SetFinalizers(tc.finalizers)
			if tc.deleting {
				obj.SetDeletionTimestamp(&deleted)
			}
			assert.Equal(t, tc.want, decide(obj))
		})
	}
}
