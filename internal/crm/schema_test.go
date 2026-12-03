package crm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func schemaConfig() Config {
	return Config{Mode: "native", Schema: &Schema{
		Pipelines: []Pipeline{{ID: "accounts", Name: "Customers", Kind: "account", Stages: []Stage{
			{"onboarding", "Onboarding", "open"}, {"active", "Active", "open"}, {"renewed", "Renewed", "won"}, {"churned", "Churned", "lost"}}}},
		Fields: []FieldDef{
			{Key: "segment", Type: "enum", Options: []string{"smb", "enterprise"}, Required: true, Pipelines: []string{"default"}},
			{Key: "contract_value", Type: "money"},
			{Key: "renewal_date", Type: "date", AlertDaysBefore: 30, Pipelines: []string{"accounts"}},
		}}}
}

func TestSchemaPipelinesFieldsAndDerivedCategory(t *testing.T) {
	c := schemaConfig()
	if e := ValidateSchema(c.Effective()); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []Schema{
		{Pipelines: []Pipeline{{ID: "x", Stages: []Stage{{"a", "", "won"}, {"b", "", "lost"}}}}},
		{Pipelines: []Pipeline{{ID: "Bad ID", Stages: []Stage{{"a", "", "open"}, {"b", "", "won"}}}}},
		{Fields: []FieldDef{{Key: "d", Type: "text", AlertDaysBefore: 3}}},
		{Fields: []FieldDef{{Key: "e", Type: "enum"}}},
	} {
		if ValidateSchema(bad) == nil {
			t.Fatal("invalid schema accepted", bad)
		}
	}
	s, _ := Open(filepath.Join(t.TempDir(), "crm.db"))
	defer s.DB.Close()
	run := func(key string, d Deal) (Deal, error) {
		r, e := s.Execute("a", c, Command{Key: key, Operation: "save_opportunity", Opportunity: &d})
		var out Deal
		if e == nil {
			json.Unmarshal(r.Value, &out)
		}
		return out, e
	}
	if _, e := run("missing", Deal{Title: "A", Stage: "lead", Currency: "BRL"}); e == nil {
		t.Fatal("required field ignored")
	}
	if _, e := run("enum", Deal{Title: "A", Stage: "lead", Currency: "BRL", Fields: map[string]any{"segment": "huge"}}); e == nil {
		t.Fatal("enum not enforced")
	}
	if _, e := run("unknown", Deal{Title: "A", Stage: "lead", Currency: "BRL", Fields: map[string]any{"segment": "smb", "nope": 1}}); e == nil {
		t.Fatal("unknown field accepted")
	}
	if _, e := run("money", Deal{Title: "A", Stage: "lead", Currency: "BRL", Fields: map[string]any{"segment": "smb", "contract_value": map[string]any{"amount_minor": 10, "currency": "brl"}}}); e == nil {
		t.Fatal("bad money accepted")
	}
	d, e := run("ok", Deal{Title: "A", Stage: "won", Category: "open", Currency: "BRL", Fields: map[string]any{"segment": "smb", "contract_value": map[string]any{"amount_minor": 5000, "currency": "BRL"}}})
	if e != nil || d.Category != "won" || d.Pipeline != "default" {
		t.Fatal("category must be derived, not chosen", d, e)
	}
	if _, e := run("stage", Deal{Title: "B", Pipeline: "accounts", Stage: "lead", Currency: "BRL"}); e == nil {
		t.Fatal("stage from another pipeline accepted")
	}
	acct, e := run("acct", Deal{Title: "B", Pipeline: "accounts", Stage: "renewed", Currency: "BRL"})
	if e != nil || acct.Category != "won" {
		t.Fatal(acct, e)
	}
	an, _ := s.Analytics()
	if *(an["closed_win_rate"].(*float64)) != 1 || an["category_counts"].(map[string]int)["won"] != 2 {
		t.Fatal("custom won stage not counted", an)
	}
}

