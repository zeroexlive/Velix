package routes

import "testing"

func TestRegistry131(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 131 {
		t.Fatalf("want 131 routes, got %d", len(all))
	}
	slugs, paths := map[string]bool{}, map[string]bool{}
	for _, r := range all {
		if slugs[r.Slug] || paths[r.Route] {
			t.Fatalf("duplicate slug/route %s %s", r.Slug, r.Route)
		}
		slugs[r.Slug], paths[r.Route] = true, true
	}
	counts, _ := Counts()
	want := map[string]int{"Public": 40, "Trader": 40, "Admin": 35, "CS": 16}
	for k, v := range want {
		if counts[k] != v {
			t.Errorf("role %s: got %d want %d", k, counts[k], v)
		}
	}
}
