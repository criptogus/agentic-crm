package crm

// Proposals: customer-facing proposal documents rendered deterministically
// from an approved quote, the opportunity and the product catalog. The CRM
// owns the numbers and the approval; the agent may attach its own narrative
// sections, but pricing always comes from the quote payload so a proposal can
// never drift from what was approved. Sending stays outside: the record tracks
// draft -> approved -> sent -> accepted/declined with receipts, mirroring the
// quote lifecycle.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type ProposalSection struct {
	Heading string `json:"heading" jsonschema:"Section heading, max 200"`
	Body    string `json:"body" jsonschema:"Markdown body, max 20000"`
}

type ProposalInput struct {
	QuoteID  string           `json:"quote_id" jsonschema:"Approved or sent quote this proposal renders"`
	Sections []ProposalSection `json:"sections,omitempty" jsonschema:"Optional agent-written narrative sections (context, pricing rationale, next steps), max 10"`
}

type ProposalDecisionInput struct {
	ProposalID  string `json:"proposal_id"`
	PayloadHash string `json:"payload_hash"`
	Decision    string `json:"decision" jsonschema:"approve or reject"`
	Note        string `json:"note" jsonschema:"The human's confirmation, as recorded in chat"`
}

type ProposalUpdateInput struct {
	ProposalID string `json:"proposal_id"`
	Status     string `json:"status" jsonschema:"sent, accepted, declined or expired"`
	ReceiptRef string `json:"receipt_ref,omitempty" jsonschema:"Message or signature receipt from your channel"`
	SourceID   string `json:"source_id,omitempty" jsonschema:"Recorded message where the customer answered"`
}

type Proposal struct {
	ID            string            `json:"id"`
	OpportunityID string            `json:"opportunity_id"`
	QuoteID       string            `json:"quote_id"`
	QuoteVersion  int               `json:"quote_version"`
	Version       int               `json:"version"`
	Currency      string            `json:"currency"`
	Total         int64             `json:"total_minor"`
	Markdown      string            `json:"markdown"`
	PayloadHash   string            `json:"payload_hash"`
	Sections      []ProposalSection `json:"sections,omitempty"`
	State         string            `json:"state" jsonschema:"awaiting_approval, approved, rejected, sent, accepted, declined, expired, superseded"`
	ValidUntil    string            `json:"valid_until"`
	CreatedBy     string            `json:"created_by"`
	ApprovedBy    string            `json:"approved_by,omitempty"`
	ApprovalNote  string            `json:"approval_note,omitempty"`
	ReceiptRef    string            `json:"receipt_ref,omitempty"`
	SourceID      string            `json:"source_id,omitempty"`
	CreatedAt     string            `json:"created_at"`
	UpdatedAt     string            `json:"updated_at"`
}

func money(currency string, minor int64) string {
	return fmt.Sprintf("%s %d.%02d", currency, minor/100, minor%100)
}

// renderProposal builds the customer-facing Markdown. Pricing rows always come
// from the quote; sections are agent narrative inserted between pricing and
// terms. Output is deterministic for a given quote+sections so the payload
// hash binds exactly what was approved.
func renderProposal(c Config, d Deal, q Quote, sections []ProposalSection) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Proposal — %s\n\n", d.Title)
	fmt.Fprintf(&b, "**Valid until:** %s  \n**Currency:** %s\n\n", q.ValidUntil, q.Currency)
	if d.EntityID != "" {
		fmt.Fprintf(&b, "Prepared for entity `%s`.\n\n", d.EntityID)
	}
	for _, s := range sections {
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", s.Heading, s.Body)
	}
	b.WriteString("## Pricing\n\n| Item | Qty | Unit | Discount | Total |\n| --- | ---: | ---: | ---: | ---: |\n")
	for _, it := range q.Items {
		name := it.Product
		if p, ok := c.product(it.Product); ok {
			name = p.Name
		}
		qty := it.Quantity
		if qty == 0 {
			qty = 1
		}
		unit := int64(0)
		if it.UnitPrice != nil {
			unit = *it.UnitPrice
		}
		fmt.Fprintf(&b, "| %s | %d | %s | %d%% | %s |\n", name, qty, money(q.Currency, unit), it.DiscountBps/100, money(q.Currency, it.Total))
	}
	fmt.Fprintf(&b, "\n**Total:** %s", money(q.Currency, q.Total))
	if q.Monthly > 0 {
		fmt.Fprintf(&b, "  \n**Monthly recurring:** %s", money(q.Currency, q.Monthly))
	}
	b.WriteString("\n")
	if q.Terms != "" {
		fmt.Fprintf(&b, "\n## Terms\n\n%s\n", q.Terms)
	}
	b.WriteString("\n---\n\nTo accept, reply to this proposal or sign below.\n\nAccepted by: ____________________  Date: ____________\n")
	return b.String(), nil
}

