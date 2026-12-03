package crm

// Follow-through: the CRM records what was promised, what the agent did about
// it and how it ended. It owns no connectors. The host agent ingests meetings and
// messages, executes deliveries through its own tools, and reports receipts here.
// The CRM enforces evidence, payload-bound approvals, single dispatch and honest
// outcome accounting, including "unknown".

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrApproval   = errors.New("action is not approved for this exact payload")
	ErrDispatched = errors.New("action already dispatched; record or reconcile its outcome instead of sending again")
	ErrSelfGrant  = errors.New("an agent cannot approve its own action")
)

// ExecutionPolicy is owner-controlled configuration. Channels listed in
// AutoApprove skip the approval gate; everything else requires a grant.
type ExecutionPolicy struct {
	AutoApprove   []string `json:"auto_approve,omitempty"`
	ApprovalHours int      `json:"approval_hours,omitempty"`
}

var Channels = map[string]bool{"email": true, "whatsapp": true, "sms": true, "linkedin": true, "call": true, "meeting": true, "other": true}

func (c Config) needsApproval(channel string) bool {
	for _, v := range c.Execution.AutoApprove {
		if v == channel {
			return false
		}
	}
	return true
}
func (c Config) approvalWindow() time.Duration {
	h := c.Execution.ApprovalHours
	if h <= 0 {
		h = 72
	}
	return time.Duration(h) * time.Hour
}

// ---------- Sources ----------

type SourceInput struct {
	Kind        string `json:"kind" jsonschema:"meeting, email, message, call or note"`
	ExternalRef string `json:"external_ref" jsonschema:"Stable ID in the host system (e.g. transcript or message ID)"`
	Title       string `json:"title,omitempty"`
	OccurredAt  string `json:"occurred_at" jsonschema:"RFC3339 timestamp of the meeting or message"`
	Language    string `json:"language,omitempty"`
	Text        string `json:"text" jsonschema:"Verbatim transcript or message text, max 200000 bytes"`
	Visibility  string `json:"visibility,omitempty" jsonschema:"private (your person only), team (default) or shared (everyone in the workspace)"`
}
type Source struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	ExternalRef string `json:"external_ref"`
	Title       string `json:"title,omitempty"`
	OccurredAt  string `json:"occurred_at"`
	Language    string `json:"language,omitempty"`
	Revision    string `json:"revision"`
	Bytes       int    `json:"bytes"`
	Actor       string `json:"actor"`
	Visibility  string `json:"visibility"`
	Created     string `json:"created_at"`
	Text        string `json:"text,omitempty"`
}

