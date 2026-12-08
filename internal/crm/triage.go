package crm

// Identity triage queue: contacts that do not confidently match an existing
// profile wait here, with an owner, an SLA deadline and the open question
// recorded, instead of being merged into a look-alike record or dropped.
// Resolving a triage item records a human/agent decision; it never merges
// entities by itself — merges stay the explicit, audited op=merge.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

// TriagePolicy is owner-controlled configuration (config.json "triage").
// SLAHours defaults to 72; DefaultOwner is used when an item is added
// without an owner. An item always ends up with exactly one owner.
type TriagePolicy struct {
	SLAHours     int    `json:"sla_hours,omitempty" jsonschema:"Hours an open triage item may wait before it breaches SLA (default 72, max 8760)"`
	DefaultOwner string `json:"default_owner,omitempty" jsonschema:"Owner assigned to triage items added without one"`
}

func (c Config) TriageSLAHours() int {
	if c.Triage != nil && c.Triage.SLAHours > 0 {
		return c.Triage.SLAHours
	}
	return 72
}

func validateTriage(p *TriagePolicy) error {
	if p == nil {
		return nil
	}
	if p.SLAHours < 0 || p.SLAHours > 8760 || len(p.DefaultOwner) > 200 {
		return errors.New("triage.sla_hours must be 0 (default 72) or 1..8760; default_owner max 200 bytes")
	}
	return nil
}

type TriageInput struct {
	Ref                string   `json:"ref" jsonschema:"Stable reference for this unmatched contact in the source system; one open item per ref"`
	Name               string   `json:"name" jsonschema:"Name as seen in the source; not proof of identity"`
	Hint               string   `json:"hint,omitempty" jsonschema:"Bounded matching hint (company, channel, partial identifier); no secrets"`
	CandidateEntityIDs []string `json:"candidate_entity_ids,omitempty" jsonschema:"Profiles this contact might be; candidates only, never auto-merged"`
	Question           string   `json:"question" jsonschema:"The exact identity question that must be answered to resolve this item"`
	Owner              string   `json:"owner,omitempty" jsonschema:"Who owns resolving it; defaults to triage.default_owner, then the caller"`
}

type TriageResolveInput struct {
	ID               string `json:"id"`
	ExpectedVersion  int    `json:"expected_version"`
	Outcome          string `json:"outcome" jsonschema:"matched (existing profile), created (new profile), duplicate (same as resolved_entity_id; merge separately) or dismissed (not a real contact)"`
	ResolvedEntityID string `json:"resolved_entity_id,omitempty" jsonschema:"Required for matched, created and duplicate"`
	Resolution       string `json:"resolution" jsonschema:"How the recorded question was answered; required for every outcome"`
}

type TriageAssignInput struct {
	ID              string `json:"id"`
	ExpectedVersion int    `json:"expected_version"`
	Owner           string `json:"owner,omitempty" jsonschema:"New owner; omit to keep"`
	Question        string `json:"question,omitempty" jsonschema:"Replacement open question; omit to keep"`
}

type TriageItem struct {
	ID                 string   `json:"id"`
	Ref                string   `json:"ref"`
	Name               string   `json:"name"`
	Hint               string   `json:"hint,omitempty"`
	CandidateEntityIDs []string `json:"candidate_entity_ids,omitempty"`
	Question           string   `json:"question"`
	Owner              string   `json:"owner"`
	State              string   `json:"state"` // open, resolved, dismissed
	Outcome            string   `json:"outcome,omitempty"`
	ResolvedEntityID   string   `json:"resolved_entity_id,omitempty"`
	Resolution         string   `json:"resolution,omitempty"`
	CreatedAt          string   `json:"created_at"`
	DueAt              string   `json:"due_at" jsonschema:"SLA deadline fixed at creation from triage.sla_hours"`
	ResolvedAt         string   `json:"resolved_at,omitempty"`
	Actor              string   `json:"actor"`
	Version            int      `json:"version"`
	SLABreached        bool     `json:"sla_breached"`
	Deduped            bool     `json:"deduped,omitempty"`
}