func proposalHash(p Proposal) string {
	b, _ := json.Marshal(struct {
		Q, M, T, S string
		Sec        []ProposalSection
	}{p.QuoteID, p.Markdown, p.Currency, "", p.Sections})
	return digest("proposal\x00" + string(b))
}

func proposalFrom(q snapshotQuery, id string) (Proposal, error) {
	var raw []byte
	var out Proposal
	if e := q.QueryRow("SELECT payload FROM proposals WHERE id=?", id).Scan(&raw); e != nil {
		return out, errors.New("proposal not found")
	}
	return out, json.Unmarshal(raw, &out)
}

func putProposal(tx *sql.Tx, p Proposal, fresh bool) error {
	raw, _ := json.Marshal(p)
	if fresh {
		_, e := tx.Exec("INSERT INTO proposals(id,opportunity_id,quote_id,version,state,payload) VALUES(?,?,?,?,?,?)", p.ID, p.OpportunityID, p.QuoteID, p.Version, p.State, raw)
		return e
	}
	_, e := tx.Exec("UPDATE proposals SET state=?,payload=? WHERE id=?", p.State, raw, p.ID)
	return e
}

func saveProposal(tx *sql.Tx, c Config, actor string, in ProposalInput, now time.Time) (Proposal, error) {
	var out Proposal
	q, e := quoteFrom(tx, in.QuoteID)
	if e != nil {
		return out, e
	}
	if q.State != "approved" && q.State != "sent" {
		return out, errors.New("proposals render approved or sent quotes only")
	}
	if len(in.Sections) > 10 {
		return out, errors.New("at most 10 sections")
	}
	for _, s := range in.Sections {
		if strings.TrimSpace(s.Heading) == "" || len(s.Heading) > 200 || strings.TrimSpace(s.Body) == "" || len(s.Body) > 20000 {
			return out, errors.New("each section needs heading (max 200) and body (max 20000)")
		}
	}
	d, e := dealFrom(tx, q.OpportunityID)
	if e != nil {
		return out, errors.New("opportunity not found")
	}
	if categoryOf(d) != "open" {
		return out, errors.New("only open opportunities can receive proposals")
	}
	if blockedOpportunity(tx, d.ID) {
		return out, ErrTakeover
	}
	md, e := renderProposal(c, d, q, in.Sections)
	if e != nil {
		return out, e
	}
	var n int
	tx.QueryRow("SELECT count(*) FROM proposals WHERE opportunity_id=?", d.ID).Scan(&n)
	// Older open versions are superseded.
	if _, e = tx.Exec("UPDATE proposals SET state='superseded',payload=json_set(payload,'$.state','superseded') WHERE opportunity_id=? AND state IN ('awaiting_approval','approved')", d.ID); e != nil {
		return out, e
	}
	ts := now.Format(time.RFC3339Nano)
	out = Proposal{ID: newID(), OpportunityID: d.ID, QuoteID: q.ID, QuoteVersion: q.Version, Version: n + 1,
		Currency: q.Currency, Total: q.Total, Markdown: md, Sections: in.Sections,
		State: "awaiting_approval", ValidUntil: q.ValidUntil, CreatedBy: actor, CreatedAt: ts, UpdatedAt: ts}
	out.PayloadHash = proposalHash(out)
	return out, putProposal(tx, out, true)
}

