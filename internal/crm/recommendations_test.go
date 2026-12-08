package crm

import (
	"strings"
	"testing"
	"time"
)

func TestProductRecommendationsEligibilityAndEvidence(t *testing.T) {
	yes := true
	zero := int64(0)
	now := time.Now().UTC()
	customer := Entity{ID: "customer", Revision: "r1", Metadata: map[string]any{"segment": "enterprise", "seats": 200}}
	products := []Product{{ID: "base", Name: "Base"}, {ID: "next", Name: "Next", Available: &yes, RecommendationRules: []RecommendationRule{{ID: "fit", FromProduct: "base", Intent: "complement", Priority: 80, RequiredAttributes: map[string]string{"segment": "enterprise"}, MinimumAttributes: map[string]float64{"seats": 100}}}}}
	h := CommercialHistory{Customer: customer.ID, Events: []CommercialEvent{{ID: "paid", Input: CommercialEventInput{Product: "base", Kind: "paid", Quantity: 2, OccurredAt: now.Add(-48 * time.Hour).Format(time.RFC3339)}}}}
	evaluate := func() RecommendationsReport { return EvaluateRecommendations(products, customer, h, nil, false, now) }
	r := evaluate()
	if len(r.Recommendations) != 1 || !r.Recommendations[0].ReviewReady || r.Recommendations[0].PurchaseProbability != nil {
		t.Fatal(r)
	}
	products[1].CapacityUnits = &zero
	r = evaluate()
	if r.Recommendations[0].ReviewReady || r.Recommendations[0].Blocks[0] != "capacity_unavailable" {
		t.Fatal(r)
	}
	products[1].CapacityUnits = nil
	products[1].Available = nil
	delete(customer.Metadata, "seats")
	r = evaluate()
	if len(r.Recommendations[0].MissingInputs) != 2 || r.Recommendations[0].ReviewReady {
		t.Fatal(r)
	}
	products[1].Available = &yes
	customer.Metadata["seats"] = "NaN"
	if evaluate().Recommendations[0].MissingInputs[0] != "customer.seats" {
		t.Fatal("nonfinite attribute accepted")
	}
	customer.Metadata["seats"] = 50
	if !strings.Contains(strings.Join(evaluate().Recommendations[0].Blocks, ","), "attribute_below_minimum") {
		t.Fatal("undersized profile accepted")
	}
	h.Events = append(h.Events, CommercialEvent{ID: "refund", Input: CommercialEventInput{Kind: "refunded", RelatedEvent: "paid", Quantity: 2}})
	if len(evaluate().Recommendations) != 0 {
		t.Fatal("fully refunded purchase used")
	}
	h.Events = h.Events[:1]
	h.Events[0].SupersededBy = "correction"
	if len(evaluate().Recommendations) != 0 {
		t.Fatal("obsolete purchase used")
	}
	h.Events[0].SupersededBy = ""
	h.Truncated = true
	if r := evaluate(); !r.HistoryTruncated || len(r.Recommendations) != 0 {
		t.Fatal(r)
	}
}
func TestProductRecommendationsRepeatIntentsAndBlocks(t *testing.T) {
	now := time.Now().UTC()
	yes := true
	for _, intent := range []string{"renewal", "replenishment", "expansion"} {
		products := []Product{{ID: "base", Name: "Base", Available: &yes, RecommendationRules: []RecommendationRule{{ID: "repeat", FromProduct: "base", Intent: intent, MinDays: 10}}}}
		if e := validateProducts(products); e != nil {
			t.Fatal(e)
		}
		customer := Entity{ID: "c"}
		h := CommercialHistory{Events: []CommercialEvent{{ID: "p", Input: CommercialEventInput{Product: "base", Kind: "paid", Quantity: 1, OccurredAt: now.AddDate(0, 0, -20).Format(time.RFC3339)}}}}
		r := EvaluateRecommendations(products, customer, h, nil, false, now)
		if len(r.Recommendations) != 1 || !r.Recommendations[0].ReviewReady {
			t.Fatal(r)
		}
		score := 4
		r = EvaluateRecommendations(products, customer, h, &score, true, now)
		if r.Recommendations[0].ReviewReady || len(r.Recommendations[0].Blocks) != 2 {
			t.Fatal(r)
		}
		h.Events[0].Input.OccurredAt = now.Format(time.RFC3339)
		r = EvaluateRecommendations(products, customer, h, nil, false, now)
		if r.Recommendations[0].Blocks[0] != "too_early" {
			t.Fatal(r)
		}
		products[0].RecommendationRules[0].FromProduct = "missing"
		if validateProducts(products) == nil {
			t.Fatal("missing prerequisite accepted")
		}
	}
}
func TestProductRecommendationsUseScopedCommercialHistory(t *testing.T) {
	s, c, in := commercialFixture(t)
	recordEventFixture(t, s, c, in, "paid")
	yes := true
	c.Products = append(c.Products, Product{ID: "consumable", Name: "Synthetic consumable", Available: &yes, RecommendationRules: []RecommendationRule{{ID: "compatible", FromProduct: "equipment", Intent: "replenishment"}}})
	customer := Entity{ID: in.Customer}
	r, e := s.ProductRecommendations(c, customer, nil, nil, nil, time.Now())
	if e != nil || len(r.Recommendations) != 1 {
		t.Fatal(r, e)
	}
	r, e = s.ProductRecommendations(c, customer, nil, func(Source) bool { return false }, nil, time.Now())
	if e != nil || len(r.Recommendations) != 0 {
		t.Fatal(r, e)
	}
}

func TestNativeProfileFieldsRequireOwnerConfiguration(t *testing.T) {
	c, _ := relationshipFixture(t)
	input := SaveEntityInput{Kind: "person", Name: "Synthetic profile", Metadata: map[string]string{"profile_sites": "2"}}
	if _, e := SaveEntity(c, input); e == nil {
		t.Fatal("unconfigured profile key writable")
	}
	c.ProfileFields = []string{"profile_sites"}
	entity, e := SaveEntity(c, input)
	if e != nil || entity.Metadata["profile_sites"] != "2" {
		t.Fatal(entity, e)
	}
	for _, fields := range [][]string{{"id"}, {"access"}, {"profile_"}, {"profile_sites", "profile_sites"}, {"profile_bad-key"}} {
		if validateProfileFields(fields) == nil {
			t.Fatal(fields)
		}
	}
	if validateProfileFields(c.ProfileFields) != nil {
		t.Fatal("valid profile rejected")
	}
	c.ProfileFields = []string{"id"}
	input.Metadata = map[string]string{"id": "spoofed"}
	if _, e := SaveEntity(c, input); e == nil {
		t.Fatal("identity override accepted")
	}
}
