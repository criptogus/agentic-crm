package crm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIdentityFieldsStableAndDuplicate(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "People"), 0700); err != nil {
		t.Fatal(err)
	}
	config := `{"mode":"markdown","root":".","namespace":"test","mappings":[{"folder":"People","kind":"person","name_field":"title","id_field":"id","identity_fields":["external_id","email"]}]}`
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "People", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "---\ntitle: Alice\nexternal_id: '  SECRET-123  '\nemail: alice@example.test\n---\n")
	scan, err := ScanBrain(c)
	if err != nil || len(scan.Entities) != 1 {
		t.Fatal(scan, err)
	}
	if scan.IdentitySources["identity_fields"] != 1 {
		t.Fatal(scan.IdentitySources)
	}
	id := scan.Entities[0].ID
	if id != "test:external_id:"+digest("secret-123")[:24] {
		t.Fatalf("unexpected derived ID %q", id)
	}
	if err := os.Rename(filepath.Join(root, "People/a.md"), filepath.Join(root, "People/renamed.md")); err != nil {
		t.Fatal(err)
	}
	scan, err = ScanBrain(c)
	if err != nil || len(scan.Entities) != 1 || scan.Entities[0].ID != id {
		t.Fatal(scan, err)
	}
	write("b.md", "---\ntitle: Bob\nexternal_id: secret-123\n---\n")
	scan, err = ScanBrain(c)
	if err != nil || len(scan.Entities) != 0 || len(scan.Issues) != 2 {
		t.Fatal(scan, err)
	}
	report, err := AssignIDs(c, false, false)
	if err != nil || len(report.DuplicateIDs) != 1 {
		t.Fatal(report, err)
	}
	b, _ := json.Marshal(struct {
		Issues []string
		Report IdentityReport
	}{scan.Issues, report})
	if strings.Contains(strings.ToLower(string(b)), "secret-123") {
		t.Fatalf("identity value leaked: %s", b)
	}
}

func TestIdentityFieldsFallbackAndExplicitID(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "People"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"explicit.md": "---\ntitle: Explicit\nid: fixed\nemail: first@example.test\n---\n",
		"fallback.md": "---\ntitle: Fallback\nemail: '  USER@EXAMPLE.TEST  '\n---\n",
		"path.md":     "---\ntitle: Path\n---\n",
	} {
		if err := os.WriteFile(filepath.Join(root, "People", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := Config{Mode: "markdown", Root: root, Namespace: "test", Mappings: []Mapping{{Folder: "People", Kind: "person", NameField: "title", IDField: "id", IdentityFields: []string{"external_id", "email"}}}}
	scan, err := ScanBrain(c)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, entity := range scan.Entities {
		ids[entity.Name] = entity.ID
	}
	if ids["Explicit"] != "test:fixed" || ids["Fallback"] != "test:email:"+digest("user@example.test")[:24] || ids["Path"] != "test:path:People/path.md" {
		t.Fatal(ids)
	}
	for _, source := range []string{"id_field", "identity_fields", "path"} {
		if scan.IdentitySources[source] != 1 {
			t.Fatal(scan.IdentitySources)
		}
	}
	c.Mappings[0].IdentityFields = nil
	scan, err = ScanBrain(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, entity := range scan.Entities {
		if entity.Name == "Fallback" && entity.ID != "test:path:People/fallback.md" {
			t.Fatal(entity.ID)
		}
	}
}
