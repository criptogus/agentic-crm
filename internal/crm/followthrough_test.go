package crm

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func ftStore(t *testing.T) (*Store, Config, Deal) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	d, e := s.Save(Deal{Title: "Keynote Acme", Stage: "qualified", Currency: "BRL"})
	if e != nil {
		t.Fatal(e)
	}
	return s, Config{Mode: "native"}, d
}
func exec[T any](t *testing.T, s *Store, actor string, c Config, cmd Command) (T, error) {
	var out T
	r, e := s.Execute(actor, c, cmd)
	if e != nil {
		return out, e
	}
	return out, json.Unmarshal(r.Value, &out)
}

const transcript = "Ana: we will send the proposal by Friday.\nBruno: I will confirm the event date next week."

func TestCommitmentsRequireExactEvidenceAndDeduplicate(t *testing.T) {
	s, c, d := ftStore(t)
	src, e := exec[Source](t, s, "sales", c, Command{Key: "src", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "granola:1", OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	if e != nil || src.Text != "" || src.Revision != digest(transcript) {
		t.Fatal(src, e)
	}
	again, _ := exec[Source](t, s, "sales", c, Command{Key: "src-2", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "granola:1", OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	if again.ID != src.ID {
		t.Fatal("same source recorded twice")
	}
	fake := CommitmentsInput{OpportunityID: d.ID, SourceID: src.ID, Items: []CommitmentInput{{Owner: "us", Description: "Send proposal", Confidence: .9, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "we will send a discount"}}}}}
	if _, e = s.Execute("sales", c, Command{Key: "fake", Operation: "save_commitments", Commitments: &fake}); !errors.Is(e, ErrEvidence) {
		t.Fatal("invented quote accepted", e)
	}
	ok := fake
	ok.Items = []CommitmentInput{{Owner: "us", Description: "Send   the proposal", Due: "2026-12-05", Confidence: .9, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "we will send the proposal by Friday"}}}, {Owner: "them", OwnerName: "Bruno", Description: "Confirm event date", Confidence: .7, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "confirm the event date"}}}}
	res, e := exec[SaveCommitmentsResult](t, s, "sales", c, Command{Key: "ok", Operation: "save_commitments", Commitments: &ok})
	if e != nil || len(res.Created) != 2 {
		t.Fatal(res, e)
	}
	ok.Items = ok.Items[:1]
	ok.Items[0].Description = "send the PROPOSAL"
	dup, e := exec[SaveCommitmentsResult](t, s, "sdr", c, Command{Key: "dup", Operation: "save_commitments", Commitments: &ok})
	if e != nil || len(dup.Created) != 0 || len(dup.Duplicates) != 1 {
		t.Fatal("duplicate commitment from a second agent", dup, e)
	}
}

