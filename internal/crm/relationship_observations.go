package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

var ErrObservation = errors.New("invalid relationship observation")

type ObservationInput struct {
	AccountID       string     `json:"account_id,omitempty" jsonschema:"Organization for a buying_role or introduction_offer only"`
	SubjectRevision string     `json:"subject_revision,omitempty" jsonschema:"Current person revision for a buying_role or introduction_offer"`
	SubjectID       string     `json:"subject_id"`
	Kind            string     `json:"kind" jsonschema:"channel_preference, work_style, interest, business_goal, decision_criterion, buying_role or introduction_offer; never a speculative personality or sensitive-trait label"`
	Value           string     `json:"value" jsonschema:"Supported work-relevant observation, max 500 bytes; channel_preference uses email/message/call/meeting"`
	Basis           string     `json:"basis" jsonschema:"declared, observed or inferred; caller assertion, not independently verified interpretation"`
	Confidence      float64    `json:"confidence" jsonschema:"Host-assessed support 0..1, not calibrated personality certainty"`
	Model           string     `json:"model,omitempty" jsonschema:"Required for inferred observations; host model/version"`
	ObservedAt      string     `json:"observed_at"`
	ExpiresAt       string     `json:"expires_at"`
	Status          string     `json:"status" jsonschema:"active, disputed or retracted"`
	Supersedes      string     `json:"supersedes,omitempty" jsonschema:"Append a correction/retraction to the latest record of the same subject and kind"`
	Evidence        []Evidence `json:"evidence" jsonschema:"1..4 exact quotes from visible, current source revisions linked to this subject"`
}
type RelationshipObservation struct {
	ID              string           `json:"id"`
	Actor           string           `json:"actor"`
	CreatedAt       string           `json:"created_at"`
	Input           ObservationInput `json:"input"`
	EffectiveStatus string           `json:"effective_status,omitempty"`
	SupersededBy    string           `json:"superseded_by,omitempty"`
	Note            string           `json:"note"`
}

func observationFrom(q snapshotQuery, id string) (RelationshipObservation, error) {
	var out RelationshipObservation
	var raw []byte
	err := q.QueryRow("SELECT payload FROM relationship_observations WHERE id=?", id).Scan(&raw)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}
func observationID(in ObservationInput) string {
	raw, _ := json.Marshal(in)
	return "observation:" + digest(string(raw))
}

func (in ObservationInput) committee() bool {
	return in.Kind == "buying_role" || in.Kind == "introduction_offer"
}

func checkObservationAccess(tx *sql.Tx, c Config, in ObservationInput, access *commandAccess, current bool, depth int) error {
	if depth > 100 {
		return ErrNotVisible
	}
	subject := canonicalEntity(tx, in.SubjectID)
	if subject == "" {
		return ErrNotVisible
	}
	if err := ValidateLink(c, Deal{EntityID: subject}); err != nil {
		return ErrNotVisible
	}
	if in.committee() && current {
		scan, err := ScanBrain(c)
		if err != nil {
			return ErrNotVisible
		}
		person, account := false, false
		for _, entity := range scan.Entities {
			if entity.ID == subject && entity.Kind == "person" && entity.Revision == in.SubjectRevision {
				person = true
			}
			if entity.ID == in.AccountID && entity.Kind == "organization" {
				account = true
			}
		}
		if !person || !account {
			return ErrNotVisible
		}
	}
	for _, ev := range in.Evidence {
		src, err := sourceFrom(tx, ev.ID)
		if err != nil {
			return ErrNotVisible
		}
		if access != nil && access.canSeeSource != nil && !access.canSeeSource(src) {
			return ErrNotVisible
		}
		if err = ValidateLink(c, Deal{ContactIDs: src.EntityIDs}); err != nil {
			return ErrNotVisible
		}
		linked := false
		for _, id := range src.EntityIDs {
			if id == subject {
				linked = true
			}
		}
		if in.committee() && (src.OpportunityID == "" || !slices.Contains(src.EntityIDs, subject) || !slices.Contains(src.EntityIDs, in.AccountID)) {
			return ErrEvidence
		}
		if src.OpportunityID != "" {
			d, err := dealFrom(tx, src.OpportunityID)
			if err != nil {
				return ErrNotVisible
			}
			if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(d.Owner) {
				return ErrNotVisible
			}
			if err = ValidateLink(c, d); err != nil {
				return ErrNotVisible
			}
			if in.committee() && (d.EntityID != in.AccountID || !slices.Contains(d.ContactIDs, subject)) {
				return ErrEvidence
			}
			if d.EntityID == subject {
				linked = true
			}
			for _, id := range d.ContactIDs {
				if id == subject {
					linked = true
				}
			}
		}
		if !linked || ev.Kind != "source" || ev.Revision != src.Revision || strings.TrimSpace(ev.Quote) == "" || len(ev.Quote) > 2000 || !strings.Contains(src.Text, ev.Quote) || current && !sourceRevisionCurrent(tx, src) {
			return ErrEvidence
		}
	}
	if in.Supersedes != "" {
		prior, err := observationFrom(tx, in.Supersedes)
		if err != nil {
			return ErrNotVisible
		}
		if err = checkObservationAccess(tx, c, prior.Input, access, false, depth+1); err != nil {
			return err
		}
	}
	if depth == 0 {
		var successors int
		if err := tx.QueryRow("SELECT COUNT(*) FROM relationship_observations WHERE supersedes=?", observationID(in)).Scan(&successors); err != nil {
			return err
		}
		if successors > 0 {
			return ErrConflict
		}
	}
	return nil
}

