package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// Generic fixtures only (Acme, Globex, Initech...): these tests describe report
// semantics, never real customers.

func saveDeal(t *testing.T, s Service, key string, opp map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"key": key, "opportunity": opp})
	r := s.Call("crm_save_opportunity", b)
	if !r.OK {
		t.Fatalf("save %s: %+v", key, r)
	}
	return mustOK(t, r)["value"].(map[string]any)["id"].(string)
}

func backdate(t *testing.T, s Service, id string, days int) {
	t.Helper()
	at := time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339Nano)
	if _, e := s.Store.DB.Exec("UPDATE deals SET payload=json_set(payload,'$.updated_at',?) WHERE id=?", at, id); e != nil {
		t.Fatal(e)
	}
}

func recordSource(s Service, key string, src map[string]any) Result {
	b, _ := json.Marshal(map[string]any{"op": "record", "key": key, "source": src})
	return s.Call("crm_sources", b)
}

func ownerReportOf(t *testing.T, s Service) map[string]any {
	t.Helper()
	return mustOK(t, s.Call("crm_reports", []byte(`{"kind":"owner"}`)))
}

func analyticsOf(t *testing.T, s Service) map[string]any {
	t.Helper()
	return mustOK(t, s.Call("crm_reports", []byte(`{"kind":"summary"}`)))["analytics"].(map[string]any)
}

func num(t *testing.T, m map[string]any, path ...string) float64 {
	t.Helper()
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("path %v: %v is not an object in %v", path, p, m)
		}
		cur, ok = mm[p]
		if !ok {
			t.Fatalf("missing %v in %v", path, m)
		}
	}
	f, ok := cur.(float64)
	if !ok {
		t.Fatalf("path %v is not a number: %v", path, cur)
	}
	return f
}

// Sends made outside the CRM (for example through a mail connector) leave no
// row in actions, so the owner report used to show zero. Sources now carry a
// direction and the report counts outbound ones separately from CRM actions.
func TestOwnerReportCountsExternalSends(t *testing.T) {
	s := setup(t)
	id := saveDeal(t, s, "d1", map[string]any{"title": "Acme", "stage": "lead", "currency": "BRL"})
	recent := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	old := time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339)
	for i, c := range []struct {
		ref, dir, at string
	}{
		{"m-out-1", "outbound", recent},
		{"m-out-2", "outbound", recent},
		{"m-in-1", "inbound", recent},
		{"m-out-old", "outbound", old},
		{"m-nodir", "", recent},
	} {
		src := map[string]any{"kind": "email", "external_ref": c.ref, "opportunity_id": id, "occurred_at": c.at, "text": "body " + c.ref}
		if c.dir != "" {
			src["direction"] = c.dir
		}
		if r := recordSource(s, fmt.Sprintf("k%d", i), src); !r.OK {
			t.Fatalf("record %s: %+v", c.ref, r)
		}
	}
	if r := recordSource(s, "bad", map[string]any{"kind": "email", "external_ref": "m-bad", "occurred_at": recent, "text": "x", "direction": "sideways"}); r.OK {
		t.Fatal("accepted an invalid direction")
	}
	r := ownerReportOf(t, s)
	if got := num(t, r, "sent_external"); got != 2 {
		t.Fatalf("sent_external = %v, want 2 (outbound sources inside the window only): %v", got, r)
	}
	if got := num(t, r, "sent", "delivered"); got != 0 {
		t.Fatalf("CRM action ledger must stay separate, delivered = %v", got)
	}
	if !strings.Contains(r["text"].(string), "outside the CRM") {
		t.Fatalf("text must label external sends: %s", r["text"])
	}
}

// The window number answers "what changed this week"; the totals answer "how
// many are closed". Both must be shown, labelled, so they are not compared as
// if they were the same metric.
func TestOwnerReportShowsWindowAndTotals(t *testing.T) {
	s := setup(t)
	oldWon := saveDeal(t, s, "w1", map[string]any{"title": "Acme", "stage": "won", "currency": "BRL"})
	saveDeal(t, s, "w2", map[string]any{"title": "Globex", "stage": "won", "currency": "BRL"})
	saveDeal(t, s, "l1", map[string]any{"title": "Initech", "stage": "lost", "currency": "BRL"})
	backdate(t, s, oldWon, 30)
	r := ownerReportOf(t, s)
	if num(t, r, "won") != 1 || num(t, r, "lost") != 1 {
		t.Fatalf("window numbers changed: %v", r)
	}
	if num(t, r, "won_total") != 2 || num(t, r, "lost_total") != 1 {
		t.Fatalf("totals missing or wrong: %v", r)
	}
	text := r["text"].(string)
	if !strings.Contains(text, "last 7 days: 1 won, 1 lost") || !strings.Contains(text, "all time: 2 won, 1 lost") {
		t.Fatalf("text must label window and totals:\n%s", text)
	}
}