func TestDateAlertSignalsHistoryTimelineAndEvents(t *testing.T) {
	c := schemaConfig()
	s, _ := Open(filepath.Join(t.TempDir(), "crm.db"))
	defer s.DB.Close()
	soon := time.Now().UTC().AddDate(0, 0, 10).Format("2006-01-02")
	far := time.Now().UTC().AddDate(0, 0, 90).Format("2006-01-02")
	r, e := s.Execute("cs", c, Command{Key: "a", Operation: "save_opportunity", Opportunity: &Deal{Title: "Acme account", Pipeline: "accounts", Stage: "onboarding", Currency: "BRL", NextAction: "Kickoff", Fields: map[string]any{"renewal_date": soon}}})
	if e != nil {
		t.Fatal(e)
	}
	var d Deal
	json.Unmarshal(r.Value, &d)
	s.Execute("cs", c, Command{Key: "b", Operation: "save_opportunity", Opportunity: &Deal{Title: "Later", Pipeline: "accounts", Stage: "active", Currency: "BRL", NextAction: "x", Fields: map[string]any{"renewal_date": far}}})
	mr, e := s.Execute("cs", c, Command{Key: "m", Operation: "monitor", Monitor: &MonitorInput{MaxSignals: 10}})
	if e != nil {
		t.Fatal(e)
	}
	sigs, _ := s.Signals()
	alerts := 0
	for _, sg := range sigs {
		if sg.Playbook == "date_field_alert:renewal_date" {
			alerts++
			if sg.OpportunityID != d.ID {
				t.Fatal("alert on wrong deal")
			}
		}
	}
	if alerts != 1 {
		t.Fatal("expected one renewal alert", string(mr.Value), sigs)
	}
	d.Stage = "active"
	r, _ = s.Execute("cs", c, Command{Key: "c", Operation: "save_opportunity", Opportunity: &d})
	json.Unmarshal(r.Value, &d)
	s.DB.Exec("UPDATE stage_history SET at='2026-01-01T00:00:00Z' WHERE from_stage=''")
	hist, _ := s.PipelineHistory(time.Now().AddDate(-2, 0, 0))
	found := false
	for _, h := range hist {
		if h.Pipeline == "accounts" && h.Stage == "onboarding" && h.Exited == 1 && h.AvgDaysInStage != nil && *h.AvgDaysInStage > 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("dwell time not derived", hist)
	}
	tl, e := s.Timeline(d.ID, "", 50)
	if e != nil || len(tl) != 2 || tl[0].Kind != "stage" || tl[0].Summary != "Stage onboarding → active (accounts)" {
		t.Fatal(tl, e)
	}
	batch, _ := s.FilteredEvents(EventFilter{Operations: []string{"monitor"}})
	if len(batch.Events) != 0 {
		batch, _ = s.FilteredEvents(EventFilter{Operations: []string{"save_opportunity"}, RecordIDs: []string{d.ID}})
	}
	if len(batch.Events) != 2 || batch.Cursor < batch.Events[1].ID {
		t.Fatal("filtered events", batch)
	}
}

func TestLoopbackWebhooksDeliverInOrderAndResume(t *testing.T) {
	var mu sync.Mutex
	got, fail := []string{}, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Event Event }
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		if fail && len(got) == 1 {
			fail = false
			w.WriteHeader(500)
			return
		}
		got = append(got, body.Event.Operation)
	}))
	defer srv.Close()
	if validateWebhooks([]Webhook{{URL: "http://example.com/hook"}}) == nil {
		t.Fatal("public webhook accepted")
	}
	c := Config{Mode: "native", Webhooks: []Webhook{{URL: srv.URL, Operations: []string{"save_opportunity", "plan_action"}}}}
	if validateWebhooks(c.Webhooks) != nil {
		t.Fatal("loopback rejected")
	}
	s, _ := Open(filepath.Join(t.TempDir(), "crm.db"))
	defer s.DB.Close()
	r, _ := s.Execute("a", c, Command{Key: "1", Operation: "save_opportunity", Opportunity: &Deal{Title: "x", Stage: "lead", Currency: "USD"}})
	var d Deal
	json.Unmarshal(r.Value, &d)
	s.Execute("a", c, Command{Key: "2", Operation: "monitor", Monitor: &MonitorInput{MaxSignals: 1}})
	s.Execute("a", c, Command{Key: "3", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "x", Body: "y"}})
	client := &http.Client{Timeout: time.Second}
	if n, e := s.DeliverWebhooks(c, client); e != nil || n != 1 {
		t.Fatal("first round should stop at the failure", n, e)
	}
	if n, e := s.DeliverWebhooks(c, client); e != nil || n != 1 {
		t.Fatal("second round resumes", n, e)
	}
	if n, _ := s.DeliverWebhooks(c, client); n != 0 {
		t.Fatal("redelivered")
	}
	if len(got) != 2 || got[0] != "save_opportunity" || got[1] != "plan_action" {
		t.Fatal(got)
	}
}
