package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ngrok/ngrok-operator/internal/errors"
)

func objWithAnnotations(anns map[string]string) client.Object {
	return &corev1.Pod{Annotations: anns}
}

func TestGetStringAnnotation(t *testing.T) {
	testCases := []struct {
		name        string
		annotations map[string]string
		want        string
		wantErr     func(error) bool
	}{
		{
			name:        "canonical key",
			annotations: map[string]string{"ngrok.com/url": "tcp://a"},
			want:        "tcp://a",
		},
		{
			name:        "legacy k8s.ngrok.com key is ignored",
			annotations: map[string]string{"k8s.ngrok.com/url": "tcp://b"},
			wantErr:     errors.IsMissingAnnotations,
		},
		{
			name: "empty canonical key with a legacy key is invalid",
			annotations: map[string]string{
				"ngrok.com/url":     "",
				"k8s.ngrok.com/url": "tcp://old",
			},
			wantErr: errors.IsInvalidContent,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GetStringAnnotation("url", objWithAnnotations(tc.annotations))
			if tc.wantErr != nil {
				assert.Error(t, err)
				assert.True(t, tc.wantErr(err))
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestGetBoolAnnotationIgnoresLegacyKey(t *testing.T) {
	_, err := GetBoolAnnotation("pooling-enabled", objWithAnnotations(
		map[string]string{"k8s.ngrok.com/pooling-enabled": "true"},
	))
	assert.True(t, errors.IsMissingAnnotations(err))
}
