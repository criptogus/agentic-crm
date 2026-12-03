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
type Task struct {
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Owner    string `json:"owner"`
	Due      string `json:"due,omitempty"`
	Revision string `json:"revision,omitempty"`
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
	if t.State != "open" && t.State != "done" && t.State != "canceled" {
		return errors.New("task state must be open, done or canceled")
	}
	if t.Due != "" {
		if _, e := time.Parse(time.RFC3339Nano, t.Due); e != nil {
			return errors.New("task due must be RFC3339")
		}
	}
	return nil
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
