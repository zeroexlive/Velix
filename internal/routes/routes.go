// Package routes embeds the 131-route registry derived verbatim (role,
// group, slug, title, route) from the pack's screens.json. It is a
// catalogue for later phases, not an authorization source.
package routes

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed registry.json
var registryJSON []byte

type Route struct {
	Role  string `json:"role"`
	Group string `json:"group"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
	Route string `json:"route"`
}

func All() ([]Route, error) {
	var out []Route
	if err := json.Unmarshal(registryJSON, &out); err != nil {
		return nil, fmt.Errorf("routes: %w", err)
	}
	return out, nil
}

// Counts returns route counts per role (Public/Trader/Admin/CS).
func Counts() (map[string]int, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	m := map[string]int{}
	for _, r := range all {
		m[r.Role]++
	}
	return m, nil
}
