package directives

import "testing"

func TestFormatArgs_EquivalentPointerValues(t *testing.T) {
	first := false
	second := false

	argsA := map[string]any{
		"roles":              []string{"csr"},
		"includeDeactivated": &first,
	}
	argsB := map[string]any{
		"roles":              []any{"csr"},
		"includeDeactivated": &second,
	}

	formattedA := formatArgs(argsA)
	formattedB := formatArgs(argsB)

	if formattedA != formattedB {
		t.Fatalf("expected equivalent args to produce same key string, got %q != %q", formattedA, formattedB)
	}
}

func TestFormatArgs_DifferentValues(t *testing.T) {
	deactivated := true

	argsA := map[string]any{
		"roles":              []string{"csr"},
		"includeDeactivated": &deactivated,
	}
	argsB := map[string]any{
		"roles": []string{"agent"},
	}

	formattedA := formatArgs(argsA)
	formattedB := formatArgs(argsB)

	if formattedA == formattedB {
		t.Fatalf("expected different args to produce different key strings, got %q", formattedA)
	}
}
