package agent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCoverageIsScopedAndOnDemand(t *testing.T) {
	base := phase0Fixture(t)
	restricted := asAgent(base, allRead(), &BrainProjection{AllowFolders: []string{"people"}, DenyTags: []string{"board"}, Fields: []string{"role"}})
	restricted.Principal.Visibility = "own"
	restricted.Principal.Person = "only-me"
	for _, d := range []struct{ key, owner string }{{"own-deal", "marketing"}, {"hidden-deal", "someone-else"}} {
		payload, _ := json.Marshal(map[string]any{"key": d.key, "opportunity": map[string]any{"title": d.key, "owner": d.owner, "stage": "lead", "currency": "BRL"}})
		if r := base.Call("crm_save_opportunity", payload); !r.OK {
			t.Fatal(dump(r))
		}
	}
	read := func() string {
		r := restricted.Call("crm_status", []byte(`{"section":"coverage"}`))
		if !r.OK {
			t.Fatal(dump(r))
		}
		text := dump(r)
		for _, forbidden := range []string{"SECRETNAME", "BOARDNAME", "someone-else", "markdown_notes", "loaded_confidential", "agents_with_confidential_access", "folders", "not_loaded"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("leaked %s: %s", forbidden, text)
			}
		}
		if !strings.Contains(text, `"visible_to_you":1`) || !strings.Contains(text, `"opportunities":1`) {
			t.Fatal(text)
		}
		return text
	}
	before := read()
	writeNote(t, base.Brain.Root, "people/hidden-extra.md", "type: person\ntitle: EXTRA SECRET\nconfidentiality: confidential")
	if after := read(); after != before {
		t.Fatalf("hidden data changed report: %s vs %s", before, after)
	}
	delete(restricted.Principal.Scopes, "brain:read")
	if r := restricted.Call("crm_status", []byte(`{"section":"coverage"}`)); r.OK {
		t.Fatal("missing brain scope accepted")
	}
	// Removing the brain proves that session discovery never evaluates coverage.
	if err := os.Rename(base.Brain.Root, base.Brain.Root+"-offline"); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(base.Brain.Root+"-offline", base.Brain.Root)
	r := restricted.Call("crm_status", []byte(`{"section":"session"}`))
	if !r.OK || !strings.Contains(dump(r), "not_checked") {
		t.Fatal(dump(r))
	}
	restricted.Principal.Scopes["brain:read"] = "allow"
	if r := restricted.Call("crm_status", []byte(`{"section":"coverage"}`)); r.OK || strings.Contains(dump(r), base.Brain.Root) {
		t.Fatal("coverage failure must be closed and path-free", dump(r))
	}
}
