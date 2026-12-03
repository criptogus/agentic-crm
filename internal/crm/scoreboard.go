package crm

import (
	"errors"
	"sort"
	"time"
)

// ScoreRow describes current opportunity totals and follow-through for one group.
type ScoreRow struct {
	Group         string            `json:"group"`
	Opportunities map[string]int    `json:"opportunities" jsonschema:"Counts by category: open, won, lost"`
	OpenValue     map[string]int64  `json:"open_value_minor_by_currency"`
	WonValue      map[string]int64  `json:"won_value_minor_by_currency"`
	Fulfillment   FulfillmentReport `json:"fulfillment"`
	Agents        []string          `json:"agents"`
}

// Scoreboard aggregates only owners authorized by groupOwner. The caller supplies
// policy-specific grouping; the store owns financial and fulfillment semantics.
func (s *Store) Scoreboard(at time.Time, groupOwner func(string) (string, bool)) ([]ScoreRow, error) {
	if groupOwner == nil {
		return nil, errors.New("scoreboard requires authorized owner grouping")
	}
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	rows := map[string]*ScoreRow{}
	members := map[string]map[string]bool{}
	byDeal := map[string]string{}
	for _, d := range deals {
		g, allowed := groupOwner(d.Owner)
		if !allowed {
			continue
		}
		byDeal[d.ID] = g
		r := rows[g]
		if r == nil {
			r = &ScoreRow{Group: g, Opportunities: map[string]int{}, OpenValue: map[string]int64{}, WonValue: map[string]int64{}}
			rows[g], members[g] = r, map[string]bool{}
		}
		if d.Owner != "" {
			members[g][d.Owner] = true
		}
		cat := d.Category
		if cat == "" {
			cat = map[string]string{"won": "won", "lost": "lost"}[d.Stage]
			if cat == "" {
				cat = "open"
			}
		}
		r.Opportunities[cat]++
		if cat == "open" {
			r.OpenValue[d.Currency] += d.Amount
		} else if cat == "won" {
			r.WonValue[d.Currency] += d.Amount
		}
	}
	out := []ScoreRow{}
	for g, r := range rows {
		group := g
		rep, e := s.FulfillmentFor(at, func(id string) bool { value, exists := byDeal[id]; return exists && value == group })
		if e != nil {
			return nil, e
		}
		r.Fulfillment = rep
		for a := range members[g] {
			r.Agents = append(r.Agents, a)
		}
		sort.Strings(r.Agents)
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out, nil
}
