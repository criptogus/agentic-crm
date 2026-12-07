package crm

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordHistoricalActionNeverAuthorizesSend(t *testing.T) {
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	cfg, _ := LoadConfig(filepath.Join(dir, "config.json"))
	s, e := Open(filepath.Join(dir, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()

	d, e := exec[Deal](t, s, "sales", cfg, Command{Key: "deal", Operation: "save_opportunity", Opportunity: &Deal{Title: "Historical", Stage: "proposal", Currency: "USD"}})
	if e != nil {
		t.Fatal(e)
	}

	in := &HistoricalActionInput{
		ExternalRef: "fixture:historical-1", OpportunityID: d.ID,
		Channel:    "email",
		Recipient:  "prospect@example.test",
		Subject:    "Proposal",
		Body:       "Already sent from the source system.",
		OccurredAt: "2026-12-01T15:00:00-03:00",
		Outcome:    "delivered",
		ReceiptRef: "msg:synthetic-1",
	}
	act, e := exec[Action](t, s, "sales", cfg, Command{Key: "hist", Operation: "record_historical_action", Historical: in})
	if e != nil {
		t.Fatal(e)
	}
	if act.State != "delivered" || act.NeedsApproval || act.LeaseToken != "" {
		t.Fatalf("unexpected action: %+v", act)
	}
	if len(act.Attempts) != 1 || act.Attempts[0].Outcome != "delivered" || act.Attempts[0].ReceiptRef != "msg:synthetic-1" {
		t.Fatalf("unexpected attempts: %+v", act.Attempts)
	}
	// The command result must be an Action, never a DispatchResult.
	raw, _ := json.Marshal(act)
	var probe map[string]any
	json.Unmarshal(raw, &probe)
	if _, ok := probe["send_authorized"]; ok {
		t.Fatal("record_historical_action must not include send_authorized")
	}
	if _, ok := probe["dispatch_token"]; ok {
		t.Fatal("record_historical_action must not include a dispatch token")
	}

	if _, e = s.Execute("sales", cfg, Command{Key: "go", Operation: "begin_dispatch", Dispatch: &DispatchInput{ActionID: act.ID, PayloadHash: act.PayloadHash}}); !errors.Is(e, ErrDispatched) {
		t.Fatalf("dispatch after historical record must be refused, got %v", e)
	}

	missing := &HistoricalActionInput{
		ExternalRef: "fixture:missing-receipt", OpportunityID: d.ID, Channel: "email", Recipient: "prospect@example.test",
		Body: "no receipt", OccurredAt: "2026-12-01T15:00:00Z", Outcome: "delivered",
	}
	if _, e = s.Execute("sales", cfg, Command{Key: "bad", Operation: "record_historical_action", Historical: missing}); e == nil {
		t.Fatal("delivered without receipt_ref must fail")
	}
}

func TestHistoricalReconciliationIsSeparateAndVersioned(t *testing.T) {
	s, c, d := ftStore(t)
	input := HistoricalActionInput{ExternalRef: "fixture:unknown-1", OpportunityID: d.ID, Channel: "email", Recipient: "history@example.test", Body: "Historical fixture", OccurredAt: "2020-01-01T10:00:00Z", Outcome: "unknown", Detail: "Provider timeout"}
	a, err := exec[Action](t, s, "sales", c, Command{Key: "record", Operation: "record_historical_action", Historical: &input})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Historical || a.Attempts[0].TokenHash != "" {
		t.Fatal("historical token fabricated", a)
	}
	if _, err = s.Execute("sales", c, Command{Key: "duplicate", Operation: "record_historical_action", Historical: &input}); err == nil {
		t.Fatal("duplicate external reference accepted")
	}
	if _, err = s.Execute("sales", c, Command{Key: "fake-token", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: a.ID, DispatchToken: "historical-record-only", Outcome: "delivered", ReceiptRef: "fake"}}); err == nil {
		t.Fatal("historical record reconciled through dispatch token")
	}
	reconcile := HistoricalOutcomeInput{ActionID: a.ID, ExpectedUpdated: "stale", Outcome: "failed", ReceiptRef: "provider:absent", Detail: "Provider confirms no delivery"}
	if _, err = s.Execute("sales", c, Command{Key: "stale", Operation: "reconcile_historical_action", HistoricalOutcome: &reconcile}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	reconcile.ExpectedUpdated = a.Updated
	resolved, err := exec[Action](t, s, "manager", c, Command{Key: "resolve", Operation: "reconcile_historical_action", HistoricalOutcome: &reconcile})
	if err != nil || resolved.State != "failed" || len(resolved.Attempts) != 1 || len(resolved.HistoricalOutcomeHistory) != 1 || resolved.HistoricalOutcomeHistory[0].Outcome != "unknown" || resolved.Attempts[0].Actor != "sales" {
		t.Fatal(resolved, err)
	}
	if _, err = s.Execute("sales", c, Command{Key: "dispatch-history", Operation: "begin_dispatch", Dispatch: &DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}}); !errors.Is(err, ErrDispatched) {
		t.Fatal(err)
	}
	future := input
	future.ExternalRef = "fixture:future"
	future.OccurredAt = "2199-01-01T00:00:00Z"
	if _, err = s.Execute("sales", c, Command{Key: "future", Operation: "record_historical_action", Historical: &future}); err == nil {
		t.Fatal("future historical event accepted")
	}
	future.OccurredAt = input.OccurredAt
	future.Detail = ""
	if _, err = s.Execute("sales", c, Command{Key: "missing-detail", Operation: "record_historical_action", Historical: &future}); err == nil {
		t.Fatal("unknown without detail accepted")
	}
}

func TestHistoricalPrivacyEraseIncludesReconciliationHistory(t *testing.T) {
	s, _, d := ftStore(t)
	ws := t.TempDir()
	if err := Init(ws); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	const email = "private-history@example.test"
	cmd := Command{Key: "privacy-history", Operation: "record_historical_action", Historical: &HistoricalActionInput{ExternalRef: "provider:" + email, OpportunityID: d.ID, Channel: "email", Recipient: email, Body: "Historical fixture", OccurredAt: "2020-01-01T00:00:00Z", Outcome: "unknown", Detail: "Awaiting provider for " + email}}
	a, err := exec[Action](t, s, "sales", c, cmd)
	if err != nil {
		t.Fatal(err)
	}
	_, err = exec[Action](t, s, "sales", c, Command{Key: "privacy-reconcile", Operation: "reconcile_historical_action", HistoricalOutcome: &HistoricalOutcomeInput{ActionID: a.ID, ExpectedUpdated: a.Updated, Outcome: "delivered", ReceiptRef: "provider:" + email, Detail: "Receipt confirms " + email}})
	if err != nil {
		t.Fatal(err)
	}
	erased, err := SubjectErase(s, c, SubjectSelector{Email: email})
	if err != nil || erased.ActionsRedacted != 1 {
		t.Fatal(erased, err)
	}
	var raw string
	if err = s.DB.QueryRow("SELECT payload FROM actions WHERE id=?", a.ID).Scan(&raw); err != nil || strings.Contains(raw, email) {
		t.Fatal(raw, err)
	}
	if _, err = s.Execute("sales", c, cmd); !errors.Is(err, ErrKeyReuse) {
		t.Fatal("erased historical replay was not denied", err)
	}
}
