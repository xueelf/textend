package theme

import "testing"

func TestVariantsAndFallback(t *testing.T) {
	all := Variants()
	if len(all) != 3 {
		t.Fatalf("len(Variants()) = %d, want 3", len(all))
	}
	for _, id := range []string{"ayu-light", "ayu-dark", "ayu-mirage"} {
		v := ByID(id)
		if v.ID != id || v.UI == nil || v.Editor == nil {
			t.Errorf("ByID(%q) = %+v", id, v)
		}
	}
	if fallback := ByID("unknown"); fallback.ID != DefaultID {
		t.Errorf("ByID(unknown) = %q, want %q", fallback.ID, DefaultID)
	}
}
