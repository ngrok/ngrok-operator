package common

import (
	"bytes"
	"encoding/json"
)

// The ngrok "metadata" field on a CRD (Domain, IPPolicy, CloudEndpoint,
// AgentEndpoint, KubernetesOperator) is a raw JSON value. Canonically it is an
// object of string key/value pairs; the operator serializes it to the string
// the ngrok API expects via MetadataAPIString. The CRD field is a bare
// json.RawMessage with schemaless/preserve-unknown-fields markers, so
// encoding/json and controller-gen handle (un)marshaling and deepcopy — no
// wrapper type is needed.

// MetadataAPIString converts a raw CRD metadata value into the string the ngrok
// API expects:
//
//   - object form -> compact JSON object with sorted keys (stable, no spurious
//     diffs against the API's stored value)
//   - unset/null / non-flat object -> "" / raw JSON verbatim respectively
func MetadataAPIString(raw json.RawMessage) string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return ""
	}

	// Canonical object form: re-marshal so the output is key-sorted and stable.
	// Decode values as raw messages (not map[string]string) so we only rewrite a
	// genuinely flat string→string map — json.Unmarshal into map[string]string
	// would coerce a null value to "", silently changing it.
	var mm map[string]json.RawMessage
	if err := json.Unmarshal(t, &mm); err == nil && allStringValues(mm) {
		// json.Marshal sorts map keys and emits each raw value verbatim.
		if out, err := json.Marshal(mm); err == nil {
			return string(out)
		}
	}
	// Not a flat string map (nested/null/non-string values): pass the raw JSON
	// through verbatim rather than rewriting or failing the reconcile.
	return string(t)
}

// allStringValues reports whether every value in the decoded object is a JSON
// string (not null, number, bool, array, or object).
func allStringValues(m map[string]json.RawMessage) bool {
	for _, v := range m {
		t := bytes.TrimSpace(v)
		if len(t) == 0 || t[0] != '"' {
			return false
		}
	}
	return true
}

// MetadataToMap parses a raw CRD metadata value into a map[string]string:
//
//   - object form -> the decoded key/value pairs
//   - unset/null / anything that doesn't decode into a flat string map -> nil
func MetadataToMap(raw json.RawMessage) map[string]string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return nil
	}

	// Decode values as raw messages first, as MetadataAPIString does:
	// json.Unmarshal into map[string]string would coerce a null value to "",
	// silently changing the metadata.
	var raws map[string]json.RawMessage
	if err := json.Unmarshal(t, &raws); err != nil || !allStringValues(raws) {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(t, &m); err != nil {
		return nil
	}
	return m
}

// MetadataFromMap builds a canonical (object-form) metadata value. json.Marshal
// emits map keys in sorted order, so the encoding is stable. An empty map
// returns nil so the field is omitted and the CRD default applies.
func MetadataFromMap(m map[string]string) json.RawMessage {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}
