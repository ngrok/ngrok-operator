package util

import (
	"encoding/json"
)

type ActionType string

const (
	PhaseOnHttpRequest  = "on_http_request"
	PhaseOnHttpResponse = "on_http_response"
)

// These types are more generic than the API types, so generated policy can be merged with unstructured user-provided policy.

type Actions struct {
	EndpointActions []RawAction
}

type EndpointAction struct {
	Type   string    `json:"type"`
	Config RawConfig `json:"config"`
}

type EndpointRule struct {
	Name    string      `json:"name"`
	Actions []RawAction `json:"actions"`
}

// RawRule exists to make generic raw json/map manipulation more legible. It adds no additional functionality on top of RawMessage.
type RawRule = json.RawMessage

// RawAction exists to make generic raw json/map manipulation more legible. It adds no additional functionality on top of RawMessage.
type RawAction = json.RawMessage

// RawConfig exists to make generic raw json/map manipulation more legible. It adds no additional functionality on top of RawMessage.
type RawConfig = json.RawMessage

type TrafficPolicy interface {
	// Merge takes another instance of TrafficPolicy and merges them.
	Merge(TrafficPolicy)
	// MergeRawRule merges the rule into the list of existing rules in the specified phase.
	MergeEndpointRule(rule EndpointRule, phase string) error
	// Deconstruct must be implemented such that two differing underlying implementations can be represented as the same
	// format during merges.
	Deconstruct() map[string][]RawRule
	// ToAPIJson() returns a raw json version of the underlying traffic policy document to be sent to the backend API.
	ToAPIJson() (json.RawMessage, error)
}

func NewTrafficPolicy() TrafficPolicy {
	return &trafficPolicyImpl{
		trafficPolicy: map[string][]RawRule{},
	}
}

func NewTrafficPolicyFromJson(msg json.RawMessage) (TrafficPolicy, error) {
	// Round-trip through a generic map so rules come out with sorted keys,
	// keeping generated policy byte-stable no matter how the user ordered them.
	var generic map[string]any
	if err := json.Unmarshal(msg, &generic); err != nil {
		return nil, err
	}
	normalized, err := json.Marshal(generic)
	if err != nil {
		return nil, err
	}

	var trafficPolicy map[string][]RawRule
	if err := json.Unmarshal(normalized, &trafficPolicy); err != nil {
		return nil, err
	}

	return &trafficPolicyImpl{
		trafficPolicy: trafficPolicy,
	}, nil
}

type trafficPolicyImpl struct {
	trafficPolicy map[string][]RawRule
}

// MergeEndpointRule marshals the rule, then merges it into the correct phase within the traffic policy document.
func (t *trafficPolicyImpl) MergeEndpointRule(rule EndpointRule, phase string) error {
	rawRule, err := json.Marshal(&rule)
	if err != nil {
		return err
	}

	mergeSinglePhase(t.trafficPolicy, []RawRule{rawRule}, phase)

	return nil
}

func (t *trafficPolicyImpl) Deconstruct() map[string][]json.RawMessage {
	return t.trafficPolicy
}

// Merge merges addedTP traffic policy into that of the receivers traffic policy. If a phase from the incoming traffic policy
// already exists in the original, the associated rules are appended. If not, the phase is added to the original traffic
// policy.
func (t *trafficPolicyImpl) Merge(addedTP TrafficPolicy) {
	deconAddedTP := addedTP.Deconstruct()
	originalTP := t.trafficPolicy

	for phase, rules := range deconAddedTP {
		mergeSinglePhase(originalTP, rules, phase)
	}
}

// ToAPIJson creates a json blob that is compatible with the `traffic_policy` API.
func (t *trafficPolicyImpl) ToAPIJson() (json.RawMessage, error) {
	tp := t.trafficPolicy

	return json.Marshal(&tp)
}

// mergeEndpointRule adds the rules to the specified phase. If the phase isn't already present, it's added.
func mergeSinglePhase(originalTP map[string][]RawRule, addedRules []RawRule, phase string) {
	if len(addedRules) == 0 {
		return
	}

	if rules, ok := originalTP[phase]; ok {
		originalTP[phase] = append(rules, addedRules...)
		return
	}

	originalTP[phase] = addedRules
}
