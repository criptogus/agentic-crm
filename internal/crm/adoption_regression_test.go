package crm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func adoptionStore(t *testing.T) (*Store, Config) {
	t.Helper()
	ws := t.TempDir()
	if err := Init(ws); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(ws, "crm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Close() })
	return s, c
}

func TestImportUpdatesCustomFieldsAndReturnsToEarlierState(t *testing.T) {
	s, c := adoptionStore(t)
	source := filepath.Join(t.TempDir(), "records.csv")
	write := func(title, segment string) {
		t.Helper()
		if err := os.WriteFile(source, []byte("id,title,stage,segment\n1,"+title+",lead,"+segment+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("A", "retail")
	p, err := SuggestImport(ImportSource{Kind: "csv", Path: source, IDColumn: "id"})
	if err != nil {
		t.Fatal(err)
	}
	c.Schema = p.SuggestedSchema
	run := func() ImportReport {
		t.Helper()
		r, err := Import(s, c, p, true)
		if err != nil || r.Failed != 0 {
			t.Fatalf("%+v %v", r, err)
		}
		return r
	}
	if run().Create != 1 {
		t.Fatal("initial import did not create")
	}
	write("A", "industry")
	if r := run(); r.Update != 1 {
		t.Fatalf("custom-only update lost: %+v", r)
	}
	records, _ := s.Deals()
	if records[0].Fields["segment"] != "industry" {
		t.Fatal(records)
	}
	write("A", "")
	if r := run(); r.Update != 1 {
		t.Fatalf("custom removal lost: %+v", r)
	}
	records, _ = s.Deals()
	if _, exists := records[0].Fields["segment"]; exists {
		t.Fatal("custom field retained")
	}
	write("B", "retail")
	run()
	write("A", "retail")
	run()
	if r := run(); r.Unchanged != 1 {
		t.Fatalf("repeat not idempotent: %+v", r)
	}
	records, _ = s.Deals()
	d := records[0]
	d.Title = "Local edit"
	d.Amount = 12345
	if _, err := s.Execute("local-owner", c, Command{Key: "local-edit", Operation: "save_opportunity", Opportunity: &d}); err != nil {
		t.Fatal(err)
	}
	if r := run(); r.Update != 1 {
		t.Fatalf("did not converge: %+v", r)
	}
	records, _ = s.Deals()
	if records[0].Title != "A" || records[0].Amount != 12345 {
		t.Fatalf("unmapped amount destroyed: %+v", records[0])
	}
}

func TestImportNamespacesAndEmptyShadow(t *testing.T) {
	s, c := adoptionStore(t)
	paths := []string{filepath.Join(t.TempDir(), "export.csv"), filepath.Join(t.TempDir(), "export.csv")}
	plans := []ImportPlan{}
	for i, path := range paths {
		if err := os.WriteFile(path, []byte("id,title,stage,next_action\n1,Deal,lead,Call\n"), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := SuggestImport(ImportSource{Kind: "csv", Path: path, IDColumn: "id"})
		if err != nil {
			t.Fatal(err)
		}
		c.Schema = p.SuggestedSchema
		r, err := Import(s, c, p, true)
		if err != nil || r.Create != 1 || r.Failed != 0 {
			t.Fatalf("source %d merged with another: %+v %v", i, r, err)
		}
		plans = append(plans, p)
	}
	records, _ := s.Deals()
	if len(records) != 2 {
		t.Fatal(records)
	}
	prefix, _ := plans[0].Source.referencePrefix()
	for _, d := range records {
		if strings.HasPrefix(d.ExternalRef, prefix) {
			d.NextAction = "Different"
			if _, err := s.Execute("local-owner", c, Command{Key: "next-action", Operation: "save_opportunity", Opportunity: &d}); err != nil {
				t.Fatal(err)
			}
		}
	}
	shadow, err := Shadow(s, c, plans[0])
	if err != nil || shadow.Divergent != 1 || shadow.Items[0].Fields["next_action"][0] != "Call" {
		t.Fatalf("missing next action divergence: %+v %v", shadow, err)
	}
	if err := os.WriteFile(paths[0], []byte("id,title,stage,next_action\n"), 0600); err != nil {
		t.Fatal(err)
	}
	shadow, err = Shadow(s, c, plans[0])
	if err != nil || shadow.Divergent != 1 || shadow.Items[0].Kind != "missing_in_source" {
		t.Fatalf("empty source not detected or crossed namespaces: %+v %v", shadow, err)
	}
	if _, err := Import(s, c, plans[0], true); err == nil {
		t.Fatal("empty import succeeded")
	}
	// An explicit namespace survives a source file relocation.
	first := ImportSource{Kind: "csv", Path: paths[0], Namespace: "upstream-sales"}
	second := first
	second.Path = paths[1]
	a, _ := first.referencePrefix()
	b, _ := second.referencePrefix()
	if a != b {
		t.Fatal("explicit identity depends on path")
	}
}

func TestImportRejectsAmbiguousAndInvalidSourceRecords(t *testing.T) {
	s, c := adoptionStore(t)
	path := filepath.Join(t.TempDir(), "records.csv")
	p := ImportPlan{Source: ImportSource{Kind: "csv", Path: path, IDColumn: "id"}, TitleField: "title", StageField: "stage", StageMap: map[string]string{"lead": "lead"}, DefaultCurrency: "BRL"}
	for _, csv := range []string{
		"id,title,stage\n1,A,lead\n1,B,lead\n",
		"id,title,stage\n,A,lead\n",
		"other,title,stage\n1,A,lead\n",
		"id,title,title,stage\n1,A,B,lead\n",
	} {
		if err := os.WriteFile(path, []byte(csv), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Import(s, c, p, true); err == nil {
			t.Fatalf("ambiguous source accepted: %q", csv)
		}
	}
	records, _ := s.Deals()
	if len(records) != 0 {
		t.Fatal("invalid batch partially applied")
	}
	p.AmountField = "amount"
	if _, err := p.toDeal(c, record{Values: map[string]any{"title": "A", "stage": "lead", "amount": "1e100"}}); err == nil {
		t.Fatal("overflow accepted")
	}
	p.AmountField = ""
	p.DueField = "due"
	if _, err := p.toDeal(c, record{Values: map[string]any{"title": "A", "stage": "lead", "due": "tomorrow"}}); err == nil {
		t.Fatal("invalid due silently cleared")
	}
}

func TestAssignIDsPreservesInvalidExistingFieldsAndSourceBytes(t *testing.T) {
	for _, value := range []string{"null", "123", `""`} {
		t.Run(value, func(t *testing.T) {
			_, c := adoptionStore(t)
			path := filepath.Join(c.Root, "people", "record.md")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			before := []byte("---\ntype: person\nid: " + value + "\n---\nSource content\n")
			if err := os.WriteFile(path, before, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := AssignIDs(c, true, false); err == nil {
				t.Fatal("ambiguous existing ID replaced")
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Fatal("source changed on rejection")
			}
		})
	}
	_, c := adoptionStore(t)
	path := filepath.Join(c.Root, "people", "record.md")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := "---\r\ntype: person\r\ntitle: Test\r\n---\r\nExact body\r\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := AssignIDs(c, true, false)
	if err != nil || r.Assigned != 1 {
		t.Fatal(r, err)
	}
	after, _ := os.ReadFile(path)
	lines := strings.SplitN(string(after), "\r\n", 3)
	if len(lines) != 3 || "---\r\n"+lines[2] != original {
		t.Fatalf("non-ID content changed: %q", after)
	}
	var id string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "id: ")), &id); err != nil || id == "" {
		t.Fatal("new ID must be quoted string", err)
	}
	r, err = AssignIDs(c, true, false)
	if err != nil || r.Assigned != 0 {
		t.Fatal("second assignment changed identity", r, err)
	}
}
