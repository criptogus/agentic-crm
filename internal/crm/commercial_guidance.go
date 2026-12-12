package crm

import (
	"errors"
	"sort"
	"time"
)

// CommercialGuidance is read-only. It never grants contact or spend authority.
type CommercialGuidance struct {
	Timing            *ReviewTiming          `json:"timing,omitempty"`
	ChannelResolution ChannelResolution      `json:"channel_resolution"`
	Customer          string                 `json:"customer"`
	Action            string                 `json:"action"`
	Reason            string                 `json:"reason"`
	Channel           *string                `json:"declared_channel"`
	LastInteraction   string                 `json:"last_visible_interaction,omitempty"`
	ChannelCounts     map[string]int         `json:"channel_counts"`
	Recommendation    *ProductRecommendation `json:"recommendation,omitempty"`
	ContactAuthorized bool                   `json:"contact_authorized"`
}

func NextCommercialAction(r RecommendationsReport, b RelationshipReport) CommercialGuidance {
	g := CommercialGuidance{Customer: r.Customer, Action: "wait", Reason: "insufficient_evidence", Channel: b.PreferredChannel, ChannelResolution: b.ChannelResolution, ChannelCounts: b.ByChannel}
	if len(b.Evidence) > 0 {
		g.LastInteraction = b.Evidence[0].OccurredAt
	}
	if r.Customer == "" || r.Customer != b.EntityID || r.HistoryTruncated || r.Truncated || b.Truncated {
		return CommercialGuidance{Customer: r.Customer, Action: "wait", Reason: "incomplete_context", ChannelResolution: ChannelResolution{State: "incomplete"}}
	}
	for _, kind := range b.Conflicts {
		if kind == "channel_preference" && b.PreferredChannel == nil {
			g.Reason = "resolve_channel_conflict"
			return g
		}
	}
	for _, item := range r.Recommendations {
		for _, block := range item.Blocks {
			switch block {
			case "detractor":
				g.Action = "review_service_issue"
				g.Reason = block
				return g
			case "open_opportunity":
				g.Action = "coordinate_with_owner"
				g.Reason = block
				return g
			}
		}
	}
	for _, item := range r.Recommendations {
		if item.ReviewReady && len(item.Blocks) == 0 && len(item.MissingInputs) == 0 {
			g.Recommendation = &item
			g.Action = "review_offer"
			g.Reason = "check_contact_policy"
			if g.Channel == nil {
				g.Reason = "confirm_channel_and_contact_policy"
			}
			return g
		}
		if len(item.Blocks) > 0 {
			g.Reason = item.Blocks[0]
		} else if len(item.MissingInputs) > 0 {
			g.Reason = "missing_fit_inputs"
		}
	}
	return g
}

// BuyingLinks joins visible opportunities to declared, revision-bound claims.
type CommitteeClaim struct {
	Kind           string `json:"kind"`
	Value          string `json:"value"`
	ObservationID  string `json:"observation_id"`
	OpportunityID  string `json:"opportunity_id"`
	SourceID       string `json:"source_id"`
	SourceRevision string `json:"source_revision"`
	ExpiresAt      string `json:"expires_at"`
}

