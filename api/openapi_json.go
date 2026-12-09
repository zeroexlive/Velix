package api

import (
	"encoding/json"
	"sync"

	"gopkg.in/yaml.v3"
)

// SpecJSON is the embedded OpenAPI spec converted to JSON, parsed once
// from Spec (api/openapi.yaml) at first use. The YAML file stays the
// single source of truth; this is a mechanical conversion of it, so the
// JSON and YAML endpoints can never drift apart. gopkg.in/yaml.v3 is
// the canonical YAML library for Go (used across the ecosystem);
// its checksum is pinned in go.sum and covered by govulncheck.
var (
	specJSONOnce sync.Once
	specJSON     []byte
	specJSONErr  error
)

// SpecJSONBytes returns the JSON form of the embedded spec.
func SpecJSONBytes() ([]byte, error) {
	specJSONOnce.Do(func() {
		var doc any
		if err := yaml.Unmarshal(Spec, &doc); err != nil {
			specJSONErr = err
			return
		}
		specJSON, specJSONErr = json.Marshal(doc)
	})
	return specJSON, specJSONErr
}
