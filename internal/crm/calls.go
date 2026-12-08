package crm

// Calls: a first-class record over an ingested source (kind call or meeting).
// The source keeps the verbatim transcript; the call record adds the structured
// shell the follow-through loop needs — participants, outcome, rep owner — and
// joins the existing commitments, conversation review and timeline through
// source_id, so transcript -> commitments -> coaching -> next steps is one
// queryable chain instead of three unrelated records.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type CallInput struct {
	SourceID       string   `json:"source_id" jsonschema:"Recorded source of kind call or meeting that holds the transcript"`
	OpportunityID  string   `json:"opportunity_id,omitempty" jsonschema:"Defaults to the source's opportunity"`
	EntityIDs      []string `json:"entity_ids,omitempty" jsonschema:"Participant entity IDs (people on the call)"`
	Participants   []string `json:"participants,omitempty" jsonschema:"Participant labels as heard in the transcript (name or name/role), max 20"`
	Outcome        string   `json:"outcome" jsonschema:"completed, no_show, rescheduled or cancelled"`
	Summary        string   `json:"summary,omitempty" jsonschema:"Short factual summary of the call, max 2000"`
	DurationMinutes int     `json:"duration_minutes,omitempty" jsonschema:"Length of the call in minutes, 0..1440"`
	Owner          string   `json:"owner,omitempty" jsonschema:"Rep/agent who ran the call; defaults to the caller"`
}

type Call struct {
	ID             string   `json:"id"`
	SourceID       string   `json:"source_id"`
	OpportunityID  string   `json:"opportunity_id"`
	EntityIDs      []string `json:"entity_ids,omitempty"`
	Participants   []string `json:"participants,omitempty"`
	Outcome        string   `json:"outcome"`
	Summary        string   `json:"summary,omitempty"`
	DurationMinutes int     `json:"duration_minutes,omitempty"`
	Owner          string   `json:"owner,omitempty"`
	Actor          string   `json:"actor"`
	Created        string   `json:"created_at"`
	Updated        string   `json:"updated_at"`
	Version        int      `json:"version"`
}

var callOutcomes = map[string]bool{"completed": true, "no_show": true, "rescheduled": true, "cancelled": true}

func saveCall(tx *sql.Tx, c Config, actor string, in CallInput, now time.Time) (Call, error) {
	var out Call
	src, e := sourceFrom(tx, in.SourceID)
	if e != nil {
		return out, errors.New("source not found; record the transcript first")
	}
	if src.Kind != "call" && src.Kind != "meeting" {
		return out, errors.New("call records require a source of kind call or meeting")
	}
	opp := firstNonEmptyS(in.OpportunityID, src.OpportunityID)
	if opp == "" {
		return out, errors.New("opportunity_id required: the source is not linked to an opportunity")
	}
	if _, e = dealFrom(tx, opp); e != nil {
		return out, errors.New("opportunity not found")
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
	if len(in.Participants) > 20 {
		return out, errors.New("at most 20 participants")
	}
	participants := []string{}
	for _, p := range in.Participants {
		p = strings.TrimSpace(p)
		if p == "" || len(p) > 200 {
			return out, errors.New("participant labels: non-empty, max 200 characters")
		}
		participants = append(participants, p)
	}
	if !callOutcomes[in.Outcome] {
		return out, errors.New("outcome must be completed, no_show, rescheduled or cancelled")
	}
	if len(in.Summary) > 2000 || in.DurationMinutes < 0 || in.DurationMinutes > 1440 {
		return out, errors.New("summary max 2000; duration_minutes 0..1440")
	}
	// One call record per source: re-saving updates the same row.
	var id string
	err = tx.QueryRow("SELECT id FROM calls WHERE source_id=?", src.ID).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	ts := now.Format(time.RFC3339Nano)
	if errors.Is(err, sql.ErrNoRows) {
		out = Call{ID: newID(), Actor: actor, Created: ts, Version: 1}
	} else {
		var raw []byte
		if e = tx.QueryRow("SELECT payload FROM calls WHERE id=?", id).Scan(&raw); e != nil {
			return out, e
		}
		if e = json.Unmarshal(raw, &out); e != nil {
			return out, e
		}
		out.Version++
	}
	out.SourceID, out.OpportunityID = src.ID, opp
	out.EntityIDs, out.Participants = entityIDs, participants
	out.Outcome, out.Summary, out.DurationMinutes = in.Outcome, in.Summary, in.DurationMinutes
	out.Owner = firstNonEmptyS(in.Owner, actor)
	out.Updated = ts
	raw, _ := json.Marshal(out)
	if errors.Is(err, sql.ErrNoRows) {
		_, e = tx.Exec("INSERT INTO calls(id,source_id,opportunity_id,payload) VALUES(?,?,?,?)", out.ID, src.ID, opp, raw)
	} else {
		var r sql.Result
		r, e = tx.Exec("UPDATE calls SET opportunity_id=?,payload=? WHERE id=? AND json_extract(payload,'$.version')=?", opp, raw, out.ID, out.Version-1)
		if e == nil {
			if n, _ := r.RowsAffected(); n != 1 {
				return out, ErrConflict
			}
		}
	}
	return out, e
}

func callFrom(q snapshotQuery, id string) (Call, error) {
	var raw []byte
	var out Call
	if e := q.QueryRow("SELECT payload FROM calls WHERE id=?", id).Scan(&raw); e != nil {
		return out, e
	}
	return out, json.Unmarshal(raw, &out)
}

// Calls returns call records; visibility follows the linked source and
// opportunity, matching conversation reviews.
func (s *Store) Calls(allow func(string) bool, sourceVisible ...func(Source) bool) ([]Call, error) {
	rows, e := s.DB.Query("SELECT c.id,c.source_id,c.payload,s.payload FROM calls c JOIN sources s ON s.id=c.source_id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Call{}
	for rows.Next() {
		var id, sourceID string
		var raw, sourceRaw []byte
		var v Call
		var src Source
		if e = rows.Scan(&id, &sourceID, &raw, &sourceRaw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(sourceRaw, &src); e != nil {
			return nil, e
		}
		if v.ID != id || v.SourceID != sourceID || src.ID != sourceID {
			return nil, errors.New("call/source identity mismatch")
		}
		if allow != nil && !allow(v.OpportunityID) {
			continue
		}
		visible := true
		for _, canSee := range sourceVisible {
			if canSee != nil && !canSee(src) {
				visible = false
				break
			}
		}
		if visible {
			out = append(out, v)
		}
	}
	return out, rows.Err()
}

// CallContext joins one call to its commitments and conversation review, closing
// the transcript -> extraction -> coaching loop in a single read.
func (s *Store) CallContext(id string) (map[string]any, error) {
	v, e := callFrom(s.DB, id)
	if e != nil {
		return nil, errors.New("call not found")
	}
	src, e := sourceFrom(s.DB, v.SourceID)
	if e != nil {
		return nil, e
	}
	commitments, e := s.Commitments()
	if e != nil {
		return nil, e
	}
	linked := []Commitment{}
	for _, cm := range commitments {
		if cm.SourceID == v.SourceID {
			linked = append(linked, cm)
		}
	}
	var reviewID string
	_ = s.DB.QueryRow("SELECT id FROM conversation_reviews WHERE source_id=?", v.SourceID).Scan(&reviewID)
	out := map[string]any{
		"call":        v,
		"source":      src,
		"commitments": linked,
	}
	if reviewID != "" {
		out["review_id"] = reviewID
	}
	return out, nil
}

