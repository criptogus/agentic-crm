package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var ErrCommercialEvent = errors.New("invalid commercial event")

type CommercialEventInput struct {
	Supersedes      string     `json:"supersedes,omitempty" jsonschema:"Optional correction of an un-reversed original event of the same kind; history remains immutable"`
	OpportunityID   string     `json:"opportunity_id"`
	ExpectedVersion int        `json:"expected_version"`
	Customer        string     `json:"customer"`
	Product         string     `json:"product"`
	Kind            string     `json:"kind" jsonschema:"requested, contracted, paid, delivered, cancelled or refunded; agent-reported fact with evidence, not provider confirmation"`
	Quantity        int64      `json:"quantity"`
	UnitPrice       *int64     `json:"unit_price_minor" jsonschema:"Explicit transaction price, including zero; never inferred from today's catalog"`
	Currency        string     `json:"currency"`
	OccurredAt      string     `json:"occurred_at"`
	SourceRef       string     `json:"source_ref" jsonschema:"Stable opaque namespace of the commercial source of record"`
	ExternalRef     string     `json:"external_ref" jsonschema:"Unique event reference in source_ref; retries cannot change its payload"`
	RelatedEvent    string     `json:"related_event_id,omitempty" jsonschema:"Required for cancellation/refund; references contracted/paid event respectively"`
	Beneficiary     string     `json:"beneficiary,omitempty" jsonschema:"Optional entity receiving the offering, distinct from purchaser"`
	AudienceRef     string     `json:"audience_ref,omitempty" jsonschema:"Optional opaque audience/cohort reference, no personal details"`
	Evidence        []Evidence `json:"evidence" jsonschema:"1..4 exact source quotes, current revisions, linked to this opportunity or customer"`
}
type CommercialEvent struct {
	BuyingContacts  []string             `json:"buying_contact_ids"`
	SupersededBy    string               `json:"superseded_by,omitempty"`
	ID              string               `json:"id"`
	Actor           string               `json:"actor"`
	CreatedAt       string               `json:"created_at"`
	Input           CommercialEventInput `json:"input"`
	ProductSnapshot Product              `json:"product_snapshot"`
	Basis           string               `json:"basis"`
}
type CommercialHistory struct {
	Customer  string            `json:"customer"`
	Events    []CommercialEvent `json:"events"`
	Truncated bool              `json:"truncated"`
	Note      string            `json:"note"`
}

func commercialEventFrom(q snapshotQuery, id string) (CommercialEvent, error) {
	var e CommercialEvent
	var raw []byte
	err := q.QueryRow("SELECT payload FROM commercial_events WHERE id=?", id).Scan(&raw)
	if err != nil {
		return e, err
	}
	err = json.Unmarshal(raw, &e)
	return e, err
}

