package audiobook

import "testing"

func TestHydratedFingerprintFieldDeclared(t *testing.T) {
	for _, field := range Bundle().MediaFields {
		if field.Name == HydratedFingerprintField {
			if field.Type != "text" {
				t.Fatalf("%s is declared as %+v, want text", HydratedFingerprintField, field)
			}
			return
		}
	}
	t.Fatalf("bundle declares no %s Media field", HydratedFingerprintField)
}

func TestDecideHydrationWrite(t *testing.T) {
	for _, tc := range []struct {
		name              string
		recorded, current string
		want              HydrationWrite
	}{
		{"never hydrated", "", "fp-a;plan=1", HydrationWriteFresh},
		{"never hydrated, no fingerprint", "", "", HydrationWriteFresh},
		{"unchanged file", "fp-a;plan=1", "fp-a;plan=1", HydrationWriteSkip},
		{"no current fingerprint", "fp-a;plan=1", "", HydrationWriteSkip},
		{"re-tagged file", "fp-a;plan=1", "fp-b;plan=2", HydrationWriteReplace},
		{"same bytes, new plan", "fp-a;plan=1", "fp-a;plan=2", HydrationWriteReplace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DecideHydrationWrite(tc.recorded, tc.current); got != tc.want {
				t.Fatalf("DecideHydrationWrite(%q, %q) = %v, want %v", tc.recorded, tc.current, got, tc.want)
			}
		})
	}
}
