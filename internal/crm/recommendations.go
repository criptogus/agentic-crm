package crm

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RecommendationRule is an owner-authored suitability rule, not a fitted model.
type RecommendationRule struct {
	ID                 string             `json:"id"`
	FromProduct        string             `json:"from_product"`
	Intent             string             `json:"intent" jsonschema:"complement, renewal, replenishment, upgrade or expansion"`
	MinDays            int                `json:"min_days,omitempty"`
	Priority           int                `json:"priority" jsonschema:"0..100 owner ranking, not a probability"`
	RequiredAttributes map[string]string  `json:"required_attributes,omitempty"`
	MinimumAttributes  map[string]float64 `json:"minimum_attributes,omitempty"`
}
type ProductRecommendation struct {
	ProductID           string   `json:"product_id"`
	RuleID              string   `json:"rule_id"`
	Intent              string   `json:"intent"`
	FitScore            int      `json:"fit_score"`
	ScoreBasis          string   `json:"score_basis"`
	PurchaseProbability *float64 `json:"purchase_probability"`
	ReviewReady         bool     `json:"review_ready"`
	Reasons             []string `json:"reasons"`
	MissingInputs       []string `json:"missing_inputs"`
	Blocks              []string `json:"blocks"`
	EvidenceEventIDs    []string `json:"evidence_event_ids"`
	RecommendedAction   string   `json:"recommended_action"`
}
type RecommendationsReport struct {
	Customer         string                  `json:"customer"`
	CustomerRevision string                  `json:"customer_revision"`
	Recommendations  []ProductRecommendation `json:"recommendations"`
	HistoryTruncated bool                    `json:"history_truncated"`
	Truncated        bool                    `json:"truncated"`
	Note             string                  `json:"note"`
}

func validateRecommendationRules(products []Product) error {
	ids := map[string]bool{}
	for _, p := range products {
		ids[p.ID] = true
	}
	total := 0
	for _, p := range products {
		if p.CapacityUnits != nil && (*p.CapacityUnits < 0 || *p.CapacityUnits > 1000000000) {
			return errors.New("capacity_units must be 0..1000000000")
		}
		if len(p.RecommendationRules) > 20 {
			return errors.New("at most 20 recommendation rules per product")
		}
		seen := map[string]bool{}
		for _, rule := range p.RecommendationRules {
			total++
			if !idPattern.MatchString(rule.ID) || len(rule.ID) > 100 || seen[rule.ID] || !ids[rule.FromProduct] || rule.MinDays < 0 || rule.MinDays > 3650 || rule.Priority < 0 || rule.Priority > 100 {
				return errors.New("invalid recommendation rule identity, product, timing or priority")
			}
			seen[rule.ID] = true
			switch rule.Intent {
			case "complement", "upgrade":
				if rule.FromProduct == p.ID {
					return errors.New("complement/upgrade requires a different product")
				}
			case "renewal", "replenishment", "expansion":
			default:
				return errors.New("invalid recommendation intent")
			}
			if len(rule.RequiredAttributes)+len(rule.MinimumAttributes) > 30 {
				return errors.New("at most 30 customer attribute requirements per rule")
			}
			for key, value := range rule.RequiredAttributes {
				if !idPattern.MatchString(key) || len(key) > 100 || strings.TrimSpace(value) == "" || len(value) > 500 {
					return errors.New("invalid required customer attribute")
				}
			}
			for key, value := range rule.MinimumAttributes {
				if !idPattern.MatchString(key) || len(key) > 100 || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e12 {
					return errors.New("invalid minimum customer attribute")
				}
			}
		}
	}
	if total > 500 {
		return errors.New("at most 500 recommendation rules per catalog")
	}
	return nil
}

