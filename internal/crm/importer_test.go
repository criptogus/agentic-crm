package crm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func deal(t *testing.T, dir, name, front string) {
	os.MkdirAll(dir, 0700)
	if e := os.WriteFile(filepath.Join(dir, name), []byte("---\n"+front+"\n---\nbody\n"), 0600); e != nil {
		t.Fatal(e)
	}
}

func TestSuggestImportShadowAndIdempotentUpsert(t *testing.T) {
	src := filepath.Join(t.TempDir(), "Deals")
	deal(t, src, "a.md", "empresa: Acme\nstage: Proposta\nvalor_bruto: \"45.000,00\"\nowner: roberta\nsegmento: varejo\ntelefone: \"+55 31 9999\"\nproximo_followup: 2026-12-10")
	deal(t, src, "b.md", "empresa: Beta\nstage: Ganho\nvalor_bruto: 1200\nowner: roberta\nsegmento: industria")
	deal(t, src, "c.md", "empresa: Gama\nstage: Perdido\nowner: hunter\nsegmento: varejo")
	deal(t, src, "d.md", "empresa: Delta\nstage: Proposta\nowner: hunter\nsegmento: varejo")
	plan, e := SuggestImport(ImportSource{Kind: "markdown", Path: src})
	if e != nil {
		t.Fatal(e)
	}
	if plan.TitleField != "empresa" || plan.StageField != "stage" || plan.AmountField != "valor_bruto" || plan.OwnerField != "owner" || plan.DueField != "proximo_followup" {
		t.Fatalf("field guesses: %+v", plan)
	}
	cats := map[string]string{}
	for _, st := range plan.SuggestedSchema.Pipelines[0].Stages {
		cats[st.Name] = st.Category
	}
	if cats["Ganho"] != "won" || cats["Perdido"] != "lost" || cats["Proposta"] != "open" {
		t.Fatal(cats)
	}
	b, _ := json.Marshal(plan)
	if strings.Contains(string(b), `"telefone":`) || !strings.Contains(string(b), "Skipped contact or sensitive column telefone") {
		t.Fatal("phone column must not become a field", string(b))
	}
	var seg FieldDef
	for _, f := range plan.SuggestedSchema.Fields {
		if f.Key == "segmento" {
			seg = f
		}
	}
	if seg.Type != "enum" || len(seg.Options) != 2 {
		t.Fatal("segmento should be an enum", seg)
	}
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	c.Schema = plan.SuggestedSchema
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()

	dry, e := Import(s, c, plan, false)
	if e != nil || dry.Create != 4 || dry.Failed != 0 {
		t.Fatalf("%+v %v", dry, e)
	}
	if deals, _ := s.Deals(); len(deals) != 0 {
		t.Fatal("dry run wrote")
	}
	sh, _ := Shadow(s, c, plan)
	if sh.Divergent != 4 || sh.Items[0].Kind != "missing_in_crm" {
		t.Fatal(sh)
	}
	r, e := Import(s, c, plan, true)
	if e != nil || r.Create != 4 {
		t.Fatalf("%+v %v", r, e)
	}
	deals, _ := s.Deals()
	byRef := map[string]Deal{}
	for _, d := range deals {
		byRef[d.ExternalRef] = d
	}
	prefix, _ := plan.Source.referencePrefix()
	a := byRef[prefix+"a.md"]
	if a.Amount != 4500000 || a.Currency != "BRL" || a.Due != "2026-12-10" || a.Category != "open" || a.Fields["segmento"] != "varejo" {
		t.Fatal(a)
	}
	if byRef[prefix+"b.md"].Category != "won" {
		t.Fatal("won stage not mapped")
	}
	if r2, _ := Import(s, c, plan, true); r2.Unchanged != 4 || r2.Create+r2.Update != 0 {
		t.Fatal("re-import not idempotent", r2)
	}
	if sh, _ = Shadow(s, c, plan); sh.Matching != 4 || sh.DivergenceRate != 0 {
		t.Fatal(sh)
	}
	// Source changes; CRM keeps the old state until re-import.
	deal(t, src, "d.md", "empresa: Delta\nstage: Ganho\nowner: hunter\nsegmento: varejo")
	os.Remove(filepath.Join(src, "c.md"))
	sh, _ = Shadow(s, c, plan)
	kinds := map[string]string{}
	for _, it := range sh.Items {
		kinds[it.Ref] = it.Kind
	}
	if kinds[prefix+"d.md"] != "differs" || kinds[prefix+"c.md"] != "missing_in_source" || sh.DivergenceRate != 0.5 {
		t.Fatal(sh)
	}
	if r3, _ := Import(s, c, plan, true); r3.Update != 1 {
		t.Fatal("changed record not updated", r3)
	}
}