func (it *TriageItem) refreshSLA(at time.Time) {
	it.SLABreached = false
	if it.State == "open" {
		if due, e := time.Parse(time.RFC3339Nano, it.DueAt); e == nil && at.After(due) {
			it.SLABreached = true
		}
	}
}

func addTriage(tx *sql.Tx, c Config, actor string, in TriageInput, now time.Time) (TriageItem, error) {
	var out TriageItem
	in.Ref, in.Name, in.Question = strings.TrimSpace(in.Ref), strings.TrimSpace(in.Name), strings.TrimSpace(in.Question)
	if in.Ref == "" || len(in.Ref) > 300 || in.Name == "" || len(in.Name) > 300 || len(in.Hint) > 500 {
		return out, errors.New("triage ref and name required (max 300), hint max 500 bytes")
	}
	if in.Question == "" || len(in.Question) > 1000 {
		return out, errors.New("triage question required (max 1000): uncertain identity stays in triage with its question recorded")
	}
	if len(in.CandidateEntityIDs) > 20 {
		return out, errors.New("triage candidate_entity_ids max 20")
	}
	for _, id := range in.CandidateEntityIDs {
		if strings.TrimSpace(id) == "" || len(id) > 300 {
			return out, errors.New("triage candidate_entity_ids must be nonempty IDs (max 300)")
		}
	}
	owner := strings.TrimSpace(in.Owner)
	if owner == "" && c.Triage != nil {
		owner = strings.TrimSpace(c.Triage.DefaultOwner)
	}
	if owner == "" {
		owner = actor
	}
	if len(owner) > 200 {
		return out, errors.New("triage owner max 200 bytes")
	}
	// One open item per ref: re-adding the same unmatched contact returns the
	// existing item instead of forking the queue.
	var raw []byte
	e := tx.QueryRow("SELECT payload FROM triage_items WHERE ref=? AND state='open'", in.Ref).Scan(&raw)
	if e == nil {
		if e = json.Unmarshal(raw, &out); e != nil {
			return out, e
		}
		out.Deduped = true
		out.refreshSLA(now)
		return out, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return out, e
	}
	out = TriageItem{
		ID: newID(), Ref: in.Ref, Name: in.Name, Hint: in.Hint,
		CandidateEntityIDs: in.CandidateEntityIDs, Question: in.Question,
		Owner: owner, State: "open", CreatedAt: now.Format(time.RFC3339Nano),
		DueAt: now.Add(time.Duration(c.TriageSLAHours()) * time.Hour).Format(time.RFC3339Nano),
		Actor: actor, Version: 1,
	}
	return out, putTriage(tx, out, true)
}

func putTriage(tx *sql.Tx, it TriageItem, insert bool) error {
	stored := it
	stored.SLABreached, stored.Deduped = false, false
	raw, e := json.Marshal(stored)
	if e != nil {
		return e
	}
	if insert {
		_, e = tx.Exec("INSERT INTO triage_items(id,ref,payload,state) VALUES(?,?,?,?)", it.ID, it.Ref, raw, it.State)
		return e
	}
	r, e := tx.Exec("UPDATE triage_items SET payload=?,state=? WHERE id=? AND json_extract(payload,'$.version')=?", raw, it.State, it.ID, it.Version-1)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

func triageFrom(tx *sql.Tx, id string) (TriageItem, error) {
	var raw []byte
	var it TriageItem
	if e := tx.QueryRow("SELECT payload FROM triage_items WHERE id=?", id).Scan(&raw); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return it, errors.New("triage item not found")
		}
		return it, e
	}
	return it, json.Unmarshal(raw, &it)
}

