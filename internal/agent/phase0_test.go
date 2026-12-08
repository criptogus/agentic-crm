package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func writeNote(t *testing.T, root, rel, front string) {
	t.Helper()
	p := filepath.Join(root, rel)
	os.MkdirAll(filepath.Dir(p), 0700)
	if e := os.WriteFile(p, []byte("---\n"+front+"\n---\nPrivate body text about "+rel+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
}

// Fixture: one public org, one confidential person (SECRETNAME), one board member
// (tag board), one note outside the allowed folder.
func phase0Fixture(t *testing.T) Service {
	s := setup(t)
	root := s.Brain.Root
	writeNote(t, root, "organizations/acme.md", "type: organization\ntitle: Acme Public\nid: acme\nindustry: retail")
	writeNote(t, root, "people/secret.md", "type: \"person\"\ntitle: SECRETNAME Person\nid: secret\nconfidentiality: confidential\nemail: secret@example.test")
	writeNote(t, root, "people/board.md", "type: person\ntitle: BOARDNAME Person\nid: board\ntags: [board, family]")
	writeNote(t, root, "people/ana.md", "type: person\ntitle: Ana Visible\nid: ana\nemail: ana@example.test\nphone: \"+55 31 99999-0000\"\nrole: CFO")
	return s
}

func asAgent(s Service, scopes map[string]string, brain *BrainProjection) Service {
	s.Principal = &Principal{ID: "marketing", Scopes: scopes, Brain: brain, Visibility: "all"}
	return s
}

func allRead() map[string]string {
	m := map[string]string{}
	for _, sc := range []string{"brain:read", "opportunities:read", "sources:read", "commitments:read", "actions:read", "intelligence:read", "signals:read", "analytics:read", "events:read", "health:read", "tasks:read", "backups:read"} {
		m[sc] = "allow"
	}
	return m
}

func dump(r Result) string { b, _ := json.Marshal(r); return string(b) }

func TestConfidentialAndProjectionHoldAcrossEveryReadPath(t *testing.T) {
	base := phase0Fixture(t)
	owner := base
	if r := owner.Call("crm_search", []byte(`{}`)); !strings.Contains(dump(r), "SECRETNAME") {
		t.Fatal("trusted local owner must still see confidential notes")
	}
	proj := &BrainProjection{AllowFolders: []string{"people"}, DenyTags: []string{"board"}, Fields: []string{"role"}}
	agent := asAgent(base, allRead(), proj)
	for _, tc := range []struct{ tool, args string }{
		{"crm_search", `{}`},
		{"crm_search", `{"query":"SECRETNAME"}`},
		{"crm_get_entity", `{"id":"native:secret"}`},
		{"crm_get_entity", `{"id":"native:board"}`},
		{"crm_get_entity", `{"id":"native:acme"}`},
		{"crm_get_context", `{"entity_id":"native:secret"}`},
		{"crm_insights", `{"op":"list"}`},
		{"crm_status", `{}`},
	} {
		out := dump(agent.Call(tc.tool, []byte(tc.args)))
		for _, leak := range []string{"SECRETNAME", "BOARDNAME", "Acme Public", "secret@example.test", "ana@example.test", "Private body text"} {
			if strings.Contains(out, leak) {
				t.Fatalf("%s %s leaked %q: %s", tc.tool, tc.args, leak, out)
			}
		}
	}
	r := agent.Call("crm_get_entity", []byte(`{"id":"native:ana"}`))
	out := dump(r)
	if !r.OK || !strings.Contains(out, "CFO") || strings.Contains(out, "99999") {
		t.Fatal("projection should keep role and drop phone/email/body", out)
	}
	// With the scope and no projection, confidential becomes visible.
	sc := allRead()
	sc["brain:read_confidential"] = "allow"
	if r := asAgent(base, sc, nil).Call("crm_get_entity", []byte(`{"id":"native:secret"}`)); !r.OK {
		t.Fatal("brain:read_confidential should unlock", r.Error)
	}
	// Linking a hidden entity to an opportunity is refused like a missing one.
	w := allRead()
	w["opportunities:write"] = "allow"
	if r := asAgent(base, w, proj).Call("crm_save_opportunity", []byte(`{"key":"k","opportunity":{"title":"x","stage":"lead","currency":"BRL","entity_id":"native:secret"}}`)); r.OK {
		t.Fatal("hidden entity linked")
	}
}

func TestReadAuditRecordsReadsAndRefusals(t *testing.T) {
	base := phase0Fixture(t)
	agent := asAgent(base, map[string]string{"brain:read": "allow"}, nil)
	agent.Call("crm_get_entity", []byte(`{"id":"native:ana"}`))
	agent.Call("crm_get_entity", []byte(`{"id":"native:secret"}`))
	agent.Call("crm_list_opportunities", []byte(`{}`))
	auditor := asAgent(base, map[string]string{"audit:read": "allow"}, nil)
	auditor.Principal.ID = "auditor"
	r := auditor.Call("crm_reports", []byte(`{"kind":"access_audit","audit":{"actor":"marketing"}}`))
	if !r.OK {
		t.Fatal(r.Error)
	}
	entries := r.Data.(map[string]any)["entries"].([]crm.ReadAudit)
	decisions := map[string]string{}
	for _, e := range entries {
		decisions[e.Tool+":"+e.RecordID] = e.Decision
	}
	if decisions["crm_get_entity:native:ana"] != "allow" || decisions["crm_get_entity:native:secret"] != "not_found" || decisions["crm_list_opportunities:"] != "forbidden" {
		t.Fatal(decisions)
	}
	if strings.Contains(dump(r), "Private body") {
		t.Fatal("audit stored content")
	}
	if r := agent.Call("crm_reports", []byte(`{"kind":"access_audit"}`)); r.OK {
		t.Fatal("audit readable without audit:read")
	}
}

// Every tool and operation refuses a principal with no scopes. New tools are
// covered automatically through Names; a tool that answers without any scope fails.
func TestScopeMatrixNoScopesNoData(t *testing.T) {
	base := phase0Fixture(t)
	nobody := asAgent(base, map[string]string{}, nil)
	ops := map[string][]string{
		"crm_revenue":   {"catalog", "product_history", "record_event", "commercial_history"},
		"crm_marketing": {"economics_snapshot", "economics_evidence"},
		"crm_sources":   {"list", "record"}, "crm_commitments": {"list", "save", "resolve"},
		"crm_actions": {"list", "plan", "approve", "dispatch", "outcome", "cancel", "claim", "activate", "retry", "record_historical", "reconcile_historical"},
		"crm_tasks":   {"list", "save"}, "crm_signals": {"list", "ack", "run_cycle"},
		"crm_insights": {"list", "reserve", "save"}, "crm_backups": {"status", "run", "record_upload"},
		"crm_reports":  {"summary", "analytics", "fulfillment", "scoreboard", "pipeline_history", "commercial", "unit_economics", "cac_reconciliation", "ltv_forecast", "ltv_monitor", "access_audit"},
		"crm_contacts": {"rules", "check_list", "optout", "takeover"},
		"crm_learning": {"messages", "record_response", "experiment", "assign", "experiments", "decide", "icp", "fit", "win_score", "offers", "recommendations", "record_nps", "nps", "nps_due", "review", "benchmark", "coach", "weekly", "relationship", "record_observation"},
	}
	for _, tool := range Names {
		variants := []string{`{}`}
		for _, op := range ops[tool] {
			field := "op"
			if tool == "crm_reports" {
				field = "kind"
			}
			variants = append(variants, `{"`+field+`":"`+op+`"}`)
		}
		if tool == "crm_get_context" {
			variants = []string{`{"opportunity_id":"x"}`, `{"entity_id":"native:ana"}`, `{"source_id":"x"}`}
		}
		if tool == "crm_get_entity" {
			variants = []string{`{"id":"native:ana"}`}
		}
		for _, v := range variants {
			r := nobody.Call(tool, []byte(v))
			if r.OK {
				t.Errorf("%s %s answered without scopes: %s", tool, v, dump(r))
				continue
			}
			if c := r.Error.Code; c != "forbidden" && c != "invalid_input" {
				t.Errorf("%s %s: expected forbidden, got %s", tool, v, c)
			}
			if strings.Contains(dump(r), "Ana Visible") {
				t.Errorf("%s leaked data in an error", tool)
			}
		}
	}
}

func TestEventsHideOtherTeamsRecords(t *testing.T) {
	base := setup(t)
	sales := base
	sales.Principal = &Principal{ID: "north", Visibility: "team", Team: "north", Scopes: map[string]string{"opportunities:write": "allow", "opportunities:read": "allow", "actions:plan": "allow", "actions:read": "allow", "events:read": "allow"}}
	other := base
	other.Principal = &Principal{ID: "south", Visibility: "team", Team: "south", Scopes: sales.Principal.Scopes}
	dir := map[string]Member{"north": sales.Principal.member(), "south": other.Principal.member()}
	sales.Principal.directory, other.Principal.directory = dir, dir
	r := sales.Call("crm_save_opportunity", []byte(`{"key":"o","opportunity":{"title":"North deal","stage":"lead","currency":"BRL"}}`))
	if !r.OK {
		t.Fatal(r.Error)
	}
	var d crm.Deal
	json.Unmarshal(r.Data.(crm.CommandResult).Value, &d)
	if r := sales.Call("crm_actions", []byte(`{"op":"plan","key":"p","plan":{"opportunity_id":"`+d.ID+`","channel":"email","recipient":"x@example.test","body":"hi"}}`)); !r.OK {
		t.Fatal(r.Error)
	}
	if own := sales.Call("crm_events", []byte(`{}`)); len(own.Data.(crm.EventBatch).Events) < 2 {
		t.Fatal("owner team should see its own events", dump(own))
	}
	ev := other.Call("crm_events", []byte(`{}`))
	if !ev.OK {
		t.Fatal(ev.Error)
	}
	for _, e := range ev.Data.(crm.EventBatch).Events {
		if e.Actor == "north" {
			t.Fatalf("event of another team leaked: %+v", e)
		}
	}
}

func TestModulesAndSearchFields(t *testing.T) {
	base := phase0Fixture(t)
	base.Brain.Modules = map[string]bool{"outbound": false}
	if r := base.Call("crm_actions", []byte(`{}`)); r.OK || r.Error.Code != "module_disabled" {
		t.Fatal("disabled module answered", r)
	}
	if r := base.Call("crm_reports", []byte(`{}`)); !r.OK && r.Error.Code == "module_disabled" {
		t.Fatal("enabled module blocked")
	}
	r := base.Call("crm_search", []byte(`{"query":"Ana","fields":["role","phone","industry"]}`))
	out := dump(r)
	if !strings.Contains(out, `"role":"CFO"`) || strings.Contains(out, "Private body") {
		t.Fatal(out)
	}
}

func TestOutboundAndLearningTools(t *testing.T) {
	s := setup(t)
	s.Principal = &Principal{ID: "sdr", Role: "sdr"}
	expandRole(s.Principal)
	s.Principal.Visibility = "all"
	r := s.Call("crm_contacts", []byte(`{"op":"check_list","contacts":[{"ref":"1","email":"new@x.test"}]}`))
	if !r.OK || !strings.Contains(dump(r), `"status":"ok"`) {
		t.Fatal(dump(r))
	}
	if r = s.Call("crm_contacts", []byte(`{"op":"optout","key":"o","optout":{"recipient":"new@x.test"}}`)); !r.OK {
		t.Fatal(r.Error)
	}
	if r = s.Call("crm_contacts", []byte(`{"op":"check_list","contacts":[{"ref":"1","email":"NEW@x.test"}]}`)); !strings.Contains(dump(r), "opted_out") {
		t.Fatal(dump(r))
	}
	if r = s.Call("crm_learning", []byte(`{"op":"experiment","key":"x","experiment":{"name":"t","hypothesis":"h","variants":["a","b"],"metric":"reply"}}`)); !r.OK {
		t.Fatal(r.Error)
	}
	for _, op := range []string{"messages", "experiments", "icp", "benchmark", "weekly"} {
		if r = s.Call("crm_learning", []byte(`{"op":"`+op+`"}`)); !r.OK {
			t.Fatal(op, r.Error)
		}
	}
	lead := s
	lead.Principal = &Principal{ID: "leads", Role: "lead_gen"}
	expandRole(lead.Principal)
	if r = lead.Call("crm_learning", []byte(`{"op":"experiment","key":"y","experiment":{"name":"t","hypothesis":"h","variants":["a","b"],"metric":"reply"}}`)); r.OK {
		t.Fatal("lead_gen created an experiment")
	}
}

func TestRecoveryInPortuguese(t *testing.T) {
	s := setup(t)
	s.Brain.Language = "pt-BR"
	s.Principal = &Principal{ID: "x", Scopes: map[string]string{}}
	r := s.Call("crm_search", []byte(`{}`))
	if r.OK || r.Error.Code != "forbidden" || !strings.Contains(r.Error.Recovery, "permissão") {
		t.Fatal(dump(r))
	}
	for code := range recoveryPT {
		if strings.TrimSpace(recoveryPT[code]) == "" {
			t.Fatal(code)
		}
	}
}

func TestEventsApplyBrainProjectionWithoutOpportunityRestrictions(t *testing.T) {
	base := phase0Fixture(t)
	for _, id := range []string{"native:ana", "native:secret", "native:board", "native:acme", "native:deleted"} {
		_, err := base.Store.DB.Exec("INSERT INTO command_events(actor,operation,command_key,request_hash,record_id,at) VALUES('owner','save_entity',?,'hash',?,'2026-12-01T00:00:00Z')", id, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	reader := asAgent(base, allRead(), &BrainProjection{AllowFolders: []string{"people"}, DenyTags: []string{"board"}})
	result := reader.Call("crm_events", []byte(`{}`))
	if !result.OK {
		t.Fatal(result.Error)
	}
	events := result.Data.(crm.EventBatch).Events
	if len(events) != 1 || events[0].RecordID != "native:ana" {
		t.Fatalf("hidden entities leaked: %+v", events)
	}
}

func TestEventsFailClosedForMissingCorruptAndPrivateRecords(t *testing.T) {
	base := setup(t)
	for _, record := range []struct{ id, payload string }{
		{"corrupt", `{`}, {"unlinked", `{"id":"unlinked"}`},
		{"orphan", `{"id":"orphan","payload":{"opportunity_id":"deleted"}}`},
	} {
		if _, err := base.Store.DB.Exec("INSERT INTO actions(id,payload,state) VALUES(?,?,'ready')", record.id, record.payload); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"corrupt", "unlinked", "orphan", "deleted"} {
		if _, err := base.Store.DB.Exec("INSERT INTO command_events(actor,operation,command_key,request_hash,record_id,at) VALUES('owner','plan_action',?,'hash',?,'2026-12-01T00:00:00Z')", id, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := base.Store.DB.Exec(`INSERT INTO sources(id,external_ref,revision,payload) VALUES('private','private','rev','{"id":"private","visibility":"private","actor":"other"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := base.Store.DB.Exec("INSERT INTO command_events(actor,operation,command_key,request_hash,record_id,at) VALUES('other','record_source','private','hash','private','2026-12-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	reader := asAgent(base, allRead(), nil)
	result := reader.Call("crm_events", []byte(`{}`))
	if !result.OK {
		t.Fatal(result.Error)
	}
	if events := result.Data.(crm.EventBatch).Events; len(events) != 0 {
		t.Fatalf("unresolvable/private records leaked: %+v", events)
	}
}

func TestReadAuditTracksReturnedRecordsWithoutContent(t *testing.T) {
	base := phase0Fixture(t)
	reader := asAgent(base, allRead(), nil)
	if r := reader.Call("crm_search", []byte(`{"query":"Ana"}`)); !r.OK {
		t.Fatal(r.Error)
	}
	rows, err := base.Store.ReadAuditLog(crm.AuditFilter{RecordID: "native:ana"})
	if err != nil || len(rows) != 1 || rows[0].Tool != "crm_search" {
		t.Fatalf("search disclosure absent: %+v %v", rows, err)
	}
	for _, tc := range []struct {
		tool  string
		items any
	}{
		{"crm_actions", []crm.Action{{ID: "action-a", Input: crm.ActionInput{Body: "PRIVATE-CONTENT"}}}},
		{"crm_tasks", []crm.Task{{ID: "task-a", Title: "PRIVATE-CONTENT"}}},
		{"crm_signals", []crm.Signal{{ID: "signal-a"}}},
	} {
		reader.audit(tc.tool, []byte(`{"op":"list"}`), Result{OK: true, Data: PageResult{Items: tc.items}})
		rows, err := base.Store.ReadAuditLog(crm.AuditFilter{Actor: "marketing"})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.Tool == tc.tool && row.RecordID != "" {
				found = true
			}
		}
		encoded, _ := json.Marshal(rows)
		if !found || strings.Contains(string(encoded), "PRIVATE-CONTENT") {
			t.Fatalf("incorrect audit: %s", encoded)
		}
	}
	// Metadata with its own ID must never be interpreted as another disclosed record.
	ids := map[string]bool{}
	auditRecordIDs(crm.Entity{ID: "entity", Metadata: map[string]any{"id": "PRIVATE-CONTENT"}}, ids)
	if len(ids) != 1 || !ids["entity"] {
		t.Fatal(ids)
	}
	Service{}.audit("crm_get_entity", []byte(`{}`), failure("forbidden", "denied", ""))
}

func TestProjectionRecordDenyRules(t *testing.T) {
	for _, tc := range []struct {
		name, file, front string
		projection        BrainProjection
	}{
		{"folder", "people/private/folder.md", "id: folder\ntype: person\ntitle: Folder Hidden", BrainProjection{AllowFolders: []string{"people"}, DenyFolders: []string{"people/private"}}},
		{"id", "people/id.md", "id: idhidden\ntype: person\ntitle: ID Hidden", BrainProjection{DenyIDs: []string{"native:idhidden"}}},
		{"scalar", "people/scalar.md", "id: scalar\ntype: person\ntitle: Scalar Hidden\ncompany: Acme Holdings", BrainProjection{DenyValues: map[string][]string{"company": {"  ACME HOLDINGS "}}}},
		{"list", "people/list.md", "id: listhidden\ntype: person\ntitle: List Hidden\nrelationship: [friend, family]", BrainProjection{DenyValues: map[string][]string{"relationship": {" FAMILY "}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := phase0Fixture(t)
			writeNote(t, base.Brain.Root, tc.file, tc.front)
			id := map[string]string{"folder": "native:folder", "id": "native:idhidden", "scalar": "native:scalar", "list": "native:listhidden"}[tc.name]
			if _, err := base.Store.DB.Exec("INSERT INTO command_events(actor,operation,command_key,request_hash,record_id,at) VALUES('owner','save_entity',?,'hash',?,'2026-12-01T00:00:00Z')", id, id); err != nil {
				t.Fatal(err)
			}
			created := base.Call("crm_save_opportunity", []byte(`{"key":"owner-deal","opportunity":{"title":"Public Deal","stage":"lead","currency":"BRL","entity_id":"`+id+`"}}`))
			if !created.OK {
				t.Fatal(dump(created))
			}
			var deal crm.Deal
			if err := json.Unmarshal(created.Data.(crm.CommandResult).Value, &deal); err != nil {
				t.Fatal(err)
			}
			scopes := allRead()
			scopes["opportunities:write"] = "allow"
			a := asAgent(base, scopes, &tc.projection)
			for _, call := range []struct{ tool, args string }{{"crm_search", `{}`}, {"crm_get_entity", `{"id":"` + id + `"}`}, {"crm_get_context", `{"entity_id":"` + id + `"}`}, {"crm_insights", `{"op":"list"}`}, {"crm_events", `{}`}, {"crm_save_opportunity", `{"key":"deny","opportunity":{"title":"x","stage":"lead","currency":"BRL","entity_id":"` + id + `"}}`}} {
				r := a.Call(call.tool, []byte(call.args))
				out := dump(r)
				if strings.Contains(out, id) || strings.Contains(out, "Hidden") {
					t.Errorf("%s leaked: %s", call.tool, out)
				}
				if (call.tool == "crm_get_entity" || call.tool == "crm_get_context") && (r.OK || r.Error.Code != "not_found") {
					t.Errorf("%s: %s", call.tool, out)
				}
				if call.tool == "crm_save_opportunity" && r.OK {
					t.Errorf("hidden link accepted: %s", out)
				}
			}
			brief := a.Call("crm_get_context", []byte(`{"opportunity_id":"`+deal.ID+`"}`))
			if strings.Contains(dump(brief), "Hidden") {
				t.Errorf("brief leaked hidden entity: %s", dump(brief))
			}
			if r := a.Call("crm_get_entity", []byte(`{"id":"native:ana"}`)); !r.OK {
				t.Fatalf("visible record: %s", dump(r))
			}
		})
	}
}

func TestProjectionValidation(t *testing.T) {
	for _, p := range []*BrainProjection{
		{DenyFolders: []string{"../private"}}, {DenyFolders: []string{"/private"}}, {AllowFolders: []string{"/private"}},
		{DenyValues: map[string][]string{"bad field": {"x"}}}, {DenyValues: map[string][]string{strings.Repeat("x", 65): {"x"}}},
		{DenyValues: map[string][]string{"field": make([]string, 51)}},
	} {
		if err := validateProjection(p); err == nil {
			t.Errorf("accepted invalid projection: %+v", p)
		}
	}
	fields := map[string][]string{}
	for i := 0; i < 21; i++ {
		fields[strings.Repeat("x", i+1)] = []string{"x"}
	}
	if err := validateProjection(&BrainProjection{DenyValues: fields}); err == nil {
		t.Error("accepted too many fields")
	}
}

func TestCommercialHistoryAuditsHistoricalBuyingContacts(t *testing.T) {
	ids := map[string]bool{}
	auditRecordIDs(crm.CommercialHistory{Customer: "customer", Events: []crm.CommercialEvent{{ID: "event", BuyingContacts: []string{"buyer"}, Input: crm.CommercialEventInput{OpportunityID: "deal", Beneficiary: "branch", Evidence: []crm.Evidence{{ID: "proof"}}}}}}, ids)
	for _, id := range []string{"customer", "event", "buyer", "deal", "branch", "proof"} {
		if !ids[id] {
			t.Fatal("missing read-audit identity", id)
		}
	}
}

func TestEvidenceSourceFilterRejectsProjectedOpportunityContacts(t *testing.T) {
	base := phase0Fixture(t)
	deal, err := base.Store.SaveWith(base.Brain.Effective(), crm.Deal{Title: "Synthetic linked source", Stage: "lead", Currency: "USD", EntityID: "native:acme", ContactIDs: []string{"native:ana", "native:board"}})
	if err != nil {
		t.Fatal(err)
	}
	scopes := allRead()
	scopes["brain:read_confidential"] = "allow"
	agent := asAgent(base, scopes, &BrainProjection{DenyIDs: []string{"native:board"}}).withView()
	filter, err := agent.evidenceSourceFilter(nil)
	if err != nil {
		t.Fatal(err)
	}
	src := crm.Source{ID: "proof", Visibility: "shared", OpportunityID: deal.ID}
	if filter(src) {
		t.Fatal("source with empty entity IDs exposed hidden opportunity contact")
	}
	unrestricted := asAgent(base, scopes, nil).withView()
	filter, err = unrestricted.evidenceSourceFilter(nil)
	if err != nil || !filter(src) {
		t.Fatal("authorized evidence hidden", err)
	}
}
