package crm

// Data subject requests (LGPD/GDPR): export everything the CRM holds about one
// person and erase it. Owner-only, run from the CLI as the OS owner. The CRM can
// erase what it owns (native brain notes, SQLite records); an external brain stays
// read-only and must be erased at its source, which the result says explicitly.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type SubjectSelector struct {
	EntityID string `json:"entity_id,omitempty"`
	Email    string `json:"email,omitempty"`
	Phone    string `json:"phone,omitempty"`
}

func (q SubjectSelector) valid() error {
	n := 0
	for _, v := range []string{q.EntityID, q.Email, q.Phone} {
		if strings.TrimSpace(v) != "" {
			n++
		}
	}
	if n == 0 {
		return errors.New("give entity_id, email or phone")
	}
	return nil
}

func norm(v string) string { return strings.ToLower(strings.TrimSpace(v)) }
func digits(v string) string {
	b := strings.Builder{}
	for _, r := range v {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// matchers returns the subject's entity IDs and the identifiers to look for in
// free-text fields (recipients).
func subjectMatch(c Config, q SubjectSelector) ([]Entity, map[string]bool, []string, error) {
	scan, e := ScanBrain(c)
	if e != nil {
		return nil, nil, nil, e
	}
	ents := []Entity{}
	ids := map[string]bool{}
	idents := []string{}
	if q.Email != "" {
		idents = append(idents, norm(q.Email))
	}
	if d := digits(q.Phone); len(d) >= 8 {
		idents = append(idents, d)
	}
	for _, x := range scan.Entities {
		email, _ := x.Metadata["email"].(string)
		phone, _ := x.Metadata["phone"].(string)
		if (q.EntityID != "" && x.ID == q.EntityID) || (q.Email != "" && norm(email) == norm(q.Email)) || samePhone(phone, q.Phone) {
			ents = append(ents, x)
			ids[x.ID] = true
			if email != "" {
				idents = append(idents, norm(email))
			}
			if d := digits(phone); len(d) >= 8 {
				idents = append(idents, d)
			}
		}
	}
	if q.EntityID != "" {
		ids[q.EntityID] = true
	}
	return ents, ids, idents, nil
}

// samePhone matches numbers with or without country/area prefixes by comparing
// the trailing digits; both sides need at least 8 digits.
func samePhone(a, b string) bool {
	x, y := digits(a), digits(b)
	if len(x) < 8 || len(y) < 8 {
		return false
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	return strings.HasSuffix(y, x)
}

func mentions(text string, idents []string) bool {
	l := strings.ToLower(text)
	d := digits(text)
	for _, i := range idents {
		if i == "" {
			continue
		}
		if strings.Contains(l, i) || (len(i) >= 8 && strings.Trim(i, "0123456789") == "" && strings.Contains(d, i)) {
			return true
		}
	}
	return false
}

type SubjectReport struct {
	Subject       SubjectSelector   `json:"subject"`
	Entities      []Entity          `json:"entities"`
	Opportunities []Deal            `json:"opportunities"`
	Sources       []json.RawMessage `json:"sources"`
	Commitments   []Commitment      `json:"commitments"`
	Actions       []json.RawMessage `json:"actions"`
	ReadAudit     []ReadAudit       `json:"read_audit"`
	ExternalBrain bool              `json:"external_brain" jsonschema:"true when entities live in a read-only external brain that must be erased at its source"`
	GeneratedAt   string            `json:"generated_at"`
}

func linked(list []string, ids map[string]bool) bool {
	for _, v := range list {
		if ids[v] {
			return true
		}
	}
	return false
}

func SubjectExport(s *Store, c Config, q SubjectSelector) (SubjectReport, error) {
	r := SubjectReport{Subject: q, Opportunities: []Deal{}, Sources: []json.RawMessage{}, Commitments: []Commitment{}, Actions: []json.RawMessage{}, ReadAudit: []ReadAudit{}, ExternalBrain: c.Mode != "native", GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	if e := q.valid(); e != nil {
		return r, e
	}
	ents, ids, idents, e := subjectMatch(c, q)
	if e != nil {
		return r, e
	}
	r.Entities = ents
	deals, e := s.Deals()
	if e != nil {
		return r, e
	}
	opps := map[string]bool{}
	for _, d := range deals {
		if ids[d.EntityID] || linked(d.ContactIDs, ids) {
			r.Opportunities = append(r.Opportunities, d)
			opps[d.ID] = true
		}
	}
	rows, e := s.DB.Query("SELECT id,payload,body FROM sources")
	if e != nil {
		return r, e
	}
	for rows.Next() {
		var id, body string
		var raw []byte
		if e = rows.Scan(&id, &raw, &body); e != nil {
			rows.Close()
			return r, e
		}
		var meta struct {
			EntityIDs []string `json:"entity_ids"`
		}
		json.Unmarshal(raw, &meta)
		if linked(meta.EntityIDs, ids) || mentions(body, idents) {
			full := map[string]any{}
			json.Unmarshal(raw, &full)
			full["text"] = body
			b, _ := json.Marshal(full)
			r.Sources = append(r.Sources, b)
		}
	}
	rows.Close()
	cms, e := s.Commitments()
	if e != nil {
		return r, e
	}
	for _, c := range cms {
		if opps[c.OpportunityID] {
			r.Commitments = append(r.Commitments, c)
		}
	}
	rows, e = s.DB.Query("SELECT payload FROM actions")
	if e != nil {
		return r, e
	}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return r, e
		}
		if mentions(string(raw), idents) {
			r.Actions = append(r.Actions, raw)
		}
	}
	rows.Close()
	for id := range ids {
		v, e := s.ReadAuditLog(AuditFilter{RecordID: id, Limit: 1000})
		if e != nil {
			return r, e
		}
		r.ReadAudit = append(r.ReadAudit, v...)
	}
	return r, nil
}

type ErasureResult struct {
	NativeNotesDeleted    int    `json:"native_notes_deleted"`
	OpportunitiesUnlinked int    `json:"opportunities_unlinked"`
	SourcesRedacted       int    `json:"sources_redacted"`
	ActionsRedacted       int    `json:"actions_redacted"`
	AuditRowsDeleted      int64  `json:"audit_rows_deleted"`
	ExternalBrainAction   string `json:"external_brain_action,omitempty"`
	Backups               string `json:"backups"`
}

const erased = "[erased on data subject request]"

// SubjectErase removes the subject from everything the CRM owns, in one
// transaction for SQLite, then deletes native notes. Commitment and opportunity
// records stay (business records) but lose their link to the person.
func SubjectErase(s *Store, c Config, q SubjectSelector) (ErasureResult, error) {
	var res ErasureResult
	if e := q.valid(); e != nil {
		return res, e
	}
	ents, ids, idents, e := subjectMatch(c, q)
	if e != nil {
		return res, e
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return res, e
	}
	defer tx.Rollback()
	deals, e := dealsTx(tx)
	if e != nil {
		return res, e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, d := range deals {
		changed := false
		if ids[d.EntityID] {
			d.EntityID, changed = "", true
		}
		kept := []string{}
		for _, id := range d.ContactIDs {
			if ids[id] {
				changed = true
			} else {
				kept = append(kept, id)
			}
		}
		if changed {
			d.ContactIDs = kept
			d.Version++
			d.Updated = now
			b, _ := json.Marshal(d)
			if _, e = tx.Exec("UPDATE deals SET payload=?,version=? WHERE id=?", string(b), d.Version, d.ID); e != nil {
				return res, e
			}
			res.OpportunitiesUnlinked++
		}
	}
	rows, e := tx.Query("SELECT id,payload,body FROM sources")
	if e != nil {
		return res, e
	}
	type upd struct{ id, payload string }
	srcUpd := []upd{}
	for rows.Next() {
		var id, body string
		var raw []byte
		if e = rows.Scan(&id, &raw, &body); e != nil {
			rows.Close()
			return res, e
		}
		full := map[string]any{}
		json.Unmarshal(raw, &full)
		var linkedIDs []string
		if list, ok := full["entity_ids"].([]any); ok {
			for _, v := range list {
				if sv, ok := v.(string); ok {
					linkedIDs = append(linkedIDs, sv)
				}
			}
		}
		if linked(linkedIDs, ids) || mentions(body, idents) {
			kept := []string{}
			for _, v := range linkedIDs {
				if !ids[v] {
					kept = append(kept, v)
				}
			}
			full["entity_ids"] = kept
			full["title"] = erased
			full["erased_at"] = now
			b, _ := json.Marshal(full)
			srcUpd = append(srcUpd, upd{id, string(b)})
		}
	}
	rows.Close()
	for _, u := range srcUpd {
		if _, e = tx.Exec("UPDATE sources SET payload=?,body=? WHERE id=?", u.payload, erased, u.id); e != nil {
			return res, e
		}
		res.SourcesRedacted++
	}
	rows, e = tx.Query("SELECT id,payload FROM actions")
	if e != nil {
		return res, e
	}
	actUpd := []upd{}
	for rows.Next() {
		var id string
		var raw []byte
		if e = rows.Scan(&id, &raw); e != nil {
			rows.Close()
			return res, e
		}
		if mentions(string(raw), idents) {
			full := map[string]any{}
			json.Unmarshal(raw, &full)
			if p, ok := full["payload"].(map[string]any); ok {
				p["recipient"], p["subject"], p["body"], p["rationale"] = erased, "", erased, ""
			}
			full["erased_at"] = now
			b, _ := json.Marshal(full)
			actUpd = append(actUpd, upd{id, string(b)})
		}
	}
	rows.Close()
	for _, u := range actUpd {
		if _, e = tx.Exec("UPDATE actions SET payload=? WHERE id=?", u.payload, u.id); e != nil {
			return res, e
		}
		res.ActionsRedacted++
	}
	for id := range ids {
		r, e := tx.Exec("DELETE FROM read_audit WHERE record_id=?", id)
		if e != nil {
			return res, e
		}
		n, _ := r.RowsAffected()
		res.AuditRowsDeleted += n
	}
	summary, _ := json.Marshal(res)
	if _, e = tx.Exec("INSERT INTO subject_requests(kind,subject_hash,summary,at) VALUES('erase',?,?,?)", digest(strings.Join([]string{norm(q.EntityID), norm(q.Email), digits(q.Phone)}, "|")), string(summary), now); e != nil {
		return res, e
	}
	if e = tx.Commit(); e != nil {
		return res, e
	}
	if c.Mode == "native" {
		for _, x := range ents {
			p := filepath.Join(c.Root, filepath.FromSlash(x.Source))
			if strings.HasPrefix(filepath.Clean(p), filepath.Clean(c.Root)+string(os.PathSeparator)) {
				if os.Remove(p) == nil {
					res.NativeNotesDeleted++
				}
			}
		}
	} else if len(ents) > 0 {
		res.ExternalBrainAction = "The external brain is read-only: erase these notes at their source: " + sourcesOf(ents)
	}
	res.Backups = "Existing encrypted backups keep the data until they rotate out; delete older backups manually if the request requires immediate erasure."
	return res, nil
}

func sourcesOf(ents []Entity) string {
	out := []string{}
	for _, x := range ents {
		out = append(out, x.Source)
	}
	return strings.Join(out, ", ")
}

func dealsTx(tx *sql.Tx) ([]Deal, error) {
	rows, e := tx.Query("SELECT payload FROM deals")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Deal{}
	for rows.Next() {
		var raw string
		var d Deal
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &d); e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
