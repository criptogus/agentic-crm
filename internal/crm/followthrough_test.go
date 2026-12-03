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
	src, e := exec[Source](t, s, "sales", c, Command{Key: "src", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "granola:1", OpportunityID: d.ID, OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	if e != nil || src.Text != "" || src.Revision != digest(transcript) || src.OpportunityID != d.ID {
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

func TestGrokBotDirectApprovalSeparateApproverAndDispatchReceipt(t *testing.T) {
	s, c, d := ftStore(t)
	src, _ := exec[Source](t, s, "sales", c, Command{Key: "src", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "m1", OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	cms, _ := exec[SaveCommitmentsResult](t, s, "sales", c, Command{Key: "cm", Operation: "save_commitments", Commitments: &CommitmentsInput{OpportunityID: d.ID, SourceID: src.ID, Items: []CommitmentInput{{Owner: "us", Description: "Send proposal", Due: "2999-01-01", Confidence: .9, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the proposal"}}}}}})
	cm := cms.Created[0]
	act, e := exec[Action](t, s, "sales", c, Command{Key: "plan", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, CommitmentID: cm.ID, Channel: "telegram", Recipient: "@ana", Subject: "Proposal", Body: "Here it is."}})
	if e != nil || act.State != "awaiting_approval" {
		t.Fatal(act, e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "early", Operation: "begin_dispatch", Dispatch: &DispatchInput{act.ID, act.PayloadHash}}); !errors.Is(e, ErrApproval) {
		t.Fatal("dispatched without approval", e)
	}
	// Self-relay without human confirmation note is rejected.
	if _, e = s.Execute("sales", c, Command{Key: "no-note", Operation: "grant_approval", Grant: &GrantInput{ActionID: act.ID, PayloadHash: act.PayloadHash, Decision: "approve", Note: ""}}); !errors.Is(e, ErrApproval) {
		t.Fatal("self approval without human confirmation note accepted", e)
	}
	// Strict mode blocks self-relay even with a note.
	strict := c
	strict.Execution.RequireSeparateApprover = true
	if _, e = s.Execute("sales", strict, Command{Key: "strict-self", Operation: "grant_approval", Grant: &GrantInput{ActionID: act.ID, PayloadHash: act.PayloadHash, Decision: "approve", Note: "human said yes"}}); !errors.Is(e, ErrSelfGrant) {
		t.Fatal("require_separate_approver ignored", e)
	}
	// Default GrokBot mode accepts human confirmation note bound to exact payload_hash.
	if _, e = s.Execute("sales", c, Command{Key: "wrong-hash", Operation: "grant_approval", Grant: &GrantInput{ActionID: act.ID, PayloadHash: digest("other"), Decision: "approve", Note: "human said yes"}}); !errors.Is(e, ErrApproval) {
		t.Fatal("approval not bound to payload", e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "yes", Operation: "grant_approval", Grant: &GrantInput{ActionID: act.ID, PayloadHash: act.PayloadHash, Decision: "approve", Note: "Human approved in GrokBot Telegram"}}); e != nil {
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
	if _, e = s.Execute("sales", c, Command{Key: "rec", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: act.ID, DispatchToken: disp.DispatchToken, Outcome: "delivered", ReceiptRef: "tg:msg-99"}}); e != nil {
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

func TestUnifiedScheduledActionsLeaseFencingAndTaskCancellation(t *testing.T) {
	s, c, d := ftStore(t)
	now := time.Now().UTC()
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	task, e := saveTask(tx, c, Task{Title: "Follow up", State: "open", Owner: "robot"})
	if e != nil {
		t.Fatal(e)
	}
	in := ActionInput{
		OpportunityID: d.ID,
		Channel:       "x",
		Recipient:     "@founder",
		Body:          "Scheduled follow-up",
		ScheduledFor:  now.Format(time.RFC3339Nano),
		Task:          &TaskRef{Provider: "native-tasks", ID: task.ID, Revision: task.Revision},
		MaxAttempts:   2,
	}
	scheduled, e := planAction(tx, c, "planner", in, now)
	if e != nil || scheduled.State != "scheduled" {
		t.Fatal(scheduled, e)
	}
	first, e := claimAction(tx, c, "worker-a", ClaimInput{LeaseSeconds: 1}, now)
	if e != nil || first.Action == nil {
		t.Fatal(first, e)
	}
	if _, e = activateAction(tx, c, "worker-b", LeaseInput{scheduled.ID, first.Action.LeaseToken}, now); !errors.Is(e, ErrLease) {
		t.Fatal("wrong lease owner accepted", e)
	}
	second, e := claimAction(tx, c, "worker-b", ClaimInput{LeaseSeconds: 10}, now.Add(2*time.Second))
	if e != nil || second.Action == nil || second.Action.ScheduleAttempts != 2 || second.Action.LeaseToken == first.Action.LeaseToken {
		t.Fatal(second, e)
	}
	if _, e = activateAction(tx, c, "worker-a", LeaseInput{scheduled.ID, first.Action.LeaseToken}, now.Add(2*time.Second)); !errors.Is(e, ErrLease) {
		t.Fatal("stale lease accepted", e)
	}
	activated, e := activateAction(tx, c, "worker-b", LeaseInput{scheduled.ID, second.Action.LeaseToken}, now.Add(2*time.Second))
	if e != nil || activated.State != "awaiting_approval" || activated.LeaseToken != "" {
		t.Fatal(activated, e)
	}

	// Completing the canonical task before activation cancels the scheduled action.
	secondSched, e := planAction(tx, c, "planner", in, now)
	if e != nil {
		t.Fatal(e)
	}
	lease, e := claimAction(tx, c, "worker-a", ClaimInput{LeaseSeconds: 10}, now)
	if e != nil || lease.Action == nil {
		t.Fatal(e)
	}
	task.State = "done"
	if _, e = saveTask(tx, c, task); e != nil {
		t.Fatal(e)
	}
	canceled, e := activateAction(tx, c, "worker-a", LeaseInput{secondSched.ID, lease.Action.LeaseToken}, now)
	if e != nil || canceled.State != "canceled" || canceled.Reason != "task_changed" {
		t.Fatal(canceled, e)
	}
}

func TestAutoApproveWildcardExpiryAndRevocation(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}, ApprovalHours: 1}
	a, _ := exec[Action](t, s, "sdr", c, Command{Key: "wild", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "slack", Recipient: "#deals", Body: "Ping"}})
	if a.State != "ready" {
		t.Fatal("wildcard auto_approve did not mark action ready", a)
	}
	revoked := c
	revoked.Execution.AutoApprove = nil
	if _, e := s.Execute("sdr", revoked, Command{Key: "blocked", Operation: "begin_dispatch", Dispatch: &DispatchInput{a.ID, a.PayloadHash}}); !errors.Is(e, ErrApproval) {
		t.Fatal("revoked auto_approve allowed dispatch", e)
	}
	cmd := Command{Key: "dispatch", Operation: "begin_dispatch", Dispatch: &DispatchInput{a.ID, a.PayloadHash}}
	fresh, e := exec[DispatchResult](t, s, "sdr", c, cmd)
	if e != nil || !fresh.SendAuthorized {
		t.Fatal(fresh, e)
	}
	replay, e := exec[DispatchResult](t, s, "sdr", c, cmd)
	if e != nil || replay.SendAuthorized || replay.DispatchToken != fresh.DispatchToken {
		t.Fatal(replay, e)
	}
}
