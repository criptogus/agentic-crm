package crm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubjectExportAndErase(t *testing.T) {
	ws := t.TempDir()
	if e := Init(ws); e != nil {
		t.Fatal(e)
	}
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	note := filepath.Join(c.Root, "people", "maria.md")
	os.MkdirAll(filepath.Dir(note), 0700)
	os.WriteFile(note, []byte("---\ntype: person\ntitle: Maria Silva\nid: maria\nemail: Maria@Example.test\nphone: \"+55 (31) 98888-7777\"\n---\nNotes\n"), 0600)
	os.WriteFile(filepath.Join(c.Root, "people", "joao.md"), []byte("---\ntype: person\ntitle: Joao\nid: joao\n---\n"), 0600)
	d, e := s.SaveWith(c.Effective(), Deal{Title: "Deal", Stage: "lead", Currency: "BRL", EntityID: "native:maria", ContactIDs: []string{"native:joao", "native:maria"}})
	if e != nil {
		t.Fatal(e)
	}
	run := func(key, op string, cmd Command) []byte {
		cmd.Key, cmd.Operation = key, op
		r, e := s.Execute("sales", c, cmd)
		if e != nil {
			t.Fatal(op, e)
		}
		return r.Value
	}
	run("s1", "record_source", Command{Source: &SourceInput{Kind: "message", ExternalRef: "wa:1", OccurredAt: "2026-12-01T10:00:00Z", Text: "Maria wrote from 31988887777: send the proposal", EntityIDs: []string{"native:maria"}}})
	run("s2", "record_source", Command{Source: &SourceInput{Kind: "message", ExternalRef: "wa:2", OccurredAt: "2026-12-01T10:00:00Z", Text: "Unrelated chat with Joao"}})
	run("a1", "plan_action", Command{Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "maria@example.test", Body: "Hi Maria"}})
	s.AuditRead(c, "sales", "crm_get_entity", "native:maria", "allow", "")

	rep, e := SubjectExport(s, c, SubjectSelector{Email: "MARIA@example.test"})
	if e != nil || len(rep.Entities) != 1 || len(rep.Opportunities) != 1 || len(rep.Sources) != 1 || len(rep.Actions) != 1 || len(rep.ReadAudit) != 1 {
		b, _ := json.Marshal(rep)
		t.Fatal(e, string(b))
	}
	if _, e = SubjectErase(s, c, SubjectSelector{}); e == nil {
		t.Fatal("empty selector accepted")
	}
	res, e := SubjectErase(s, c, SubjectSelector{Phone: "31 98888-7777"})
	if e != nil || res.NativeNotesDeleted != 1 || res.OpportunitiesUnlinked != 1 || res.SourcesRedacted != 1 || res.ActionsRedacted != 1 || res.AuditRowsDeleted != 1 {
		t.Fatalf("%+v %v", res, e)
	}
	if _, err := os.Stat(note); !os.IsNotExist(err) {
		t.Fatal("native note not deleted")
	}
	deals, _ := s.Deals()
	if deals[0].EntityID != "" || len(deals[0].ContactIDs) != 1 || deals[0].ContactIDs[0] != "native:joao" {
		t.Fatal("opportunity not unlinked", deals[0])
	}
	var body string
	s.DB.QueryRow("SELECT body FROM sources WHERE external_ref='wa:1'").Scan(&body)
	var raw string
	s.DB.QueryRow("SELECT payload FROM actions").Scan(&raw)
	if strings.Contains(body, "98888") || strings.Contains(strings.ToLower(raw), "maria") {
		t.Fatal("personal data left behind", body, raw)
	}
	s.DB.QueryRow("SELECT body FROM sources WHERE external_ref='wa:2'").Scan(&body)
	if !strings.Contains(body, "Joao") {
		t.Fatal("unrelated source erased")
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM subject_requests WHERE summary NOT LIKE '%maria%'").Scan(&n)
	if n != 1 {
		t.Fatal("erasure not recorded without PII")
	}
}

func TestConfigurableConfidentialityAndQuotedType(t *testing.T) {
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	os.MkdirAll(filepath.Join(c.Root, "people"), 0700)
	os.WriteFile(filepath.Join(c.Root, "people", "a.md"), []byte("---\ntype: \"'person'\"\ntitle: Quoted\n---\n"), 0600)
	os.WriteFile(filepath.Join(c.Root, "people", "b.md"), []byte("---\ntype: person\ntitle: Family\nconfidentiality: family\n---\n"), 0600)
	os.WriteFile(filepath.Join(c.Root, "people", "c.md"), []byte("---\ntype: person\ntitle: Old\nstatus: inactive\n---\n"), 0600)
	scan, _ := ScanBrain(c)
	if len(scan.Entities) != 3 {
		t.Fatal("defaults should keep all three", len(scan.Entities))
	}
	c.Access = AccessPolicy{BlockedLevels: []string{"family"}, HiddenStatuses: []string{"inactive"}}
	scan, _ = ScanBrain(c)
	if len(scan.Entities) != 1 || scan.Entities[0].Name != "Quoted" {
		t.Fatal(scan.Entities)
	}
	if validateAccess(AccessPolicy{BlockedLevels: []string{"x"}, ConfidentialLevels: []string{"x"}}) == nil {
		t.Fatal("contradictory access accepted")
	}
}
