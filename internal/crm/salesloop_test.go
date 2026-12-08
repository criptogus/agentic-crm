package crm

import (
	"strings"
	"testing"
)

func loopStore(t *testing.T) (*Store, Config, Deal, Source) {
	s, c, d := ftStore(t)
	c.Products = []Product{{ID: "seat", Name: "Synthetic seat", PriceMin: 10000, Currency: "BRL"}}
	src, e := exec[Source](t, s, "sales", c, Command{Key: "src", Operation: "record_source", Source: &SourceInput{
		Kind: "call", ExternalRef: "zoom:abc", OpportunityID: d.ID, OccurredAt: "2026-12-01T14:00:00Z", Text: transcript}})
	if e != nil {
		t.Fatal(e)
	}
	return s, c, d, src
}

func TestCallWrapsSourceAndJoinsCommitments(t *testing.T) {
	s, c, d, src := loopStore(t)
	call, e := exec[Call](t, s, "sales", c, Command{Key: "call", Operation: "save_call", Call: &CallInput{
		SourceID: src.ID, Outcome: "completed", Summary: "Discovery call",
		Participants: []string{"Ana/CEO", "Bruno/CTO"}, DurationMinutes: 30}})
	if e != nil || call.OpportunityID != d.ID || call.Owner != "sales" || call.Version != 1 {
		t.Fatal(call, e)
	}
	// One record per source: re-save bumps version.
	again, e := exec[Call](t, s, "sales", c, Command{Key: "call2", Operation: "save_call", Call: &CallInput{
		SourceID: src.ID, Outcome: "completed", Summary: "Updated"}})
	if e != nil || again.ID != call.ID || again.Version != 2 {
		t.Fatal("call re-save", again, e)
	}
	// Commitments extracted from the same source join through source_id.
	cms, e := exec[SaveCommitmentsResult](t, s, "sales", c, Command{Key: "cm", Operation: "save_commitments", Commitments: &CommitmentsInput{
		OpportunityID: d.ID, SourceID: src.ID, Items: []CommitmentInput{{Owner: "us", Description: "Send proposal", Confidence: .9,
			Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the proposal"}}}}}})
	if e != nil || len(cms.Created) != 1 {
		t.Fatal(cms, e)
	}
	ctx, e := s.CallContext(call.ID)
	if e != nil {
		t.Fatal(e)
	}
	linked, _ := ctx["commitments"].([]Commitment)
	if len(linked) != 1 || linked[0].ID != cms.Created[0].ID {
		t.Fatal("call context missing commitment", ctx)
	}
	// Wrong source kind and bad outcome are rejected.
	note, _ := exec[Source](t, s, "sales", c, Command{Key: "note", Operation: "record_source", Source: &SourceInput{
		Kind: "note", ExternalRef: "n1", OccurredAt: "2026-12-01T15:00:00Z", Text: "plain note"}})
	if _, e = s.Execute("sales", c, Command{Key: "badkind", Operation: "save_call", Call: &CallInput{SourceID: note.ID, Outcome: "completed"}}); e == nil {
		t.Fatal("call on a note source accepted")
	}
	if _, e = s.Execute("sales", c, Command{Key: "badout", Operation: "save_call", Call: &CallInput{SourceID: src.ID, Outcome: "great"}}); e == nil {
		t.Fatal("invalid outcome accepted")
	}
}

func TestPlaybookVersionsDraftThenActivate(t *testing.T) {
	s, c, _, src := loopStore(t)
	in := PlaybookInput{Slug: "sdr_first_touch", Name: "SDR first touch", Kind: "sdr",
		Summary: "Opening sequence", Content: "# First touch\n\nReference their trigger.",
		Steps:    []PlaybookStep{{Order: 1, Channel: "email", Action: "Send intro", Timing: "day 0"}},
		Evidence: []PlaybookEvidence{{Kind: "source", ID: src.ID, Note: "call that converted"}}}
	v1, e := exec[Playbook](t, s, "sdr", c, Command{Key: "pb1", Operation: "save_playbook", Playbook: &in})
	if e != nil || v1.Version != 1 || v1.Status != "draft" {
		t.Fatal(v1, e)
	}
	v2in := in
	v2in.Content = "# First touch v2\n\nReference trigger + proof."
	v2, e := exec[Playbook](t, s, "sdr", c, Command{Key: "pb2", Operation: "save_playbook", Playbook: &v2in})
	if e != nil || v2.Version != 2 {
		t.Fatal(v2, e)
	}
	// Activate v1: v2 stays draft, v1 becomes the only active.
	act, e := exec[Playbook](t, s, "sdr", c, Command{Key: "pba", Operation: "activate_playbook", PlaybookAct: &PlaybookActivation{Slug: "sdr_first_touch", Version: 1}})
	if e != nil || act.Status != "active" || act.ActivatedAt == "" {
		t.Fatal(act, e)
	}
	all, e := s.Playbooks("sdr_first_touch")
	if e != nil || len(all) != 2 {
		t.Fatal(all, e)
	}
	active := 0
	for _, p := range all {
		if p.Status == "active" {
			active++
		}
	}
	if active != 1 {
		t.Fatal("expected exactly one active version", all)
	}
	// Re-activating archives the previous one.
	act2, e := exec[Playbook](t, s, "sdr", c, Command{Key: "pba2", Operation: "activate_playbook", PlaybookAct: &PlaybookActivation{Slug: "sdr_first_touch", Version: 2}})
	if e != nil || act2.Status != "active" {
		t.Fatal(act2, e)
	}
	all, _ = s.Playbooks("sdr_first_touch")
	for _, p := range all {
		if p.Version == 1 && p.Status != "archived" {
			t.Fatal("v1 not archived after v2 activation", p)
		}
	}
	// Evidence must resolve.
	bad := in
	bad.Slug = "bad_evidence"
	bad.Evidence = []PlaybookEvidence{{Kind: "source", ID: "nonexistent"}}
	if _, e = s.Execute("sdr", c, Command{Key: "pbbad", Operation: "save_playbook", Playbook: &bad}); e == nil {
		t.Fatal("playbook with dangling evidence accepted")
	}
}

func TestProposalLifecycleFromApprovedQuote(t *testing.T) {
	s, c, d, _ := loopStore(t)
	d.LineItems = []LineItem{{Product: "seat", Quantity: 2, DiscountBps: 2000}}
	d, e := exec[Deal](t, s, "sales", c, Command{Key: "priced", Operation: "save_opportunity", Opportunity: &d})
	if e != nil {
		t.Fatal("priced deal", e)
	}
	q, e := exec[Quote](t, s, "sales", c, Command{Key: "q", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID, Terms: "Net 30"}})
	if e != nil {
		t.Fatal("quote", e)
	}
	// Proposal requires approved/sent quote.
	if _, e = s.Execute("sales", c, Command{Key: "p0", Operation: "save_proposal", Proposal: &ProposalInput{QuoteID: q.ID}}); e == nil {
		t.Fatal("proposal from unapproved quote accepted")
	}
	if q.State == "awaiting_approval" {
		q, e = exec[Quote](t, s, "manager", c, Command{Key: "qd", Operation: "decide_quote", QuoteDecision: &QuoteApprovalInput{
			QuoteID: q.ID, PayloadHash: q.PayloadHash, Decision: "approve", Note: "approved"}})
		if e != nil {
			t.Fatal("quote approve", e)
		}
	}
	p, e := exec[Proposal](t, s, "sales", c, Command{Key: "p1", Operation: "save_proposal", Proposal: &ProposalInput{
		QuoteID: q.ID, Sections: []ProposalSection{{Heading: "Why us", Body: "Synthetic rationale."}}}})
	if e != nil || p.State != "awaiting_approval" || p.PayloadHash == "" {
		t.Fatal(p, e)
	}
	if p.Markdown == "" || !strings.Contains(p.Markdown, "Pricing") || !strings.Contains(p.Markdown, q.Currency) {
		t.Fatal("proposal markdown missing pricing")
	}
	// Wrong hash rejected; correct approval flips state.
	if _, e = s.Execute("manager", c, Command{Key: "pd0", Operation: "decide_proposal", ProposalDec: &ProposalDecisionInput{
		ProposalID: p.ID, PayloadHash: "wrong", Decision: "approve", Note: "ok"}}); e == nil {
		t.Fatal("proposal approved with wrong hash")
	}
	p, e = exec[Proposal](t, s, "manager", c, Command{Key: "pd1", Operation: "decide_proposal", ProposalDec: &ProposalDecisionInput{
		ProposalID: p.ID, PayloadHash: p.PayloadHash, Decision: "approve", Note: "human confirmed"}})
	if e != nil || p.State != "approved" {
		t.Fatal(p, e)
	}
	p, e = exec[Proposal](t, s, "sales", c, Command{Key: "pu1", Operation: "update_proposal", ProposalUpd: &ProposalUpdateInput{
		ProposalID: p.ID, Status: "sent", ReceiptRef: "email-msg-1"}})
	if e != nil || p.State != "sent" {
		t.Fatal(p, e)
	}
	// Answer needs receipt or source.
	if _, e = s.Execute("sales", c, Command{Key: "pu2", Operation: "update_proposal", ProposalUpd: &ProposalUpdateInput{
		ProposalID: p.ID, Status: "accepted"}}); e == nil {
		t.Fatal("acceptance without receipt accepted")
	}
	p, e = exec[Proposal](t, s, "sales", c, Command{Key: "pu3", Operation: "update_proposal", ProposalUpd: &ProposalUpdateInput{
		ProposalID: p.ID, Status: "accepted", ReceiptRef: "signed-pdf-1"}})
	if e != nil || p.State != "accepted" {
		t.Fatal(p, e)
	}
	list, e := s.Proposals(nil, d.ID)
	if e != nil || len(list) != 1 {
		t.Fatal(list, e)
	}
}