// EvaluateRecommendations uses only the caller-filtered history and customer.
// It never fills missing profile fields or infers a provider-confirmed payment.
func EvaluateRecommendations(products []Product, customer Entity, history CommercialHistory, nps *int, openOpportunity bool, now time.Time) RecommendationsReport {
	r := RecommendationsReport{Customer: customer.ID, CustomerRevision: customer.Revision, Recommendations: []ProductRecommendation{}, HistoryTruncated: history.Truncated, Note: "Owner-configured fit rules over visible agent-reported paid facts, not statistical predictions. Missing coverage is unknown. Review readiness is not permission to contact, promise inventory or spend; use existing contact and action policy. Capacity is not reserved. No causal or production calibration claim."}
	if history.Truncated {
		return r
	}
	refunds := map[string]int64{}
	for _, e := range history.Events {
		if e.Input.Kind == "refunded" && e.SupersededBy == "" {
			refunds[e.Input.RelatedEvent] += e.Input.Quantity
		}
	}
	owned := map[string]CommercialEvent{}
	for _, e := range history.Events {
		if e.Input.Kind != "paid" || e.SupersededBy != "" || e.Input.Quantity <= refunds[e.ID] {
			continue
		}
		at := priorTime(e.Input.OccurredAt)
		if at.IsZero() || at.After(now) {
			continue
		}
		previous, ok := owned[e.Input.Product]
		if !ok || at.After(priorTime(previous.Input.OccurredAt)) || at.Equal(priorTime(previous.Input.OccurredAt)) && e.ID < previous.ID {
			owned[e.Input.Product] = e
		}
	}
	for _, p := range products {
		for _, rule := range p.RecommendationRules {
			seed, ok := owned[rule.FromProduct]
			if !ok {
				continue
			}
			row := ProductRecommendation{ProductID: p.ID, RuleID: rule.ID, Intent: rule.Intent, FitScore: rule.Priority, ScoreBasis: "owner_configured_rule_priority", Reasons: []string{"Visible paid fact for " + rule.FromProduct}, MissingInputs: []string{}, Blocks: []string{}, EvidenceEventIDs: []string{seed.ID}, RecommendedAction: "resolve_blocks"}
			if p.Available == nil {
				row.MissingInputs = append(row.MissingInputs, "product_availability")
			} else if !*p.Available {
				row.Blocks = append(row.Blocks, "product_unavailable")
			}
			if p.CapacityUnits != nil && *p.CapacityUnits == 0 {
				row.Blocks = append(row.Blocks, "capacity_unavailable")
			}
			if now.Sub(priorTime(seed.Input.OccurredAt)) < time.Duration(rule.MinDays)*24*time.Hour {
				row.Blocks = append(row.Blocks, "too_early")
			}
			if _, already := owned[p.ID]; already && (rule.Intent == "complement" || rule.Intent == "upgrade") {
				row.Blocks = append(row.Blocks, "already_purchased")
			}
			for key, want := range rule.RequiredAttributes {
				value, exists := customer.Metadata[key]
				text, valid := value.(string)
				if !exists || !valid || strings.TrimSpace(text) == "" {
					row.MissingInputs = append(row.MissingInputs, "customer."+key)
				} else if text != want {
					row.Blocks = append(row.Blocks, "attribute_mismatch:"+key)
				} else {
					row.Reasons = append(row.Reasons, "Customer attribute matches: "+key)
				}
			}
			for key, min := range rule.MinimumAttributes {
				value, exists := customer.Metadata[key]
				number, valid := attributeNumber(value)
				if !exists || !valid {
					row.MissingInputs = append(row.MissingInputs, "customer."+key)
				} else if number < min {
					row.Blocks = append(row.Blocks, "attribute_below_minimum:"+key)
				} else {
					row.Reasons = append(row.Reasons, "Customer minimum met: "+key)
				}
			}
			if nps != nil && *nps <= 6 {
				row.Blocks = append(row.Blocks, "detractor")
			}
			if openOpportunity {
				row.Blocks = append(row.Blocks, "open_opportunity")
			}
			sort.Strings(row.MissingInputs)
			sort.Strings(row.Blocks)
			sort.Strings(row.Reasons)
			row.ReviewReady = len(row.MissingInputs) == 0 && len(row.Blocks) == 0
			if row.ReviewReady {
				row.RecommendedAction = "review_fit_and_contact_policy"
			}
			r.Recommendations = append(r.Recommendations, row)
		}
	}
	sort.Slice(r.Recommendations, func(i, j int) bool {
		a, b := r.Recommendations[i], r.Recommendations[j]
		if a.ReviewReady != b.ReviewReady {
			return a.ReviewReady
		}
		if a.FitScore != b.FitScore {
			return a.FitScore > b.FitScore
		}
		return a.ProductID+"/"+a.RuleID < b.ProductID+"/"+b.RuleID
	})
	if len(r.Recommendations) > 100 {
		r.Truncated = true
		r.Recommendations = r.Recommendations[:100]
	}
	return r
}
func attributeNumber(v any) (float64, bool) {
	var raw string
	switch n := v.(type) {
	case string:
		raw = n
	case float64:
		raw = strconv.FormatFloat(n, 'g', -1, 64)
	case int:
		raw = strconv.Itoa(n)
	case int64:
		raw = strconv.FormatInt(n, 10)
	default:
		return 0, false
	}
	n, e := strconv.ParseFloat(raw, 64)
	return n, e == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func (s *Store) ProductRecommendations(c Config, customer Entity, allow func(string) bool, sourceAllowed func(Source) bool, entityAllowed func(string) bool, now time.Time) (RecommendationsReport, error) {
	h, e := s.CommercialHistory(customer.ID, allow, sourceAllowed, entityAllowed)
	if e != nil {
		return RecommendationsReport{}, e
	}
	sourceIDAllowed := func(id string) bool {
		src, e := s.Source(id)
		return e == nil && (sourceAllowed == nil || sourceAllowed(src))
	}
	scores, e := s.latestNPS(allow, entityAllowed, sourceIDAllowed)
	if e != nil {
		return RecommendationsReport{}, e
	}
	var nps *int
	if score, ok := scores[customer.ID]; ok {
		nps = &score
	}
	deals, e := s.Deals()
	if e != nil {
		return RecommendationsReport{}, e
	}
	open := false
	for _, d := range deals {
		if d.EntityID != customer.ID || categoryOf(d) != "open" || allow != nil && !allow(d.ID) {
			continue
		}
		visible := true
		for _, id := range d.ContactIDs {
			if entityAllowed != nil && !entityAllowed(id) {
				visible = false
			}
		}
		if visible {
			open = true
		}
	}
	return EvaluateRecommendations(c.Products, customer, h, nps, open, now), nil
}

// Profile keys cannot override identities, access labels or built-in metadata.
func validateProfileFields(fields []string) error {
	if len(fields) > 30 {
		return errors.New("at most 30 profile_fields")
	}
	seen := map[string]bool{}
	for _, key := range fields {
		if !idPattern.MatchString(key) || !strings.HasPrefix(key, "profile_") || len(key) <= len("profile_") || seen[key] {
			return errors.New("profile_fields must be unique profile_-prefixed identifiers")
		}
		seen[key] = true
	}
	return nil
}
func (c Config) profileFieldAllowed(key string) bool {
	if !strings.HasPrefix(key, "profile_") || !idPattern.MatchString(key) {
		return false
	}
	for _, field := range c.ProfileFields {
		if field == key {
			return true
		}
	}
	return false
}