func TestSuggestImportCSVAndAssignIDs(t *testing.T) {
	csvPath := filepath.Join(t.TempDir(), "deals.csv")
	os.WriteFile(csvPath, []byte("id,name,status,amount,email\n1,Acme,open,10,a@x.test\n2,Beta,won,20,b@x.test\n"), 0600)
	plan, e := SuggestImport(ImportSource{Kind: "csv", Path: csvPath, IDColumn: "id"})
	if e != nil || plan.TitleField != "name" || plan.StageField != "status" || plan.AmountField != "amount" {
		t.Fatal(plan, e)
	}
	recs, _ := readRecords(plan.Source)
	prefix, _ := plan.Source.referencePrefix()
	if recs[0].Ref != prefix+"1" {
		t.Fatal(recs[0].Ref)
	}
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	os.MkdirAll(filepath.Join(c.Root, "people"), 0700)
	note := filepath.Join(c.Root, "people", "x.md")
	os.WriteFile(note, []byte("---\ntype: person\ntitle: X\n---\nkeep this body\n"), 0600)
	scan, _ := ScanBrain(c)
	before := scan.Entities[0].ID
	r, _ := AssignIDs(c, false, false)
	if r.WithoutID != 1 || r.Assigned != 0 {
		t.Fatal("dry run", r)
	}
	if r, _ = AssignIDs(c, true, false); r.Assigned != 1 {
		t.Fatal(r)
	}
	b, _ := os.ReadFile(note)
	if !strings.Contains(string(b), "keep this body") || !strings.HasPrefix(string(b), "---\nid: ") {
		t.Fatal(string(b))
	}
	os.Rename(note, filepath.Join(c.Root, "people", "renamed.md"))
	scan, _ = ScanBrain(c)
	if scan.Entities[0].ID == before || !strings.HasPrefix(scan.Entities[0].ID, "native:") || strings.Contains(scan.Entities[0].ID, "path:") {
		t.Fatal("identity should now survive renames", scan.Entities[0].ID)
	}
	ext := c
	ext.Mode = "markdown"
	if _, e = AssignIDs(ext, true, false); e == nil {
		t.Fatal("wrote to external brain without consent")
	}
}

func TestExternalApprovalAuthority(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{ExternalAuthorities: []string{"donna"}, RequireExternalAuthority: true}
	act, _ := exec[Action](t, s, "sales", c, Command{Key: "p", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "whatsapp", Recipient: "+55", Body: "Oi"}})
	grant := func(key string, g GrantInput) error {
		g.ActionID, g.PayloadHash, g.Decision = act.ID, act.PayloadHash, "approve"
		_, e := s.Execute("relay", c, Command{Key: key, Operation: "grant_approval", Grant: &g})
		return e
	}
	if grant("none", GrantInput{Note: "ok"}) == nil {
		t.Fatal("approval without authority accepted")
	}
	if grant("bad", GrantInput{Authority: "other", AuthorityRef: "x"}) == nil {
		t.Fatal("unknown authority accepted")
	}
	if e := grant("ok", GrantInput{Authority: "donna", AuthorityRef: "tok-123"}); e != nil {
		t.Fatal(e)
	}
	got, _ := actionFrom(s.DB, act.ID)
	if got.State != "ready" || got.Approval.Authority != "donna" || got.Approval.AuthorityRef != "tok-123" {
		t.Fatal(got.Approval)
	}
}
