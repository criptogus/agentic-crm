package crm

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// TaskProvider is independent of the knowledge provider. No implicit native
// fallback is allowed for an existing connected brain.
type TaskProvider struct {
	Mode          string `json:"mode"`
	Path          string `json:"path,omitempty"`
	Namespace     string `json:"namespace,omitempty"`
	MaxAgeSeconds int    `json:"max_age_seconds,omitempty"`
}

// Task is one canonical task. A task with Kind "follow_up" is a follow-up
// obligation (call, send, check back) and carries stricter closure rules
// than a general task: done requires CompletedAt plus EvidenceRef, archived
// requires ArchivedAt plus ArchiveReason, and each item is closed on its own
// record — there is no bulk archive. General tasks keep the legacy states.
type Task struct {
	ID            string `json:"id,omitempty"`
	Title         string `json:"title"`
	State         string `json:"state" jsonschema:"open, done, canceled, or archived (follow_up tasks)"`
	Owner         string `json:"owner"`
	Due           string `json:"due,omitempty"`
	Revision      string `json:"revision,omitempty"`
	Kind          string `json:"kind,omitempty" jsonschema:"follow_up for a follow-up obligation; omit for a general task"`
	EntityID      string `json:"entity_id,omitempty" jsonschema:"Optional person/organization the follow-up is about"`
	OpportunityID string `json:"opportunity_id,omitempty" jsonschema:"Optional opportunity the follow-up is about"`
	CompletedAt   string `json:"completed_at,omitempty" jsonschema:"RFC3339; required with evidence_ref when a follow_up task is done"`
	EvidenceRef   string `json:"evidence_ref,omitempty" jsonschema:"Where the completion evidence lives (source ID, receipt, message ID); required when a follow_up task is done"`
	ArchivedAt    string `json:"archived_at,omitempty" jsonschema:"RFC3339; required with archive_reason when a follow_up task is archived"`
	ArchiveReason string `json:"archive_reason,omitempty" jsonschema:"Why this single follow-up will not be done; required when archived, never a bulk reason"`
}
type TaskRef struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Revision string `json:"revision"`
}
type TaskSnapshot struct {
	GeneratedAt string `json:"generated_at"`
	Tasks       []Task `json:"tasks"`
}

var ErrTaskSource = errors.New("task source unavailable or stale")
var ErrTaskChanged = errors.New("canonical task changed or is not open")

func (c Config) TaskMode() string {
	if c.Tasks.Mode != "" {
		return c.Tasks.Mode
	}
	if c.Mode == "native" {
		return "native"
	}
	return "disabled"
}
func (c Config) TaskNamespace() string {
	if c.TaskMode() == "native" {
		return "native-tasks"
	}
	return c.Tasks.Namespace
}
func validTask(t Task) error {
	if strings.TrimSpace(t.Title) == "" || len(t.Title) > 300 || strings.TrimSpace(t.Owner) == "" || len(t.Owner) > 200 || len(t.ID) > 300 || len(t.Revision) > 300 {
		return errors.New("task title and owner required; fields exceed limits")
	}
	if t.Kind != "" && t.Kind != "follow_up" {
		return errors.New("task kind must be follow_up or omitted")
	}
	if len(t.EntityID) > 300 || len(t.OpportunityID) > 300 || len(t.EvidenceRef) > 500 || len(t.ArchiveReason) > 500 {
		return errors.New("task link, evidence_ref and archive_reason fields exceed limits")
	}
	switch t.State {
	case "open", "done", "canceled":
	case "archived":
		if t.Kind != "follow_up" {
			return errors.New("only follow_up tasks can be archived; general tasks use canceled")
		}
	default:
		return errors.New("task state must be open, done, canceled or archived")
	}
	for _, ts := range []struct{ name, value string }{{"due", t.Due}, {"completed_at", t.CompletedAt}, {"archived_at", t.ArchivedAt}} {
		if ts.value != "" {
			if _, e := time.Parse(time.RFC3339Nano, ts.value); e != nil {
				return errors.New("task " + ts.name + " must be RFC3339")
			}
			if ts.name != "due" {
				at, _ := time.Parse(time.RFC3339Nano, ts.value)
				if at.After(time.Now().UTC()) {
					return errors.New("task closure cannot be in the future")
				}
			}
		}
	}
	if t.Kind == "follow_up" {
		// Closure is evidence-bearing and per item: a follow-up cannot be
		// marked done without when + proof, nor archived without when + why.
		switch t.State {
		case "done":
			if t.CompletedAt == "" || strings.TrimSpace(t.EvidenceRef) == "" {
				return errors.New("done follow_up task requires completed_at and evidence_ref")
			}
			if t.ArchivedAt != "" || t.ArchiveReason != "" {
				return errors.New("done follow_up task must not carry archived_at or archive_reason")
			}
		case "archived":
			if t.ArchivedAt == "" || strings.TrimSpace(t.ArchiveReason) == "" {
				return errors.New("archived follow_up task requires archived_at and archive_reason for this item")
			}
			if t.CompletedAt != "" || t.EvidenceRef != "" {
				return errors.New("archived follow_up task must not carry completed_at or evidence_ref")
			}
		case "open":
			if t.CompletedAt != "" || t.EvidenceRef != "" || t.ArchivedAt != "" || t.ArchiveReason != "" {
				return errors.New("open follow_up task must not carry closure fields; clear them when reopening")
			}
		case "canceled":
			return errors.New("follow_up tasks close as done (with evidence) or archived (with reason), not canceled")
		}
	}
	return nil
}

