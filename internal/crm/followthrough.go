package crm

// Follow-through & unified scheduled actions: the CRM records what was promised,
// schedules or prepares actions, gates approval (the owner's approver credential
// in execution mode "approval"; no gate in mode "autonomous" except always_ask
// channels), enforces single dispatch and records honest outcomes including "unknown".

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
	// ErrUnknownOutcome blocks a replacement action while an earlier send to
	// the same recipient has an unreconciled unknown outcome (CRP-17).
	ErrUnknownOutcome = errors.New("an earlier send to this recipient has an unknown outcome; reconcile it to delivered or failed before planning or dispatching a replacement")
	ErrSelfGrant      = errors.New("separate approver identity required by workspace policy")
	ErrLease          = errors.New("lease is expired, stale or owned by another agent")
)

// ExecutionPolicy is owner-controlled configuration.
//
// Mode chooses how much the agents may do on their own, like the permission
// modes of a coding agent:
//   - "approval" (default): every outbound action waits for a human approval,
//     except channels listed in AutoApprove (or "*").
//   - "autonomous": agents send on their own within the outbound guards, except
//     channels listed in AlwaysAsk (or "*"), which still wait for a human.
//
// When a policy file is in use, an approval must come from a principal with the
// approver role: the owner's own credential, used in the owner console or the
// CLI and never handed to an agent. AllowChatApproval restores the weaker legacy
// flow in which an agent relays the human's yes from chat with a note.
type ExecutionPolicy struct {
	EmailVerifier           string   `json:"email_verifier_spki_base64,omitempty"`
	Mode                    string   `json:"mode,omitempty" jsonschema:"approval (default) or autonomous"`
	AutoApprove             []string `json:"auto_approve,omitempty"`
	AlwaysAsk               []string `json:"always_ask,omitempty"`
	AllowChatApproval       bool     `json:"allow_chat_approval,omitempty"`
	ApprovalHours           int      `json:"approval_hours,omitempty"`
	RequireSeparateApprover bool     `json:"require_separate_approver,omitempty"`
	// External approval authorities (e.g. a one-time token issued by another
	// system or a signature tool). When RequireExternalAuthority is set, every
	// approval must cite one of them and its reference.
	ExternalAuthorities      []string `json:"external_authorities,omitempty"`
	RequireExternalAuthority bool     `json:"require_external_authority,omitempty"`
}

// ExecutionModes lists the accepted values of execution.mode.
var ExecutionModes = []string{"approval", "autonomous"}

// ExecutionMode returns the effective mode ("approval" when unset).
func (c Config) ExecutionMode() string {
	if c.Execution.Mode == "" {
		return "approval"
	}
	return c.Execution.Mode
}

func validateExecution(x ExecutionPolicy) error {
	if x.Mode != "" && !has(ExecutionModes, x.Mode) {
		return errors.New("execution.mode must be approval or autonomous")
	}
	for _, list := range [][]string{x.AutoApprove, x.AlwaysAsk} {
		for _, ch := range list {
			if ch != "*" && !Channels[ch] {
				return errors.New("unknown channel in execution: " + ch)
			}
		}
	}
	return nil
}

var Channels = map[string]bool{
	"email": true, "whatsapp": true, "sms": true, "linkedin": true,
	"x": true, "telegram": true, "slack": true, "discord": true,
	"call": true, "meeting": true, "other": true,
}

func (c Config) needsApproval(channel string) bool {
	if c.Execution.RequireExternalAuthority {
		return true
	}
	if c.ExecutionMode() == "autonomous" {
		for _, v := range c.Execution.AlwaysAsk {
			if v == "*" || v == channel {
				return true
			}
		}
		return false
	}
	for _, v := range c.Execution.AutoApprove {
		if v == "*" || v == channel {
			return false
		}
	}
	return true
}

// NeedsApproval reports whether an outbound action on channel waits for a human.
func (c Config) NeedsApproval(channel string) bool { return c.needsApproval(channel) }

func (c Config) approvalWindow() time.Duration {
	h := c.Execution.ApprovalHours
	if h <= 0 {
		h = 72
	}
	return time.Duration(h) * time.Hour
}

// ---------- Sources ----------

type SourceInput struct {
	Kind          string   `json:"kind" jsonschema:"meeting, email, message, call or note"`
	ExternalRef   string   `json:"external_ref" jsonschema:"Stable ID in the host system (e.g. transcript or message ID)"`
	OpportunityID string   `json:"opportunity_id,omitempty" jsonschema:"Optional linked opportunity ID"`
	EntityIDs     []string `json:"entity_ids,omitempty" jsonschema:"Optional linked entity IDs"`
	Title         string   `json:"title,omitempty"`
	OccurredAt    string   `json:"occurred_at" jsonschema:"RFC3339 timestamp of the meeting or message"`
	Language      string   `json:"language,omitempty"`
	Text          string   `json:"text" jsonschema:"Verbatim transcript or message text, max 200000 bytes"`
	Visibility    string   `json:"visibility,omitempty" jsonschema:"private (your person only), team (default) or shared (everyone in the workspace)"`
	Direction     string   `json:"direction,omitempty" jsonschema:"Optional: outbound (we sent it) or inbound (we received it). Lets the owner report count sends made outside the CRM; omit when unknown. A source already recorded with the same external_ref and text keeps its first direction"`
}

