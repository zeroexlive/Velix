package api

import (
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestSpecJSONMatchesYAML: the JSON form is a mechanical conversion of
// the YAML file — same version, same path set. V23.
func TestSpecJSONMatchesYAML(t *testing.T) {
	body, err := SpecJSONBytes()
	if err != nil {
		t.Fatalf("SpecJSONBytes: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("SpecJSONBytes is not valid JSON: %v", err)
	}
	var ydoc map[string]any
	if err := yaml.Unmarshal(Spec, &ydoc); err != nil {
		t.Fatalf("Spec YAML does not parse: %v", err)
	}
	yinfo, _ := ydoc["info"].(map[string]any)
	jinfo, _ := doc["info"].(map[string]any)
	if yinfo["version"] != jinfo["version"] {
		t.Fatalf("version mismatch yaml %v json %v", yinfo["version"], jinfo["version"])
	}
	ypaths, _ := ydoc["paths"].(map[string]any)
	jpaths, _ := doc["paths"].(map[string]any)
	if len(ypaths) != len(jpaths) {
		t.Fatalf("path count mismatch yaml %d json %d", len(ypaths), len(jpaths))
	}
	for p := range ypaths {
		if _, ok := jpaths[p]; !ok {
			t.Fatalf("JSON spec missing path %q", p)
		}
	}
	if _, ok := jpaths["/api/openapi.json"]; !ok {
		t.Fatal("JSON spec missing /api/openapi.json")
	}
}
