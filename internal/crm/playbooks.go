package crm

// Playbooks: versioned sales/SDR/outbound playbooks stored in the database
// instead of only as brain Markdown notes. Each save creates a new draft
// version; activate promotes one version per slug. Evidence refs point back to
// the sources, opportunities or entities that justify each section, so a
// playbook is a diff-able, evidence-backed artifact rather than prose an agent
// cannot trace.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type PlaybookEvidence struct {
	Kind string `json:"kind" jsonschema:"source, opportunity or entity"`
	ID   string `json:"id"`
	Note string `json:"note,omitempty" jsonschema:"What this reference supports, max 300"`
}

type PlaybookStep struct {
	Order   int    `json:"order"`
	Channel string `json:"channel,omitempty" jsonschema:"email, call, linkedin, meeting, task or other"`
	Action  string `json:"action" jsonschema:"What the rep/agent does, max 500"`
	Timing  string `json:"timing,omitempty" jsonschema:"When, e.g. day 0, after reply, before proposal"`
}

type PlaybookInput struct {
	Slug        string              `json:"slug" jsonschema:"Stable lowercase id for the playbook family (e.g. sdr_first_touch)"`
	Name        string              `json:"name" jsonschema:"Display name, max 200"`
	Kind        string              `json:"kind" jsonschema:"sales, sdr, outbound, account_management or other"`
	Summary     string              `json:"summary,omitempty" jsonschema:"One-paragraph purpose, max 1000"`
	Content     string              `json:"content" jsonschema:"Full Markdown playbook body, max 60000"`
	Steps       []PlaybookStep      `json:"steps,omitempty" jsonschema:"Optional ordered executable steps"`
	Evidence    []PlaybookEvidence  `json:"evidence,omitempty" jsonschema:"Refs (source/opportunity/entity) that ground this version"`
}

type PlaybookActivation struct {
	Slug    string `json:"slug"`
	Version int    `json:"version"`
}

type Playbook struct {
	ID        string            `json:"id"`
	Slug      string            `json:"slug"`
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	Version   int               `json:"version"`
	Status    string            `json:"status" jsonschema:"draft, active or archived"`
	Summary   string            `json:"summary,omitempty"`
	Content   string            `json:"content"`
	Steps     []PlaybookStep    `json:"steps,omitempty"`
	Evidence  []PlaybookEvidence `json:"evidence,omitempty"`
	Actor     string            `json:"actor"`
	CreatedAt string            `json:"created_at"`
	ActivatedAt string          `json:"activated_at,omitempty"`
	UpdatedAt string            `json:"updated_at"`
}

var playbookKinds = map[string]bool{"sales": true, "sdr": true, "outbound": true, "account_management": true, "other": true}

func validatePlaybookEvidence(tx *sql.Tx, ev []PlaybookEvidence) error {
	if len(ev) > 20 {
		return errors.New("at most 20 evidence refs")
	}
	for _, e := range ev {
		if len(e.Note) > 300 {
			return errors.New("evidence note max 300")
		}
		switch e.Kind {
		case "source":
			if _, err := sourceMetaFrom(tx, e.ID); err != nil {
				return fmt.Errorf("evidence source %s not found", e.ID)
			}
		case "opportunity":
			if _, err := dealFrom(tx, e.ID); err != nil {
				return fmt.Errorf("evidence opportunity %s not found", e.ID)
			}
		case "entity":
			// Entity existence is a brain concern; the agent layer validates it.
		default:
			return errors.New("evidence kind must be source, opportunity or entity")
		}
	}
	return nil
}

