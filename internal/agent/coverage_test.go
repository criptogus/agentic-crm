package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoverageTellsWhatIsMissing(t *testing.T) {
	s := setup(t)
	root := s.Brain.Root
	people := filepath.Join(root, s.Brain.Mappings[0].Folder)
	os.MkdirAll(people, 0o755)
	write := func(name, body string) { os.WriteFile(filepath.Join(people, name), []byte(body), 0o600) }
	write("conf.md", "---\ntype: person\ntitle: Ana\nconfidentiality: confidential\n---\n")
	write("meeting.md", "---\ntype: meeting\ntitle: Kickoff\n---\n")
	write("plain.md", "no frontmatter")
	write("secret.md", "---\ntype: person\ntitle: Bia\nconfidentiality: secret\n---\n")
	sdr := s
	sdr.Principal = &Principal{ID: "sdr", Role: "sdr"}
	expandRole(sdr.Principal)
	r := sdr.Call("crm_status", []byte(`{"section":"coverage"}`))
	if !r.OK {
		t.Fatal(r.Error)
	}
	b, _ := json.Marshal(r.Data)
	txt := string(b)
	for _, want := range []string{`"complete":false`, "different type", "no frontmatter", "restricted/secret", "confidential", "No opportunities were imported", `"visible_to_you"`} {
		if !strings.Contains(txt, want) {
			t.Fatalf("missing %q in %s", want, txt)
		}
	}
	sess := sdr.Call("crm_status", []byte(`{}`))
	b, _ = json.Marshal(sess.Data)
	if !strings.Contains(string(b), "coverage_notice") || !strings.Contains(string(b), "never say the CRM has all") {
		t.Fatal("session does not surface the coverage gap", string(b))
	}
}
