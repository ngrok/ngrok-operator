package util

import (
	"testing"

	"github.com/ngrok/ngrok-operator/internal/errors"
	"github.com/stretchr/testify/assert"
)

func TestMerge(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name                        string
		addedTrafficPolicy          trafficPolicyImpl
		expectedMergedTrafficPolicy trafficPolicyImpl
	}{
		{
			name: "added traffic policy, existing and new phases",
			addedTrafficPolicy: trafficPolicyImpl{
				trafficPolicy: map[string][]RawRule{
					PhaseOnHttpRequest: {
						[]byte(`b`),
					},
					PhaseOnHttpResponse: {
						[]byte(`c`),
					},
				}},
			expectedMergedTrafficPolicy: trafficPolicyImpl{
				trafficPolicy: map[string][]RawRule{
					PhaseOnHttpRequest: {
						[]byte(`a`),
						[]byte(`b`),
					},
					PhaseOnHttpResponse: {
						[]byte(`c`),
					},
				}},
		},
		{
			name: "empty added map",
			addedTrafficPolicy: trafficPolicyImpl{
				trafficPolicy: map[string][]RawRule{},
			},
			expectedMergedTrafficPolicy: *newBaseTrafficPolicy(t),
		},
		{
			name:                        "nil added map",
			addedTrafficPolicy:          trafficPolicyImpl{},
			expectedMergedTrafficPolicy: *newBaseTrafficPolicy(t),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			baseTrafficPolicy := newBaseTrafficPolicy(t)

			baseTrafficPolicy.Merge(&tc.addedTrafficPolicy)

			assert.Equal(t, tc.expectedMergedTrafficPolicy, *baseTrafficPolicy)
		})
	}
}

func TestMergeEndpointRule(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name                        string
		addedRule                   EndpointRule
		addedPhase                  string
		expectedMergedTrafficPolicy trafficPolicyImpl
		expectedErr                 error
	}{
		{
			name: "rule added to existing phase",
			addedRule: EndpointRule{
				Name: "test-rule",
				Actions: []RawAction{
					[]byte(`{"c":"d"}`),
				},
			},
			addedPhase: PhaseOnHttpRequest,
			expectedMergedTrafficPolicy: trafficPolicyImpl{
				trafficPolicy: map[string][]RawRule{
					PhaseOnHttpRequest: {
						[]byte(`a`),
						[]byte(`{"name":"test-rule","actions":[{"c":"d"}]}`),
					},
				},
			},
		},
		{
			name: "rule added to new phase",
			addedRule: EndpointRule{
				Name: "test-rule",
				Actions: []RawAction{
					[]byte(`{"c":"d"}`),
				},
			},
			addedPhase: PhaseOnHttpResponse,
			expectedMergedTrafficPolicy: trafficPolicyImpl{
				trafficPolicy: map[string][]RawRule{
					PhaseOnHttpRequest: {
						[]byte(`a`),
					},
					PhaseOnHttpResponse: {
						[]byte(`{"name":"test-rule","actions":[{"c":"d"}]}`),
					},
				}},
		},
		{
			name: "malformed json",
			addedRule: EndpointRule{
				Name: "test-rule",
				Actions: []RawAction{
					[]byte(`invalid-json`),
				},
			},
			addedPhase: PhaseOnHttpRequest,
			// original traffic policy should be unaffected
			expectedMergedTrafficPolicy: *newBaseTrafficPolicy(t),
			expectedErr:                 errors.New("json: error calling MarshalJSON for type *jsontext.Value: invalid character 'i' looking for beginning of value"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			baseTrafficPolicy := newBaseTrafficPolicy(t)

			err := baseTrafficPolicy.MergeEndpointRule(tc.addedRule, tc.addedPhase)

			assert.Equal(t, tc.expectedMergedTrafficPolicy, *baseTrafficPolicy)
			if tc.expectedErr == nil {
				assert.NoError(t, err)
			} else {
				// Can't compare the exact error as we don't have access to json SyntaxError underlying `msg` field`
				assert.Equal(t, tc.expectedErr.Error(), err.Error())
			}
		})
	}
}

func TestMergeSinglePhase(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name                        string
		addedRules                  []RawRule
		addedPhase                  string
		expectedMergedTrafficPolicy map[string][]RawRule
	}{
		{
			name: "rules merged into existing phase",
			addedRules: []RawRule{
				[]byte(`b`),
				[]byte(`c`),
			},
			addedPhase: PhaseOnHttpRequest,
			expectedMergedTrafficPolicy: map[string][]RawRule{
				PhaseOnHttpRequest: {
					[]byte(`a`),
					[]byte(`b`),
					[]byte(`c`),
				},
			},
		},
		{
			name: "rules merged into non-existing phase",
			addedRules: []RawRule{
				[]byte(`b`),
				[]byte(`c`),
			},
			addedPhase: PhaseOnHttpResponse,
			expectedMergedTrafficPolicy: map[string][]RawRule{
				PhaseOnHttpRequest: {
					[]byte(`a`),
				},
				PhaseOnHttpResponse: {
					[]byte(`b`),
					[]byte(`c`),
				},
			},
		},
		{
			name:                        "empty added rules",
			addedRules:                  []RawRule{},
			addedPhase:                  PhaseOnHttpRequest,
			expectedMergedTrafficPolicy: newBaseTrafficPolicy(t).Deconstruct(),
		},
		{
			name:                        "nil added rules",
			addedRules:                  nil,
			addedPhase:                  PhaseOnHttpResponse,
			expectedMergedTrafficPolicy: newBaseTrafficPolicy(t).Deconstruct(),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			baseTrafficPolicy := newBaseTrafficPolicy(t).Deconstruct()

			mergeSinglePhase(baseTrafficPolicy, tc.addedRules, tc.addedPhase)

			assert.Equal(t, tc.expectedMergedTrafficPolicy, baseTrafficPolicy)
		})
	}
}

// newBaseTrafficPolicy gives a simple base that the "merge" functions can use for testing.
func newBaseTrafficPolicy(t *testing.T) *trafficPolicyImpl {
	t.Helper()

	return &trafficPolicyImpl{
		trafficPolicy: map[string][]RawRule{
			PhaseOnHttpRequest: {
				[]byte(`a`),
			},
		},
	}
}
