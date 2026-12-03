package crm

import (
	"errors"
	"strings"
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

// OpportunityOfRecord maps an audited/evented record to its opportunity so
// visibility can be applied to event metadata. Empty when not opportunity-scoped.
func (s *Store) OpportunityOfRecord(id string) string {
	if id == "" {
		return ""
	}
	var n int
	if s.DB.QueryRow("SELECT count(*) FROM deals WHERE id=?", id).Scan(&n) == nil && n > 0 {
		return id
	}
	for _, q := range []string{
		"SELECT json_extract(payload,'$.payload.opportunity_id') FROM actions WHERE id=?",
		"SELECT json_extract(payload,'$.opportunity_id') FROM actions WHERE id=?",
		"SELECT json_extract(payload,'$.opportunity_id') FROM commitments WHERE id=?",
		"SELECT json_extract(payload,'$.opportunity_id') FROM sources WHERE id=?",
		"SELECT json_extract(payload,'$.opportunity_id') FROM insights WHERE id=?",
		"SELECT json_extract(payload,'$.opportunity_id') FROM signals WHERE id=?",
	} {
		var v *string
		if s.DB.QueryRow(q, id).Scan(&v) == nil && v != nil && strings.TrimSpace(*v) != "" {
			return *v
		}
	}
	return ""
}
