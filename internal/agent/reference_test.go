package agent

import (
	"os"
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
