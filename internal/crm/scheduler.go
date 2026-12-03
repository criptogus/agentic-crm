package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrLease = errors.New("lease is expired, stale or owned by another agent")

type ScheduleInput struct {
	Task        TaskRef `json:"task"`
	Due         string  `json:"due"`
	Draft       Draft   `json:"draft"`
	MaxAttempts int     `json:"max_attempts"`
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
type Job struct {
	ID          string  `json:"id"`
	Task        TaskRef `json:"task"`
	Due         string  `json:"due"`
	Draft       Draft   `json:"draft"`
	MaxAttempts int     `json:"max_attempts"`
	Attempts    int     `json:"attempts"`
	State       string  `json:"state"`
	CreatedBy   string  `json:"created_by"`
	LeaseOwner  string  `json:"lease_owner,omitempty"`
	LeaseToken  string  `json:"lease_token,omitempty"`
	LeaseUntil  string  `json:"lease_until,omitempty"`
	DraftID     string  `json:"draft_id,omitempty"`
	Reason      string  `json:"reason,omitempty"`
}
type ClaimResult struct {
	Job *Job `json:"job"`
}

func putJob(tx *sql.Tx, j Job) error {
	raw, e := json.Marshal(j)
	if e != nil {
		return e
	}
	due, e := time.Parse(time.RFC3339Nano, j.Due)
	if e != nil {
		return e
	}
	var until int64
	if j.LeaseUntil != "" {
		t, e := time.Parse(time.RFC3339Nano, j.LeaseUntil)
		if e != nil {
			return e
		}
		until = t.UnixNano()
	}
	_, e = tx.Exec(`INSERT INTO jobs(id,payload,state,due,lease_until) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,state=excluded.state,due=excluded.due,lease_until=excluded.lease_until`, j.ID, raw, j.State, due.UnixNano(), until)
	return e
}
func loadJob(tx *sql.Tx, id string) (Job, error) {
	var raw []byte
	var j Job
	e := tx.QueryRow("SELECT payload FROM jobs WHERE id=?", id).Scan(&raw)
	if e != nil {
		return j, e
	}
	e = json.Unmarshal(raw, &j)
	return j, e
}
func clearLease(j *Job) { j.LeaseOwner = ""; j.LeaseToken = ""; j.LeaseUntil = "" }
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
func scheduleJob(tx *sql.Tx, c Config, actor string, in ScheduleInput, now time.Time) (Job, error) {
	var j Job
	due, e := time.Parse(time.RFC3339Nano, in.Due)
	if e != nil || due.Year() < 1970 || due.Year() > 2200 {
		return j, errors.New("due must be RFC3339 between 1970 and 2200")
	}
	if in.MaxAttempts < 1 || in.MaxAttempts > 10 {
		return j, errors.New("max_attempts must be 1..10")
	}
	if e = taskReady(tx, c, in.Task, now); e != nil {
		return j, e
	}
	// Validate the payload without inserting a draft before its due execution.
	if e = validateDraft(tx, in.Draft); e != nil {
		return j, e
	}
	if in.Draft.ID != "" || in.Draft.Status != "" || in.Draft.Hash != "" || in.Draft.Created != "" {
		return j, errors.New("scheduled draft must omit server-owned fields")
	}
	j = Job{ID: newID(), Task: in.Task, Due: due.UTC().Format(time.RFC3339Nano), Draft: in.Draft, MaxAttempts: in.MaxAttempts, State: "pending", CreatedBy: actor}
	return j, putJob(tx, j)
}
func claimJob(tx *sql.Tx, c Config, actor string, in ClaimInput, now time.Time) (ClaimResult, error) {
	var result ClaimResult
	if in.LeaseSeconds < 1 || in.LeaseSeconds > 300 {
		return result, errors.New("lease_seconds must be 1..300")
	}
	rows, e := tx.Query(`SELECT payload FROM jobs WHERE (state='pending' AND due<=?) OR (state='leased' AND lease_until<=?) ORDER BY due,id LIMIT 100`, now.UnixNano(), now.UnixNano())
	if e != nil {
		return result, e
	}
	candidates := []Job{}
	for rows.Next() {
		var raw []byte
		var j Job
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return result, e
		}
		if e = json.Unmarshal(raw, &j); e != nil {
			rows.Close()
			return result, e
		}
		candidates = append(candidates, j)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return result, e
	}
	for _, j := range candidates {
		if j.Attempts >= j.MaxAttempts {
			j.State = "failed"
			j.Reason = "attempts_exhausted"
			clearLease(&j)
		} else {
			e = taskReady(tx, c, j.Task, now)
			if errors.Is(e, ErrTaskChanged) {
				j.State = "canceled"
				j.Reason = "task_changed"
				clearLease(&j)
			} else if e != nil {
				return result, e
			} else {
				if e = spend(tx, now.Format("2006-01-02"), "job_attempts", 1, c.Limits().DailyJobs); e != nil {
					return result, e
				}
				j.State = "leased"
				j.Attempts++
				j.LeaseOwner = actor
				j.LeaseToken = newID()
				j.LeaseUntil = now.Add(time.Duration(in.LeaseSeconds) * time.Second).Format(time.RFC3339Nano)
				if e = putJob(tx, j); e != nil {
					return result, e
				}
				result.Job = &j
				return result, nil
			}
		}
		if e = putJob(tx, j); e != nil {
			return result, e
		}
		if e = recordEvent(tx, actor, "job."+j.State, "", "", j.ID); e != nil {
			return result, e
		}
	}
	return result, nil
}
func ownedLease(j Job, actor, token string, now time.Time) bool {
	until, e := time.Parse(time.RFC3339Nano, j.LeaseUntil)
	return e == nil && j.State == "leased" && j.LeaseOwner == actor && token != "" && j.LeaseToken == token && until.After(now)
}
func finishJob(tx *sql.Tx, c Config, actor string, in LeaseInput, now time.Time) (Job, error) {
	j, e := loadJob(tx, in.ID)
	if e != nil {
		return j, e
	}
	if !ownedLease(j, actor, in.Token, now) {
		return j, ErrLease
	}
	if e = taskReady(tx, c, j.Task, now); errors.Is(e, ErrTaskChanged) {
		j.State = "canceled"
		j.Reason = "task_changed"
	} else if e != nil {
		return j, e
	} else {
		d, e := createDraft(tx, j.Draft)
		if e != nil {
			return j, e
		}
		j.DraftID = d.ID
		j.State = "succeeded"
		if e = recordEvent(tx, actor, "create_draft", "", "", d.ID); e != nil {
			return j, e
		}
	}
	clearLease(&j)
	return j, putJob(tx, j)
}
func retryJob(tx *sql.Tx, actor string, in RetryInput, now time.Time) (Job, error) {
	j, e := loadJob(tx, in.ID)
	if e != nil {
		return j, e
	}
	if !ownedLease(j, actor, in.Token, now) {
		return j, ErrLease
	}
	if in.Reason == "" || len(in.Reason) > 200 {
		return j, errors.New("reason required, max 200 bytes; do not include secrets")
	}
	j.Reason = in.Reason
	if j.Attempts >= j.MaxAttempts {
		j.State = "failed"
	} else {
		j.State = "pending"
		j.Due = now.Add(time.Duration(1<<uint(j.Attempts-1)) * time.Second).Format(time.RFC3339Nano)
	}
	clearLease(&j)
	return j, putJob(tx, j)
}
func cancelJob(tx *sql.Tx, in CancelInput) (Job, error) {
	j, e := loadJob(tx, in.ID)
	if e != nil {
		return j, e
	}
	if j.State != "pending" && j.State != "leased" {
		return j, ErrConflict
	}
	j.State = "canceled"
	j.Reason = "explicit_cancel"
	clearLease(&j)
	return j, putJob(tx, j)
}
func (s *Store) Jobs() ([]Job, error) {
	rows, e := s.DB.Query("SELECT payload FROM jobs ORDER BY due,id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var raw []byte
		var j Job
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &j); e != nil {
			return nil, e
		}
		j.LeaseToken = ""
		out = append(out, j)
	}
	return out, rows.Err()
}