func approveProposal(tx *sql.Tx, c Config, actor string, in ProposalDecisionInput, now time.Time) (Proposal, error) {
	p, e := proposalFrom(tx, in.ProposalID)
	if e != nil {
		return p, e
	}
	if p.State != "awaiting_approval" {
		return p, errors.New("proposal is not awaiting approval")
	}
	if in.PayloadHash != p.PayloadHash {
		return p, errors.New("payload_hash does not match this proposal version")
	}
	if strings.TrimSpace(in.Note) == "" || len(in.Note) > 1000 {
		return p, errors.New("note required: record the human's confirmation (max 1000)")
	}
	if c.Execution.RequireSeparateApprover && actor == p.CreatedBy {
		return p, ErrOwnership
	}
	switch in.Decision {
	case "approve":
		p.State = "approved"
	case "reject":
		p.State = "rejected"
	default:
		return p, errors.New("decision must be approve or reject")
	}
	p.ApprovedBy, p.ApprovalNote, p.UpdatedAt = actor, in.Note, now.Format(time.RFC3339Nano)
	return p, putProposal(tx, p, false)
}

func updateProposal(tx *sql.Tx, in ProposalUpdateInput, now time.Time) (Proposal, error) {
	p, e := proposalFrom(tx, in.ProposalID)
	if e != nil {
		return p, e
	}
	if len(in.ReceiptRef) > 500 {
		return p, errors.New("receipt_ref max 500")
	}
	if in.SourceID != "" {
		if _, e := sourceFrom(tx, in.SourceID); e != nil {
			return p, errors.New("source not found")
		}
	}
	expired := now.Format("2006-01-02") > p.ValidUntil
	switch in.Status {
	case "sent":
		if p.State != "approved" {
			return p, errors.New("only an approved proposal can be sent")
		}
		if expired {
			return p, errors.New("proposal expired; create a new version")
		}
		if blockedOpportunity(tx, p.OpportunityID) {
			return p, ErrTakeover
		}
	case "accepted", "declined":
		if p.State != "sent" {
			return p, errors.New("record status sent before the customer's answer")
		}
		if in.Status == "accepted" && expired {
			return p, errors.New("proposal expired before acceptance; create a new version")
		}
		if in.ReceiptRef == "" && in.SourceID == "" {
			return p, errors.New("receipt_ref or source_id required as proof of the customer's answer")
		}
	case "expired":
		if p.State != "sent" && p.State != "approved" {
			return p, errors.New("only approved or sent proposals can expire")
		}
	default:
		return p, errors.New("status must be sent, accepted, declined or expired")
	}
	p.State, p.UpdatedAt = in.Status, now.Format(time.RFC3339Nano)
	if in.ReceiptRef != "" {
		p.ReceiptRef = in.ReceiptRef
	}
	if in.SourceID != "" {
		p.SourceID = in.SourceID
	}
	return p, putProposal(tx, p, false)
}

func (s *Store) Proposal(id string) (Proposal, error) { return proposalFrom(s.DB, id) }

func (s *Store) Proposals(allow func(string) bool, opportunityID string) ([]Proposal, error) {
	rows, e := s.DB.Query("SELECT payload FROM proposals WHERE (?='' OR opportunity_id=?) ORDER BY opportunity_id,version", opportunityID, opportunityID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Proposal{}
	for rows.Next() {
		var raw []byte
		var p Proposal
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &p) != nil || (allow != nil && !allow(p.OpportunityID)) {
			continue
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