func historicalSchema() *crm.Schema {
	return &crm.Schema{Fields: []crm.FieldDef{{Key: "import_batch", Label: "Import batch", Type: "text"}}}
}

// A bulk historical load stamps updated_at with the load date, so it used to
// inflate "closed this week" and the summary. Marked opportunities are reported
// apart and leave the active funnel numbers alone.
func TestHistoricalImportIsReportedSeparately(t *testing.T) {
	s := setup(t)
	s.Brain.Schema = historicalSchema()
	saveDeal(t, s, "a1", map[string]any{"title": "Acme", "stage": "won", "currency": "BRL"})
	saveDeal(t, s, "a2", map[string]any{"title": "Globex", "stage": "lead", "currency": "BRL", "amount_minor": 50000})
	for i, st := range []string{"lost", "lost", "won"} {
		saveDeal(t, s, fmt.Sprintf("h%d", i), map[string]any{"title": fmt.Sprintf("[archive] Old %d", i), "stage": st, "currency": "BRL", "fields": map[string]any{"import_batch": "archive-2020"}})
	}
	r := ownerReportOf(t, s)
	if num(t, r, "won") != 1 || num(t, r, "lost") != 0 || num(t, r, "won_total") != 1 || num(t, r, "lost_total") != 0 {
		t.Fatalf("active funnel polluted by the historical load: %v", r)
	}
	if num(t, r, "historical_import", "total") != 3 || num(t, r, "historical_import", "won") != 1 || num(t, r, "historical_import", "lost") != 2 {
		t.Fatalf("historical block wrong: %v", r["historical_import"])
	}
	if !strings.Contains(r["text"].(string), "Historical import (outside the active funnel): 3") {
		t.Fatalf("text must show the load apart:\n%s", r["text"])
	}
	a := analyticsOf(t, s)
	if num(t, a, "category_counts", "won") != 1 || num(t, a, "category_counts", "lost") != 0 || num(t, a, "category_counts", "open") != 1 {
		t.Fatalf("category_counts must describe the active funnel: %v", a["category_counts"])
	}
	if num(t, a, "total_opportunities") != 5 || num(t, a, "active_opportunities") != 2 {
		t.Fatalf("totals: %v", a)
	}
	if num(t, a, "historical_import", "total") != 3 || num(t, a, "historical_import", "category_counts", "lost") != 2 || num(t, a, "historical_import", "category_counts", "won") != 1 {
		t.Fatalf("historical analytics: %v", a["historical_import"])
	}
}

// Unmarked workspaces must see no change in the numbers they already had.
func TestUnmarkedWorkspaceKeepsExistingNumbers(t *testing.T) {
	s := setup(t)
	saveDeal(t, s, "u1", map[string]any{"title": "Acme", "stage": "won", "currency": "BRL"})
	saveDeal(t, s, "u2", map[string]any{"title": "Globex", "stage": "lost", "currency": "BRL"})
	a := analyticsOf(t, s)
	if num(t, a, "category_counts", "won") != 1 || num(t, a, "category_counts", "lost") != 1 || num(t, a, "total_opportunities") != 2 {
		t.Fatalf("%v", a)
	}
	if num(t, a, "historical_import", "total") != 0 {
		t.Fatalf("no deal is marked: %v", a["historical_import"])
	}
}

// stage_counts only counts the default pipeline, which is zero for a workspace
// whose opportunities all live in a custom pipeline. The scope is now explicit
// and the all-pipelines view is additive, so existing consumers keep their keys.
func TestStageCountsScopeIsExplicit(t *testing.T) {
	s := setup(t)
	s.Brain.Schema = &crm.Schema{Pipelines: []crm.Pipeline{{ID: "talks", Name: "Talks", Kind: "sales", Stages: []crm.Stage{
		{ID: "intro", Name: "Intro", Category: "open"}, {ID: "won", Name: "Won", Category: "won"}, {ID: "lost", Name: "Lost", Category: "lost"},
	}}}}
	for i, st := range []string{"intro", "intro", "won", "lost"} {
		saveDeal(t, s, fmt.Sprintf("t%d", i), map[string]any{"title": fmt.Sprintf("Deal %d", i), "pipeline": "talks", "stage": st, "currency": "BRL"})
	}
	a := analyticsOf(t, s)
	if a["stage_counts_scope"] != "default_pipeline" {
		t.Fatalf("scope not declared: %v", a)
	}
	if num(t, a, "stage_counts", "won") != 0 {
		t.Fatalf("stage_counts keeps its default-pipeline meaning: %v", a["stage_counts"])
	}
	if num(t, a, "stage_counts_all_pipelines", "intro") != 2 || num(t, a, "stage_counts_all_pipelines", "won") != 1 || num(t, a, "stage_counts_all_pipelines", "lost") != 1 {
		t.Fatalf("all-pipelines view wrong: %v", a["stage_counts_all_pipelines"])
	}
}
