package crm

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"
)

type ReadAudit struct {
	ID       int64  `json:"id"`
	Actor    string `json:"actor"`
	Tool     string `json:"tool"`
	RecordID string `json:"record_id,omitempty"`
	Decision string `json:"decision" jsonschema:"allow, or the refusal code (forbidden, not_found, approval_required)"`
	Detail   string `json:"detail,omitempty"`
	At       string `json:"at"`
}

var auditWrites atomic.Int64

// AuditRead records a read or a refusal. It never stores source text, queries or
// payloads: only who, which tool, which record and the decision. Best effort: a
// failed audit write never blocks the read, but is reported by crm_status.
func (s *Store) AuditRead(c Config, actor, tool, recordID, decision, detail string) error {
	if len(recordID) > 300 {
		recordID = recordID[:300]
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}
	now := time.Now().UTC()
	_, e := s.DB.Exec("INSERT INTO read_audit(actor,tool,record_id,decision,detail,at) VALUES(?,?,?,?,?,?)", actor, tool, recordID, decision, detail, now.Format(time.RFC3339Nano))
	if e == nil && auditWrites.Add(1)%500 == 0 {
		cutoff := now.AddDate(0, 0, -c.Access.AuditDays()).Format(time.RFC3339Nano)
		_, e = s.DB.Exec("DELETE FROM read_audit WHERE at < ?", cutoff)
	}
	return e
}

type AuditFilter struct {
	Actor    string `json:"actor,omitempty"`
	RecordID string `json:"record_id,omitempty"`
	Decision string `json:"decision,omitempty" jsonschema:"allow or denied (every refusal)"`
	Since    string `json:"since,omitempty" jsonschema:"RFC3339"`
	Limit    int    `json:"limit,omitempty"`
}

func (s *Store) ReadAuditLog(f AuditFilter) ([]ReadAudit, error) {
	if f.Limit == 0 {
		f.Limit = 100
	}
	if f.Limit < 1 || f.Limit > 1000 {
		return nil, errors.New("limit 1..1000")
	}
	q := "SELECT id,actor,tool,record_id,decision,detail,at FROM read_audit WHERE 1=1"
	args := []any{}
	if f.Actor != "" {
		q += " AND actor=?"
		args = append(args, f.Actor)
	}
	if f.RecordID != "" {
		q += " AND record_id=?"
		args = append(args, f.RecordID)
	}
	switch f.Decision {
	case "":
	case "allow":
		q += " AND decision='allow'"
	case "denied":
		q += " AND decision<>'allow'"
	default:
		return nil, errors.New("decision must be allow or denied")
	}
	if f.Since != "" {
		t, e := time.Parse(time.RFC3339, f.Since)
		if e != nil {
			return nil, errors.New("since must be RFC3339")
		}
		q += " AND at>=?"
		args = append(args, t.UTC().Format(time.RFC3339Nano))
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, e := s.DB.Query(q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []ReadAudit{}
	for rows.Next() {
		var v ReadAudit
		if e = rows.Scan(&v.ID, &v.Actor, &v.Tool, &v.RecordID, &v.Decision, &v.Detail, &v.At); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// EventOpportunity resolves the event's current record. Missing, corrupt and
// unknown records are errors, never an implicit grant of global visibility.
func (s *Store) EventOpportunity(ev Event) (string, error) {
	var query string
	required := true
	switch ev.Operation {
	case "record_decision":
		var id string
		if err := s.DB.QueryRow("SELECT opportunity_id FROM sales_decisions WHERE id=?", ev.RecordID).Scan(&id); err != nil {
			return "", err
		}
		return id, s.eventDealExists(id)
	case "save_opportunity", "save_commitments", "capture_lead", "save_quote", "decide_quote", "update_quote":
		if err := s.eventDealExists(ev.RecordID); err != nil {
			return "", err
		}
		return ev.RecordID, nil
	case "plan_action", "claim_action", "activate_action", "retry_action", "cancel_action", "grant_approval", "begin_dispatch", "record_outcome", "record_historical_action", "reconcile_historical_action":
		if ev.Operation == "claim_action" && ev.RecordID == "" {
			return "", nil
		}
		query = "SELECT payload FROM actions WHERE id=?"
	case "resolve_commitment":
		query = "SELECT payload FROM commitments WHERE id=?"
	case "record_source":
		query = "SELECT payload FROM sources WHERE id=?"
		required = false
	case "save_insight":
		query = "SELECT payload FROM insights WHERE id=?"
	case "reserve_reasoning":
		query = "SELECT payload FROM reasoning_runs WHERE id=?"
	case "ack_signal":
		query = "SELECT payload FROM signals WHERE id=?"
	case "save_task":
		query = "SELECT payload FROM tasks WHERE id=?"
		required = false
	case "monitor", "record_backup_upload":
		return "", nil
	default:
		return "", errors.New("unknown event record kind")
	}
	var raw []byte
	if err := s.DB.QueryRow(query, ev.RecordID).Scan(&raw); err != nil {
		return "", err
	}
	var record struct {
		ID            string `json:"id"`
		OpportunityID string `json:"opportunity_id"`
		Payload       struct {
			OpportunityID string `json:"opportunity_id"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return "", err
	}
	if record.ID != ev.RecordID {
		return "", errors.New("event record identity mismatch")
	}
	opportunity := record.OpportunityID
	if opportunity == "" {
		opportunity = record.Payload.OpportunityID
	}
	if required && opportunity == "" {
		return "", errors.New("event record has no opportunity")
	}
	if opportunity != "" {
		if err := s.eventDealExists(opportunity); err != nil {
			return "", err
		}
	}
	return opportunity, nil
}

func (s *Store) eventDealExists(id string) error {
	var raw []byte
	if err := s.DB.QueryRow("SELECT payload FROM deals WHERE id=?", id).Scan(&raw); err != nil {
		return err
	}
	var deal Deal
	if err := json.Unmarshal(raw, &deal); err != nil {
		return err
	}
	if deal.ID != id {
		return errors.New("event opportunity identity mismatch")
	}
	return nil
}
