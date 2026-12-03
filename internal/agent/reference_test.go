package agent

import (
	"os"
	"strings"
	"testing"
)

// docs/REFERENCE.md must match the registered tools. Regenerate with:
// go run ./cmd/crm reference > docs/REFERENCE.md
func TestReferenceIsCurrent(t *testing.T) {
	got, err := ToolReference()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../docs/REFERENCE.md")
	if err != nil || string(want) != got {
		t.Fatal("docs/REFERENCE.md is out of date: run go run ./cmd/crm reference > docs/REFERENCE.md")
	}
}

func TestReferenceIncludesNestedRequiredFieldsAndConstraints(t *testing.T) {
	reference, err := ToolReference()
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"payload_hash"`, `"authority_ref"`, `"required"`, `"additionalProperties"`, `"recipient"`, `"scores"`} {
		if !strings.Contains(reference, field) {
			t.Fatalf("reference omits nested contract %s", field)
		}
	}
	input := map[string]any{"type": "object", "properties": map[string]any{"nested": map[string]any{"type": "object", "required": []string{"token"}, "properties": map[string]any{"token": map[string]any{"type": "string", "minLength": 4}}}}}
	var before, after strings.Builder
	if err := writeReferenceSchema(&before, input); err != nil {
		t.Fatal(err)
	}
	nested := input["properties"].(map[string]any)["nested"].(map[string]any)
	nested["properties"].(map[string]any)["token"].(map[string]any)["minLength"] = 8
	if err := writeReferenceSchema(&after, input); err != nil {
		t.Fatal(err)
	}
	if before.String() == after.String() || !strings.Contains(after.String(), `"minLength": 8`) {
		t.Fatal("nested constraint changes do not affect generated reference")
	}
}
