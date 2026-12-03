package crm

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeAndExternalContract(t *testing.T) {
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	c, e := LoadConfig(filepath.Join(dir, "config.json"))
	if e != nil {
		t.Fatal(e)
	}
	a, e := CreateEntity(c, "person", "Ana <Teste>")
	if e != nil {
		t.Fatal(e)
	}
	b, e := CreateEntity(c, "person", "Ana <Teste>")
	if e != nil || a.ID == b.ID {
		t.Fatal("homonyms must remain distinct")
	}
	scan, e := ScanBrain(c)
	if e != nil || len(scan.Entities) != 2 {
		t.Fatal(scan, e)
	}
	c.Mode = "markdown"
	if _, e = CreateEntity(c, "person", "No"); e == nil {
		t.Fatal("external write allowed")
	}
	scan, e = ScanBrain(c)
	if e != nil || len(scan.Entities) != 2 {
		t.Fatal(e)
	}
	if e = Init(dir); e == nil {
		t.Fatal("reinit overwrites config")
	}
}
func TestAlternateSchemaAndMalformed(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Contacts"), 0700)
	os.WriteFile(filepath.Join(root, "Contacts/a.md"), []byte("---\nuid: stable\nfull_name: Ana\n---\nContext"), 0600)
	os.WriteFile(filepath.Join(root, "Contacts/b.md"), []byte("---\nbroken: [\n---\n"), 0600)
	os.Symlink("/etc/passwd", filepath.Join(root, "Contacts/leak.md"))
	c := Config{Mode: "markdown", Root: root, Namespace: "alternate", Mappings: []Mapping{{"Contacts", "person", "full_name", "uid"}}}
	v, e := ScanBrain(c)
	if e != nil || len(v.Entities) != 1 || len(v.Issues) != 1 || v.Entities[0].ID != "alternate:stable" {
		t.Fatal(v, e)
	}
	os.Rename(filepath.Join(root, "Contacts/a.md"), filepath.Join(root, "Contacts/renamed.md"))
	v, _ = ScanBrain(c)
	if v.Entities[0].ID != "alternate:stable" {
		t.Fatal("stable ID lost on rename")
	}
}
func TestMappingTraversal(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	os.WriteFile(p, []byte(`{"mode":"markdown","root":".","namespace":"test","mappings":[{"folder":"../outside","kind":"person"}]}`), 0600)
	if _, e := LoadConfig(p); e == nil {
		t.Fatal("traversal allowed")
	}
}
func TestStoreConcurrencyAndPersistence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "crm.db")
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.Save(Deal{Title: "Pilot", Stage: "lead", Currency: "BRL"})
	if e != nil {
		t.Fatal(e)
	}
	old := d
	d.Stage = "proposal"
	if _, e = s.Save(d); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Save(old); !errors.Is(e, ErrConflict) {
		t.Fatal("stale write accepted", e)
	}
	draft, e := s.CreateDraft(Draft{DealID: d.ID, Recipient: "ana@example.test", Body: "Hello"})
	if e != nil || draft.Status != "draft" || draft.Hash == "" {
		t.Fatal(draft, e)
	}
	s.DB.Close()
	s, e = Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	ds, _ := s.Deals()
	if len(ds) != 1 || ds[0].Stage != "proposal" || ds[0].Version != 2 {
		t.Fatal(ds)
	}
	dr, _ := s.Drafts()
	if len(dr) != 1 || dr[0].Body != "Hello" {
		t.Fatal(dr)
	}
}
func TestPrivateSourceRules(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "People"), 0700)
	for _, status := range []string{"archived", "superseded"} {
		os.WriteFile(filepath.Join(root, "People", status+".md"), []byte("---\ntitle: Private\nstatus: "+status+"\n---\n"), 0600)
	}
	os.WriteFile(filepath.Join(root, "People/secret.md"), []byte("---\ntitle: Secret\nconfidentiality: secret\n---\n"), 0600)
	c := Config{Root: root, Mode: "markdown", Namespace: "test", Mappings: []Mapping{{"People", "person", "title", "id"}}}
	s, e := ScanBrain(c)
	if e != nil || len(s.Entities) != 0 {
		t.Fatal(s, e)
	}
}
func TestValidation(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	for _, d := range []Deal{{Title: "", Stage: "lead", Currency: "BRL"}, {Title: "x", Stage: "invalid", Currency: "BRL"}, {Title: "x", Stage: "lead", Currency: "BRL", Due: "tomorrow"}, {Title: "x", Stage: "lead", Currency: "BRL", Amount: -1}} {
		if _, e := s.Save(d); e == nil {
			t.Fatal("invalid deal accepted", d)
		}
	}
	if _, e := s.CreateDraft(Draft{DealID: "missing", Recipient: "x", Body: strings.Repeat("x", 20001)}); e == nil {
		t.Fatal("invalid draft accepted")
	}
}

func TestCompanyReportsAreNotEntities(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Companies"), 0700)
	os.WriteFile(filepath.Join(root, "Companies/company.md"), []byte("---\nid: acme\ntitle: Acme\ntype: company\n---\n"), 0600)
	os.WriteFile(filepath.Join(root, "Companies/meeting.md"), []byte("---\ntitle: Quarterly meeting\ntype: meeting\n---\n"), 0600)
	c := Config{Mode: "markdown", Root: root, Namespace: "test", Mappings: []Mapping{{"Companies", "organization", "title", "id"}}}
	result, e := ScanBrain(c)
	if e != nil || len(result.Entities) != 1 || result.Entities[0].Name != "Acme" {
		t.Fatal(result, e)
	}
}
