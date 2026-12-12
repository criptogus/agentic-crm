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

// CRP-17 + CRP-7: an unknown outcome blocks replacement actions (planned
// before or after the unknown) until reconciled, and autonomous sends record
// a basis=rule approval while always_ask channels still wait for the owner.
func TestUnknownOutcomeBlocksReplacementAndRuleApprovalRecorded(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{Mode: "autonomous", AlwaysAsk: []string{"linkedin"}}
	src, _ := exec[Source](t, s, "sales", c, Command{Key: "src", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "m-crp", OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	cms, _ := exec[SaveCommitmentsResult](t, s, "sales", c, Command{Key: "cm", Operation: "save_commitments", Commitments: &CommitmentsInput{OpportunityID: d.ID, SourceID: src.ID, Items: []CommitmentInput{{Owner: "us", Description: "Send proposal", Due: "2999-01-01", Confidence: .9, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the proposal"}}}}}})
	cm := cms.Created[0]
	plan := func(key string, in ActionInput) (Action, error) {
		return exec[Action](t, s, "sales", c, Command{Key: key, Operation: "plan_action", Action: &in})
	}
	first, e := plan("plan-first", ActionInput{OpportunityID: d.ID, CommitmentID: cm.ID, Channel: "email", Recipient: "ana@example.test", Subject: "Proposal", Body: "Here is the proposal."})
	if e != nil || first.State != "ready" || first.NeedsApproval {
		t.Fatal(first, e)
	}
	if first.Approval == nil || first.Approval.Basis != "rule" || first.Approval.RuleRef != "execution.mode=autonomous" || first.Approval.PayloadHash != first.PayloadHash || first.Approval.Decision != "approve" {
		t.Fatal("autonomous action has no basis=rule approval record", first.Approval)
	}
	// A replacement planned before the unknown exists is still blocked at dispatch.
	replacement, e := plan("plan-replacement", ActionInput{OpportunityID: d.ID, CommitmentID: cm.ID, Channel: "email", Recipient: "ana@example.test", Subject: "Proposal", Body: "Here is the proposal, again."})
	if e != nil {
		t.Fatal(replacement, e)
	}
	disp, e := exec[DispatchResult](t, s, "sales", c, Command{Key: "go", Operation: "begin_dispatch", Dispatch: &DispatchInput{first.ID, first.PayloadHash}})
	if e != nil || !disp.SendAuthorized {
		t.Fatal(disp, e)
	}
	if _, e = plan("cross-channel", ActionInput{OpportunityID: d.ID, CommitmentID: cm.ID, Channel: "telegram", Recipient: "@ana", Body: "Other version"}); !errors.Is(e, ErrUnknownOutcome) {
		t.Fatal("duplicate commitment during dispatch", e)
	}
	if _, e = plan("same-content", ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "ana@example.test", Subject: "Proposal", Body: "Here is the proposal."}); !errors.Is(e, ErrUnknownOutcome) {
		t.Fatal("duplicate content during dispatch", e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "race", Operation: "begin_dispatch", Dispatch: &DispatchInput{replacement.ID, replacement.PayloadHash}}); !errors.Is(e, ErrUnknownOutcome) {
		t.Fatal("preplanned duplicate during dispatch", e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "unk", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: first.ID, DispatchToken: disp.DispatchToken, Outcome: "unknown", Detail: "provider timeout"}}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "go-replacement", Operation: "begin_dispatch", Dispatch: &DispatchInput{replacement.ID, replacement.PayloadHash}}); !errors.Is(e, ErrUnknownOutcome) {
		t.Fatal("replacement dispatch after unknown was authorized", e)
	}
	// Planning an identical replacement after the unknown is refused too.
	if _, e = plan("plan-identical", ActionInput{OpportunityID: d.ID, CommitmentID: cm.ID, Channel: "email", Recipient: "ana@example.test", Subject: "Proposal", Body: "Here is the proposal."}); !errors.Is(e, ErrUnknownOutcome) {
		t.Fatal("identical replacement planned after unknown", e)
	}
	// A genuinely different message to the same recipient is not a resend.
	if _, e = plan("plan-different", ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "ana@example.test", Subject: "Agenda", Body: "Different topic entirely."}); e != nil {
		t.Fatal("unrelated message blocked by unknown outcome", e)
	}
	// Reconciling the unknown to failed unblocks the replacement.
	if _, e = s.Execute("sales", c, Command{Key: "reconcile", Operation: "record_outcome", Outcome: &OutcomeInput{ActionID: first.ID, DispatchToken: disp.DispatchToken, Outcome: "failed", Detail: "provider confirms not sent"}}); e != nil {
		t.Fatal(e)
	}
	disp2, e := exec[DispatchResult](t, s, "sales", c, Command{Key: "go-replacement-2", Operation: "begin_dispatch", Dispatch: &DispatchInput{replacement.ID, replacement.PayloadHash}})
	if e != nil || !disp2.SendAuthorized {
		t.Fatal("replacement still blocked after reconciliation", disp2, e)
	}
	// always_ask still waits for the owner and records basis=owner.
	asked, e := plan("plan-asked", ActionInput{OpportunityID: d.ID, Channel: "linkedin", Recipient: "ana", Body: "Always ask check"})
	if e != nil || asked.State != "awaiting_approval" || asked.Approval != nil {
		t.Fatal(asked, e)
	}
	if _, e = s.Execute("sales", c, Command{Key: "ask-early", Operation: "begin_dispatch", Dispatch: &DispatchInput{asked.ID, asked.PayloadHash}}); !errors.Is(e, ErrApproval) {
		t.Fatal("always_ask dispatched without owner approval", e)
	}
	approved, e := exec[Action](t, s, "approver", c, Command{Key: "ask-yes", Operation: "grant_approval", Grant: &GrantInput{ActionID: asked.ID, PayloadHash: asked.PayloadHash, Decision: "approve", Note: "Owner approved"}})
	if e != nil || approved.Approval == nil || approved.Approval.Basis != "owner" || approved.Approval.PayloadHash != asked.PayloadHash {
		t.Fatal(approved, e)
	}
}

func TestDeliveryEvidenceIsNotProviderConfirmation(t *testing.T) {
	var got DeliveryEvidence
	a := Action{State: "delivered"}
	got.count(a)
	a.Attempts = []Attempt{{Outcome: "delivered", ReceiptRef: " "}}
	got.count(a)
	a.Attempts[0].ReceiptRef = "provider-confirmed:claim"
	got.count(a)
	a.Historical = true
	got.count(a)
	a.State = "unknown"
	got.count(a)
	if got != (DeliveryEvidence{MissingReceipt: 2, AgentReported: 1, HistoricalReported: 1}) {
		t.Fatal(got)
	}
}

func TestMissingFulfillmentTimestampNeedsReview(t *testing.T) {
	s, _, d := ftStore(t)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = putCommitment(tx, Commitment{ID: "legacy", OpportunityID: d.ID, Owner: "us", State: "fulfilled", Due: "2026-01-01"}, "legacy", true); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	r, err := s.Fulfillment(time.Now())
	if err != nil || r.OnTimeRate == nil || *r.OnTimeRate != 0 || r.Commitments["fulfilled_time_unknown"] != 1 || len(r.Attention) != 1 {
		t.Fatal(r, err)
	}
}

func TestObjectiveConsumesGrantOnlyAfterDispatch(t *testing.T) {
	s, _, d := ftStore(t)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	now := time.Now().UTC().Truncate(time.Second)
	deadline := now.Add(time.Minute)
	in := ActionInput{OpportunityID: d.ID, ObjectiveKey: digest("objective"), ObjectiveExpiresAt: deadline.Format(time.RFC3339)}
	a := Action{ID: "test-objective", Input: in, State: "failed", Actor: "sales", Created: now.Format(time.RFC3339), Updated: now.Format(time.RFC3339)}
	if err = putAction(tx, a, false); err != nil {
		t.Fatal(err)
	}
	if err = checkObjective(tx, in, now); err != nil {
		t.Fatal(err)
	}
	if err = checkObjective(tx, in, deadline); err == nil {
		t.Fatal("expired objective allowed")
	}
	a.Attempts = []Attempt{{Actor: "sales", Started: now.Format(time.RFC3339)}}
	if err = putAction(tx, a, false); err != nil {
		t.Fatal(err)
	}
	if err = checkObjective(tx, in, now); !errors.Is(err, ErrDispatched) {
		t.Fatal("grant reused after failure", err)
	}
}
