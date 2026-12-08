package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestPeopleTeamsVisibilityAndScheduledActionIsolation(t *testing.T) {
	type spec struct{ id, role, person, team, vis string }
	specs := []spec{
		{"ana_sdr", "sdr", "Ana", "south", ""},
		{"ana_sales", "sales", "Ana", "south", "own"},
		{"bia_sales", "sales", "Bia", "south", ""},
		{"caio_sales", "sales", "Caio", "north", ""},
		{"boss", "crm_manager", "Gus", "", ""},
	}
	p := Policy{}
	for _, sp := range specs {
		h := sha256.Sum256([]byte("t-" + sp.id))
		p.Principals = append(p.Principals, Principal{ID: sp.id, Role: sp.role, Person: sp.person, Team: sp.team, Visibility: sp.vis, TokenSHA256: hex.EncodeToString(h[:])})
	}
	raw, _ := json.Marshal(p)
	path := filepath.Join(t.TempDir(), "policy.json")
	os.WriteFile(path, raw, 0600)
	policy, e := LoadPolicy(path)
	if e != nil {
		t.Fatal(e)
	}
	base := setup(t)
	as := func(id string) Service {
		who, e := policy.Authenticate("t-" + id)
		if e != nil {
			t.Fatal(e)
		}
		s := base
		s.Principal = who
		return s
	}
	call := func(id, tool string, payload any) Result {
		b, _ := json.Marshal(payload)
		return as(id).Call(tool, b)
	}
	value := func(r Result, out any) {
		if !r.OK {
			t.Fatalf("%+v", r.Error)
		}
		json.Unmarshal(r.Data.(crm.CommandResult).Value, out)
	}
	total := func(id string) int {
		r := call(id, "crm_list_opportunities", map[string]any{})
		if !r.OK {
			t.Fatalf("%+v", r.Error)
		}
		switch d := r.Data.(type) {
		case PageResult:
			return d.Total
		case map[string]any:
			switch n := d["total"].(type) {
			case float64:
				return int(n)
			case int:
				return n
			}
		}
		t.Fatalf("unexpected list data %T", r.Data)
		return 0
	}
	var south, north, bias crm.Deal
	value(call("ana_sdr", "crm_save_opportunity", SaveOpportunityCall{Key: "s", Opportunity: crm.Deal{Title: "South deal", Stage: "lead", Currency: "BRL", Amount: 100}}), &south)
	value(call("caio_sales", "crm_save_opportunity", SaveOpportunityCall{Key: "n", Opportunity: crm.Deal{Title: "North deal", Stage: "proposal", Currency: "BRL", Amount: 900}}), &north)
	value(call("bia_sales", "crm_save_opportunity", SaveOpportunityCall{Key: "b", Opportunity: crm.Deal{Title: "Bia deal", Stage: "lead", Currency: "BRL"}}), &bias)

	if total("bia_sales") != 2 || total("caio_sales") != 1 || total("boss") != 3 || total("ana_sales") != 1 {
		t.Fatal("visibility counts wrong", total("bia_sales"), total("caio_sales"), total("boss"), total("ana_sales"))
	}

	// Scheduled action isolation regression check: North team cannot read or cancel South's scheduled action!
	var southScheduled crm.Action
	value(call("ana_sdr", "crm_actions", ActionsInput{Op: "plan", Key: "sched-south", Plan: &crm.ActionInput{
		OpportunityID: south.ID, Channel: "whatsapp", Recipient: "+55-secret-south", Body: "Confidential South pitch", ScheduledFor: "2030-01-01T00:00:00Z",
	}}), &southScheduled)
	if r := call("caio_sales", "crm_actions", ActionsInput{Op: "list"}); r.Data.(PageResult).Total != 0 {
		t.Fatal("scheduled action leaked across teams", r.Data)
	}
	if r := call("caio_sales", "crm_actions", ActionsInput{Op: "cancel", Key: "steal-cancel", Cancel: &crm.CancelInput{ID: southScheduled.ID}}); r.OK || r.Error.Code != "not_found" {
		t.Fatal("other team canceled a hidden scheduled action!", r)
	}

	// Hidden records cannot be read or referenced by ID.
	if r := call("caio_sales", "crm_get_context", ContextInput{OpportunityID: south.ID}); r.OK || r.Error.Code != "not_found" {
		t.Fatal("context leaked", r)
	}
	if r := call("caio_sales", "crm_actions", ActionsInput{Op: "plan", Key: "p", Plan: &crm.ActionInput{OpportunityID: south.ID, Channel: "email", Recipient: "x", Body: "y"}}); r.OK || r.Error.Code != "not_found" {
		t.Fatal("hidden opportunity referenced", r)
	}

	// Private source: Ana's record stays with Ana; commitments from it are visible to her team, but private title never leaks on teammate timeline.
	var src crm.Source
	value(call("ana_sdr", "crm_sources", SourcesInput{Op: "record", Key: "src", Source: &crm.SourceInput{
		Kind: "meeting", ExternalRef: "m1", OpportunityID: south.ID, Title: "Private 1:1 salary note", OccurredAt: "2026-12-01T10:00:00Z", Text: "We will send the case study tomorrow.", Visibility: "private",
	}}), &src)
	value(call("ana_sdr", "crm_commitments", CommitmentsInput{Op: "save", Key: "cm", Save: &crm.CommitmentsInput{
		OpportunityID: south.ID, SourceID: src.ID, Items: []crm.CommitmentInput{{Owner: "us", Description: "Send case study", Confidence: .9, Evidence: []crm.Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the case study"}}}},
	}}), &struct{}{})
	if r := call("ana_sales", "crm_get_context", ContextInput{SourceID: src.ID}); !r.OK {
		t.Fatal("same person cannot read own private source", r.Error)
	}
	if r := call("bia_sales", "crm_get_context", ContextInput{SourceID: src.ID}); r.OK {
		t.Fatal("private source leaked to teammate")
	}
	biaCtx, _ := json.Marshal(call("bia_sales", "crm_get_context", ContextInput{OpportunityID: south.ID}).Data)
	if strings.Contains(string(biaCtx), "Private 1:1 salary note") {
		t.Fatal("private source title leaked on teammate timeline", string(biaCtx))
	}
	if r := call("bia_sales", "crm_commitments", CommitmentsInput{Op: "list"}); r.Data.(PageResult).Total != 1 {
		t.Fatal("team should see commitments extracted from a private source")
	}
	if r := call("caio_sales", "crm_commitments", CommitmentsInput{Op: "list"}); r.Data.(PageResult).Total != 0 {
		t.Fatal("other team saw commitments")
	}

	// Cross-team handoff recorded on timeline; replay still works.
	handoff := south
	handoff.Owner = "caio_sales"
	value(call("ana_sdr", "crm_save_opportunity", SaveOpportunityCall{Key: "handoff", Opportunity: handoff}), &south)
	if r := call("ana_sdr", "crm_save_opportunity", SaveOpportunityCall{Key: "handoff", Opportunity: handoff}); !r.OK || !r.Data.(crm.CommandResult).Replayed {
		t.Fatal("replay after cross-team handoff", r.Error)
	}
	if total("caio_sales") != 2 || total("bia_sales") != 1 {
		t.Fatal("handoff did not move visibility")
	}
	tl := call("boss", "crm_get_context", ContextInput{OpportunityID: south.ID})
	b, _ := json.Marshal(tl.Data)
	if !strings.Contains(string(b), `"kind":"handoff"`) || !strings.Contains(string(b), "ana_sdr → caio_sales") {
		t.Fatal("handoff missing from timeline", string(b))
	}

	sb := call("boss", "crm_reports", ReportsInput{Kind: "scoreboard", GroupBy: "team"})
	rows := sb.Data.(map[string]any)["rows"].([]ScoreRow)
	teams := map[string]ScoreRow{}
	for _, r := range rows {
		teams[r.Group] = r
	}
	if teams["north"].Opportunities["open"] != 2 || teams["north"].OpenValue["BRL"] != 1000 || teams["south"].Opportunities["open"] != 1 {
		t.Fatal(rows)
	}
}