func (s *Store) BuyingLinks(id string, allow func(string) bool, entities map[string]Entity, visible func(Source) bool, now time.Time) (map[string]any, error) {
	deals, err := s.Deals()
	if err != nil {
		return nil, err
	}
	links := map[string]map[string]bool{}
	for _, d := range deals {
		if d.EntityID != id || allow != nil && !allow(d.ID) {
			continue
		}
		complete := true
		for _, contact := range d.ContactIDs {
			if _, ok := entities[contact]; !ok {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		for _, contact := range d.ContactIDs {
			if links[contact] == nil {
				links[contact] = map[string]bool{}
			}
			links[contact][d.ID] = true
		}
	}
	ids := []string{}
	for key := range links {
		ids = append(ids, key)
	}
	sort.Strings(ids)
	rows := []map[string]any{}
	for _, key := range ids[:min(100, len(ids))] {
		person := entities[key]
		claims, err := s.relationshipObservations(key, now.AddDate(0, 0, -730), now, visible, id)
		if err != nil {
			return nil, err
		}
		current := []CommitteeClaim{}
		intro := "unknown"
		for _, claim := range claims {
			in := claim.Input
			if claim.EffectiveStatus != "active" || person.Kind != "person" || entities[id].Kind != "organization" || in.SubjectID != key || in.SubjectRevision != person.Revision || len(in.Evidence) != 1 {
				continue
			}
			ev := in.Evidence[0]
			src, err := s.Source(ev.ID)
			if err != nil {
				return nil, err
			}
			if !links[key][src.OpportunityID] {
				continue
			}
			if in.Kind == "introduction_offer" {
				if intro == "unknown" {
					intro = in.Value
				} else if intro != in.Value {
					intro = "conflict"
				}
			}
			current = append(current, CommitteeClaim{in.Kind, in.Value, claim.ID, src.OpportunityID, ev.ID, ev.Revision, in.ExpiresAt})
		}
		if len(current) > 20 {
			current = nil
			intro = "incomplete"
		}
		rows = append(rows, map[string]any{"contact_id": key, "opportunities": len(links[key]), "claims": current, "introduction": intro, "claims_truncated": current == nil})
	}
	return map[string]any{"customer": id, "contacts": rows, "truncated": len(ids) > 100, "contact_authorized": false, "basis": "Opportunity links and host-reported declarations for the current person revision. Recheck roles, introductions and authority separately."}, nil
}

type ContributionScenario struct {
	Currency      string   `json:"currency"`
	Snapshot      string   `json:"snapshot_id"`
	PaybackMonths *int     `json:"payback_months"`
	Net           *float64 `json:"net_contribution_per_customer_minor"`
	MarginalCAC   *float64 `json:"incremental_cac_minor"`
	Status        string   `json:"status"`
	Basis         string   `json:"basis"`
}

func Contribution(s EconomicsSnapshot, prior *EconomicsSnapshot) (ContributionScenario, error) {
	r := ContributionScenario{Currency: s.Input.Currency, Snapshot: s.ID, Status: "missing_census_or_assumptions", Basis: "Discounted contribution scenario. Incremental CAC compares adjacent equal periods with higher spend and acquisitions. No causal attribution."}
	if prior != nil {
		a, _ := time.Parse("2006-01-02", prior.Input.PeriodStart)
		b, _ := time.Parse("2006-01-02", s.Input.PeriodStart)
		c, _ := time.Parse("2006-01-02", s.Input.PeriodEnd)
		if prior.Input.Currency != s.Input.Currency || prior.Input.PeriodEnd != s.Input.PeriodStart || b.Sub(a) != c.Sub(b) || prior.Input.AcquiredCustomers == nil || s.Input.AcquiredCustomers == nil {
			return r, errors.New("comparison requires adjacent equal-length periods, same currency and complete census")
		}
		if n := *s.Input.AcquiredCustomers - *prior.Input.AcquiredCustomers; n > 0 && s.AllocatedCosts > prior.AllocatedCosts {
			v := float64(s.AllocatedCosts-prior.AllocatedCosts) / float64(n)
			r.MarginalCAC = &v
		}
	}
	m := s.Input.LTV
	if m == nil || s.CAC.Value == nil || s.LTV.Value == nil {
		return r, nil
	}
	if m.RevenuePerPeriod == nil || m.MarginBPS == nil || m.RetentionBPS == nil || m.DiscountBPS == nil {
		return r, errors.New("incomplete assumptions")
	}
	net := *s.LTV.Value - *s.CAC.Value
	r.Net = &net
	r.Status = "outside_horizon"
	remaining := *s.CAC.Value
	if remaining == 0 {
		z := 0
		r.PaybackMonths = &z
		r.Status = "no_acquisition_cost"
		return r, nil
	}
	amount := float64(*m.RevenuePerPeriod) * float64(*m.MarginBPS) / 10000
	for i := 1; i <= m.HorizonPeriods; i++ {
		remaining -= amount
		if remaining <= 0 {
			months := i * m.PeriodMonths
			r.PaybackMonths = &months
			r.Status = "scenario_payback"
			break
		}
		amount *= float64(*m.RetentionBPS) / float64(10000+*m.DiscountBPS)
	}
	return r, nil
}