type Source struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	ExternalRef   string   `json:"external_ref"`
	OpportunityID string   `json:"opportunity_id,omitempty"`
	EntityIDs     []string `json:"entity_ids,omitempty"`
	Title         string   `json:"title,omitempty"`
	OccurredAt    string   `json:"occurred_at"`
	Language      string   `json:"language,omitempty"`
	Revision      string   `json:"revision"`
	Bytes         int      `json:"bytes"`
	Actor         string   `json:"actor"`
	Visibility    string   `json:"visibility"`
	Created       string   `json:"created_at"`
	Direction     string   `json:"direction,omitempty"`
	Text          string   `json:"text,omitempty"`
}

func recordSource(tx *sql.Tx, c Config, actor string, in SourceInput, now time.Time) (Source, error) {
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
	if in.OpportunityID != "" {
		if _, e := dealFrom(tx, in.OpportunityID); e != nil {
			return out, errors.New("opportunity not found")
		}
	}
	entityIDs, err := normalizeContacts(in.EntityIDs)
	if err != nil {
		return out, err
	}
	if len(entityIDs) > 0 {
		if err = ValidateLink(c, Deal{ContactIDs: entityIDs}); err != nil {
			return out, err
		}
	}
	if in.Visibility == "" {
		in.Visibility = "team"
	}
	if in.Visibility != "private" && in.Visibility != "team" && in.Visibility != "shared" {
		return out, errors.New("visibility must be private, team or shared")
	}
	if in.Direction != "" && in.Direction != "outbound" && in.Direction != "inbound" {
		return out, errors.New("direction must be outbound or inbound")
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
	out = Source{
		ID: newID(), Kind: in.Kind, ExternalRef: in.ExternalRef,
		OpportunityID: in.OpportunityID, EntityIDs: entityIDs,
		Title: in.Title, OccurredAt: in.OccurredAt, Language: in.Language,
		Revision: rev, Bytes: len(in.Text), Actor: actor, Visibility: in.Visibility,
		Created: now.Format(time.RFC3339Nano), Direction: in.Direction,
	}
	raw, _ = json.Marshal(out)
	if _, e = tx.Exec("INSERT INTO sources(id,external_ref,revision,payload,body) VALUES(?,?,?,?,?)", out.ID, out.ExternalRef, rev, raw, in.Text); e != nil {
		return out, e
	}
	return out, nil
}

func sourceMetaFrom(q snapshotQuery, id string) (Source, error) {
	var raw []byte
	var s Source
	if e := q.QueryRow("SELECT payload FROM sources WHERE id=?", id).Scan(&raw); e != nil {
		return s, e
	}
	e := json.Unmarshal(raw, &s)
	s.Text = ""
	return s, e
}

func sourceFrom(q snapshotQuery, id string) (Source, error) {
	var raw []byte
	var body string
	var s Source
	if e := q.QueryRow("SELECT payload,body FROM sources WHERE id=?", id).Scan(&raw, &body); e != nil {
		return s, e
	}
	if e := json.Unmarshal(raw, &s); e != nil {
		return s, e
	}
	if body != "" {
		s.Text = body
	}
	return s, nil
}

// Sources returns metadata only; verbatim transcripts remain in the separate body column.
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
	if _, e = sourceMetaFrom(tx, in.SourceID); e != nil {
		return res, errors.New("source not found; record source first")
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

// ---------- Unified Actions (immediate, scheduled, approval, single dispatch, receipts) ----------

type ActionInput struct {
	ObjectiveKey       string       `json:"objective_key,omitempty" jsonschema:"Stable lowercase SHA-256 from the objective coordinator, one dispatch per key"`
	ObjectiveExpiresAt string       `json:"objective_expires_at,omitempty" jsonschema:"Required RFC3339 deadline with objective_key"`
	OpportunityID      string       `json:"opportunity_id"`
	CommitmentID       string       `json:"commitment_id,omitempty"`
	Channel            string       `json:"channel" jsonschema:"email, whatsapp, sms, linkedin, x, telegram, slack, discord, call, meeting or other"`
	Recipient          string       `json:"recipient"`
	Subject            string       `json:"subject,omitempty"`
	Body               string       `json:"body"`
	Rationale          string       `json:"rationale,omitempty"`
	ScheduledFor       string       `json:"scheduled_for,omitempty" jsonschema:"Optional RFC3339 timestamp to schedule activation by crm work"`
	Task               *TaskRef     `json:"task,omitempty" jsonschema:"Optional canonical task reference revalidated before activation"`
	MaxAttempts        int          `json:"max_attempts,omitempty" jsonschema:"Bounded worker activation retries (1..10, default 3 when scheduled)"`
	RecipientTimezone  string       `json:"recipient_timezone,omitempty" jsonschema:"IANA zone of the recipient for contact hours; defaults to contact.timezone"`
	Tags               *MessageTags `json:"tags,omitempty" jsonschema:"Labels for learning (hook, cta, personalization, segment, sequence, experiment); not part of the payload hash"`
}

type Attempt struct {
	EmailVerifiedAt   string `json:"email_verified_at,omitempty"`
	EmailVerifierHash string `json:"email_verifier_sha256,omitempty"`
	EmailProof        string `json:"email_proof,omitempty"`
	Actor             string `json:"actor,omitempty"`
	Token             string `json:"-"`
	TokenHash         string `json:"token_sha256"`
	Started           string `json:"started_at"`
	Outcome           string `json:"outcome,omitempty"`
	ReceiptRef        string `json:"receipt_ref,omitempty"`
	Detail            string `json:"detail,omitempty"`
	Recorded          string `json:"recorded_at,omitempty"`
}

type Approval struct {
	Actor    string `json:"actor"`
	Decision string `json:"decision"`
	// Basis is "owner" (direct owner decision), "rule" (autonomous or
	// auto_approve rule configured by the owner, CRP-7) or "external".
	Basis string `json:"basis,omitempty"`
	// RuleRef names the configured rule for Basis "rule".
	RuleRef string `json:"rule_ref,omitempty"`
	// PayloadHash is the exact payload hash this decision covers.
	PayloadHash  string `json:"payload_hash,omitempty"`
	Note         string `json:"note,omitempty"`
	Authority    string `json:"authority,omitempty"`
	AuthorityRef string `json:"authority_ref,omitempty"`
	At           string `json:"at"`
}

// ruleApproval records the authorization for an action that needs no human
// approval under the owner's execution policy, so autonomous sends are as
// auditable as approved ones (CRP-7). It returns nil when a human approval
// is required.
func (c Config) ruleApproval(a Action, now time.Time) *Approval {
	if c.needsApproval(a.Input.Channel) {
		return nil
	}
	ref := ""
	if c.ExecutionMode() == "autonomous" {
		ref = "execution.mode=autonomous"
	} else {
		for _, v := range c.Execution.AutoApprove {
			if v == "*" || v == a.Input.Channel {
				ref = "execution.auto_approve=" + v
				break
			}
		}
	}
	if ref == "" {
		return nil
	}
	return &Approval{
		Actor: "policy:execution", Decision: "approve", Basis: "rule",
		RuleRef: ref, PayloadHash: a.PayloadHash, At: now.Format(time.RFC3339Nano),
	}
}

type Action struct {
	HistoricalOutcomeHistory []Attempt   `json:"historical_outcome_history,omitempty"`
	Historical               bool        `json:"historical,omitempty"`
	HistoricalRef            string      `json:"historical_ref,omitempty"`
	ID                       string      `json:"id"`
	Input                    ActionInput `json:"payload"`
	PayloadHash              string      `json:"payload_hash"`
	State                    string      `json:"state"`
	NeedsApproval            bool        `json:"needs_approval"`
	ApprovalBy               string      `json:"approval_expires_at,omitempty"`
	Approval                 *Approval   `json:"approval,omitempty"`
	Attempts                 []Attempt   `json:"attempts"`
	Due                      string      `json:"due,omitempty"`
	MaxAttempts              int         `json:"max_attempts,omitempty"`
	ScheduleAttempts         int         `json:"schedule_attempts,omitempty"`
	LeaseOwner               string      `json:"lease_owner,omitempty"`
	LeaseToken               string      `json:"lease_token,omitempty"`
	LeaseUntil               string      `json:"lease_until,omitempty"`
	Reason                   string      `json:"reason,omitempty"`
	Actor                    string      `json:"actor"`
	Created                  string      `json:"created_at"`
	Updated                  string      `json:"updated_at"`
}

type ClaimInput struct {
	LeaseSeconds int `json:"lease_seconds"`
}

type LeaseInput struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

type RetryInput struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Reason string `json:"reason"`
}

type CancelInput struct {
	ID string `json:"id"`
}

type ClaimResult struct {
	Action *Action `json:"action"`
}

func actionHash(in ActionInput) string {
	fields := []string{in.OpportunityID, in.CommitmentID, in.Channel, in.Recipient, in.Subject, in.Body}
	if in.ObjectiveKey != "" {
		fields = append(fields, in.ObjectiveKey, in.ObjectiveExpiresAt)
	}
	payload, _ := json.Marshal(fields)
	return digest(string(payload))
}

func clearActionLease(a *Action) {
	a.LeaseOwner = ""
	a.LeaseToken = ""
	a.LeaseUntil = ""
}

func taskReady(tx *sql.Tx, c Config, ref TaskRef, now time.Time) error {
	t, e := readTask(tx, c, ref, now)
	if e != nil {
		return e
	}
	if t.State != "open" || t.Revision != ref.Revision {
		return ErrTaskChanged
	}
	return nil
}

// Check within the same write transaction as planning or dispatch. A coordinated
// objective is one-shot even after a reported failure. A new attempt requires
// a separately reviewed objective. Legacy actions keep their normal retry policy.
func checkObjective(tx *sql.Tx, in ActionInput, now time.Time) error {
	if in.ObjectiveKey == "" && in.ObjectiveExpiresAt == "" {
		return nil
	}
	_, err := hex.DecodeString(in.ObjectiveKey)
	expires, timeErr := time.Parse(time.RFC3339Nano, in.ObjectiveExpiresAt)
	if len(in.ObjectiveKey) != 64 || err != nil || strings.ToLower(in.ObjectiveKey) != in.ObjectiveKey || timeErr != nil || !now.Before(expires) {
		return errors.New("objective requires a lowercase SHA-256 key and a future RFC3339 deadline")
	}
	if in.ScheduledFor != "" {
		due, err := time.Parse(time.RFC3339Nano, in.ScheduledFor)
		if err != nil || !due.Before(expires) {
			return errors.New("schedule must precede objective expiry")
		}
	}
	var used bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM actions WHERE state IN ('dispatched','unknown','delivered','failed')
 AND json_extract(CAST(payload AS TEXT),'$.payload.objective_key')=?
 AND (state!='failed' OR json_array_length(CAST(payload AS TEXT),'$.attempts')>0))`, in.ObjectiveKey).Scan(&used)
	if err != nil {
		return err
	}
	if used {
		return ErrDispatched
	}
	return nil
}

// checkUnknownReplacement refuses a replacement for a send whose outcome is
// still unknown (CRP-17): same recipient and channel with an equivalent body,
// or the same linked commitment, until the unknown is reconciled to
// delivered or failed. excludeID is the action being dispatched itself.
func checkUnknownReplacement(tx *sql.Tx, in ActionInput, excludeID string) error {
	rows, e := tx.Query("SELECT payload FROM actions WHERE state IN ('unknown','dispatched')")
	if e != nil {
		return e
	}
	defer rows.Close()
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return e
		}
		var prior Action
		if e = json.Unmarshal(raw, &prior); e != nil {
			return e
		}
		if prior.ID == excludeID {
			continue
		}
		if in.CommitmentID != "" && prior.Input.CommitmentID == in.CommitmentID {
			return ErrUnknownOutcome
		}
		if prior.Input.Channel != in.Channel ||
			!strings.EqualFold(strings.TrimSpace(prior.Input.Recipient), strings.TrimSpace(in.Recipient)) {
			continue
		}
		sameBody := norm(prior.Input.Body) == norm(in.Body) && norm(prior.Input.Subject) == norm(in.Subject)
		if sameBody {
			return ErrUnknownOutcome
		}
	}
	return rows.Err()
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
	if e := validateTags(in.Tags); e != nil {
		return a, e
	}
	if in.RecipientTimezone != "" {
		if _, e := time.LoadLocation(in.RecipientTimezone); e != nil || len(in.RecipientTimezone) > 64 {
			return a, errors.New("recipient_timezone must be an IANA zone")
		}
	}
	if e := checkObjective(tx, in, now); e != nil {
		return a, e
	}
	if e := checkUnknownReplacement(tx, in, ""); e != nil {
		return a, e
	}
	if e := checkBeforePlan(tx, in); e != nil {
		return a, e
	}
	if e := checkExperimentTags(tx, in); e != nil {
		return a, e
	}
	// Scheduled actions are intentionally accepted outside the current contact window;
	// the full policy is rechecked when they are actually dispatched.
	if in.ScheduledFor == "" {
		if e := checkBeforeDispatch(tx, c, actor, Action{Input: in}, now); e != nil {
			return a, e
		}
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
	a = Action{
		ID: newID(), Input: in, PayloadHash: actionHash(in),
		NeedsApproval: c.needsApproval(in.Channel),
		Attempts:      []Attempt{}, Actor: actor, Created: ts, Updated: ts,
	}
	if in.ScheduledFor != "" || in.Task != nil {
		due := now
		if in.ScheduledFor != "" {
			var e error
			due, e = time.Parse(time.RFC3339Nano, in.ScheduledFor)
			if e != nil || due.Year() < 1970 || due.Year() > 2200 {
				return a, errors.New("scheduled_for must be RFC3339 between 1970 and 2200")
			}
		}
		maxAttempts := in.MaxAttempts
		if maxAttempts == 0 {
			maxAttempts = 3
		}
		if maxAttempts < 1 || maxAttempts > 10 {
			return a, errors.New("max_attempts must be 1..10")
		}
		if in.Task != nil {
			if e := taskReady(tx, c, *in.Task, now); e != nil {
				return a, e
			}
		}
		a.State = "scheduled"
		a.Due = due.UTC().Format(time.RFC3339Nano)
		a.MaxAttempts = maxAttempts
		return a, putAction(tx, a, true)
	}
	if in.MaxAttempts != 0 {
		return a, errors.New("max_attempts is only valid with scheduled_for or task")
	}
	a.State = "ready"
	if a.NeedsApproval {
		a.State = "awaiting_approval"
		a.ApprovalBy = now.Add(c.approvalWindow()).Format(time.RFC3339Nano)
	} else {
		a.Approval = c.ruleApproval(a, now)
	}
	return a, putAction(tx, a, true)
}

func putAction(tx *sql.Tx, a Action, _ bool) error {
	raw, e := json.Marshal(a)
	if e != nil {
		return e
	}
	var dueNano, untilNano int64
	if a.Due != "" {
		t, err := time.Parse(time.RFC3339Nano, a.Due)
		if err != nil {
			return err
		}
		dueNano = t.UnixNano()
	}
	if a.LeaseUntil != "" {
		t, err := time.Parse(time.RFC3339Nano, a.LeaseUntil)
		if err != nil {
			return err
		}
		untilNano = t.UnixNano()
	}
	_, e = tx.Exec(`INSERT INTO actions(id,payload,state,due,lease_until) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,state=excluded.state,due=excluded.due,lease_until=excluded.lease_until`, a.ID, raw, a.State, dueNano, untilNano)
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

func claimAction(tx *sql.Tx, c Config, actor string, in ClaimInput, now time.Time) (ClaimResult, error) {
	var result ClaimResult
	if in.LeaseSeconds < 1 || in.LeaseSeconds > 300 {
		return result, errors.New("lease_seconds must be 1..300")
	}
	rows, e := tx.Query(`SELECT payload FROM actions WHERE (state='scheduled' AND due<=?) OR (state='leased' AND lease_until<=?) ORDER BY due,id LIMIT 100`, now.UnixNano(), now.UnixNano())
	if e != nil {
		return result, e
	}
	candidates := []Action{}
	for rows.Next() {
		var raw []byte
		var a Action
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return result, e
		}
		if e = json.Unmarshal(raw, &a); e != nil {
			rows.Close()
			return result, e
		}
		candidates = append(candidates, a)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return result, e
	}
	for _, a := range candidates {
		if a.ScheduleAttempts >= a.MaxAttempts {
			a.State = "failed"
			a.Reason = "attempts_exhausted"
			clearActionLease(&a)
		} else {
			if a.Input.Task != nil {
				e = taskReady(tx, c, *a.Input.Task, now)
			} else {
				e = nil
			}
			if errors.Is(e, ErrTaskChanged) {
				a.State = "canceled"
				a.Reason = "task_changed"
				clearActionLease(&a)
			} else if e != nil {
				return result, e
			} else {
				if e = spend(tx, now.Format("2006-01-02"), "job_attempts", 1, c.Limits().DailyJobs); e != nil {
					return result, e
				}
				a.State = "leased"
				a.ScheduleAttempts++
				a.LeaseOwner = actor
				a.LeaseToken = newID()
				a.LeaseUntil = now.Add(time.Duration(in.LeaseSeconds) * time.Second).Format(time.RFC3339Nano)
				a.Updated = now.Format(time.RFC3339Nano)
				if e = putAction(tx, a, false); e != nil {
					return result, e
				}
				result.Action = &a
				return result, nil
			}
		}
		a.Updated = now.Format(time.RFC3339Nano)
		if e = putAction(tx, a, false); e != nil {
			return result, e
		}
		if e = recordEvent(tx, actor, "action."+a.State, "", "", a.ID); e != nil {
			return result, e
		}
	}
	return result, nil
}

func ownedActionLease(a Action, actor, token string, now time.Time) bool {
	until, e := time.Parse(time.RFC3339Nano, a.LeaseUntil)
	return e == nil && a.State == "leased" && a.LeaseOwner == actor && token != "" && a.LeaseToken == token && until.After(now)
}

func activateAction(tx *sql.Tx, c Config, actor string, in LeaseInput, now time.Time) (Action, error) {
	a, e := actionFrom(tx, in.ID)
	if e != nil {
		return a, e
	}
	if !ownedActionLease(a, actor, in.Token, now) {
		return a, ErrLease
	}
	if a.Input.Task != nil {
		if e = taskReady(tx, c, *a.Input.Task, now); errors.Is(e, ErrTaskChanged) {
			a.State = "canceled"
			a.Reason = "task_changed"
			clearActionLease(&a)
			a.Updated = now.Format(time.RFC3339Nano)
			return a, putAction(tx, a, false)
		} else if e != nil {
			return a, e
		}
	}
	if e = checkObjective(tx, a.Input, now); e != nil {
		return a, e
	}
	if e = checkUnknownReplacement(tx, a.Input, a.ID); e != nil {
		return a, e
	}
	a.NeedsApproval = c.needsApproval(a.Input.Channel)
	a.State = "ready"
	if a.NeedsApproval {
		a.State = "awaiting_approval"
		a.ApprovalBy = now.Add(c.approvalWindow()).Format(time.RFC3339Nano)
		a.Approval = nil
	} else {
		a.Approval = c.ruleApproval(a, now)
	}
	clearActionLease(&a)
	a.Updated = now.Format(time.RFC3339Nano)
	if e = putAction(tx, a, false); e != nil {
		return a, e
	}
	if e = recordEvent(tx, actor, "action.activated", "", "", a.ID); e != nil {
		return a, e
	}
	return a, nil
}

func retryAction(tx *sql.Tx, actor string, in RetryInput, now time.Time) (Action, error) {
	a, e := actionFrom(tx, in.ID)
	if e != nil {
		return a, e
	}
	if !ownedActionLease(a, actor, in.Token, now) {
		return a, ErrLease
	}
	if in.Reason == "" || len(in.Reason) > 200 {
		return a, errors.New("reason required, max 200 bytes; do not include secrets")
	}
	a.Reason = in.Reason
	if a.ScheduleAttempts >= a.MaxAttempts {
		a.State = "failed"
	} else {
		a.State = "scheduled"
		a.Due = now.Add(time.Duration(1<<uint(a.ScheduleAttempts-1)) * time.Second).Format(time.RFC3339Nano)
	}
	clearActionLease(&a)
	a.Updated = now.Format(time.RFC3339Nano)
	return a, putAction(tx, a, false)
}

func cancelAction(tx *sql.Tx, in CancelInput, now time.Time) (Action, error) {
	a, e := actionFrom(tx, in.ID)
	if e != nil {
		return a, e
	}
	switch a.State {
	case "scheduled", "leased", "awaiting_approval", "ready":
	default:
		return a, ErrConflict
	}
	a.State = "canceled"
	a.Reason = "explicit_cancel"
	clearActionLease(&a)
	a.Updated = now.Format(time.RFC3339Nano)
	return a, putAction(tx, a, false)
}

type GrantInput struct {
	ActionID     string `json:"action_id"`
	PayloadHash  string `json:"payload_hash" jsonschema:"Exact payload_hash shown to the human"`
	Decision     string `json:"decision" jsonschema:"approve or reject"`
	Note         string `json:"note,omitempty" jsonschema:"Human confirmation summary (required when relaying the human's answer directly in GrokBot)"`
	Authority    string `json:"authority,omitempty" jsonschema:"External approval authority configured by the owner (execution.external_authorities)"`
	AuthorityRef string `json:"authority_ref,omitempty" jsonschema:"Reference issued by that authority (token ID, signature ID); never a secret"`
}

func grantApproval(tx *sql.Tx, c Config, actor string, in GrantInput, now time.Time) (Action, error) {
	a, e := actionFrom(tx, in.ActionID)
	if e != nil {
		return a, e
	}
	if expire(&a, now) {
		_ = putAction(tx, a, false)
		return a, errors.New("approval window expired; plan a new action")
	}
	if a.State != "awaiting_approval" {
		return a, errors.New("action is " + a.State + ", not awaiting approval")
	}
	if in.PayloadHash != a.PayloadHash {
		return a, ErrApproval
	}
	if len(in.Note) > 1000 {
		return a, errors.New("note max 1000 bytes")
	}
	if actor == a.Actor {
		if c.Execution.RequireSeparateApprover {
			return a, ErrSelfGrant
		}
		if strings.TrimSpace(in.Note) == "" {
			return a, ErrApproval
		}
	}
	if in.Authority != "" || in.AuthorityRef != "" {
		ok := false
		for _, v := range c.Execution.ExternalAuthorities {
			if v == in.Authority {
				ok = true
			}
		}
		if !ok || strings.TrimSpace(in.AuthorityRef) == "" || len(in.AuthorityRef) > 300 {
			return a, errors.New("authority must be one of execution.external_authorities and authority_ref is required (max 300)")
		}
	} else if c.Execution.RequireExternalAuthority && in.Decision == "approve" {
		return a, ErrApproval
	}
	switch in.Decision {
	case "approve":
		a.State = "ready"
	case "reject":
		a.State = "rejected"
	default:
		return a, errors.New("decision must be approve or reject")
	}
	basis := "owner"
	if in.Authority != "" {
		basis = "external"
	}
	a.Approval = &Approval{Actor: actor, Decision: in.Decision, Basis: basis, PayloadHash: a.PayloadHash, Note: strings.TrimSpace(in.Note), Authority: in.Authority, AuthorityRef: strings.TrimSpace(in.AuthorityRef), At: now.Format(time.RFC3339Nano)}
	a.Updated = now.Format(time.RFC3339Nano)
	a.LeaseToken = ""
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

func beginDispatch(tx *sql.Tx, c Config, actor string, in DispatchInput, now time.Time) (DispatchResult, error) {
	var r DispatchResult
	a, e := actionFrom(tx, in.ActionID)
	if e != nil {
		return r, e
	}
	if a.Historical {
		return r, ErrDispatched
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
	if e = checkObjective(tx, a.Input, now); e != nil {
		return r, e
	}
	if e = checkUnknownReplacement(tx, a.Input, a.ID); e != nil {
		return r, e
	}
	if a.Approval != nil && a.Approval.PayloadHash != "" && a.Approval.PayloadHash != a.PayloadHash {
		return r, ErrApproval
	}
	if a.NeedsApproval || c.needsApproval(a.Input.Channel) {
		expires, err := time.Parse(time.RFC3339Nano, a.ApprovalBy)
		if a.Approval == nil || a.Approval.Decision != "approve" || a.Approval.Basis == "rule" || err != nil || !now.Before(expires) {
			return r, ErrApproval
		}
	} else if a.Approval == nil || a.Approval.Basis == "rule" {
		// Record the currently applicable rule, including policy changes since
		// planning. This does not replace the approval with dispatch authority.
		a.Approval = c.ruleApproval(a, now)
	}
	if c.Execution.RequireExternalAuthority {
		if a.Approval == nil || strings.TrimSpace(a.Approval.AuthorityRef) == "" {
			return r, ErrApproval
		}
		allowed := false
		for _, authority := range c.Execution.ExternalAuthorities {
			if authority == a.Approval.Authority {
				allowed = true
			}
		}
		if !allowed {
			return r, ErrApproval
		}
	}
	if a.Input.CommitmentID != "" {
		if cm, e := commitmentFrom(tx, a.Input.CommitmentID); e != nil || cm.State != "open" {
			return r, errors.New("linked commitment is no longer open; do not send")
		}
	}
	if e = checkExperimentTags(tx, a.Input); e != nil {
		return r, e
	}
	if e = checkBeforeDispatch(tx, c, actor, a, now); e != nil {
		return r, e
	}
	var b [24]byte
	if _, e = rand.Read(b[:]); e != nil {
		return r, e
	}
	token := hex.EncodeToString(b[:])
	a.Attempts = append(a.Attempts, Attempt{Actor: actor, TokenHash: digest(token), Started: now.Format(time.RFC3339Nano)})
	a.State, a.Updated = "dispatched", now.Format(time.RFC3339Nano)
	a.LeaseToken = ""
	if e = putAction(tx, a, false); e != nil {
		return r, e
	}
	return DispatchResult{SendAuthorized: true, Action: a, DispatchToken: token, Instruction: "Send exactly the approved payload once through your own connector, then record_outcome with this token. If you cannot tell whether it was sent, record outcome unknown; never resend blindly."}, nil
}

type OutcomeInput struct {
	EmailProof    string `json:"email_proof,omitempty" jsonschema:"Optional base64 signature from the trusted email delivery verifier"`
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
	if a.Historical {
		return a, errors.New("historical records require reconcile_historical, never a dispatch token")
	}
	if len(a.Attempts) == 0 {
		return a, errors.New("no dispatch attempt exists")
	}
	at := &a.Attempts[len(a.Attempts)-1]
	if digest(in.DispatchToken) != at.TokenHash {
		return a, errors.New("dispatch token does not match the latest attempt")
	}
	if in.EmailProof != "" {
		if len(in.ReceiptRef) > 500 || strings.TrimSpace(in.ReceiptRef) == "" {
			return a, errors.New("invalid email receipt")
		}
		hash, err := verifyEmailReceipt(tx, c, a, in)
		if err != nil {
			return a, err
		}
		at.EmailVerifierHash, at.EmailProof = hash, in.EmailProof
		at.EmailVerifiedAt = now.Format(time.RFC3339Nano)
		if a.State == "delivered" && at.ReceiptRef == in.ReceiptRef && at.Outcome == "delivered" {
			a.Updated = now.Format(time.RFC3339Nano)
			return a, putAction(tx, a, false)
		}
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
	a.LeaseToken = ""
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

// HistoricalActionInput records a send that already happened outside the CRM.
// It never authorizes delivery: no dispatch token is issued and SendAuthorized is not set.
type HistoricalActionInput struct {
	ExternalRef   string       `json:"external_ref" jsonschema:"Stable namespaced source record ID; unique across historical records"`
	OpportunityID string       `json:"opportunity_id"`
	Channel       string       `json:"channel" jsonschema:"email, whatsapp, sms, linkedin, x, telegram, slack, discord, call, meeting or other"`
	Recipient     string       `json:"recipient"`
	Subject       string       `json:"subject,omitempty"`
	Body          string       `json:"body" jsonschema:"Record of what was already sent; this operation never authorizes delivery"`
	Rationale     string       `json:"rationale,omitempty"`
	OccurredAt    string       `json:"occurred_at" jsonschema:"RFC3339 timestamp when the message was already sent"`
	Outcome       string       `json:"outcome" jsonschema:"delivered, failed or unknown"`
	ReceiptRef    string       `json:"receipt_ref,omitempty" jsonschema:"Provider message ID or other verifiable receipt; required for delivered"`
	Detail        string       `json:"detail,omitempty"`
	Tags          *MessageTags `json:"tags,omitempty"`
}

func recordHistoricalAction(tx *sql.Tx, actor string, in HistoricalActionInput, now time.Time) (Action, error) {
	var a Action
	if strings.TrimSpace(in.ExternalRef) == "" || len(in.ExternalRef) > 500 {
		return a, errors.New("external_ref required, max 500")
	}
	var exists int
	err := tx.QueryRow("SELECT 1 FROM actions WHERE json_extract(payload,'$.historical_ref')=? LIMIT 1", in.ExternalRef).Scan(&exists)
	if err == nil {
		return a, errors.New("historical external_ref already exists; reconcile the existing record")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return a, err
	}
	if !Channels[in.Channel] {
		return a, errors.New("unsupported channel")
	}
	if strings.TrimSpace(in.Recipient) == "" || len(in.Recipient) > 500 || strings.TrimSpace(in.Body) == "" || len(in.Body) > 20000 || len(in.Subject) > 500 || len(in.Rationale) > 2000 {
		return a, errors.New("recipient (max 500) and body (max 20000) required")
	}
	if len(in.ReceiptRef) > 500 || len(in.Detail) > 2000 {
		return a, errors.New("receipt_ref max 500, detail max 2000")
	}
	if _, e := dealFrom(tx, in.OpportunityID); e != nil {
		return a, errors.New("opportunity not found")
	}
	if e := validateTags(in.Tags); e != nil {
		return a, e
	}
	if in.Tags != nil && (in.Tags.ExperimentID != "" || in.Tags.Variant != "") {
		return a, errors.New("historical imports cannot claim experiment assignment")
	}
	switch in.Outcome {
	case "delivered":
		if strings.TrimSpace(in.ReceiptRef) == "" {
			return a, errors.New("delivered requires a receipt_ref from the provider")
		}
	case "failed", "unknown":
		if strings.TrimSpace(in.Detail) == "" {
			return a, errors.New("failed or unknown requires detail")
		}
	default:
		return a, errors.New("outcome must be delivered, failed or unknown")
	}
	occurred, e := time.Parse(time.RFC3339Nano, in.OccurredAt)
	if e != nil {
		occurred, e = time.Parse(time.RFC3339, in.OccurredAt)
	}
	if e != nil || occurred.Year() < 1970 || occurred.After(now) {
		return a, errors.New("occurred_at must be RFC3339 between 1970 and the current time")
	}
	ts := occurred.UTC().Format(time.RFC3339Nano)
	payload := ActionInput{
		OpportunityID: in.OpportunityID,
		Channel:       in.Channel,
		Recipient:     in.Recipient,
		Subject:       in.Subject,
		Body:          in.Body,
		Rationale:     in.Rationale,
		Tags:          in.Tags,
	}
	a = Action{
		ID:         newID(),
		Historical: true, HistoricalRef: in.ExternalRef,
		Input:         payload,
		PayloadHash:   actionHash(payload),
		NeedsApproval: false,
		State:         in.Outcome,
		Attempts: []Attempt{{
			Actor: actor,

			Started:    ts,
			Outcome:    in.Outcome,
			ReceiptRef: in.ReceiptRef,
			Detail:     in.Detail,
			Recorded:   now.Format(time.RFC3339Nano),
		}},
		Actor:   actor,
		Created: now.Format(time.RFC3339Nano),
		Updated: now.Format(time.RFC3339Nano),
	}
	return a, putAction(tx, a, true)
}

// HistoricalOutcomeInput reconciles an imported unknown without dispatch authority.
type HistoricalOutcomeInput struct {
	ActionID        string `json:"action_id"`
	ExpectedUpdated string `json:"expected_updated_at"`
	Outcome         string `json:"outcome" jsonschema:"delivered or failed"`
	ReceiptRef      string `json:"receipt_ref" jsonschema:"Evidence reference supporting reconciliation, required for either outcome"`
	Detail          string `json:"detail"`
}

func reconcileHistoricalAction(tx *sql.Tx, in HistoricalOutcomeInput, now time.Time) (Action, error) {
	a, err := actionFrom(tx, in.ActionID)
	if err != nil {
		return a, err
	}
	if !a.Historical || a.State != "unknown" || len(a.Attempts) == 0 {
		return a, errors.New("only an unknown historical record can be reconciled")
	}
	if in.ExpectedUpdated == "" || in.ExpectedUpdated != a.Updated {
		return a, ErrConflict
	}
	if in.Outcome != "delivered" && in.Outcome != "failed" {
		return a, errors.New("reconciliation outcome must be delivered or failed")
	}
	if strings.TrimSpace(in.ReceiptRef) == "" || len(in.ReceiptRef) > 500 || strings.TrimSpace(in.Detail) == "" || len(in.Detail) > 2000 {
		return a, errors.New("reconciliation requires receipt_ref (max 500) and detail (max 2000)")
	}
	ts := now.Format(time.RFC3339Nano)
	a.HistoricalOutcomeHistory = append(a.HistoricalOutcomeHistory, a.Attempts[0])
	a.Attempts[0] = Attempt{Actor: a.Attempts[0].Actor, Started: a.Attempts[0].Started, Outcome: in.Outcome, ReceiptRef: in.ReceiptRef, Detail: in.Detail, Recorded: ts}
	a.State, a.Updated = in.Outcome, ts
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
		v.LeaseToken = ""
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

// DeliveryEvidence classifies visible delivered actions by provenance.
// A reference supplied by the caller does not authenticate a provider.
type DeliveryEvidence struct {
	AgentReported      int `json:"agent_reported"`
	HistoricalReported int `json:"historical_reported"`
	MissingReceipt     int `json:"missing_receipt"`
	ProviderConfirmed  int `json:"provider_confirmed"`
}

func (e *DeliveryEvidence) count(a Action) {
	if a.State != "delivered" {
		return
	}
	if len(a.Attempts) == 0 {
		e.MissingReceipt++
		return
	}
	last := a.Attempts[len(a.Attempts)-1]
	switch {
	case last.Outcome != "delivered" || strings.TrimSpace(last.ReceiptRef) == "":
		e.MissingReceipt++
	case a.Historical:
		e.HistoricalReported++
	case last.EmailVerifiedAt != "" && last.EmailVerifierHash != "" && last.EmailProof != "" && a.Input.Channel == "email":
		e.ProviderConfirmed++
	default:
		e.AgentReported++
	}
}

type FulfillmentReport struct {
	DeliveryEvidence DeliveryEvidence          `json:"delivery_evidence"`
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

func (s *Store) FulfillmentFor(now time.Time, allow func(opportunityID string) bool) (FulfillmentReport, error) {
	r := FulfillmentReport{AsOf: now.Format(time.RFC3339), Commitments: map[string]int{}, ByOwner: map[string]map[string]int{"us": {}, "them": {}}, Actions: map[string]int{}, Attention: []AttentionItem{}, OnTimeDefinition: "fulfilled on or before due / (fulfilled with a due date + open past due). Commitments without a due date are excluded. Unknown outcomes are not counted as delivered. Fulfillment includes reported outcomes without provider verification."}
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
			fulfilled, parseErr := time.Parse(time.RFC3339Nano, cm.FulfilledAt)
			if parseErr != nil {
				bucket = "fulfilled_time_unknown"
				r.Attention = append(r.Attention, AttentionItem{"invalid_fulfillment_time", cm.ID, cm.OpportunityID, "Review missing or invalid fulfillment timestamp", cm.Due})
			} else if fulfilled.Format("2006-01-02") <= cm.Due {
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
		r.DeliveryEvidence.count(a)
		switch a.State {
		case "unknown":
			r.Attention = append(r.Attention, AttentionItem{"outcome_unknown", a.ID, a.Input.OpportunityID, "Delivery outcome unknown; check the provider and reconcile before any resend", ""})
		case "awaiting_approval":
			r.Attention = append(r.Attention, AttentionItem{"awaiting_approval", a.ID, a.Input.OpportunityID, "Owner approval pending in the owner console for " + a.Input.Channel + " to " + a.Input.Recipient, ""})
		case "ready":
			r.Attention = append(r.Attention, AttentionItem{"ready_to_dispatch", a.ID, a.Input.OpportunityID, "Approved/ready action waiting for dispatch on " + a.Input.Channel, ""})
		case "dispatched":
			if t, e := time.Parse(time.RFC3339Nano, a.Updated); e == nil && now.Sub(t) > time.Hour {
				r.Attention = append(r.Attention, AttentionItem{"dispatch_unreported", a.ID, a.Input.OpportunityID, "Dispatched over an hour ago without an outcome; record unknown or the actual result", ""})
			}
		}
	}
	sort.SliceStable(r.Attention, func(i, j int) bool { return r.Attention[i].Kind < r.Attention[j].Kind })
	return r, nil
}