func recordObservation(tx *sql.Tx, actor string, in ObservationInput, now time.Time) (RelationshipObservation, error) {
	var out RelationshipObservation
	bad := func(s string) (RelationshipObservation, error) { return out, fmt.Errorf("%w: %s", ErrObservation, s) }
	if in.SubjectID == "" || strings.TrimSpace(in.Value) == "" || len(in.Value) > 500 || len(in.Model) > 200 || math.IsNaN(in.Confidence) || in.Confidence < 0 || in.Confidence > 1 || len(in.Evidence) < 1 || len(in.Evidence) > 4 {
		return bad("subject, value 1..500 bytes, confidence 0..1 and 1..4 source quotes required")
	}
	if !in.committee() && (in.AccountID != "" || in.SubjectRevision != "") {
		return bad("account and subject revision are only for committee evidence")
	}
	if in.committee() && (in.Basis != "declared" || in.AccountID == "" || in.SubjectRevision == "" || len(in.Evidence) != 1) {
		return bad("committee claims require a declaration, account, current person revision and one source")
	}
	switch in.Kind {
	case "buying_role":
		switch in.Value {
		case "sponsor", "decision_maker", "evaluator", "procurement", "user", "influencer":
		default:
			return bad("unsupported buying role")
		}
	case "introduction_offer":
		if in.Value != "offered" && in.Value != "declined" {
			return bad("introduction_offer requires offered or declined")
		}
	case "channel_preference", "work_style", "interest", "business_goal", "decision_criterion":
	default:
		return bad("unsupported observation kind")
	}
	if in.Kind == "channel_preference" {
		switch in.Value {
		case "email", "message", "call", "meeting":
		default:
			return bad("channel must be email, message, call or meeting")
		}
	}
	switch in.Basis {
	case "declared", "observed":
	case "inferred":
		if strings.TrimSpace(in.Model) == "" {
			return bad("inferred observations require model provenance")
		}
	default:
		return bad("basis must be declared, observed or inferred")
	}
	switch in.Status {
	case "active", "disputed", "retracted":
	default:
		return bad("status must be active, disputed or retracted")
	}
	at, e1 := time.Parse(time.RFC3339Nano, in.ObservedAt)
	expiry, e2 := time.Parse(time.RFC3339Nano, in.ExpiresAt)
	if e1 != nil || e2 != nil || at.After(now) || !expiry.After(at) || expiry.After(at.AddDate(0, 0, 730)) {
		return bad("observed timestamp must not be future; expiry must follow it by at most 730 days")
	}
	if in.Status != "active" && in.Supersedes == "" {
		return bad("dispute/retraction must reference the prior observation")
	}
	id := observationID(in)
	if prior, err := observationFrom(tx, id); err == nil {
		return prior, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if in.Supersedes != "" {
		prior, err := observationFrom(tx, in.Supersedes)
		if err != nil {
			return bad("prior observation missing")
		}
		if canonicalEntity(tx, prior.Input.SubjectID) != canonicalEntity(tx, in.SubjectID) || prior.Input.Kind != in.Kind || prior.Input.AccountID != in.AccountID {
			return bad("correction must preserve subject and kind")
		}
		if in.committee() {
			if len(prior.Input.Evidence) != 1 {
				return bad("prior committee evidence missing")
			}
			previous, e := sourceMetaFrom(tx, prior.Input.Evidence[0].ID)
			if e != nil {
				return out, ErrNotVisible
			}
			updated, e := sourceMetaFrom(tx, in.Evidence[0].ID)
			if e != nil || updated.OpportunityID != previous.OpportunityID {
				return bad("correction must preserve opportunity")
			}
		}
		var count int
		if err = tx.QueryRow("SELECT COUNT(*) FROM relationship_observations WHERE supersedes=?", prior.ID).Scan(&count); err != nil {
			return out, err
		}
		if count != 0 {
			return out, ErrConflict
		}
	}
	out = RelationshipObservation{ID: id, Actor: actor, CreatedAt: now.UTC().Format(time.RFC3339Nano), Input: in, Note: "Host assertion; exact source quote and revision checked, interpretation not independently verified. Confidence is assessed support, not a calibrated personal trait or purchase probability. No contact permission implied."}
	raw, _ := json.Marshal(out)
	_, err := tx.Exec("INSERT INTO relationship_observations(id,subject_id,supersedes,payload) VALUES(?,?,?,?)", id, canonicalEntity(tx, in.SubjectID), in.Supersedes, raw)
	return out, err
}

func (s *Store) relationshipObservations(subject string, start, now time.Time, visible func(Source) bool, account string) ([]RelationshipObservation, error) {
	rows, err := s.DB.Query("SELECT payload FROM relationship_observations WHERE subject_id=? ORDER BY id", subject)
	if err != nil {
		return nil, err
	}
	all := []RelationshipObservation{}
	for rows.Next() {
		var raw []byte
		var out RelationshipObservation
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal(raw, &out); err != nil {
			rows.Close()
			return nil, err
		}
		if out.Input.AccountID == account && out.Input.committee() == (account != "") {
			all = append(all, out)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	next := map[string]string{}
	allowed := map[string]bool{}
	for _, o := range all {
		if o.Input.Supersedes != "" {
			next[o.Input.Supersedes] = o.ID
		}
	}
	for _, o := range all {
		good := true
		for _, ev := range o.Input.Evidence {
			src, e := s.Source(ev.ID)
			if e != nil || visible != nil && !visible(src) || src.Revision != ev.Revision || !strings.Contains(src.Text, ev.Quote) || next[o.ID] == "" && !sourceRevisionCurrent(s.DB, src) {
				good = false
				break
			}
		}
		allowed[o.ID] = good
	}
	for changed := true; changed; {
		changed = false
		for _, o := range all {
			if !allowed[o.ID] {
				continue
			}
			for _, ref := range []string{o.Input.Supersedes, next[o.ID]} {
				if ref != "" && !allowed[ref] {
					allowed[o.ID] = false
					changed = true
					break
				}
			}
		}
	}
	result := []RelationshipObservation{}
	for _, o := range all {
		if !allowed[o.ID] {
			continue
		}
		observed, _ := time.Parse(time.RFC3339Nano, o.Input.ObservedAt)
		if observed.After(now) {
			continue
		}
		o.EffectiveStatus = o.Input.Status
		if successor := next[o.ID]; successor != "" {
			o.SupersededBy = successor
			o.EffectiveStatus = "superseded"
		} else if !priorTime(o.Input.ExpiresAt).After(now) {
			o.EffectiveStatus = "expired"
		}
		// A short interaction window must not erase a still-valid declaration
		// or hide a competing declaration. Keep its evidence in the brief.
		if observed.Before(start) && !(o.EffectiveStatus == "active" && o.Input.Kind == "channel_preference" && o.Input.Basis == "declared") {
			continue
		}
		result = append(result, o)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := priorTime(result[i].Input.ObservedAt), priorTime(result[j].Input.ObservedAt)
		if a.Equal(b) {
			return result[i].ID < result[j].ID
		}
		return a.After(b)
	})
	return result, nil
}