// savePlaybook appends a new draft version for the slug. Previous drafts stay
// for diff/audit; only one version is active at a time.
func savePlaybook(tx *sql.Tx, c Config, actor string, in PlaybookInput, now time.Time) (Playbook, error) {
	var out Playbook
	if !idPattern.MatchString(in.Slug) {
		return out, errors.New("slug must be lowercase id (a-z, digits, underscore)")
	}
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 200 || len(in.Summary) > 1000 {
		return out, errors.New("name required (max 200); summary max 1000")
	}
	if !playbookKinds[in.Kind] {
		return out, errors.New("kind must be sales, sdr, outbound, account_management or other")
	}
	if strings.TrimSpace(in.Content) == "" || len(in.Content) > 60000 {
		return out, errors.New("content (Markdown) required, max 60000 bytes")
	}
	if len(in.Steps) > 50 {
		return out, errors.New("at most 50 steps")
	}
	for i, st := range in.Steps {
		if st.Order != i+1 || strings.TrimSpace(st.Action) == "" || len(st.Action) > 500 || len(st.Channel) > 50 || len(st.Timing) > 200 {
			return out, fmt.Errorf("step %d: order must be sequential from 1; action required (max 500)", i+1)
		}
	}
	if err := validatePlaybookEvidence(tx, in.Evidence); err != nil {
		return out, err
	}
	var n int
	if err := tx.QueryRow("SELECT count(*) FROM playbooks WHERE slug=?", in.Slug).Scan(&n); err != nil {
		return out, err
	}
	if n >= 100 {
		return out, errors.New("playbook version limit reached (100); archive old slugs first")
	}
	ts := now.Format(time.RFC3339Nano)
	out = Playbook{ID: newID(), Slug: in.Slug, Name: in.Name, Kind: in.Kind, Version: n + 1,
		Status: "draft", Summary: in.Summary, Content: in.Content, Steps: in.Steps, Evidence: in.Evidence,
		Actor: actor, CreatedAt: ts, UpdatedAt: ts}
	raw, _ := json.Marshal(out)
	_, e := tx.Exec("INSERT INTO playbooks(id,slug,version,status,payload) VALUES(?,?,?,?,?)", out.ID, out.Slug, out.Version, out.Status, raw)
	return out, e
}

func playbookFrom(q snapshotQuery, id string) (Playbook, error) {
	var raw []byte
	var out Playbook
	if e := q.QueryRow("SELECT payload FROM playbooks WHERE id=?", id).Scan(&raw); e != nil {
		return out, errors.New("playbook version not found")
	}
	return out, json.Unmarshal(raw, &out)
}

func (s *Store) Playbooks(slug string) ([]Playbook, error) {
	rows, e := s.DB.Query("SELECT payload FROM playbooks WHERE (?='' OR slug=?) ORDER BY slug,version", slug, slug)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Playbook{}
	for rows.Next() {
		var raw []byte
		var v Playbook
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &v) != nil {
			continue
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// activatePlaybook promotes one version to active and archives the others of
// the same slug. Activation is a separate audited command so publishing a
// playbook is never implicit in editing it.
func activatePlaybook(tx *sql.Tx, in PlaybookActivation, now time.Time) (Playbook, error) {
	// Resolve by slug+version.
	var raw []byte
	var target Playbook
	var e error
	if e = tx.QueryRow("SELECT payload FROM playbooks WHERE slug=? AND version=?", in.Slug, in.Version).Scan(&raw); e != nil {
		return target, errors.New("playbook version not found")
	}
	if e = json.Unmarshal(raw, &target); e != nil {
		return target, e
	}
	if target.Status == "archived" {
		return target, errors.New("cannot activate an archived version")
	}
	ts := now.Format(time.RFC3339Nano)
	target.Status, target.ActivatedAt, target.UpdatedAt = "active", ts, ts
	traw, _ := json.Marshal(target)
	if _, e = tx.Exec("UPDATE playbooks SET status='active',payload=? WHERE id=?", traw, target.ID); e != nil {
		return target, e
	}
	rows, e := tx.Query("SELECT id,payload FROM playbooks WHERE slug=? AND id!=? AND status='active'", in.Slug, target.ID)
	if e != nil {
		return target, e
	}
	defer rows.Close()
	type other struct {
		id  string
		raw []byte
	}
	others := []other{}
	for rows.Next() {
		var o other
		if rows.Scan(&o.id, &o.raw) == nil {
			others = append(others, o)
		}
	}
	for _, o := range others {
		var p Playbook
		if json.Unmarshal(o.raw, &p) == nil {
			p.Status, p.UpdatedAt = "archived", ts
			b, _ := json.Marshal(p)
			if _, e = tx.Exec("UPDATE playbooks SET status='archived',payload=? WHERE id=?", b, o.id); e != nil {
				return target, e
			}
		}
	}
	return target, rows.Err()
}
