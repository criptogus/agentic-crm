package crm

// Data subject requests: export and erase identifier-linked CRM records.
// Name-only references and external data require owner review. Owner-only, run from the CLI as the OS owner. The CRM can
// erase what it owns (native brain notes, SQLite records); an external brain stays
// read-only and must be erased at its source, which the result says explicitly.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	if n != 1 {
		return errors.New("give exactly one of entity_id, email or phone")
	}
	if q.Phone != "" && len(digits(q.Phone)) < 10 {
		return errors.New("phone requires at least 10 digits; use an exact entity ID for ambiguous local numbers")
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
	c.View = nil
	c.Access.BlockedLevels = []string{"\x00"}
	c.Access.HiddenStatuses = []string{"\x00"}
	scan, e := ScanBrain(c)
	if e != nil {
		return nil, nil, nil, e
	}
	if len(scan.Issues) > 0 {
		return nil, nil, nil, errors.New("subject discovery incomplete: repair unreadable or invalid brain notes before retrying")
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
	if q.Phone != "" {
		phones := map[string]bool{}
		for _, x := range ents {
			p, _ := x.Metadata["phone"].(string)
			phones[digits(p)] = true
		}
		if len(phones) > 1 {
			return nil, nil, nil, errors.New("ambiguous phone matches multiple numbers; select an entity ID")
		}
	}
	if q.EntityID != "" {
		ids[q.EntityID] = true
	}
	for id := range ids {
		idents = append(idents, norm(id))
	}
	return ents, ids, idents, nil
}

// samePhone accepts an optional 1..3 digit country prefix only for numbers
// containing at least 10 local digits. subjectMatch rejects ambiguous matches.
func samePhone(a, b string) bool {
	x, y := digits(a), digits(b)
	if len(x) < 10 || len(y) < 10 {
		return false
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	return len(y)-len(x) <= 3 && strings.HasSuffix(y, x)
}

var subjectPhones = regexp.MustCompile(`[+]?[0-9][0-9 ().-]{8,}[0-9]`)

func identifierRune(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || strings.ContainsRune("_.@+:-", rune(b))
}
func mentions(text string, idents []string) bool {
	l := strings.ToLower(text)
	for _, i := range idents {
		if i == "" {
			continue
		}
		if len(i) >= 10 && digits(i) == i {
			for _, p := range subjectPhones.FindAllString(l, -1) {
				if digits(p) == i {
					return true
				}
			}
			continue
		}
		start := 0
		for start < len(l) {
			at := strings.Index(l[start:], i)
			if at < 0 {
				break
			}
			at += start
			end := at + len(i)
			if (at == 0 || !identifierRune(l[at-1])) && (end == len(l) || !identifierRune(l[end])) {
				return true
			}
			start = end
		}
	}
	return false
}

const subjectScope = "Identifier-based coverage of mapped notes and CRM records only. Name-only references, unmapped files, external systems and encrypted backups require owner review; already-dispatched messages cannot be recalled. Opt-out suppression hashes are intentionally retained to prevent recontact; their reason, source and actor metadata are erased. Human-takeover blocks remain with identifying metadata removed."

type SubjectReport struct {
	RelatedRecords map[string][]json.RawMessage `json:"related_records"`
	Subject        SubjectSelector              `json:"subject"`
	Entities       []Entity                     `json:"entities"`
	Opportunities  []Deal                       `json:"opportunities"`
	Sources        []json.RawMessage            `json:"sources"`
	Commitments    []Commitment                 `json:"commitments"`
	Actions        []json.RawMessage            `json:"actions"`
	ReadAudit      []ReadAudit                  `json:"read_audit"`
	ExternalBrain  bool                         `json:"external_brain" jsonschema:"true when entities live in a read-only external brain that must be erased at its source"`
	Coverage       string                       `json:"coverage"`
	GeneratedAt    string                       `json:"generated_at"`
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
	r := SubjectReport{RelatedRecords: map[string][]json.RawMessage{}, Subject: q, Opportunities: []Deal{}, Sources: []json.RawMessage{}, Commitments: []Commitment{}, Actions: []json.RawMessage{}, ReadAudit: []ReadAudit{}, ExternalBrain: c.Mode != "native", Coverage: subjectScope, GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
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
	records := map[string]bool{}
	for id := range ids {
		records[id] = true
	}
	for _, d := range deals {
		if ids[d.EntityID] || linked(d.ContactIDs, ids) {
			r.Opportunities = append(r.Opportunities, d)
			opps[d.ID] = true
			records[d.ID] = true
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
		if e = json.Unmarshal(raw, &meta); e != nil {
			rows.Close()
			return r, e
		}
		if linked(meta.EntityIDs, ids) || mentions(body, idents) || mentions(string(raw), idents) {
			records[id] = true
			full := map[string]any{}
			if e = json.Unmarshal(raw, &full); e != nil || full == nil {
				rows.Close()
				return r, errors.New("invalid stored source JSON")
			}
			full["text"] = body
			b, _ := json.Marshal(full)
			r.Sources = append(r.Sources, b)
		}
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return r, e
	}
	rows.Close()
	cms, e := s.Commitments()
	if e != nil {
		return r, e
	}
	for _, c := range cms {
		b, _ := json.Marshal(c)
		if opps[c.OpportunityID] || records[c.SourceID] || mentions(string(b), idents) {
			records[c.ID] = true
			r.Commitments = append(r.Commitments, c)
		}
	}
	rows, e = s.DB.Query("SELECT id,payload FROM actions")
	if e != nil {
		return r, e
	}
	for rows.Next() {
		var raw []byte
		var id string
		if e = rows.Scan(&id, &raw); e != nil {
			rows.Close()
			return r, e
		}
		if !json.Valid(raw) {
			rows.Close()
			return r, errors.New("invalid action JSON")
		}
		if mentions(string(raw), idents) {
			records[id] = true
			r.Actions = append(r.Actions, raw)
		}
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return r, e
	}
	rows.Close()
	learning, e := subjectLearningRows(s.DB, idents, records)
	if e != nil {
		return r, e
	}
	for _, row := range learning {
		r.RelatedRecords[row.table] = append(r.RelatedRecords[row.table], row.raw)
	}
	if e = exportRelated(s, &r, idents, records); e != nil {
		return r, e
	}
	if e = exportMarketing(s, &r, q, ids, idents); e != nil {
		return r, e
	}
	rows, e = s.DB.Query("SELECT id,actor,tool,record_id,decision,detail,at FROM read_audit ORDER BY id")
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		var v ReadAudit
		if e = rows.Scan(&v.ID, &v.Actor, &v.Tool, &v.RecordID, &v.Decision, &v.Detail, &v.At); e != nil {
			return r, e
		}
		if records[v.RecordID] {
			r.ReadAudit = append(r.ReadAudit, v)
		}
	}
	if e = rows.Err(); e != nil {
		return r, e
	}

	return r, nil
}

type ErasureResult struct {
	NativeNotesDeleted     int    `json:"native_notes_deleted"`
	OpportunitiesUnlinked  int    `json:"opportunities_unlinked"`
	SourcesRedacted        int    `json:"sources_redacted"`
	ActionsRedacted        int    `json:"actions_redacted"`
	AuditRowsDeleted       int64  `json:"audit_rows_deleted"`
	ExternalBrainAction    string `json:"external_brain_action,omitempty"`
	Coverage               string `json:"coverage"`
	RelatedRecordsRedacted int    `json:"related_records_redacted"`
	ReplayResultsRedacted  int    `json:"replay_results_redacted"`
	Backups                string `json:"backups"`
	MarketingRowsDeleted   int64  `json:"marketing_rows_deleted" jsonschema:"Touches, consents, identities and journey enrollments"`
}

const erased = "[erased on data subject request]"

// SubjectErase removes the subject from everything the CRM owns, in one
// transaction for SQLite, then deletes native notes. Commitment and opportunity
// records stay (business records) but lose their link to the person.
func SubjectErase(s *Store, c Config, q SubjectSelector) (ErasureResult, error) {
	res := ErasureResult{Coverage: subjectScope}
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
	if _, e = tx.Exec("UPDATE commands SET key=key WHERE 0"); e != nil {
		return res, e
	}
	records := map[string]bool{}
	for id := range ids {
		records[id] = true
	}
	deals, e := dealsTx(tx)
	if e != nil {
		return res, e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, d := range deals {
		changed := false
		rawDeal, _ := json.Marshal(d)
		if mentions(string(rawDeal), idents) {
			var full map[string]any
			if e = json.Unmarshal(rawDeal, &full); e != nil {
				return res, e
			}
			scrubSubjectJSON(full, idents)
			b, _ := json.Marshal(full)
			var clean Deal
			if e = json.Unmarshal(b, &clean); e != nil {
				return res, e
			}
			clean.ID = d.ID
			clean.EntityID = d.EntityID
			clean.ContactIDs = d.ContactIDs
			d = clean
			changed = true
		}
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
			records[d.ID] = true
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
		var source Source
		if e = json.Unmarshal(raw, &source); e != nil || source.ID == "" {
			rows.Close()
			return res, errors.New("invalid stored source JSON")
		}
		full := map[string]any{}
		if e = json.Unmarshal(raw, &full); e != nil || full == nil {
			rows.Close()
			return res, errors.New("invalid stored source JSON")
		}
		var linkedIDs []string
		if list, ok := full["entity_ids"].([]any); ok {
			for _, v := range list {
				if sv, ok := v.(string); ok {
					linkedIDs = append(linkedIDs, sv)
				}
			}
		}
		if linked(linkedIDs, ids) || mentions(body, idents) || mentions(string(raw), idents) {
			records[id] = true
			kept := []string{}
			for _, v := range linkedIDs {
				if !ids[v] {
					kept = append(kept, v)
				}
			}
			scrubSubjectJSON(full, idents)
			full["entity_ids"] = kept
			full["external_ref"] = "erased:" + id
			full["revision"] = digest(erased)
			full["bytes"] = len(erased)
			full["title"] = erased
			full["erased_at"] = now
			b, _ := json.Marshal(full)
			srcUpd = append(srcUpd, upd{id, string(b)})
		}
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return res, e
	}
	rows.Close()
	for _, u := range srcUpd {
		if _, e = tx.Exec("UPDATE sources SET payload=?,body=?,external_ref=?,revision=? WHERE id=?", u.payload, erased, "erased:"+u.id, digest(erased), u.id); e != nil {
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
		var action Action
		if e = json.Unmarshal(raw, &action); e != nil || action.ID == "" {
			rows.Close()
			return res, errors.New("invalid stored action JSON")
		}
		if mentions(string(raw), idents) {
			records[id] = true
			action.Input.Recipient, action.Input.Subject, action.Input.Body, action.Input.Rationale = erased, "", erased, ""
			action.Input.Task = nil
			action.Input.Tags = nil
			action.Approval = nil
			action.HistoricalRef = ""
			action.HistoricalOutcomeHistory = nil
			for i := range action.Attempts {
				action.Attempts[i].ReceiptRef = ""
				action.Attempts[i].Detail = ""
			}
			switch action.State {
			case "scheduled", "leased", "awaiting_approval", "ready":
				action.State = "canceled"
			}
			clearActionLease(&action)
			action.Reason = erased
			action.Updated = now
			action.PayloadHash = digest(erased + id)
			b, _ := json.Marshal(action)
			actUpd = append(actUpd, upd{id, string(b)})
		}
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return res, e
	}
	rows.Close()
	for _, u := range actUpd {
		if _, e = tx.Exec("UPDATE actions SET payload=?,state=json_extract(?,'$.state'),due=0,lease_until=0 WHERE id=?", u.payload, u.payload, u.id); e != nil {
			return res, e
		}
		res.ActionsRedacted++
	}
	learning, e := subjectLearningRows(tx, idents, records)
	if e != nil {
		return res, e
	}
	for _, row := range learning {
		query := "DELETE FROM " + row.table + " WHERE rowid=?"
		args := []any{row.rowid}
		switch row.table {
		case "contact_optouts":
			query = "UPDATE contact_optouts SET reason='',source_id='',actor='' WHERE rowid=?"
		case "takeovers":
			query = "UPDATE takeovers SET person='',reason='',actor='' WHERE rowid=?"
		case "experiments":
			var obj map[string]any
			if e = json.Unmarshal(row.raw, &obj); e != nil {
				return res, e
			}
			scrubSubjectJSON(obj, idents)
			raw, err := json.Marshal(obj)
			if err != nil {
				return res, err
			}
			query = "UPDATE experiments SET payload=? WHERE rowid=?"
			args = []any{raw, row.rowid}
		}
		if _, e = tx.Exec(query, args...); e != nil {
			return res, e
		}
		res.RelatedRecordsRedacted++
	}
	if e = eraseRelated(tx, ids, idents, records, &res, now); e != nil {
		return res, e
	}
	if e = eraseMarketing(tx, q, ids, idents, &res); e != nil {
		return res, e
	}
	for id := range records {
		r, e := tx.Exec("DELETE FROM read_audit WHERE record_id=?", id)
		if e != nil {
			return res, e
		}
		n, _ := r.RowsAffected()
		res.AuditRowsDeleted += n
	}
	if len(ents) == 0 && res.OpportunitiesUnlinked == 0 && res.SourcesRedacted == 0 && res.ActionsRedacted == 0 && res.RelatedRecordsRedacted == 0 && res.ReplayResultsRedacted == 0 && res.AuditRowsDeleted == 0 && res.MarketingRowsDeleted == 0 {
		return res, errors.New("no matching subject records found")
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
				if e = os.Remove(p); e != nil {
					return res, fmt.Errorf("database erasure committed but native note deletion failed: %w", e)
				}
				res.NativeNotesDeleted++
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

// eraseRelated removes derived evidence and invalidates cached replies while
// preserving command keys: replaying an erased command must never recreate it.
func eraseRelated(tx *sql.Tx, ids map[string]bool, idents []string, records map[string]bool, res *ErasureResult, now string) error {
	for _, table := range []string{"commitments", "insights", "tasks", "signals", "reasoning_runs", "triage_items"} {
		rows, e := tx.Query("SELECT id,payload FROM " + table)
		if e != nil {
			return e
		}
		type update struct {
			id  string
			raw []byte
		}
		updates := []update{}
		for rows.Next() {
			var id string
			var raw []byte
			if e = rows.Scan(&id, &raw); e != nil {
				rows.Close()
				return e
			}
			var obj map[string]any
			if e = json.Unmarshal(raw, &obj); e != nil || obj == nil {
				rows.Close()
				return fmt.Errorf("invalid stored %s JSON", table)
			}
			related := mentions(string(raw), idents)
			if table == "commitments" || table == "insights" {
				if sid, ok := obj["source_id"].(string); ok && records[sid] {
					related = true
				}
				if evs, ok := obj["evidence"].([]any); ok {
					for _, ev := range evs {
						if m, ok := ev.(map[string]any); ok {
							if eid, ok := m["id"].(string); ok && (ids[eid] || records[eid]) {
								related = true
							}
						}
					}
				}
			}
			if !related {
				continue
			}
			records[id] = true
			scrubSubjectJSON(obj, idents)
			if table == "commitments" {
				obj["description"] = erased
				obj["owner_name"] = ""
				obj["resolution"] = erased
				obj["evidence"] = []any{}
				obj["updated_at"] = now
				if obj["state"] == "open" {
					obj["state"] = "cancelled"
				}
			}
			if table == "triage_items" {
				for _, key := range []string{"name", "hint", "question", "resolution", "ref"} {
					if _, ok := obj[key]; ok {
						obj[key] = erased
					}
				}
				obj["candidate_entity_ids"] = []any{}
				if obj["state"] == "open" {
					obj["state"] = "dismissed"
					obj["outcome"] = "dismissed"
				}
			}
			if table == "insights" {
				for _, key := range []string{"summary", "rationale", "recommendation", "content", "text", "body"} {
					if _, ok := obj[key]; ok {
						obj[key] = erased
					}
				}
				obj["evidence"] = []any{}
			}
			b, _ := json.Marshal(obj)
			updates = append(updates, update{id, b})
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		for _, u := range updates {
			query := "UPDATE " + table + " SET payload=? WHERE id=?"
			args := []any{u.raw, u.id}
			if table == "commitments" || table == "signals" || table == "triage_items" {
				query = "UPDATE " + table + " SET payload=?,state=json_extract(?,'$.state') WHERE id=?"
				args = []any{u.raw, u.raw, u.id}
			}
			if table == "tasks" {
				query = "UPDATE tasks SET payload=?,revision=? WHERE id=?"
				args = []any{u.raw, digest(string(u.raw)), u.id}
			}
			if table == "triage_items" {
				query = "UPDATE triage_items SET payload=?,state=json_extract(?,'$.state'),ref=? WHERE id=?"
				args = []any{u.raw, u.raw, erased + ":" + u.id, u.id}
			}
			if _, e = tx.Exec(query, args...); e != nil {
				return e
			}
			res.RelatedRecordsRedacted++
		}
	}
	rows, e := tx.Query("SELECT actor,key,result FROM commands")
	if e != nil {
		return e
	}
	type cached struct{ actor, key string }
	replacements := []cached{}
	needles := append([]string{}, idents...)
	for id := range records {
		needles = append(needles, norm(id))
	}
	for rows.Next() {
		var actor, key string
		var raw []byte
		if e = rows.Scan(&actor, &key, &raw); e != nil {
			rows.Close()
			return e
		}
		if !json.Valid(raw) {
			rows.Close()
			return errors.New("invalid cached command JSON")
		}
		if mentions(string(raw), needles) {
			replacements = append(replacements, cached{actor, key})
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, r := range replacements {
		if _, e = tx.Exec("UPDATE commands SET request_hash=?,result=? WHERE actor=? AND key=?", "erased", `{"erased":true}`, r.actor, r.key); e != nil {
			return e
		}
		res.ReplayResultsRedacted++
	}
	return nil
}

func scrubSubjectJSON(v any, idents []string) {
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			if s, ok := v.(string); ok {
				if mentions(s, idents) {
					x[k] = erased
				}
			} else {
				scrubSubjectJSON(v, idents)
			}
		}
	case []any:
		for i, v := range x {
			if s, ok := v.(string); ok {
				if mentions(s, idents) {
					x[i] = erased
				}
			} else {
				scrubSubjectJSON(v, idents)
			}
		}
	}
}

func exportRelated(s *Store, r *SubjectReport, idents []string, records map[string]bool) error {
	for _, table := range []string{"insights", "tasks", "signals", "reasoning_runs", "triage_items", "commands"} {
		query := "SELECT id,payload FROM " + table
		if table == "commands" {
			query = "SELECT '',result FROM commands"
		}
		rows, e := s.DB.Query(query)
		if e != nil {
			return e
		}
		needles := append([]string{}, idents...)
		for id := range records {
			needles = append(needles, norm(id))
		}
		for rows.Next() {
			var id string
			var raw []byte
			if e = rows.Scan(&id, &raw); e != nil {
				rows.Close()
				return e
			}
			var v map[string]any
			if e = json.Unmarshal(raw, &v); e != nil || v == nil {
				rows.Close()
				return fmt.Errorf("invalid stored %s JSON", table)
			}
			if mentions(string(raw), needles) {
				r.RelatedRecords[table] = append(r.RelatedRecords[table], json.RawMessage(raw))
				if id != "" {
					records[id] = true
				}
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
	}
	return nil
}

// Marketing rows are keyed by a hash of the email or phone, or by entity.
func subjectLeadKeys(q SubjectSelector, ids map[string]bool, idents []string) []string {
	keys := []string{}
	seen := map[string]bool{}
	for _, ident := range idents {
		if !ids[ident] {
			key := recipientKey(ident)
			if !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
	}
	if q.Email != "" {
		keys = append(keys, recipientKey(q.Email))
	}
	if q.Phone != "" {
		keys = append(keys, recipientKey(q.Phone))
	}
	for id := range ids {
		keys = append(keys, "ent:"+id)
	}
	unique := []string{}
	seen = map[string]bool{}
	for _, k := range keys {
		if !seen[k] {
			unique = append(unique, k)
			seen[k] = true
		}
	}
	return unique
}

func exportMarketing(s *Store, r *SubjectReport, q SubjectSelector, ids map[string]bool, idents []string) error {
	if r.RelatedRecords == nil {
		r.RelatedRecords = map[string][]json.RawMessage{}
	}
	for _, k := range subjectLeadKeys(q, ids, idents) {
		p, e := leadPath(s.DB, k)
		if e != nil {
			return e
		}
		for _, t := range p.Touches {
			b, _ := json.Marshal(t)
			r.RelatedRecords["touches"] = append(r.RelatedRecords["touches"], b)
		}
		var m int
		var text, at string
		if s.DB.QueryRow("SELECT marketing,text,at FROM consents WHERE lead_key=?", k).Scan(&m, &text, &at) == nil {
			b, _ := json.Marshal(map[string]any{"marketing": m == 1, "text": text, "at": at})
			r.RelatedRecords["consents"] = append(r.RelatedRecords["consents"], b)
		}
		rows, err := s.DB.Query("SELECT external_key,at FROM identities WHERE lead_key=?", k)
		if err != nil {
			return err
		}
		for rows.Next() {
			var key, at string
			if err = rows.Scan(&key, &at); err != nil {
				rows.Close()
				return err
			}
			b, _ := json.Marshal(map[string]string{"external_key": key, "lead_key": k, "at": at})
			r.RelatedRecords["identities"] = append(r.RelatedRecords["identities"], b)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		ens, e := loadEnrollments(s.DB, "lead_key=?", k)
		if e != nil {
			return e
		}
		for _, en := range ens {
			b, _ := json.Marshal(map[string]any{"journey_id": en.journey, "step": en.step, "enrolled_at": en.enrolled})
			r.RelatedRecords["journey_enrollments"] = append(r.RelatedRecords["journey_enrollments"], b)
		}
	}
	return nil
}

func eraseMarketing(tx *sql.Tx, q SubjectSelector, ids map[string]bool, idents []string, res *ErasureResult) error {
	for _, k := range subjectLeadKeys(q, ids, idents) {
		for _, stmt := range []string{"DELETE FROM touches WHERE lead_key=?", "DELETE FROM consents WHERE lead_key=?", "DELETE FROM identities WHERE lead_key=?", "DELETE FROM enrollments WHERE lead_key=?"} {
			r, e := tx.Exec(stmt, k)
			if e != nil {
				return e
			}
			n, _ := r.RowsAffected()
			res.MarketingRowsDeleted += n
		}
	}
	for id := range ids {
		r, e := tx.Exec("DELETE FROM touches WHERE entity_id=?", id)
		if e != nil {
			return e
		}
		n, _ := r.RowsAffected()
		res.MarketingRowsDeleted += n
		// Merge records hold the subject's IDs and a free-text reason.
		if _, e = tx.Exec("DELETE FROM entity_merges WHERE duplicate_id=? OR survivor_id=?", id, id); e != nil {
			return e
		}
	}
	return nil
}

// subjectLearningRows discovers both identifier text and hashed contact references.
// Source/action IDs bridge derived quotes whose text contains no identifying token.
// Only constant table/query fragments are used here; caller identifiers remain data.
func subjectLearningRows(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, idents []string, records map[string]bool) ([]subjectLearningRow, error) {
	tables := []struct{ name, projection string }{
		{"nps", "json_object('id',id,'entity_id',entity_id,'opportunity_id',opportunity_id,'recipient_key',recipient_key,'product',product,'score',score,'source_id',source_id,'actor',actor,'at',at)"},
		{"conversation_reviews", "payload"},
		{"commercial_events", "payload"},
		{"relationship_observations", "payload"},
		{"responses", "json_object('id',id,'action_id',action_id,'recipient_key',recipient_key,'kind',kind,'source_id',source_id,'actor',actor,'at',at)"},
		{"experiment_assignments", "json_object('experiment_id',experiment_id,'contact_key',contact_key,'variant',variant)"},
		{"contact_optouts", "json_object('recipient_key',recipient_key,'kind',kind,'reason',reason,'source_id',source_id,'actor',actor,'at',at)"},
		{"takeovers", "json_object('opportunity_id',opportunity_id,'person',person,'reason',reason,'actor',actor,'at',at)"},
		{"experiments", "payload"},
	}
	out := []subjectLearningRow{}
	for _, table := range tables {
		needles := append([]string{}, idents...)
		for _, ident := range idents {
			needles = append(needles, recipientKey(ident))
		}
		for id := range records {
			needles = append(needles, norm(id))
		}
		rows, err := q.Query("SELECT rowid," + table.projection + " FROM " + table.name)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var row subjectLearningRow
			row.table = table.name
			var raw []byte
			if err = rows.Scan(&row.rowid, &raw); err != nil {
				rows.Close()
				return nil, err
			}
			row.raw = json.RawMessage(raw)
			var obj map[string]any
			if err = json.Unmarshal(row.raw, &obj); err != nil || obj == nil {
				rows.Close()
				return nil, fmt.Errorf("invalid stored %s JSON", table.name)
			}
			if mentions(string(row.raw), needles) {
				out = append(out, row)
				if id, ok := obj["id"].(string); ok {
					records[id] = true
				}
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

type subjectLearningRow struct {
	table string
	rowid int64
	raw   json.RawMessage
}
