package agent

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestCommunicationBudgetAndFocusedReads(t *testing.T) {
	s := phase0Fixture(t)
	full := s.Call("crm_status", []byte(`{"section":"all"}`))
	short := s.Call("crm_status", []byte(`{}`))
	a, _ := json.Marshal(full)
	b, _ := json.Marshal(short)
	if !full.OK || !short.OK || len(b)*2 >= len(a) {
		t.Fatalf("session must save at least 50%%: full=%d session=%d", len(a), len(b))
	}
	t.Logf("synthetic status bytes: all=%d session=%d saved=%.1f%%", len(a), len(b), 100*(1-float64(len(b))/float64(len(a))))
	writeNote(t, s.Brain.Root, "people/large.md", "id: large\ntype: person\ntitle: Large")
	// Unicode makes byte budgeting different from character budgeting.
	path := s.Brain.Root + "/people/large.md"
	raw := []byte("---\nid: large\ntype: person\ntitle: Large\n---\n" + strings.Repeat("界", 7000))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := s.Call("crm_get_entity", []byte(`{"id":"native:large"}`))
	if r.OK || r.Data != nil || r.Error.Code != "response_too_large" || r.Error.Retryable {
		t.Fatalf("unbounded read: %s", dump(r))
	}
	r = s.Call("crm_get_entity", []byte(`{"id":"native:large","output":{"fields":["entity.id","entity.name"]}}`))
	if !r.OK || strings.Contains(dump(r), "界") || !strings.Contains(dump(r), "native:large") {
		t.Fatal(dump(r))
	}
	r = s.Call("crm_get_entity", []byte(`{"id":"native:large","output":{"max_bytes":32768}}`))
	if !r.OK || !strings.Contains(dump(r), "界") {
		t.Fatal(dump(r))
	}
	denied := asAgent(s, map[string]string{}, nil).Call("crm_get_entity", []byte(`{"id":"native:large","output":{"fields":["entity.id"]}}`))
	if denied.OK || denied.Error.Code != "forbidden" {
		t.Fatal(dump(denied))
	}
}

func TestCommunicationDoesNotHideWritesOrPagination(t *testing.T) {
	s := phase0Fixture(t)
	for _, body := range []string{
		`{"key":"must-not-write","entity":{"kind":"person","name":"Never Created"},"output":{"fields":["value.id"]}}`,
		`{"key":"must-not-write","entity":{"kind":"person","name":"Never Created"},"output":{"max_bytes":512}}`,
	} {
		r := s.Call("crm_save_entity", []byte(body))
		if r.OK || r.Error.Code != "invalid_input" {
			t.Fatal(dump(r))
		}
	}
	r := s.Call("crm_search", []byte(`{"query":"Never Created"}`))
	if !r.OK || r.Data.(PageResult).Total != 0 {
		t.Fatal(dump(r))
	}
	r = s.Call("crm_search", []byte(`{"limit":1,"output":{"fields":["items.id"],"max_bytes":512}}`))
	b := dump(r)
	if !r.OK || !strings.Contains(b, "next_offset") || !strings.Contains(b, "total") || strings.Contains(b, "revision") {
		t.Fatal(b)
	}
	for _, args := range []string{`{"output":{"max_bytes":1}}`, `{"output":{"max_bytes":262145}}`, `{"output":{"fields":["items..id"]}}`, `{"output":{"unknown":1}}`} {
		r = s.Call("crm_search", []byte(args))
		if r.OK || r.Error.Code != "invalid_input" {
			t.Fatal(dump(r))
		}
	}
	// All mutating variants of mixed tools must bypass output limiting.
	for name, op := range map[string]string{"crm_actions": "dispatch", "crm_sources": "record", "crm_signals": "run_cycle", "crm_backups": "run", "crm_insights": "save", "crm_contacts": "merge", "crm_learning": "record_response"} {
		_, budget, err := prepareCommunication(name, json.RawMessage(`{"op":"`+op+`"}`))
		if err != nil || budget != nil {
			t.Fatalf("%s %s budgeted: %v", name, op, err)
		}
	}
}

