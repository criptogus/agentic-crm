package crm

import (
	"encoding/json"
	"errors"
	"path/filepath"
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
		OpportunityID: d.ID,
		Channel:       "email",
		Recipient:     "prospect@example.test",
		Subject:       "Proposal",
		Body:          "Already sent from the source system.",
		OccurredAt:    "2026-12-01T15:00:00-03:00",
		Outcome:       "delivered",
		ReceiptRef:    "msg:synthetic-1",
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
		OpportunityID: d.ID, Channel: "email", Recipient: "prospect@example.test",
		Body: "no receipt", OccurredAt: "2026-12-01T15:00:00Z", Outcome: "delivered",
	}
	if _, e = s.Execute("sales", cfg, Command{Key: "bad", Operation: "record_historical_action", Historical: missing}); e == nil {
		t.Fatal("delivered without receipt_ref must fail")
	}
}
