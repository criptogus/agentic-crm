package crm

import (
	"errors"
	"sort"
	"time"
)

// RelationshipBrief is an observation of visible source records, not a personality
// assessment. No source text, private titles or inferred preferences are exported.
type RelationshipReport struct {
	EntityID         string                 `json:"entity_id"`
	WindowStart      string                 `json:"window_start"`
	WindowEnd        string                 `json:"window_end"`
	ObservedSources  int                    `json:"observed_sources"`
	ByChannel        map[string]int         `json:"by_channel"`
	Evidence         []RelationshipEvidence `json:"evidence"`
	Truncated        bool                   `json:"truncated"`
	PreferredChannel *string                `json:"preferred_channel"`
	Note             string                 `json:"note"`
}
type RelationshipEvidence struct {
	SourceID   string `json:"source_id"`
	Revision   string `json:"revision"`
	Channel    string `json:"channel"`
	OccurredAt string `json:"occurred_at"`
}

func (s *Store) RelationshipBrief(entity string, days int, now time.Time, visible func(Source) bool) (RelationshipReport, error) {
	if days == 0 {
		days = 90
	}
	if days < 1 || days > 730 {
		return RelationshipReport{}, errors.New("days 1..730")
	}
	now = now.UTC()
	start := now.AddDate(0, 0, -days)
	r := RelationshipReport{EntityID: entity, WindowStart: start.Format(time.RFC3339Nano), WindowEnd: now.Format(time.RFC3339Nano), ByChannel: map[string]int{}, Evidence: []RelationshipEvidence{}, Note: "Counts describe visible recorded sources, not preferred channels, response rates, personality or relationship strength. Missing sources mean unknown coverage. No permission to contact is implied."}
	sources, e := s.Sources()
	if e != nil {
		return r, e
	}
	for _, src := range sources {
		linked := false
		for _, id := range src.EntityIDs {
			if id == entity {
				linked = true
				break
			}
		}
		if !linked {
			continue
		}
		at, e := time.Parse(time.RFC3339Nano, src.OccurredAt)
		if e != nil || at.Before(start) || at.After(now) {
			continue
		}
		if visible != nil && !visible(src) {
			continue
		}
		r.ObservedSources++
		r.ByChannel[src.Kind]++
		r.Evidence = append(r.Evidence, RelationshipEvidence{src.ID, src.Revision, src.Kind, src.OccurredAt})
	}
	sort.Slice(r.Evidence, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, r.Evidence[i].OccurredAt)
		b, _ := time.Parse(time.RFC3339Nano, r.Evidence[j].OccurredAt)
		if a.Equal(b) {
			return r.Evidence[i].SourceID < r.Evidence[j].SourceID
		}
		return a.After(b)
	})
	if len(r.Evidence) > 100 {
		r.Truncated = true
		r.Evidence = r.Evidence[:100]
	}
	return r, nil
}

// ProductHistory is an explicitly labeled projection of existing records. It
// never treats quote acceptance or a won opportunity as delivery/contract proof.
type ProductHistoryRow struct {
	OpportunityID string     `json:"opportunity_id"`
	QuoteID       string     `json:"quote_id,omitempty"`
	QuoteVersion  int        `json:"quote_version,omitempty"`
	State         string     `json:"state"`
	Basis         string     `json:"basis"`
	Products      []string   `json:"products"`
	Items         []LineItem `json:"items,omitempty"`
	Currency      string     `json:"currency"`
	At            string     `json:"at"`
}
type ProductHistoryReport struct {
	Customer  string              `json:"customer"`
	Rows      []ProductHistoryRow `json:"rows"`
	Truncated bool                `json:"truncated"`
	Note      string              `json:"note"`
}

func (s *Store) ProductHistory(customer string, allow func(string) bool, sourceAllowed func(string) bool) (ProductHistoryReport, error) {
	r := ProductHistoryReport{Customer: customer, Rows: []ProductHistoryRow{}, Note: "Current visible opportunity state and versioned quote snapshots, not an immutable purchase ledger. Won does not prove a contract, payment or delivery. Quote states are not additive purchases. Legacy products may lack catalog snapshots."}
	deals, e := s.Deals()
	if e != nil {
		return r, e
	}
	ids := map[string]bool{}
	for _, d := range deals {
		if d.EntityID != customer || (allow != nil && !allow(d.ID)) {
			continue
		}
		ids[d.ID] = true
		if len(d.Products) == 0 {
			continue
		}
		r.Rows = append(r.Rows, ProductHistoryRow{OpportunityID: d.ID, State: categoryOf(d), Basis: "opportunity_current_state", Products: d.Products, Items: d.LineItems, Currency: d.Currency, At: d.Updated})
	}
	quotes, e := s.Quotes(func(id string) bool { return ids[id] }, "")
	if e != nil {
		return r, e
	}
	for _, q := range quotes {
		if q.SourceID != "" && sourceAllowed != nil && !sourceAllowed(q.SourceID) {
			continue
		}
		products := []string{}
		seen := map[string]bool{}
		for _, it := range q.Items {
			if !seen[it.Product] {
				products = append(products, it.Product)
				seen[it.Product] = true
			}
		}
		r.Rows = append(r.Rows, ProductHistoryRow{OpportunityID: q.OpportunityID, QuoteID: q.ID, QuoteVersion: q.Version, State: q.State, Basis: "quote_version_snapshot", Products: products, Items: q.Items, Currency: q.Currency, At: q.UpdatedAt})
	}
	sort.Slice(r.Rows, func(i, j int) bool {
		a, b := r.Rows[i], r.Rows[j]
		if a.At != b.At {
			return a.At > b.At
		}
		return a.OpportunityID+a.QuoteID < b.OpportunityID+b.QuoteID
	})
	if len(r.Rows) > 200 {
		r.Rows = r.Rows[:200]
		r.Truncated = true
	}
	return r, nil
}
