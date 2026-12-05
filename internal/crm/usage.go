package crm

import (
	"errors"
	"time"
)

// UsageRow contains only bounded operational dimensions, never request payloads.
// Actor is used internally for authorization and is replaced by an export alias.
type UsageRow struct {
	Actor     string  `json:"-"`
	Agent     string  `json:"agent"`
	Tool      string  `json:"tool"`
	Operation string  `json:"operation"`
	Outcome   string  `json:"outcome"`
	Calls     int64   `json:"calls"`
	TotalMS   float64 `json:"-"`
	MeanMS    float64 `json:"mean_ms"`
	MaxMS     float64 `json:"max_ms"`
	LastAt    string  `json:"last_at"`
}

const UsageRetentionDays = 30

func (s *Store) RecordUsage(actor, tool, operation, outcome string, elapsed time.Duration) error {
	now := time.Now().UTC()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO tool_usage(hour,actor,tool,operation,outcome,calls,total_ms,max_ms,last_at)
 VALUES(?,?,?,?,?,1,?,?,?) ON CONFLICT(hour,actor,tool,operation,outcome) DO UPDATE SET
 calls=calls+1,total_ms=total_ms+excluded.total_ms,max_ms=MAX(max_ms,excluded.max_ms),last_at=MAX(last_at,excluded.last_at)`,
		now.Truncate(time.Hour).Unix(), actor, tool, operation, outcome, float64(elapsed)/float64(time.Millisecond), float64(elapsed)/float64(time.Millisecond), now.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM tool_usage WHERE hour < ?", now.Truncate(time.Hour).AddDate(0, 0, -UsageRetentionDays).Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Usage reads completed hour buckets plus the current partial hour. It never
// reconstructs call counts from per-record audits or mutation events.
func (s *Store) Usage(actor string, all bool, since, until time.Time) ([]UsageRow, bool, error) {
	if !all && actor == "" {
		return nil, false, errors.New("actor required")
	}
	q := `SELECT actor,tool,operation,outcome,SUM(calls),SUM(total_ms),MAX(max_ms),MAX(last_at) FROM tool_usage WHERE hour>=? AND hour<=?`
	args := []any{since.Unix(), until.Unix()}
	if !all {
		q += " AND actor=?"
		args = append(args, actor)
	}
	q += " GROUP BY actor,tool,operation,outcome ORDER BY actor,tool,operation,outcome LIMIT 1001"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []UsageRow{}
	for rows.Next() {
		var v UsageRow
		if err = rows.Scan(&v.Actor, &v.Tool, &v.Operation, &v.Outcome, &v.Calls, &v.TotalMS, &v.MaxMS, &v.LastAt); err != nil {
			return nil, false, err
		}
		v.MeanMS = v.TotalMS / float64(v.Calls)
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	truncated := len(out) > 1000
	if truncated {
		out = out[:1000]
	}
	return out, truncated, nil
}

// UsageStartedAt is initialization evidence, not a guarantee of continuous coverage.
func (s *Store) UsageStartedAt() (string, error) {
	var started string
	err := s.DB.QueryRow("SELECT started_at FROM usage_metadata WHERE id=1").Scan(&started)
	return started, err
}