func TestCommunicationPreservesReadAuditAndLocalizedRecovery(t *testing.T) {
	s := phase0Fixture(t)
	s.Brain.Language = "pt-BR"
	r := s.Call("crm_status", []byte(`{"section":"all","output":{"max_bytes":512}}`))
	if r.OK || r.Error.Code != "response_too_large" || !strings.Contains(r.Error.Recovery, "Restrinja") {
		t.Fatal(dump(r))
	}
	s.Brain.Access.ReadAuditRequired = true
	if _, err := s.Store.DB.Exec("DROP TABLE read_audit"); err != nil {
		t.Fatal(err)
	}
	r = s.Call("crm_get_entity", []byte(`{"id":"native:ana","output":{"fields":["entity.id"]}}`))
	if r.OK || r.Data != nil || r.Error.Code != "audit_unavailable" {
		t.Fatal(dump(r))
	}
}

func TestResourcesHaveAByteBudget(t *testing.T) {
	r, err := jsonResource("crm://playbooks", map[string]any{"text": strings.Repeat("界", 6000)})
	if r != nil || err == nil || !strings.Contains(err.Error(), "response_too_large") {
		t.Fatalf("unbounded resource: %+v %v", r, err)
	}
	r, err = jsonResource("crm://playbooks", map[string]any{"text": "synthetic"})
	if err != nil || len(r.Contents) != 1 || strings.Contains(r.Contents[0].Text, "\n") {
		t.Fatalf("resource JSON: %+v %v", r, err)
	}
}

func TestListOpportunitiesDefaultsToCompactSummary(t *testing.T) {
	s := phase0Fixture(t)
	note := strings.Repeat("follow up with the stakeholder about the draft. ", 30)
	for i := 0; i < 40; i++ {
		body, _ := json.Marshal(map[string]any{
			"key": "deal-" + strconv.Itoa(i),
			"opportunity": map[string]any{
				"title":        "Synthetic Deal " + strconv.Itoa(i),
				"stage":        "proposal",
				"currency":     "BRL",
				"amount_minor": 100000 + i,
				"next_action":  note,
			},
		})
		r := s.Call("crm_save_opportunity", body)
		if !r.OK {
			t.Fatalf("save %d: %s", i, dump(r))
		}
	}
	compact := s.Call("crm_list_opportunities", []byte(`{"limit":100}`))
	got, _ := json.Marshal(compact)
	if !compact.OK {
		t.Fatal(dump(compact))
	}
	if len(got) > DefaultResponseBytes {
		t.Fatalf("compact list exceeded budget: %d", len(got))
	}
	if strings.Contains(string(got), "next_action") || strings.Contains(string(got), "follow up with the stakeholder") {
		t.Fatal("compact list leaked bulky fields")
	}
	data, _ := compact.Data.(map[string]any)
	if data == nil {
		t.Fatalf("compact data type %T", compact.Data)
	}
	items, _ := data["items"].([]any)
	if len(items) != 40 || int(data["total"].(float64)) != 40 {
		t.Fatalf("expected 40 compact items, got %d total=%v", len(items), data["total"])
	}
	item, _ := items[0].(map[string]any)
	for _, k := range []string{"id", "title", "stage", "amount_minor", "currency", "updated_at"} {
		if item[k] == nil {
			t.Fatalf("missing %s in compact item: %v", k, item)
		}
	}
	full := s.Call("crm_list_opportunities", []byte(`{"limit":100,"output":{"fields":["items"],"max_bytes":262144}}`))
	fullRaw, _ := json.Marshal(full)
	if !full.OK {
		t.Fatal(dump(full))
	}
	if len(fullRaw) <= len(got) || !strings.Contains(string(fullRaw), "next_action") {
		t.Fatalf("full list should be larger and include next_action: compact=%d full=%d", len(got), len(fullRaw))
	}
	_, budget, err := prepareCommunication("crm_list_opportunities", json.RawMessage(`{}`))
	if err != nil || budget == nil || strings.Join(budget.Fields, ",") != strings.Join(DefaultListOpportunityFields, ",") {
		t.Fatalf("default fields: %v %v", budget, err)
	}
	_, budget, err = prepareCommunication("crm_list_opportunities", json.RawMessage(`{"output":{"fields":["items.id"]}}`))
	if err != nil || len(budget.Fields) != 1 || budget.Fields[0] != "items.id" {
		t.Fatalf("explicit fields should win: %v %v", budget, err)
	}
	_, budget, err = prepareCommunication("crm_list_opportunities", json.RawMessage(`{"rank_priority":true}`))
	if err != nil || budget == nil || len(budget.Fields) != 0 {
		t.Fatalf("rank_priority must keep recommendation fields: %v %v", budget, err)
	}
}
