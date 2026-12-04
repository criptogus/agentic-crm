package crm

import (
	"errors"
	"os"
	"path/filepath"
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
	updated, e := SaveEntity(c, SaveEntityInput{
		ID:               a.ID,
		ExpectedRevision: a.Revision,
		Kind:             "person",
		Name:             "Ana Silva",
		Body:             "# Ana Silva\n\nVP of Operations.",
		Metadata:         map[string]string{"email": "ana@example.test", "role": "VP Ops"},
	})
	if e != nil || updated.Revision == a.Revision || updated.Metadata["email"] != "ana@example.test" {
		t.Fatal("native entity update failed", updated, e)
	}
	if _, e = SaveEntity(c, SaveEntityInput{ID: a.ID, ExpectedRevision: a.Revision, Kind: "person", Name: "Stale"}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale entity revision accepted", e)
	}
	pb, e := SaveEntity(c, SaveEntityInput{Kind: "playbook", Name: "B2B SaaS Playbook", Body: "# Playbook\n\nQualify budget and authority."})
	if e != nil || pb.Kind != "playbook" {
		t.Fatal(pb, e)
	}
	scan, e := ScanBrain(c)
	if e != nil || len(scan.Entities) != 3 {
		t.Fatal(scan, e)
	}
	c.Mode = "markdown"
	if _, e = CreateEntity(c, "person", "No"); e == nil {
		t.Fatal("external write allowed")
	}
	if _, e = SaveEntity(c, SaveEntityInput{ID: a.ID, ExpectedRevision: updated.Revision, Kind: "person", Name: "No"}); e == nil {
		t.Fatal("external update allowed")
	}
	scan, e = ScanBrain(c)
	if e != nil || len(scan.Entities) != 3 {
		t.Fatal(e)
	}
	if e = Init(dir); e == nil {
		t.Fatal("reinit overwrites config")
	}
}

func TestAlternateSchemaMalformedAndCacheInvalidation(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Contacts"), 0700)
	os.WriteFile(filepath.Join(root, "Contacts/a.md"), []byte("---\nuid: stable\nfull_name: Ana\n---\nContext v1"), 0600)
	os.WriteFile(filepath.Join(root, "Contacts/b.md"), []byte("---\nbroken: [\n---\n"), 0600)
	os.Symlink("/etc/passwd", filepath.Join(root, "Contacts/leak.md"))
	c := Config{Mode: "markdown", Root: root, Namespace: "alternate", Mappings: []Mapping{{Folder: "Contacts", Kind: "person", NameField: "full_name", IDField: "uid"}}}
	v, e := ScanBrain(c)
	if e != nil || len(v.Entities) != 1 || len(v.Issues) != 1 || v.Entities[0].ID != "alternate:stable" {
		t.Fatal(v, e)
	}
	rev1 := v.Entities[0].Revision
	os.WriteFile(filepath.Join(root, "Contacts/a.md"), []byte("---\nuid: stable\nfull_name: Ana\n---\nContext v2 with extra bytes"), 0600)
	v, _ = ScanBrain(c)
	if v.Entities[0].Revision == rev1 || v.Entities[0].Content != "Context v2 with extra bytes" {
		t.Fatal("cache returned stale content after edit", v.Entities[0])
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

func TestStoreConcurrencyContactsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	c, _ := LoadConfig(filepath.Join(dir, "config.json"))
	org, _ := CreateEntity(c, "organization", "Horizonte")
	p1, _ := CreateEntity(c, "person", "Ana")
	p2, _ := CreateEntity(c, "person", "Bruno")
	p := filepath.Join(dir, "crm.db")
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	d, e := SaveLinked(s, c, Deal{Title: "Pilot", EntityID: org.ID, ContactIDs: []string{p1.ID, p2.ID, p1.ID}, Stage: "lead", Currency: "BRL"})
	if e != nil || len(d.ContactIDs) != 2 {
		t.Fatal(d, e)
	}
	if _, e = SaveLinked(s, c, Deal{Title: "Bad contact", ContactIDs: []string{"missing"}, Stage: "lead", Currency: "BRL"}); e == nil {
		t.Fatal("invalid contact_ids accepted")
	}
	old := d
	d.Stage = "proposal"
	if _, e = s.Save(d); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Save(old); !errors.Is(e, ErrConflict) {
		t.Fatal("stale write accepted", e)
	}
	s.DB.Close()
	s, e = Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	ds, _ := s.Deals()
	if len(ds) != 1 || ds[0].Stage != "proposal" || ds[0].Version != 2 || len(ds[0].ContactIDs) != 2 {
		t.Fatal(ds)
	}
}

func TestPrivateSourceRules(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "People"), 0700)
	for _, status := range []string{"archived", "superseded"} {
		os.WriteFile(filepath.Join(root, "People", status+".md"), []byte("---\ntitle: Private\nstatus: "+status+"\n---\n"), 0600)
	}
	os.WriteFile(filepath.Join(root, "People/secret.md"), []byte("---\ntitle: Secret\nconfidentiality: secret\n---\n"), 0600)
	c := Config{Root: root, Mode: "markdown", Namespace: "test", Mappings: []Mapping{{Folder: "People", Kind: "person", NameField: "title", IDField: "id"}}}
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
	for _, d := range []Deal{
		{Title: "", Stage: "lead", Currency: "BRL"},
		{Title: "x", Stage: "invalid", Currency: "BRL"},
		{Title: "x", Stage: "lead", Currency: "BRL", Due: "tomorrow"},
		{Title: "x", Stage: "lead", Currency: "BRL", Amount: -1},
	} {
		if _, e := s.Save(d); e == nil {
			t.Fatal("invalid deal accepted", d)
		}
	}
}

func TestCompanyReportsAreNotEntities(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Companies"), 0700)
	os.WriteFile(filepath.Join(root, "Companies/company.md"), []byte("---\nid: acme\ntitle: Acme\ntype: company\n---\n"), 0600)
	os.WriteFile(filepath.Join(root, "Companies/meeting.md"), []byte("---\ntitle: Quarterly meeting\ntype: meeting\n---\n"), 0600)
	c := Config{Mode: "markdown", Root: root, Namespace: "test", Mappings: []Mapping{{Folder: "Companies", Kind: "organization", NameField: "title", IDField: "id"}}}
	result, e := ScanBrain(c)
	if e != nil || len(result.Entities) != 1 || result.Entities[0].Name != "Acme" {
		t.Fatal(result, e)
	}
}
