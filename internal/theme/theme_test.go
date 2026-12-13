package theme

import "testing"

func TestVariantsAndFallback(t *testing.T) {
	all := Variants()
	if len(all) != 3 {
		t.Fatalf("len(Variants()) = %d, want 3", len(all))
	}
	for _, id := range []string{"ayu-light", "ayu-dark", "ayu-mirage"} {
		variant := ByID(id)
		if variant.ID != id || variant.UI == nil || variant.Editor == nil {
			t.Fatalf("ByID(%q) = %+v", id, variant)
		}
		if variant.Editor.GutterBorder != variant.UI.Border {
			t.Errorf("%s gutter border does not match the window border", id)
		}
	}
	if fallback := ByID("unknown"); fallback.ID != DefaultID {
		t.Errorf("ByID(unknown) = %q, want %q", fallback.ID, DefaultID)
	}
}
