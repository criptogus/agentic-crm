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

// Two teams, three people, five agents in one workspace.
func TestPeopleTeamsVisibility(t *testing.T) {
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
	cmd := func(id, key, op, field string, payload any) Result {
		b, _ := json.Marshal(map[string]any{"key": key, "operation": op, field: payload})
		return as(id).Call("crm_execute_command", b)
	}
	value := func(r Result, out any) {
		if !r.OK {
			t.Fatalf("%+v", r.Error)
		}
		json.Unmarshal(r.Data.(crm.CommandResult).Value, out)
	}
	total := func(id string) int {
		r := as(id).Call("crm_list_opportunities", []byte(`{}`))
		return r.Data.(PageResult).Total
	}
	var south, north, bias crm.Deal
	value(cmd("ana_sdr", "s", "save_opportunity", "opportunity", crm.Deal{Title: "South deal", Stage: "lead", Currency: "BRL", Amount: 100}), &south)
	value(cmd("caio_sales", "n", "save_opportunity", "opportunity", crm.Deal{Title: "North deal", Stage: "proposal", Currency: "BRL", Amount: 900}), &north)
	value(cmd("bia_sales", "b", "save_opportunity", "opportunity", crm.Deal{Title: "Bia deal", Stage: "lead", Currency: "BRL"}), &bias)

	if total("bia_sales") != 2 || total("caio_sales") != 1 || total("boss") != 3 {
		t.Fatal("team visibility wrong", total("bia_sales"), total("caio_sales"), total("boss"))
	}
	// own: Ana's sales agent sees Ana's SDR deal but not Bia's.
	if total("ana_sales") != 1 {
		t.Fatal("own visibility should cover same person's agents only", total("ana_sales"))
	}
	// Hidden records cannot be read or referenced by ID.
	if r := as("caio_sales").Call("crm_get_brief", []byte(`{"id":"`+south.ID+`"}`)); r.OK || r.Error.Code != "not_found" {
		t.Fatal("brief leaked", r)
	}
	if r := cmd("caio_sales", "p", "plan_action", "action", crm.ActionInput{OpportunityID: south.ID, Channel: "email", Recipient: "x", Body: "y"}); r.OK || r.Error.Code != "not_found" {
		t.Fatal("hidden opportunity referenced", r)
	}
	// Private source: Ana's record stays with Ana; commitments from it are visible to her team.
	var src crm.Source
	value(cmd("ana_sdr", "src", "record_source", "source", crm.SourceInput{Kind: "meeting", ExternalRef: "m1", OccurredAt: "2026-12-01T10:00:00Z", Text: "We will send the case study tomorrow.", Visibility: "private"}), &src)
	value(cmd("ana_sdr", "cm", "save_commitments", "commitments", crm.CommitmentsInput{OpportunityID: south.ID, SourceID: src.ID, Items: []crm.CommitmentInput{{Owner: "us", Description: "Send case study", Confidence: .9, Evidence: []crm.Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the case study"}}}}}), &struct{}{})
	if r := as("ana_sales").Call("crm_get_source", []byte(`{"id":"`+src.ID+`"}`)); !r.OK {
		t.Fatal("same person cannot read own private source", r.Error)
	}
	if r := as("bia_sales").Call("crm_get_source", []byte(`{"id":"`+src.ID+`"}`)); r.OK {
		t.Fatal("private source leaked to teammate")
	}
	if r := as("bia_sales").Call("crm_list_commitments", []byte(`{}`)); r.Data.(PageResult).Total != 1 {
		t.Fatal("team should see commitments extracted from a private source")
	}
	if r := as("caio_sales").Call("crm_list_commitments", []byte(`{}`)); r.Data.(PageResult).Total != 0 {
		t.Fatal("other team saw commitments")
	}
	// Handoff between people across teams, recorded on the timeline; replay still works.
	handoff := south
	handoff.Owner = "caio_sales"
	value(cmd("ana_sdr", "handoff", "save_opportunity", "opportunity", handoff), &south)
	if r := cmd("ana_sdr", "handoff", "save_opportunity", "opportunity", handoff); !r.OK || !r.Data.(crm.CommandResult).Replayed {
		t.Fatal("replay after cross-team handoff", r.Error)
	}
	if total("caio_sales") != 2 || total("bia_sales") != 1 {
		t.Fatal("handoff did not move visibility")
	}
	tl := as("boss").Call("crm_timeline", []byte(`{"opportunity_id":"`+south.ID+`"}`))
	b, _ := json.Marshal(tl.Data)
	if !strings.Contains(string(b), `"kind":"handoff"`) || !strings.Contains(string(b), "ana_sdr → caio_sales") {
		t.Fatal("handoff missing from timeline", string(b))
	}
	// Scoreboards respect visibility and group by person or team.
	sb := as("boss").Call("crm_scoreboard", []byte(`{"group_by":"team"}`))
	rows := sb.Data.(map[string]any)["rows"].([]ScoreRow)
	teams := map[string]ScoreRow{}
	for _, r := range rows {
		teams[r.Group] = r
	}
	if teams["north"].Opportunities["open"] != 2 || teams["north"].OpenValue["BRL"] != 1000 || teams["south"].Opportunities["open"] != 1 {
		t.Fatal(rows)
	}
	sb = as("bia_sales").Call("crm_scoreboard", []byte(`{"group_by":"person"}`))
	for _, r := range sb.Data.(map[string]any)["rows"].([]ScoreRow) {
		if r.Group != "Bia" {
			t.Fatal("scoreboard leaked another team", r.Group)
		}
	}
	dir := as("bia_sales").Call("crm_directory", []byte(`{}`))
	if b, _ := json.Marshal(dir.Data); strings.Contains(string(b), "token") && strings.Contains(string(b), "sha256") {
		t.Fatal("directory exposes token digests")
	}
	who := as("ana_sales").Call("crm_whoami", []byte(`{}`)).Data.(map[string]any)
	if who["person"] != "Ana" || who["visibility"] != "own" {
		t.Fatal(who)
	}
}
