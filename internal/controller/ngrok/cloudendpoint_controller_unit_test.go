package ngrok

import (
	"encoding/json"
	"testing"

	"github.com/ngrok/ngrok-api-go/v9"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/stretchr/testify/assert"
)

func TestEndpointNeedsUpdate(t *testing.T) {
	baseEndpoint := func() *ngrok.Endpoint {
		return &ngrok.Endpoint{
			URL:            "https://example.ngrok.app",
			Description:    "Created by the ngrok-operator",
			Metadata:       `{"owned-by":"ngrok-operator"}`,
			TrafficPolicy:  `{"on_http_request":[]}`,
			Bindings:       []string{"public"},
			PoolingEnabled: false,
		}
	}

	baseSpec := func() ngrokv1.CloudEndpointSpec {
		return ngrokv1.CloudEndpointSpec{
			URL:            "https://example.ngrok.app",
			Description:    "Created by the ngrok-operator",
			Metadata:       map[string]string{"owned-by": "ngrok-operator"},
			Bindings:       []string{"public"},
			PoolingEnabled: new(false),
		}
	}

	basePolicy := `{"on_http_request":[]}`

	tests := []struct {
		name     string
		endpoint *ngrok.Endpoint
		spec     ngrokv1.CloudEndpointSpec
		policy   string
		want     bool
	}{
		{
			name:     "no update needed when everything matches",
			endpoint: baseEndpoint(),
			spec:     baseSpec(),
			policy:   basePolicy,
			want:     false,
		},
		{
			name:     "update needed when URL changes",
			endpoint: baseEndpoint(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.URL = "https://other.ngrok.app"
				return s
			}(),
			policy: basePolicy,
			want:   true,
		},
		{
			name:     "update needed when description changes",
			endpoint: baseEndpoint(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.Description = "new description"
				return s
			}(),
			policy: basePolicy,
			want:   true,
		},
		{
			name:     "update needed when metadata changes",
			endpoint: baseEndpoint(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.Metadata = map[string]string{"owned-by": "someone-else"}
				return s
			}(),
			policy: basePolicy,
			want:   true,
		},
		{
			name: "metadata key order does not matter",
			endpoint: func() *ngrok.Endpoint {
				e := baseEndpoint()
				e.Metadata = `{"b":"2","a":"1"}`
				return e
			}(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.Metadata = map[string]string{"a": "1", "b": "2"}
				return s
			}(),
			policy: basePolicy,
			want:   false,
		},
		{
			name:     "update needed when traffic policy changes",
			endpoint: baseEndpoint(),
			spec:     baseSpec(),
			policy:   `{"on_http_request":[{"actions":[]}]}`,
			want:     true,
		},
		{
			name:     "update needed when bindings change",
			endpoint: baseEndpoint(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.Bindings = []string{"internal"}
				return s
			}(),
			policy: basePolicy,
			want:   true,
		},
		{
			name:     "update needed when pooling enabled changes",
			endpoint: baseEndpoint(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.PoolingEnabled = new(true)
				return s
			}(),
			policy: basePolicy,
			want:   true,
		},
		{
			name:     "nil pooling enabled in spec skips comparison",
			endpoint: baseEndpoint(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.PoolingEnabled = nil
				return s
			}(),
			policy: basePolicy,
			want:   false,
		},
		{
			name: "nil and empty bindings are equal",
			endpoint: func() *ngrok.Endpoint {
				e := baseEndpoint()
				e.Bindings = nil
				return e
			}(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.Bindings = nil
				return s
			}(),
			policy: basePolicy,
			want:   false,
		},
		{
			name: "empty slice and nil bindings are equal",
			endpoint: func() *ngrok.Endpoint {
				e := baseEndpoint()
				e.Bindings = []string{}
				return e
			}(),
			spec: func() ngrokv1.CloudEndpointSpec {
				s := baseSpec()
				s.Bindings = nil
				return s
			}(),
			policy: basePolicy,
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := endpointNeedsUpdate(tt.endpoint, tt.spec, tt.policy)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestIndexCloudEndpointTrafficPolicyRefs covers indexCloudEndpointTrafficPolicyRefs:
// only a canonical targetRef produces an index entry, since that's the only
// shape with an external ref to watch.
func TestIndexCloudEndpointTrafficPolicyRefs(t *testing.T) {
	tests := []struct {
		name string
		clep *ngrokv1.CloudEndpoint
		want []string
	}{
		{
			name: "non-CloudEndpoint object returns nil",
			clep: nil,
			want: nil,
		},
		{
			name: "no policy configured returns nil",
			clep: &ngrokv1.CloudEndpoint{
				Namespace: "ns",
			},
			want: nil,
		},
		{
			name: "canonical targetRef indexes namespace/name in the endpoint's namespace",
			clep: &ngrokv1.CloudEndpoint{
				Namespace: "ns",
				Spec: ngrokv1.CloudEndpointSpec{
					TrafficPolicy: &ngrokv1.TrafficPolicyCfg{
						Reference: &ngrokv1.K8sObjectRef{Name: "policy"},
					},
				},
			},
			want: []string{"ns/policy"},
		},
		{
			name: "canonical inline returns nil (no external ref to watch)",
			clep: &ngrokv1.CloudEndpoint{
				Namespace: "ns",
				Spec: ngrokv1.CloudEndpointSpec{
					TrafficPolicy: &ngrokv1.TrafficPolicyCfg{
						Inline: json.RawMessage(`{"on_http_request":[]}`),
					},
				},
			},
			want: nil,
		},
		{
			name: "empty trafficPolicy{} returns nil",
			clep: &ngrokv1.CloudEndpoint{
				Namespace: "ns",
				Spec: ngrokv1.CloudEndpointSpec{
					TrafficPolicy: &ngrokv1.TrafficPolicyCfg{},
				},
			},
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.clep == nil {
				assert.Nil(t, indexCloudEndpointTrafficPolicyRefs(&ngrokv1.TrafficPolicy{}))
				return
			}
			got := indexCloudEndpointTrafficPolicyRefs(tt.clep)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMetadataEqual(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"both empty", "", "", true},
		{"identical objects", `{"a":"1"}`, `{"a":"1"}`, true},
		{"reordered keys", `{"a":"1","b":"2"}`, `{"b":"2","a":"1"}`, true},
		{"whitespace differs", `{"a":"1"}`, `{ "a": "1" }`, true},
		{"different value", `{"a":"1"}`, `{"a":"2"}`, false},
		{"extra key", `{"a":"1"}`, `{"a":"1","b":"2"}`, false},
		{"empty vs object", "", `{"a":"1"}`, false},
		{"identical free text", "free text", "free text", true},
		{"different free text", "free text", "other text", false},
		{"free text vs object", "free text", `{"a":"1"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, metadataEqual(tt.a, tt.b))
			assert.Equal(t, tt.want, metadataEqual(tt.b, tt.a))
		})
	}
}