func TestActionApprovalDispatchReceiptAndFulfillment(t *testing.T) {
	s, c, d := ftStore(t)
	src, _ := exec[Source](t, s, "sales", c, Command{Key: "src", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "m1", OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	cms, _ := exec[SaveCommitmentsResult](t, s, "sales", c, Command{Key: "cm", Operation: "save_commitments", Commitments: &CommitmentsInput{OpportunityID: d.ID, SourceID: src.ID, Items: []CommitmentInput{{Owner: "us", Description: "Send proposal", Due: "2999-01-01", Confidence: .9, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the proposal"}}}}}})
	cm := cms.Created[0]
	act, e := exec[Action](t, s, "sales", c, Command{Key: "plan", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, CommitmentID: cm.ID, Channel: "email", Recipient: "ana@example.com", Subject: "Proposal", Body: "Here it is."}})
	if e != nil || act.State != "awaiting_approval" {
		t.Fatal(act, e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "early", Operation: "begin_dispatch", Dispatch: &DispatchInput{act.ID, act.PayloadHash}}); !errors.Is(e, ErrApproval) {
		t.Fatal("dispatched without approval", e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "self", Operation: "grant_approval", Grant: &GrantInput{act.ID, act.PayloadHash, "approve", ""}}); !errors.Is(e, ErrSelfGrant) {
		t.Fatal("self approval", e)
	}
	if _, e = s.Execute("owner-relay", c, Command{Key: "wrong", Operation: "grant_approval", Grant: &GrantInput{act.ID, digest("other"), "approve", ""}}); !errors.Is(e, ErrApproval) {
		t.Fatal("approval not bound to payload", e)
	}
	if _, e = s.Execute("owner-relay", c, Command{Key: "yes", Operation: "grant_approval", Grant: &GrantInput{act.ID, act.PayloadHash, "approve", "ok via WhatsApp"}}); e != nil {
		t.Fatal(e)
	}
	disp, e := exec[DispatchResult](t, s, "sales", c, Command{Key: "go", Operation: "begin_dispatch", Dispatch: &DispatchInput{act.ID, act.PayloadHash}})
	if e != nil || disp.DispatchToken == "" {
		t.Fatal(disp, e)
	}
	if _, e = s.Execute("sdr", c, Command{Key: "go2", Operation: "begin_dispatch", Dispatch: &DispatchInput{act.ID, act.PayloadHash}}); !errors.Is(e, ErrDispatched) {
		t.Fatal("second agent could send again", e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "unk", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: act.ID, DispatchToken: disp.DispatchToken, Outcome: "unknown", Detail: "timeout"}}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "go3", Operation: "begin_dispatch", Dispatch: &DispatchInput{act.ID, act.PayloadHash}}); !errors.Is(e, ErrDispatched) {
		t.Fatal("blind resend after unknown", e)
	}
	rep, _ := s.Fulfillment(time.Now().UTC())
	if rep.Actions["unknown"] != 1 || len(rep.Attention) == 0 || rep.Attention[0].Kind != "outcome_unknown" {
		t.Fatal(rep)
	}
	if _, e = s.Execute("sales", c, Command{Key: "noreceipt", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: act.ID, DispatchToken: disp.DispatchToken, Outcome: "delivered"}}); e == nil {
		t.Fatal("delivered without receipt")
	}
	if _, e = s.Execute("sales", c, Command{Key: "rec", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: act.ID, DispatchToken: disp.DispatchToken, Outcome: "delivered", ReceiptRef: "gmail:abc"}}); e != nil {
		t.Fatal(e)
	}
	list, _ := s.Commitments()
	if list[0].State != "fulfilled" || list[0].FulfilledBy != act.ID {
		t.Fatal("receipt did not fulfil commitment", list[0])
	}
	rep, _ = s.Fulfillment(time.Now().UTC())
	if rep.OnTimeRate == nil || *rep.OnTimeRate != 1 || rep.Commitments["fulfilled_on_time"] != 1 {
		t.Fatal(rep)
	}
}

func TestAutoApproveExpiryAndOverdue(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"call"}, ApprovalHours: 1}
	a, _ := exec[Action](t, s, "sdr", c, Command{Key: "call", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "call", Recipient: "+55", Body: "Script"}})
	if a.State != "ready" {
		t.Fatal(a)
	}
	b, _ := exec[Action](t, s, "sdr", c, Command{Key: "wa", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "whatsapp", Recipient: "+55", Body: "Oi"}})
	s.DB.Exec("UPDATE actions SET payload=json_set(payload,'$.approval_expires_at','2000-01-01T00:00:00Z') WHERE id=?", b.ID)
	if _, e := s.Execute("owner", c, Command{Key: "late", Operation: "grant_approval", Grant: &GrantInput{b.ID, b.PayloadHash, "approve", ""}}); e == nil {
		t.Fatal("expired approval granted")
	}
	src, _ := exec[Source](t, s, "sdr", c, Command{Key: "s", Operation: "record_source", Source: &SourceInput{Kind: "message", ExternalRef: "wa:1", OccurredAt: "2026-11-01T10:00:00Z", Text: "I will send the deck tomorrow"}})
	exec[SaveCommitmentsResult](t, s, "sdr", c, Command{Key: "c", Operation: "save_commitments", Commitments: &CommitmentsInput{d.ID, src.ID, []CommitmentInput{{Owner: "us", Description: "Send deck", Due: "2026-11-02", Confidence: .8, Evidence: []Evidence{{"source", src.ID, src.Revision, "send the deck"}}}}}})
	rep, _ := s.Fulfillment(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	if rep.Commitments["overdue"] != 1 || rep.OnTimeRate == nil || *rep.OnTimeRate != 0 {
		t.Fatal(rep)
	}
}