func recordSource(tx *sql.Tx, actor string, in SourceInput, now time.Time) (Source, error) {
	var out Source
	switch in.Kind {
	case "meeting", "email", "message", "call", "note":
	default:
		return out, errors.New("kind must be meeting, email, message, call or note")
	}
	if strings.TrimSpace(in.ExternalRef) == "" || len(in.ExternalRef) > 500 || strings.TrimSpace(in.Text) == "" || len(in.Text) > 200000 || !utf8.ValidString(in.Text) || len(in.Title) > 300 || len(in.Language) > 20 {
		return out, errors.New("external_ref (max 500) and UTF-8 text (max 200000 bytes) required; title max 300")
	}
	if _, e := time.Parse(time.RFC3339, in.OccurredAt); e != nil {
		return out, errors.New("occurred_at must be RFC3339")
	}
	if in.Visibility == "" {
		in.Visibility = "team"
	}
	if in.Visibility != "private" && in.Visibility != "team" && in.Visibility != "shared" {
		return out, errors.New("visibility must be private, team or shared")
	}
	rev := digest(in.Text)
	var raw []byte
	e := tx.QueryRow("SELECT payload FROM sources WHERE external_ref=? AND revision=?", in.ExternalRef, rev).Scan(&raw)
	if e == nil {
		e = json.Unmarshal(raw, &out)
		out.Text = ""
		return out, e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return out, e
	}
	out = Source{ID: newID(), Kind: in.Kind, ExternalRef: in.ExternalRef, Title: in.Title, OccurredAt: in.OccurredAt, Language: in.Language, Revision: rev, Bytes: len(in.Text), Actor: actor, Visibility: in.Visibility, Created: now.Format(time.RFC3339Nano), Text: in.Text}
	raw, _ = json.Marshal(out)
	if _, e = tx.Exec("INSERT INTO sources(id,external_ref,revision,payload) VALUES(?,?,?,?)", out.ID, out.ExternalRef, rev, raw); e != nil {
		return out, e
	}
	out.Text = ""
	return out, nil
}
func sourceFrom(q snapshotQuery, id string) (Source, error) {
	var raw []byte
	var s Source
	if e := q.QueryRow("SELECT payload FROM sources WHERE id=?", id).Scan(&raw); e != nil {
		return s, e
	}
	return s, json.Unmarshal(raw, &s)
}
func (s *Store) Sources() ([]Source, error) {
	rows, e := s.DB.Query("SELECT payload FROM sources ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		var raw []byte
		var v Source
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		v.Text = ""
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) Source(id string) (Source, error) { return sourceFrom(s.DB, id) }

// ---------- Commitments ----------

type CommitmentInput struct {
	Owner       string     `json:"owner" jsonschema:"us (we promised) or them (counterparty promised)"`
	OwnerName   string     `json:"owner_name,omitempty"`
	Description string     `json:"description"`
	Due         string     `json:"due,omitempty" jsonschema:"YYYY-MM-DD; omit when no deadline was stated"`
	Confidence  float64    `json:"confidence"`
	Evidence    []Evidence `json:"evidence" jsonschema:"1..4 exact quotes; kind source, opportunity or entity"`
}
type CommitmentsInput struct {
	OpportunityID string            `json:"opportunity_id"`
	SourceID      string            `json:"source_id"`
	Items         []CommitmentInput `json:"items"`
}
type Commitment struct {
	ID              string     `json:"id"`
	OpportunityID   string     `json:"opportunity_id"`
	SourceID        string     `json:"source_id"`
	Owner           string     `json:"owner"`
	OwnerName       string     `json:"owner_name,omitempty"`
	Description     string     `json:"description"`
	Due             string     `json:"due,omitempty"`
	Confidence      float64    `json:"confidence"`
	Evidence        []Evidence `json:"evidence"`
	State           string     `json:"state"`
	Resolution      string     `json:"resolution,omitempty"`
	FulfilledAt     string     `json:"fulfilled_at,omitempty"`
	FulfilledBy     string     `json:"fulfilled_by_action,omitempty"`
	Version         int        `json:"version"`
	Actor           string     `json:"actor"`
	Created         string     `json:"created_at"`
	Updated         string     `json:"updated_at"`
	EpistemicStatus string     `json:"epistemic_status"`
}
type SaveCommitmentsResult struct {
	Created    []Commitment `json:"created"`
	Duplicates []string     `json:"duplicate_ids"`
}

func normalize(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func checkEvidence(tx *sql.Tx, c Config, d Deal, evidence []Evidence, max int) error {
	if len(evidence) < 1 || len(evidence) > max {
		return ErrEvidence
	}
	base, e := contextSources(c, d)
	if e != nil {
		return e
	}
	for _, ev := range evidence {
		if strings.TrimSpace(ev.Quote) == "" || len(ev.Quote) > 2000 {
			return ErrEvidence
		}
		ok := false
		if ev.Kind == "source" {
			src, e := sourceFrom(tx, ev.ID)
			ok = e == nil && src.Revision == ev.Revision && strings.Contains(src.Text, ev.Quote)
		} else {
			for _, s := range base {
				if ev.Kind == s.Kind && ev.ID == s.ID && ev.Revision == s.Revision && strings.Contains(s.Text, ev.Quote) {
					ok = true
					break
				}
			}
		}
		if !ok {
			return ErrEvidence
		}
	}
	return nil
}

func saveCommitments(tx *sql.Tx, c Config, actor string, in CommitmentsInput, now time.Time) (SaveCommitmentsResult, error) {
	res := SaveCommitmentsResult{Created: []Commitment{}, Duplicates: []string{}}
	if len(in.Items) < 1 || len(in.Items) > 25 {
		return res, errors.New("items must contain 1..25 commitments")
	}
	d, e := dealFrom(tx, in.OpportunityID)
	if e != nil {
		return res, errors.New("opportunity not found")
	}
	if _, e = sourceFrom(tx, in.SourceID); e != nil {
		return res, errors.New("source not found; record_source first")
	}
	for _, it := range in.Items {
		if it.Owner != "us" && it.Owner != "them" {
			return res, errors.New("owner must be us or them")
		}
		if strings.TrimSpace(it.Description) == "" || len(it.Description) > 1000 || len(it.OwnerName) > 200 || math.IsNaN(it.Confidence) || it.Confidence < 0 || it.Confidence > 1 {
			return res, errors.New("description required (max 1000), confidence 0..1")
		}
		if it.Due != "" {
			if _, e := time.Parse("2006-01-02", it.Due); e != nil {
				return res, errors.New("due must be YYYY-MM-DD")
			}
		}
		if e = checkEvidence(tx, c, d, it.Evidence, 4); e != nil {
			return res, e
		}
		dedupe := digest(d.ID + "\x00" + it.Owner + "\x00" + normalize(it.Description))
		var existing string
		e = tx.QueryRow("SELECT id FROM commitments WHERE dedupe=?", dedupe).Scan(&existing)
		if e == nil {
			res.Duplicates = append(res.Duplicates, existing)
			continue
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return res, e
		}
		ts := now.Format(time.RFC3339Nano)
		cm := Commitment{ID: newID(), OpportunityID: d.ID, SourceID: in.SourceID, Owner: it.Owner, OwnerName: it.OwnerName, Description: it.Description, Due: it.Due, Confidence: it.Confidence, Evidence: it.Evidence, State: "open", Version: 1, Actor: actor, Created: ts, Updated: ts, EpistemicStatus: "agent_extraction; provenance_checked; inference_not_verified"}
		if e = putCommitment(tx, cm, dedupe, true); e != nil {
			return res, e
		}
		res.Created = append(res.Created, cm)
	}
	return res, nil
}
func putCommitment(tx *sql.Tx, cm Commitment, dedupe string, insert bool) error {
	raw, _ := json.Marshal(cm)
	if insert {
		_, e := tx.Exec("INSERT INTO commitments(id,dedupe,payload,state) VALUES(?,?,?,?)", cm.ID, dedupe, raw, cm.State)
		return e
	}
	r, e := tx.Exec("UPDATE commitments SET payload=?,state=? WHERE id=? AND json_extract(payload,'$.version')=?", raw, cm.State, cm.ID, cm.Version-1)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}
func commitmentFrom(q snapshotQuery, id string) (Commitment, error) {
	var raw []byte
	var cm Commitment
	if e := q.QueryRow("SELECT payload FROM commitments WHERE id=?", id).Scan(&raw); e != nil {
		return cm, e
	}
	return cm, json.Unmarshal(raw, &cm)
}

type ResolveCommitmentInput struct {
	ID              string     `json:"id"`
	ExpectedVersion int        `json:"expected_version"`
	State           string     `json:"state" jsonschema:"fulfilled or cancelled"`
	Resolution      string     `json:"resolution"`
	Evidence        []Evidence `json:"evidence,omitempty" jsonschema:"Required for fulfilled without a delivered action: proof quote from a recorded source"`
}

// Commitments delivered through an action are fulfilled automatically by the
// receipt. Manual fulfillment needs its own evidence; cancellation needs a reason.
func resolveCommitment(tx *sql.Tx, c Config, in ResolveCommitmentInput, now time.Time) (Commitment, error) {
	cm, e := commitmentFrom(tx, in.ID)
	if e != nil {
		return cm, errors.New("commitment not found")
	}
	if cm.Version != in.ExpectedVersion {
		return cm, ErrConflict
	}
	if cm.State != "open" {
		return cm, errors.New("commitment is already " + cm.State)
	}
	if strings.TrimSpace(in.Resolution) == "" || len(in.Resolution) > 1000 {
		return cm, errors.New("resolution required, max 1000 bytes")
	}
	switch in.State {
	case "fulfilled":
		d, e := dealFrom(tx, cm.OpportunityID)
		if e != nil {
			return cm, e
		}
		if e = checkEvidence(tx, c, d, in.Evidence, 4); e != nil {
			return cm, e
		}
		cm.FulfilledAt = now.Format(time.RFC3339Nano)
		cm.Evidence = append(cm.Evidence, in.Evidence...)
	case "cancelled":
	default:
		return cm, errors.New("state must be fulfilled or cancelled")
	}
	cm.State, cm.Resolution, cm.Version, cm.Updated = in.State, in.Resolution, cm.Version+1, now.Format(time.RFC3339Nano)
	return cm, putCommitment(tx, cm, "", false)
}
func (s *Store) Commitments() ([]Commitment, error) {
	rows, e := s.DB.Query("SELECT payload FROM commitments ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Commitment{}
	for rows.Next() {
		var raw []byte
		var v Commitment
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------- Actions: approval, single dispatch, receipts ----------

type ActionInput struct {
	OpportunityID string `json:"opportunity_id"`
	CommitmentID  string `json:"commitment_id,omitempty"`
	Channel       string `json:"channel" jsonschema:"email, whatsapp, sms, linkedin, call, meeting or other"`
	Recipient     string `json:"recipient"`
	Subject       string `json:"subject,omitempty"`
	Body          string `json:"body"`
	Rationale     string `json:"rationale,omitempty"`
}
type Attempt struct {
	Token      string `json:"-"`
	TokenHash  string `json:"token_sha256"`
	Started    string `json:"started_at"`
	Outcome    string `json:"outcome,omitempty"`
	ReceiptRef string `json:"receipt_ref,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Recorded   string `json:"recorded_at,omitempty"`
}
type Approval struct {
	Actor    string `json:"actor"`
	Decision string `json:"decision"`
	Note     string `json:"note,omitempty"`
	At       string `json:"at"`
}
type Action struct {
	ID            string      `json:"id"`
	Input         ActionInput `json:"payload"`
	PayloadHash   string      `json:"payload_hash"`
	State         string      `json:"state"`
	NeedsApproval bool        `json:"needs_approval"`
	ApprovalBy    string      `json:"approval_expires_at,omitempty"`
	Approval      *Approval   `json:"approval,omitempty"`
	Attempts      []Attempt   `json:"attempts"`
	Actor         string      `json:"actor"`
	Created       string      `json:"created_at"`
	Updated       string      `json:"updated_at"`
}

func actionHash(in ActionInput) string {
	payload, _ := json.Marshal([]string{in.OpportunityID, in.CommitmentID, in.Channel, in.Recipient, in.Subject, in.Body})
	return digest(string(payload))
}
func planAction(tx *sql.Tx, c Config, actor string, in ActionInput, now time.Time) (Action, error) {
	var a Action
	if !Channels[in.Channel] {
		return a, errors.New("unsupported channel")
	}
	if strings.TrimSpace(in.Recipient) == "" || len(in.Recipient) > 500 || strings.TrimSpace(in.Body) == "" || len(in.Body) > 20000 || len(in.Subject) > 500 || len(in.Rationale) > 2000 {
		return a, errors.New("recipient (max 500) and body (max 20000) required")
	}
	if _, e := dealFrom(tx, in.OpportunityID); e != nil {
		return a, errors.New("opportunity not found")
	}
	if in.CommitmentID != "" {
		cm, e := commitmentFrom(tx, in.CommitmentID)
		if e != nil || cm.OpportunityID != in.OpportunityID {
			return a, errors.New("commitment not found for this opportunity")
		}
		if cm.State != "open" {
			return a, errors.New("commitment is already " + cm.State)
		}
	}
	ts := now.Format(time.RFC3339Nano)
	a = Action{ID: newID(), Input: in, PayloadHash: actionHash(in), NeedsApproval: c.needsApproval(in.Channel), Attempts: []Attempt{}, Actor: actor, Created: ts, Updated: ts}
	a.State = "ready"
	if a.NeedsApproval {
		a.State = "awaiting_approval"
		a.ApprovalBy = now.Add(c.approvalWindow()).Format(time.RFC3339Nano)
	}
	return a, putAction(tx, a, true)
}
func putAction(tx *sql.Tx, a Action, insert bool) error {
	raw, _ := json.Marshal(a)
	if insert {
		_, e := tx.Exec("INSERT INTO actions(id,payload,state) VALUES(?,?,?)", a.ID, raw, a.State)
		return e
	}
	_, e := tx.Exec("UPDATE actions SET payload=?,state=? WHERE id=?", raw, a.State, a.ID)
	return e
}
func actionFrom(q snapshotQuery, id string) (Action, error) {
	var raw []byte
	var a Action
	if e := q.QueryRow("SELECT payload FROM actions WHERE id=?", id).Scan(&raw); e != nil {
		return a, errors.New("action not found")
	}
	return a, json.Unmarshal(raw, &a)
}
func expire(a *Action, now time.Time) bool {
	if !a.NeedsApproval || (a.State != "awaiting_approval" && a.State != "ready" && a.State != "failed") {
		return false
	}
	t, e := time.Parse(time.RFC3339Nano, a.ApprovalBy)
	if e == nil && !now.Before(t) {
		a.State = "expired"
		return true
	}
	return false
}

type GrantInput struct {
	ActionID    string `json:"action_id"`
	PayloadHash string `json:"payload_hash" jsonschema:"Exact payload_hash shown to the approver"`
	Decision    string `json:"decision" jsonschema:"approve or reject"`
	Note        string `json:"note,omitempty"`
}

func grantApproval(tx *sql.Tx, actor string, in GrantInput, now time.Time) (Action, error) {
	a, e := actionFrom(tx, in.ActionID)
	if e != nil {
		return a, e
	}
	if expire(&a, now) {
		putAction(tx, a, false)
		return a, errors.New("approval window expired; plan a new action")
	}
	if a.State != "awaiting_approval" {
		return a, errors.New("action is " + a.State + ", not awaiting approval")
	}
	if in.PayloadHash != a.PayloadHash {
		return a, ErrApproval
	}
	if actor == a.Actor {
		return a, ErrSelfGrant
	}
	if len(in.Note) > 1000 {
		return a, errors.New("note max 1000 bytes")
	}
	switch in.Decision {
	case "approve":
		a.State = "ready"
	case "reject":
		a.State = "rejected"
	default:
		return a, errors.New("decision must be approve or reject")
	}
	a.Approval = &Approval{Actor: actor, Decision: in.Decision, Note: in.Note, At: now.Format(time.RFC3339Nano)}
	a.Updated = now.Format(time.RFC3339Nano)
	return a, putAction(tx, a, false)
}

type DispatchInput struct {
	ActionID    string `json:"action_id"`
	PayloadHash string `json:"payload_hash"`
}
type DispatchResult struct {
	SendAuthorized bool   `json:"send_authorized"`
	Action         Action `json:"action"`
	DispatchToken  string `json:"dispatch_token"`
	Instruction    string `json:"instruction"`
}

// beginDispatch is the single gate before the host sends anything. It succeeds
// once per attempt; a second call while an attempt is open is refused.
func beginDispatch(tx *sql.Tx, c Config, actor string, in DispatchInput, now time.Time) (DispatchResult, error) {
	var r DispatchResult
	a, e := actionFrom(tx, in.ActionID)
	if e != nil {
		return r, e
	}
	if in.PayloadHash != a.PayloadHash {
		return r, ErrApproval
	}
	switch a.State {
	case "ready", "failed":
	case "dispatched", "unknown", "delivered":
		return r, ErrDispatched
	default:
		return r, ErrApproval
	}
	if a.NeedsApproval || c.needsApproval(a.Input.Channel) {
		expires, err := time.Parse(time.RFC3339Nano, a.ApprovalBy)
		if a.Approval == nil || a.Approval.Decision != "approve" || err != nil || !now.Before(expires) {
			return r, ErrApproval
		}
	}
	if a.Input.CommitmentID != "" {
		if cm, e := commitmentFrom(tx, a.Input.CommitmentID); e != nil || cm.State != "open" {
			return r, errors.New("linked commitment is no longer open; do not send")
		}
	}
	var b [24]byte
	if _, e = rand.Read(b[:]); e != nil {
		return r, e
	}
	token := hex.EncodeToString(b[:])
	a.Attempts = append(a.Attempts, Attempt{TokenHash: digest(token), Started: now.Format(time.RFC3339Nano)})
	a.State, a.Updated = "dispatched", now.Format(time.RFC3339Nano)
	if e = putAction(tx, a, false); e != nil {
		return r, e
	}
	return DispatchResult{SendAuthorized: true, Action: a, DispatchToken: token, Instruction: "Send exactly the approved payload once through your own connector, then call record_outcome with this token. If you cannot tell whether it was sent, record outcome unknown; never resend blindly."}, nil
}

type OutcomeInput struct {
	ActionID      string `json:"action_id"`
	DispatchToken string `json:"dispatch_token"`
	Outcome       string `json:"outcome" jsonschema:"delivered, failed or unknown; an unknown outcome may later be reconciled to delivered or failed"`
	ReceiptRef    string `json:"receipt_ref,omitempty" jsonschema:"Provider message ID or other verifiable receipt; required for delivered"`
	Detail        string `json:"detail,omitempty"`
}

func recordOutcome(tx *sql.Tx, c Config, in OutcomeInput, now time.Time) (Action, error) {
	a, e := actionFrom(tx, in.ActionID)
	if e != nil {
		return a, e
	}
	if len(a.Attempts) == 0 {
		return a, errors.New("no dispatch attempt exists")
	}
	at := &a.Attempts[len(a.Attempts)-1]
	if digest(in.DispatchToken) != at.TokenHash {
		return a, errors.New("dispatch token does not match the latest attempt")
	}
	if a.State != "dispatched" && a.State != "unknown" {
		return a, errors.New("outcome already final: " + a.State)
	}
	if len(in.ReceiptRef) > 500 || len(in.Detail) > 2000 {
		return a, errors.New("receipt_ref max 500, detail max 2000")
	}
	switch in.Outcome {
	case "delivered":
		if strings.TrimSpace(in.ReceiptRef) == "" {
			return a, errors.New("delivered requires a receipt_ref from the provider")
		}
	case "failed":
	case "unknown":
		if a.State == "unknown" {
			return a, errors.New("outcome is already unknown; reconcile to delivered or failed")
		}
	default:
		return a, errors.New("outcome must be delivered, failed or unknown")
	}
	ts := now.Format(time.RFC3339Nano)
	at.Outcome, at.ReceiptRef, at.Detail, at.Recorded = in.Outcome, in.ReceiptRef, in.Detail, ts
	a.State, a.Updated = in.Outcome, ts
	if in.Outcome == "delivered" && a.Input.CommitmentID != "" {
		cm, e := commitmentFrom(tx, a.Input.CommitmentID)
		if e != nil {
			return a, e
		}
		if cm.State == "open" {
			cm.State, cm.FulfilledAt, cm.FulfilledBy = "fulfilled", ts, a.ID
			cm.Resolution = "Delivered via " + a.Input.Channel + " (receipt " + in.ReceiptRef + ")"
			cm.Version, cm.Updated = cm.Version+1, ts
			if e = putCommitment(tx, cm, "", false); e != nil {
				return a, e
			}
		}
	}
	return a, putAction(tx, a, false)
}
func (s *Store) Actions() ([]Action, error) {
	rows, e := s.DB.Query("SELECT payload FROM actions ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Action{}
	now := time.Now().UTC()
	for rows.Next() {
		var raw []byte
		var v Action
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		expire(&v, now)
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------- Fulfillment report ----------

type AttentionItem struct {
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	OpportunityID string `json:"opportunity_id"`
	Reason        string `json:"reason"`
	Due           string `json:"due,omitempty"`
}
type FulfillmentReport struct {
	AsOf             string                    `json:"as_of"`
	Commitments      map[string]int            `json:"commitments"`
	ByOwner          map[string]map[string]int `json:"by_owner"`
	OnTimeRate       *float64                  `json:"on_time_rate"`
	OnTimeDefinition string                    `json:"on_time_definition"`
	Actions          map[string]int            `json:"actions"`
	Attention        []AttentionItem           `json:"attention"`
}

func (s *Store) Fulfillment(now time.Time) (FulfillmentReport, error) {
	return s.FulfillmentFor(now, nil)
}

// FulfillmentFor limits the report to opportunities allowed by the filter (nil = all).
func (s *Store) FulfillmentFor(now time.Time, allow func(opportunityID string) bool) (FulfillmentReport, error) {
	r := FulfillmentReport{AsOf: now.Format(time.RFC3339), Commitments: map[string]int{}, ByOwner: map[string]map[string]int{"us": {}, "them": {}}, Actions: map[string]int{}, Attention: []AttentionItem{}, OnTimeDefinition: "fulfilled on or before due / (fulfilled with a due date + open past due). Commitments without a due date are excluded. Unknown outcomes are not counted as delivered."}
	cms, e := s.Commitments()
	if e != nil {
		return r, e
	}
	today := now.Format("2006-01-02")
	var onTime, denom int
	for _, cm := range cms {
		if allow != nil && !allow(cm.OpportunityID) {
			continue
		}
		bucket := cm.State
		if cm.State == "open" && cm.Due != "" && cm.Due < today {
			bucket = "overdue"
		}
		if cm.State == "fulfilled" && cm.Due != "" {
			denom++
			if cm.FulfilledAt[:10] <= cm.Due {
				onTime++
				bucket = "fulfilled_on_time"
			} else {
				bucket = "fulfilled_late"
			}
		}
		if bucket == "overdue" {
			denom++
			r.Attention = append(r.Attention, AttentionItem{"commitment_overdue", cm.ID, cm.OpportunityID, cm.Owner + ": " + cm.Description, cm.Due})
		}
		r.Commitments[bucket]++
		r.ByOwner[cm.Owner][bucket]++
	}
	if denom > 0 {
		v := float64(onTime) / float64(denom)
		r.OnTimeRate = &v
	}
	acts, e := s.Actions()
	if e != nil {
		return r, e
	}
	for _, a := range acts {
		if allow != nil && !allow(a.Input.OpportunityID) {
			continue
		}
		r.Actions[a.State]++
		switch a.State {
		case "unknown":
			r.Attention = append(r.Attention, AttentionItem{"outcome_unknown", a.ID, a.Input.OpportunityID, "Delivery outcome unknown; check the provider and reconcile before any resend", ""})
		case "awaiting_approval":
			r.Attention = append(r.Attention, AttentionItem{"awaiting_approval", a.ID, a.Input.OpportunityID, "Waiting for an approver on " + a.Input.Channel, ""})
		case "dispatched":
			if t, e := time.Parse(time.RFC3339Nano, a.Updated); e == nil && now.Sub(t) > time.Hour {
				r.Attention = append(r.Attention, AttentionItem{"dispatch_unreported", a.ID, a.Input.OpportunityID, "Dispatched over an hour ago without an outcome; record unknown or the actual result", ""})
			}
		}
	}
	sort.SliceStable(r.Attention, func(i, j int) bool { return r.Attention[i].Kind < r.Attention[j].Kind })
	return r, nil
}
