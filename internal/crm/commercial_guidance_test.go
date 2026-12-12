package crm

import "testing"

func TestCommercialGuidanceBoundaries(t *testing.T) {
	ch := "message"
	b := RelationshipReport{EntityID: "customer", PreferredChannel: &ch, ByChannel: map[string]int{"email": 90}, Conflicts: []string{"channel_preference"}}
	r := RecommendationsReport{Customer: "customer", Recommendations: []ProductRecommendation{{ReviewReady: true, ProductID: "service"}}}
	if v := NextCommercialAction(r, b); v.Action != "review_offer" || *v.Channel != ch || v.ContactAuthorized {
		t.Fatal(v)
	}
	b.PreferredChannel = nil
	if v := NextCommercialAction(r, b); v.Action != "wait" || v.Recommendation != nil {
		t.Fatal(v)
	}
	b.Conflicts = nil
	for _, block := range []string{"detractor", "open_opportunity"} {
		r.Recommendations = []ProductRecommendation{{Blocks: []string{block}}}
		if v := NextCommercialAction(r, b); v.Action == "review_offer" || v.Recommendation != nil || v.Reason != block {
			t.Fatal(v)
		}
	}
	b.Truncated = true
	if v := NextCommercialAction(r, b); v.Action != "wait" {
		t.Fatal(v)
	}
}
func TestIncrementalCost(t *testing.T) {
	a, b := 3, 5
	prior := EconomicsSnapshot{Input: EconomicsInput{PeriodStart: "2026-01-01", PeriodEnd: "2026-01-08", Currency: "USD", AcquiredCustomers: &a}, AllocatedCosts: 1000}
	current := EconomicsSnapshot{Input: EconomicsInput{PeriodStart: "2026-01-08", PeriodEnd: "2026-01-15", Currency: "USD", AcquiredCustomers: &b}, AllocatedCosts: 1500}
	v, e := Contribution(current, &prior)
	if e != nil || v.MarginalCAC == nil || *v.MarginalCAC != 250 || v.Net != nil || v.PaybackMonths != nil {
		t.Fatal(v, e)
	}
	prior.Input.Currency = "EUR"
	if _, e = Contribution(current, &prior); e == nil {
		t.Fatal("mixed currencies")
	}
}