// Revalidate even before a command replay: erased evidence and hidden identities
// cannot be recovered from an old cached response.
func validateCommercialAccess(tx *sql.Tx, c Config, in CommercialEventInput, access *commandAccess) error {
	if err := validateCommercialChain(tx, c, in, access, 0, true); err != nil {
		return err
	}
	var id string
	err := tx.QueryRow("SELECT id FROM commercial_events WHERE source_ref=? AND external_ref=?", in.SourceRef, in.ExternalRef).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	event, err := commercialEventFrom(tx, id)
	if err != nil {
		return err
	}
	if err = validateHistoricalLinks(tx, c, Deal{EntityID: event.Input.Customer, ContactIDs: event.BuyingContacts}); err != nil {
		return ErrNotVisible
	}
	var successors int
	if err = tx.QueryRow("SELECT COUNT(*) FROM commercial_events WHERE supersedes=?", id).Scan(&successors); err != nil {
		return err
	}
	if successors > 0 {
		return ErrConflict
	}
	return nil
}
func validateCommercialChain(tx *sql.Tx, c Config, in CommercialEventInput, access *commandAccess, depth int, requireCurrent bool) error {
	if depth > 100 {
		return ErrNotVisible
	}
	d, err := dealFrom(tx, in.OpportunityID)
	if err != nil {
		return ErrNotVisible
	}
	if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(d.Owner) {
		return ErrNotVisible
	}
	if err = validateHistoricalLinks(tx, c, Deal{EntityID: in.Customer}); err != nil {
		return err
	}
	if in.Beneficiary != "" {
		if err = validateHistoricalLinks(tx, c, Deal{EntityID: in.Beneficiary}); err != nil {
			return err
		}
	}
	if err = ValidateLink(c, d); err != nil {
		return err
	}
	for _, ev := range in.Evidence {
		src, err := sourceFrom(tx, ev.ID)
		if err != nil {
			return ErrNotVisible
		}
		if access != nil && access.canSeeSource != nil && !access.canSeeSource(src) {
			return ErrNotVisible
		}
		if src.OpportunityID != "" {
			sd, err := dealFrom(tx, src.OpportunityID)
			if err != nil {
				return ErrNotVisible
			}
			if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(sd.Owner) {
				return ErrNotVisible
			}
			if err = ValidateLink(c, sd); err != nil {
				return err
			}
		}
		if err = ValidateLink(c, Deal{ContactIDs: src.EntityIDs}); err != nil {
			return err
		}
		if requireCurrent && !sourceRevisionCurrent(tx, src) || ev.Kind != "source" || ev.Revision != src.Revision || strings.TrimSpace(ev.Quote) == "" || len(ev.Quote) > 2000 || !strings.Contains(src.Text, ev.Quote) {
			return ErrEvidence
		}
		linked := src.OpportunityID == in.OpportunityID
		for _, id := range src.EntityIDs {
			if id == canonicalEntity(tx, in.Customer) {
				linked = true
			}
		}
		if !linked {
			return ErrEvidence
		}
	}
	for _, ref := range []string{in.RelatedEvent, in.Supersedes} {
		if ref == "" {
			continue
		}
		prior, err := commercialEventFrom(tx, ref)
		if err != nil {
			return ErrNotVisible
		}
		if err = validateHistoricalLinks(tx, c, Deal{EntityID: prior.Input.Customer, ContactIDs: prior.BuyingContacts}); err != nil {
			return ErrNotVisible
		}
		if err = validateCommercialChain(tx, c, prior.Input, access, depth+1, ref == in.RelatedEvent); err != nil {
			return err
		}
	}
	return nil
}
func recordCommercialEvent(tx *sql.Tx, c Config, actor string, in CommercialEventInput, now time.Time) (CommercialEvent, error) {
	var out CommercialEvent
	bad := func(message string) (CommercialEvent, error) {
		return out, fmt.Errorf("%w: %s", ErrCommercialEvent, message)
	}
	if in.Customer == "" || in.ExpectedVersion < 1 || in.Quantity < 1 || in.Quantity > 1000000 || in.UnitPrice == nil || *in.UnitPrice < 0 || *in.UnitPrice > 1000000000000 || !economicRef(in.SourceRef) || !economicRef(in.ExternalRef) || len(in.Evidence) < 1 || len(in.Evidence) > 4 || len(in.AudienceRef) > 200 {
		return bad("customer, version, quantity 1..1e6, explicit price 0..1e12, source/event references and 1..4 source quotes required")
	}
	switch in.Kind {
	case "requested", "contracted", "paid", "delivered", "cancelled", "refunded":
	default:
		return bad("unsupported commercial event kind")
	}
	at, err := time.Parse(time.RFC3339Nano, in.OccurredAt)
	if err != nil || at.After(now) {
		return bad("occurred_at must be an observed RFC3339 time, not future")
	}
	if len(in.Currency) != 3 || strings.Trim(in.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return bad("three uppercase currency letters required")
	}
	if (in.Kind == "cancelled" || in.Kind == "refunded") != (in.RelatedEvent != "") {
		return bad("only cancellation/refund requires related_event_id")
	}
	// External identity is immutable; new transport keys cannot duplicate a fact.
	raw, _ := json.Marshal(in)
	var oldRaw []byte
	err = tx.QueryRow("SELECT payload FROM commercial_events WHERE source_ref=? AND external_ref=?", in.SourceRef, in.ExternalRef).Scan(&oldRaw)
	if err == nil {
		if err = json.Unmarshal(oldRaw, &out); err != nil {
			return out, err
		}
		previous, _ := json.Marshal(out.Input)
		if string(previous) != string(raw) {
			return CommercialEvent{}, ErrKeyReuse
		}
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	d, err := dealFrom(tx, in.OpportunityID)
	if err != nil {
		return out, err
	}
	if d.Version != in.ExpectedVersion {
		return out, ErrConflict
	}
	if d.EntityID != canonicalEntity(tx, in.Customer) || in.Currency != d.Currency {
		return bad("customer and currency must match the opportunity")
	}
	found := false
	for _, p := range c.Products {
		if p.ID == in.Product {
			out.ProductSnapshot = p
			found = true
			break
		}
	}
	if !found && in.RelatedEvent == "" && in.Supersedes == "" {
		return bad("product must exist in the configured catalog")
	}
	if in.Supersedes != "" {
		if in.RelatedEvent != "" {
			return bad("reversals cannot be corrected; record a new bounded commercial fact")
		}
		prior, err := commercialEventFrom(tx, in.Supersedes)
		if err != nil {
			return bad("superseded event missing")
		}
		v := prior.Input
		if v.Kind != in.Kind || v.OpportunityID != in.OpportunityID || canonicalEntity(tx, v.Customer) != canonicalEntity(tx, in.Customer) || v.Product != in.Product || v.Currency != in.Currency || canonicalEntity(tx, v.Beneficiary) != canonicalEntity(tx, in.Beneficiary) || v.AudienceRef != in.AudienceRef {
			return bad("correction must preserve kind, customer, product, currency and beneficiary identity")
		}
		var children int
		if err = tx.QueryRow("SELECT COUNT(*) FROM commercial_events WHERE related_id=? OR supersedes=?", prior.ID, prior.ID).Scan(&children); err != nil {
			return out, err
		}
		if children != 0 {
			return bad("event already reversed or corrected; reconcile descendants before a new correction")
		}
		out.ProductSnapshot = prior.ProductSnapshot
	}
	if in.RelatedEvent != "" {
		prior, err := commercialEventFrom(tx, in.RelatedEvent)
		if err != nil {
			return bad("related event missing")
		}
		var corrections int
		if err = tx.QueryRow("SELECT COUNT(*) FROM commercial_events WHERE supersedes=?", prior.ID).Scan(&corrections); err != nil {
			return out, err
		}
		if corrections > 0 {
			return bad("reverse the current corrected event instead")
		}
		want := "contracted"
		if in.Kind == "refunded" {
			want = "paid"
		}
		v := prior.Input
		if v.Kind != want || v.OpportunityID != in.OpportunityID || canonicalEntity(tx, v.Customer) != canonicalEntity(tx, in.Customer) || v.Product != in.Product || v.Currency != in.Currency || canonicalEntity(tx, v.Beneficiary) != canonicalEntity(tx, in.Beneficiary) || v.AudienceRef != in.AudienceRef || at.Before(priorTime(v.OccurredAt)) {
			return bad("reversal must match original event, purchaser, offering, beneficiary and audience and follow its time")
		}
		rows, err := tx.Query("SELECT payload FROM commercial_events WHERE related_id=?", prior.ID)
		if err != nil {
			return out, err
		}
		var usedQty, usedAmount int64
		for rows.Next() {
			var b []byte
			var e CommercialEvent
			if err = rows.Scan(&b); err != nil {
				rows.Close()
				return out, err
			}
			if err = json.Unmarshal(b, &e); err != nil {
				rows.Close()
				return out, err
			}
			usedQty += e.Input.Quantity
			usedAmount += e.Input.Quantity * *e.Input.UnitPrice
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		if in.Quantity > v.Quantity-usedQty || in.Quantity**in.UnitPrice > v.Quantity**v.UnitPrice-usedAmount {
			return bad("reversal exceeds remaining quantity or transaction amount")
		}
		// A current catalog edit cannot rewrite the original offering in a reversal.
		out.ProductSnapshot = prior.ProductSnapshot
	}
	out.ID = "commercial:" + digest(in.SourceRef+"\x00"+in.ExternalRef)
	out.BuyingContacts = append([]string{}, d.ContactIDs...)
	out.Actor = actor
	out.CreatedAt = now.UTC().Format(time.RFC3339Nano)
	out.Input = in
	out.Basis = "agent_reported; source_revision_and_exact_quote_checked; commercial_meaning_not_independently_verified"
	payload, _ := json.Marshal(out)
	_, err = tx.Exec("INSERT INTO commercial_events(id,source_ref,external_ref,customer,opportunity_id,related_id,supersedes,payload) VALUES(?,?,?,?,?,?,?,?)", out.ID, in.SourceRef, in.ExternalRef, canonicalEntity(tx, in.Customer), in.OpportunityID, in.RelatedEvent, in.Supersedes, payload)
	return out, err
}

func (s *Store) CommercialHistory(customer string, allow func(string) bool, sourceAllowed func(Source) bool, entityAllowed func(string) bool) (CommercialHistory, error) {
	r := CommercialHistory{Customer: customer, Events: []CommercialEvent{}, Note: "Immutable agent-reported commercial facts with source proof; no automatic payment, contract or delivery inference from won deals/quotes. Reversals are separate bounded facts. Prices and catalog metadata are snapshots; records are not additive revenue across kinds. Missing/revoked/stale evidence hides dependent events. Privacy erasure remains authoritative."}
	rows, err := s.DB.Query("SELECT payload FROM commercial_events WHERE customer=? ORDER BY id", customer)
	if err != nil {
		return r, err
	}
	var events []CommercialEvent
	for rows.Next() {
		var raw []byte
		var event CommercialEvent
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return r, err
		}
		if err = json.Unmarshal(raw, &event); err != nil {
			rows.Close()
			return r, err
		}
		events = append(events, event)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return r, err
	}
	visible := map[string]bool{}
	superseded := map[string]string{}
	for _, e := range events {
		if e.Input.Supersedes != "" {
			superseded[e.Input.Supersedes] = e.ID
		}
	}
	for _, event := range events {
		in := event.Input
		if allow != nil && !allow(in.OpportunityID) {
			continue
		}
		if entityAllowed != nil && (!entityAllowed(canonicalEntity(s.DB, in.Customer)) || in.Beneficiary != "" && !entityAllowed(canonicalEntity(s.DB, in.Beneficiary))) {
			continue
		}
		good := true
		if entityAllowed != nil {
			for _, id := range event.BuyingContacts {
				if !entityAllowed(canonicalEntity(s.DB, id)) {
					good = false
				}
			}
		}
		for _, ev := range in.Evidence {
			src, e := s.Source(ev.ID)
			if e != nil || superseded[event.ID] == "" && !sourceRevisionCurrent(s.DB, src) || src.Revision != ev.Revision || !strings.Contains(src.Text, ev.Quote) || sourceAllowed != nil && !sourceAllowed(src) || src.OpportunityID != "" && allow != nil && !allow(src.OpportunityID) {
				good = false
				break
			}
			if entityAllowed != nil {
				for _, id := range src.EntityIDs {
					if !entityAllowed(canonicalEntity(s.DB, id)) {
						good = false
					}
				}
			}
		}
		if good {
			visible[event.ID] = true
		}
	}
	// Hide the entire dependent chain if any required ancestor or correction is
	// hidden. Never resurrect an obsolete fact because its correction is private.
	for changed := true; changed; {
		changed = false
		for _, event := range events {
			if !visible[event.ID] {
				continue
			}
			for _, ref := range []string{event.Input.RelatedEvent, event.Input.Supersedes, superseded[event.ID]} {
				if ref != "" && !visible[ref] {
					visible[event.ID] = false
					changed = true
					break
				}
			}
		}
	}
	for _, event := range events {
		if !visible[event.ID] || event.Input.RelatedEvent != "" && !visible[event.Input.RelatedEvent] || event.Input.Supersedes != "" && !visible[event.Input.Supersedes] {
			continue
		}
		if next := superseded[event.ID]; next != "" {
			if !visible[next] {
				continue
			}
			event.SupersededBy = next
		}
		r.Events = append(r.Events, event)
	}
	sort.Slice(r.Events, func(i, j int) bool {
		a, b := r.Events[i], r.Events[j]
		at, bt := priorTime(a.Input.OccurredAt), priorTime(b.Input.OccurredAt)
		if at.Equal(bt) {
			return a.ID < b.ID
		}
		return at.After(bt)
	})
	// Deterministic bounded result; caller must inspect truncation before totals.
	if len(r.Events) > 200 {
		r.Truncated = true
		r.Events = r.Events[:200]
	}
	return r, nil
}

func priorTime(value string) time.Time { at, _ := time.Parse(time.RFC3339Nano, value); return at }

// Local ingestion order defines the latest known revision; it does not authenticate
// provider revision ordering. A newly imported revision conservatively invalidates
// dependent facts until the host reconciles them.
func sourceRevisionCurrent(q snapshotQuery, src Source) bool {
	var newer int
	err := q.QueryRow("SELECT COUNT(*) FROM sources WHERE external_ref=? AND rowid>(SELECT rowid FROM sources WHERE id=?)", src.ExternalRef, src.ID).Scan(&newer)
	return err == nil && newer == 0
}
