package ngrok

import (
	"testing"

	"github.com/ngrok/ngrok-api-go/v9"
	"github.com/stretchr/testify/assert"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
)

func TestBuildResolvesToRequest(t *testing.T) {
	tests := []struct {
		name     string
		input    []ngrokv1.DomainResolvesToEntry
		expected []ngrok.ReservedDomainResolvesToEntry
	}{
		{
			name:     "nil input",
			input:    nil,
			expected: nil,
		},
		{
			name:     "empty slice",
			input:    []ngrokv1.DomainResolvesToEntry{},
			expected: nil,
		},
		{
			name:     "single entry",
			input:    []ngrokv1.DomainResolvesToEntry{{Value: "us"}},
			expected: []ngrok.ReservedDomainResolvesToEntry{{Value: "us"}},
		},
		{
			name:     "multiple entries",
			input:    []ngrokv1.DomainResolvesToEntry{{Value: "us"}, {Value: "eu"}},
			expected: []ngrok.ReservedDomainResolvesToEntry{{Value: "us"}, {Value: "eu"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := buildResolvesToRequest(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestBuildResolvesToStatus(t *testing.T) {
	tests := []struct {
		name     string
		input    []ngrok.ReservedDomainResolvesToEntry
		expected []ngrokv1.DomainResolvesToEntry
	}{
		{
			name:     "nil input",
			input:    nil,
			expected: nil,
		},
		{
			name:     "empty slice",
			input:    []ngrok.ReservedDomainResolvesToEntry{},
			expected: nil,
		},
		{
			name:     "single entry",
			input:    []ngrok.ReservedDomainResolvesToEntry{{Value: "us"}},
			expected: []ngrokv1.DomainResolvesToEntry{{Value: "us"}},
		},
		{
			name:     "multiple entries",
			input:    []ngrok.ReservedDomainResolvesToEntry{{Value: "us"}, {Value: "eu"}},
			expected: []ngrokv1.DomainResolvesToEntry{{Value: "us"}, {Value: "eu"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := buildResolvesToStatus(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}
