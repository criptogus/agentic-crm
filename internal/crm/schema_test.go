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

func alertDays(n int) *int { return &n }

func schemaConfig() Config {
	return Config{Mode: "native", Schema: &Schema{
		Pipelines: []Pipeline{{ID: "accounts", Name: "Customers", Kind: "account", Stages: []Stage{
			{"onboarding", "Onboarding", "open"}, {"active", "Active", "open"}, {"renewed", "Renewed", "won"}, {"churned", "Churned", "lost"}}}},
		Fields: []FieldDef{
			{Key: "segment", Type: "enum", Options: []string{"smb", "enterprise"}, Required: true, Pipelines: []string{"default"}},
			{Key: "contract_value", Type: "money"},
			{Key: "renewal_date", Type: "date", AlertDaysBefore: alertDays(30), Pipelines: []string{"accounts"}},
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
		{Fields: []FieldDef{{Key: "d", Type: "text", AlertDaysBefore: alertDays(3)}}},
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
		if sg.Rule == "date_field_alert:renewal_date" {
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

func TestTypedFieldsRejectMalformedValues(t *testing.T) {
	enum := FieldDef{Key: "choice", Type: "enum", Options: []string{"", "yes"}}
	for _, value := range []any{false, float64(0), map[string]any{}} {
		if _, err := checkField(enum, value); err == nil {
			t.Errorf("enum accepted non-string %#v", value)
		}
	}
	if value, err := checkField(enum, ""); err != nil || value != "" {
		t.Fatalf("explicit empty enum option rejected: %v %v", value, err)
	}
	money := FieldDef{Key: "value", Type: "money"}
	for _, raw := range []string{
		`{"currency":"USD"}`, `{"amount_minor":0}`, `{"amount_minor":null,"currency":"USD"}`,
		`{"amount_minor":0,"currency":null}`, `{"amount_minor":0,"currency":"123"}`,
		`{"amount_minor":0,"currency":"US$"}`, `{"amount_minor":0,"currency":"usd"}`,
		`{"amount_minor":0,"currency":"€"}`, `{"amount_minor":1.5,"currency":"USD"}`,
	} {
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			t.Fatal(err)
		}
		if _, err := checkField(money, value); err == nil {
			t.Errorf("accepted malformed money %s", raw)
		}
	}
	if _, err := checkField(money, map[string]any{"amount_minor": 0, "currency": "USD"}); err != nil {
		t.Fatalf("explicit zero money rejected: %v", err)
	}
}

func TestZeroDayDateAlerts(t *testing.T) {
	var schema Schema
	if err := json.Unmarshal([]byte(`{"fields":[{"key":"due","type":"date","alert_days_before":0},{"key":"silent","type":"date"}]}`), &schema); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSchema(schema); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for _, date := range []string{"2026-12-02", "2026-12-03", "2026-12-04"} {
		d := Deal{Stage: "lead", Fields: map[string]any{"due": date, "silent": "2026-12-01"}}
		alerts := dateAlerts(schema, d, now)
		if date <= "2026-12-03" {
			if len(alerts) != 1 || alerts[0] != "due" {
				t.Errorf("due alert missing or unconfigured alert emitted: %v", alerts)
			}
		} else if len(alerts) != 0 {
			t.Errorf("future date alerted: %v", alerts)
		}
		d.Category = "won"
		if len(dateAlerts(schema, d, now)) != 0 {
			t.Error("closed opportunity alerted")
		}
	}
	for _, days := range []int{-1, 366} {
		if ValidateSchema(Schema{Fields: []FieldDef{{Key: "d", Type: "date", AlertDaysBefore: alertDays(days)}}}) == nil {
			t.Errorf("invalid days %d accepted", days)
		}
	}
	if ValidateSchema(Schema{Fields: []FieldDef{{Key: "d", Type: "text", AlertDaysBefore: alertDays(0)}}}) == nil {
		t.Error("zero-day alert accepted on non-date field")
	}
}

func TestEventDrivenWakeSkipsIdleAndDeduplicatesWithinCooldown(t *testing.T) {
	var mu sync.Mutex
	wakes := []WakeDigest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var d WakeDigest
		json.NewDecoder(r.Body).Decode(&d)
		mu.Lock()
		wakes = append(wakes, d)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer srv.Close()

	s, _ := Open(filepath.Join(t.TempDir(), "crm.db"))
	defer s.DB.Close()
	c := Config{Mode: "native", Wake: &WakePolicy{URL: srv.URL, CooldownSeconds: 900}}
	now := time.Now().UTC()

	// Idle workspace: zero wakes emitted.
	sent, err := s.DeliverWake(c, now, &http.Client{Timeout: time.Second})
	if err != nil || sent || len(wakes) != 0 {
		t.Fatal("idle workspace triggered wake", sent, err, wakes)
	}
	// Create an opportunity and monitor -> open signal triggers exactly one wake.
	r, _ := s.Execute("a", c, Command{Key: "d1", Operation: "save_opportunity", Opportunity: &Deal{Title: "Wake test", Stage: "proposal", Currency: "USD"}})
	var d Deal
	json.Unmarshal(r.Value, &d)
	s.Execute("a", c, Command{Key: "m1", Operation: "monitor", Monitor: &MonitorInput{MaxSignals: 10}})

	sent, err = s.DeliverWake(c, now, &http.Client{Timeout: time.Second})
	if err != nil || !sent || len(wakes) != 1 || wakes[0].OpenSignals == 0 {
		t.Fatal("expected first wake", sent, err, wakes)
	}
	// Within 15m cooldown with unchanged fingerprint: no duplicate wake.
	sent, err = s.DeliverWake(c, now.Add(60*time.Second), &http.Client{Timeout: time.Second})
	if err != nil || sent || len(wakes) != 1 {
		t.Fatal("cooldown did not suppress duplicate wake", sent, err, len(wakes))
	}
	// New awaiting_approval action changes the fingerprint -> wakes immediately!
	s.Execute("a", c, Command{Key: "p1", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "whatsapp", Recipient: "+55", Body: "Follow up"}})
	sent, err = s.DeliverWake(c, now.Add(120*time.Second), &http.Client{Timeout: time.Second})
	if err != nil || !sent || len(wakes) != 2 {
		t.Fatal("changed actionable work did not wake immediately", sent, err, len(wakes))
	}
}
