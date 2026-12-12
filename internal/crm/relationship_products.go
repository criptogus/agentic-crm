package crm

import (
	"errors"
	"sort"
	"time"
)

// RelationshipBrief is an observation of visible source records, not a personality
// assessment. Explicit host observations carry permission-filtered supporting quotes.
type RelationshipReport struct {
	ChannelResolution ChannelResolution         `json:"channel_resolution"`
	Observations      []RelationshipObservation `json:"observations"`
	Conflicts         []string                  `json:"conflicts"`
	EntityID          string                    `json:"entity_id"`
	WindowStart       string                    `json:"window_start"`
	WindowEnd         string                    `json:"window_end"`
	ObservedSources   int                       `json:"observed_sources"`
	ByChannel         map[string]int            `json:"by_channel"`
	Evidence          []RelationshipEvidence    `json:"evidence"`
	Truncated         bool                      `json:"truncated"`
	PreferredChannel  *string                   `json:"preferred_channel"`
	Note              string                    `json:"note"`
}

// ChannelResolution references visible declarations without copying quotes
// into downstream action guidance. Recheck at the first expiry or sooner.
type ChannelResolution struct {
	State          string   `json:"state"`
	DeclarationIDs []string `json:"declaration_ids,omitempty"`
	RecheckAt      string   `json:"recheck_at,omitempty"`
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
	r := RelationshipReport{Observations: []RelationshipObservation{}, Conflicts: []string{}, EntityID: entity, WindowStart: start.Format(time.RFC3339Nano), WindowEnd: now.Format(time.RFC3339Nano), ByChannel: map[string]int{}, Evidence: []RelationshipEvidence{}, Note: "Counts describe visible recorded sources, not preferred channels, response rates, personality or relationship strength. Missing sources mean unknown coverage. No permission to contact is implied."}
	sources, e := s.Sources()
	if e != nil {
		return r, e
	}
	for _, src := range sources {
		if visible != nil && !visible(src) {
			continue
		}
		linked := false
		for _, id := range src.EntityIDs {
			if id == entity {
				linked = true
				break
			}
		}
		if !linked && src.OpportunityID != "" {
			d, e := dealFrom(s.DB, src.OpportunityID)
			if e == nil {
				linked = d.EntityID == entity
				for _, id := range d.ContactIDs {
					if id == entity {
						linked = true
					}
				}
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
	observations, e := s.relationshipObservations(entity, start, now, visible, "")
	if e != nil {
		return r, e
	}
	values := map[string]map[string]bool{}
	declaredChannels := map[string]bool{}
	resolution := ChannelResolution{State: "unknown"}
	var recheck time.Time
	for _, o := range observations {
		if o.EffectiveStatus != "active" {
			continue
		}
		if values[o.Input.Kind] == nil {
			values[o.Input.Kind] = map[string]bool{}
		}
		values[o.Input.Kind][o.Input.Value] = true
		if o.Input.Kind == "channel_preference" && o.Input.Basis == "declared" {
			declaredChannels[o.Input.Value] = true
			resolution.DeclarationIDs = append(resolution.DeclarationIDs, o.ID)
			expiry := priorTime(o.Input.ExpiresAt)
			if recheck.IsZero() || expiry.Before(recheck) {
				recheck = expiry
			}
		}
	}
	for kind, v := range values {
		if len(v) > 1 {
			r.Conflicts = append(r.Conflicts, kind)
		}
	}
	sort.Strings(r.Conflicts)
	if !recheck.IsZero() {
		resolution.RecheckAt = recheck.UTC().Format(time.RFC3339Nano)
	}
	switch len(declaredChannels) {
	case 0:
		if len(values["channel_preference"]) > 0 {
			resolution.State = "patterns_only"
		}
	case 1:
		resolution.State = "declared"
		for channel := range declaredChannels {
			r.PreferredChannel = &channel
		}
	default:
		resolution.State = "conflicting_declarations"
	}
	if len(observations) > 100 {
		r.PreferredChannel = nil // Do not publish a preference without its complete visible claim set.
		r.Truncated = true
		observations = observations[:100]
		resolution = ChannelResolution{State: "incomplete"}
	}
	r.ChannelResolution = resolution
	r.Observations = observations
	r.Note = "Source counts use the interaction window. Active declared channel preferences remain visible until expiry even outside that window. Preferences come only from active host-recorded declared observations; conflicting declarations remain unresolved. Interpretations are not independently verified. No personality inference or contact permission."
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