// FollowUpStats summarizes follow_up tasks only. CompletionRate is
// done/(done+archived) over closed follow-ups and is nil when none closed,
// so an empty queue never reads as 0% or 100%.
type FollowUpStats struct {
	Open           int      `json:"open"`
	OverdueOpen    int      `json:"overdue_open"`
	Done           int      `json:"done"`
	Archived       int      `json:"archived"`
	DoneInWindow   int      `json:"done_in_window"`
	ArchivedInWin  int      `json:"archived_in_window"`
	CompletionRate *float64 `json:"completion_rate"`
	OldestOpenDue  string   `json:"oldest_open_due,omitempty"`
}

func SummarizeFollowUps(tasks []Task, at time.Time, windowDays int) FollowUpStats {
	var st FollowUpStats
	since := at.AddDate(0, 0, -windowDays)
	for _, t := range tasks {
		if t.Kind != "follow_up" {
			continue
		}
		switch t.State {
		case "open":
			st.Open++
			if t.Due != "" {
				if due, e := time.Parse(time.RFC3339Nano, t.Due); e == nil && due.Before(at) {
					st.OverdueOpen++
				}
				oldest, _ := time.Parse(time.RFC3339Nano, st.OldestOpenDue)
				current, _ := time.Parse(time.RFC3339Nano, t.Due)
				if st.OldestOpenDue == "" || current.Before(oldest) {
					st.OldestOpenDue = t.Due
				}
			}
		case "done":
			st.Done++
			if ts, e := time.Parse(time.RFC3339Nano, t.CompletedAt); e == nil && !ts.Before(since) && !ts.After(at) {
				st.DoneInWindow++
			}
		case "archived":
			st.Archived++
			if ts, e := time.Parse(time.RFC3339Nano, t.ArchivedAt); e == nil && !ts.Before(since) && !ts.After(at) {
				st.ArchivedInWin++
			}
		}
	}
	if closed := st.Done + st.Archived; closed > 0 {
		rate := float64(st.Done) / float64(closed)
		st.CompletionRate = &rate
	}
	return st
}
func externalSnapshot(c Config, now time.Time) (TaskSnapshot, error) {
	f, e := os.Open(c.Tasks.Path)
	if e != nil {
		return TaskSnapshot{}, ErrTaskSource
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil || len(raw) > 1<<20 {
		return TaskSnapshot{}, ErrTaskSource
	}
	var snapshot TaskSnapshot
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(&snapshot); e != nil {
		return TaskSnapshot{}, ErrTaskSource
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return TaskSnapshot{}, ErrTaskSource
	}
	at, e := time.Parse(time.RFC3339Nano, snapshot.GeneratedAt)
	maxAge := c.Tasks.MaxAgeSeconds
	if maxAge == 0 {
		maxAge = 60
	}
	if snapshot.Tasks == nil || e != nil || now.Sub(at) > time.Duration(maxAge)*time.Second || at.After(now.Add(30*time.Second)) {
		return TaskSnapshot{}, ErrTaskSource
	}
	seen := map[string]bool{}
	for _, t := range snapshot.Tasks {
		if t.ID == "" || t.Revision == "" || seen[t.ID] || validTask(t) != nil {
			return TaskSnapshot{}, ErrTaskSource
		}
		seen[t.ID] = true
	}
	return snapshot, nil
}
func readTask(tx *sql.Tx, c Config, ref TaskRef, now time.Time) (Task, error) {
	if ref.Provider != c.TaskNamespace() || ref.ID == "" || ref.Revision == "" {
		return Task{}, ErrTaskChanged
	}
	switch c.TaskMode() {
	case "native":
		var raw []byte
		if e := tx.QueryRow("SELECT payload FROM tasks WHERE id=?", ref.ID).Scan(&raw); e != nil {
			if errors.Is(e, sql.ErrNoRows) {
				return Task{}, ErrTaskChanged
			}
			return Task{}, e
		}
		var t Task
		e := json.Unmarshal(raw, &t)
		return t, e
	case "json":
		snapshot, e := externalSnapshot(c, now)
		if e != nil {
			return Task{}, e
		}
		if e = observeSnapshot(tx, c, snapshot); e != nil {
			return Task{}, e
		}
		for _, t := range snapshot.Tasks {
			if t.ID == ref.ID {
				return t, nil
			}
		}
		return Task{}, ErrTaskChanged
	default:
		return Task{}, ErrTaskSource
	}
}
func saveTask(tx *sql.Tx, c Config, t Task) (Task, error) {
	if c.TaskMode() != "native" {
		return t, errors.New("task provider is read-only or disabled")
	}
	if e := validTask(t); e != nil {
		return t, e
	}
	if t.ID != "" {
		previous, err := taskFrom(tx, t.ID)
		if err != nil {
			return t, err
		}
		if previous.Kind == "follow_up" && t.Kind != "follow_up" {
			return t, errors.New("follow_up task kind cannot be removed")
		}
	}
	fresh := t.ID == ""
	old := t.Revision
	if fresh {
		if old != "" {
			return t, errors.New("new task must omit revision")
		}
		t.ID = newID()
		t.Revision = "1"
	} else {
		revision, e := strconv.ParseUint(old, 10, 62)
		if e != nil || revision == 0 {
			return t, ErrConflict
		}
		t.Revision = strconv.FormatUint(revision+1, 10)
	}
	raw, e := json.Marshal(t)
	if e != nil {
		return t, e
	}
	if fresh {
		_, e = tx.Exec("INSERT INTO tasks(id,payload,revision) VALUES(?,?,?)", t.ID, raw, t.Revision)
	} else {
		var result sql.Result
		result, e = tx.Exec("UPDATE tasks SET payload=?,revision=? WHERE id=? AND revision=?", raw, t.Revision, t.ID, old)
		if e == nil {
			n, _ := result.RowsAffected()
			if n != 1 {
				return t, ErrConflict
			}
		}
	}
	return t, e
}
func (s *Store) Tasks(c Config) ([]Task, error) {
	switch c.TaskMode() {
	case "json":
		snapshot, e := externalSnapshot(c, time.Now().UTC())
		if e != nil {
			return nil, e
		}
		if e = checkSnapshot(s.DB, c, snapshot); e != nil {
			return nil, e
		}
		return snapshot.Tasks, nil
	case "native":
		rows, e := s.DB.Query("SELECT payload FROM tasks ORDER BY id")
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		out := []Task{}
		for rows.Next() {
			var raw []byte
			var t Task
			if e = rows.Scan(&raw); e != nil {
				return nil, e
			}
			if e = json.Unmarshal(raw, &t); e != nil {
				return nil, e
			}
			out = append(out, t)
		}
		return out, rows.Err()
	default:
		return nil, fmt.Errorf("task provider disabled; explicitly configure canonical task authority")
	}
}

type snapshotQuery interface{ QueryRow(string, ...any) *sql.Row }

func snapshotStamp(snapshot TaskSnapshot) (int64, string) {
	at, _ := time.Parse(time.RFC3339Nano, snapshot.GeneratedAt)
	raw, _ := json.Marshal(snapshot)
	return at.UnixNano(), digest(string(raw))
}
func checkSnapshot(q snapshotQuery, c Config, snapshot TaskSnapshot) error {
	at, hash := snapshotStamp(snapshot)
	var previous int64
	var oldHash string
	e := q.QueryRow("SELECT generated_at,hash FROM task_source_heads WHERE provider=?", c.TaskNamespace()).Scan(&previous, &oldHash)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	if at < previous || (at == previous && hash != oldHash) {
		return ErrTaskSource
	}
	return nil
}

// The head is only advanced with a successful scheduler transaction. This is
// an anti-regression watermark, not a second canonical task store.
func observeSnapshot(tx *sql.Tx, c Config, snapshot TaskSnapshot) error {
	if e := checkSnapshot(tx, c, snapshot); e != nil {
		return e
	}
	at, hash := snapshotStamp(snapshot)
	_, e := tx.Exec("INSERT INTO task_source_heads(provider,generated_at,hash) VALUES(?,?,?) ON CONFLICT(provider) DO UPDATE SET generated_at=excluded.generated_at,hash=excluded.hash", c.TaskNamespace(), at, hash)
	return e
}