func resolveTriage(tx *sql.Tx, actor string, in TriageResolveInput, now time.Time) (TriageItem, error) {
	it, e := triageFrom(tx, in.ID)
	if e != nil {
		return it, e
	}
	if it.Version != in.ExpectedVersion {
		return it, ErrConflict
	}
	if it.State != "open" {
		return it, errors.New("triage item is already " + it.State)
	}
	if strings.TrimSpace(in.Resolution) == "" || len(in.Resolution) > 1000 {
		return it, errors.New("triage resolution required (max 1000): record how the question was answered")
	}
	switch in.Outcome {
	case "matched", "created", "duplicate":
		if strings.TrimSpace(in.ResolvedEntityID) == "" || len(in.ResolvedEntityID) > 300 {
			return it, errors.New("resolved_entity_id required for outcome " + in.Outcome)
		}
		it.State = "resolved"
	case "dismissed":
		if in.ResolvedEntityID != "" {
			return it, errors.New("dismissed triage items take no resolved_entity_id")
		}
		it.State = "dismissed"
	default:
		return it, errors.New("triage outcome must be matched, created, duplicate or dismissed")
	}
	// Recording a duplicate decision does not merge anything: the merge, if
	// warranted, is a separate explicit op=merge with its own reason.
	it.Outcome, it.ResolvedEntityID, it.Resolution = in.Outcome, strings.TrimSpace(in.ResolvedEntityID), strings.TrimSpace(in.Resolution)
	it.ResolvedAt, it.Actor, it.Version = now.Format(time.RFC3339Nano), actor, it.Version+1
	return it, putTriage(tx, it, false)
}

func assignTriage(tx *sql.Tx, actor string, in TriageAssignInput, now time.Time) (TriageItem, error) {
	it, e := triageFrom(tx, in.ID)
	if e != nil {
		return it, e
	}
	if it.Version != in.ExpectedVersion {
		return it, ErrConflict
	}
	if it.State != "open" {
		return it, errors.New("only open triage items can be reassigned")
	}
	if strings.TrimSpace(in.Owner) == "" && strings.TrimSpace(in.Question) == "" {
		return it, errors.New("assign requires a new owner and/or question")
	}
	if len(in.Owner) > 200 || len(in.Question) > 1000 {
		return it, errors.New("triage owner max 200, question max 1000 bytes")
	}
	if strings.TrimSpace(in.Owner) != "" {
		it.Owner = strings.TrimSpace(in.Owner)
	}
	if strings.TrimSpace(in.Question) != "" {
		it.Question = strings.TrimSpace(in.Question)
	}
	it.Actor, it.Version = actor, it.Version+1
	it.refreshSLA(now)
	return it, putTriage(tx, it, false)
}

// TriageItems returns queue items, oldest open first, with SLA state derived
// at read time (never stored, so it cannot go stale).
func (s *Store) TriageItems(state string, at time.Time) ([]TriageItem, error) {
	rows, e := s.DB.Query("SELECT payload FROM triage_items")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []TriageItem{}
	for rows.Next() {
		var raw []byte
		var it TriageItem
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &it); e != nil {
			return nil, e
		}
		if state != "" && it.State != state {
			continue
		}
		it.refreshSLA(at)
		out = append(out, it)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].State == "open") != (out[j].State == "open") {
			return out[i].State == "open"
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out, nil
}

type TriageStats struct {
	Open        int            `json:"open"`
	SLABreached int            `json:"sla_breached"`
	Resolved    int            `json:"resolved"`
	Dismissed   int            `json:"dismissed"`
	OpenByOwner map[string]int `json:"open_by_owner"`
	OldestOpen  string         `json:"oldest_open_created_at,omitempty"`
	SLAHours    int            `json:"sla_hours"`
}

func SummarizeTriage(items []TriageItem, slaHours int) TriageStats {
	st := TriageStats{OpenByOwner: map[string]int{}, SLAHours: slaHours}
	for _, it := range items {
		switch it.State {
		case "open":
			st.Open++
			st.OpenByOwner[it.Owner]++
			if it.SLABreached {
				st.SLABreached++
			}
			if st.OldestOpen == "" || it.CreatedAt < st.OldestOpen {
				st.OldestOpen = it.CreatedAt
			}
		case "resolved":
			st.Resolved++
		case "dismissed":
			st.Dismissed++
		}
	}
	return st
}
