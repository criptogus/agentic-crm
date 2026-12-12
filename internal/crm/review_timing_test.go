package crm

import (
	"testing"
	"time"
)

func TestReviewTimingPriority(t *testing.T) {
	now := time.Date(2026, 12, 12, 21, 30, 0, 0, time.FixedZone("local", -3*3600))
	items := []Commitment{{ID: "done", State: "fulfilled", Due: "2026-12-10"}}
	for _, tc := range []struct{ id, due, state, on string }{
		{"later", "2027-01-01", "await_commitment", "2027-01-01"},
		{"soon", "2026-12-15", "await_commitment", "2026-12-15"},
		{"unknown", "", "confirm_commitment_date", "2026-12-13"},
		{"today", "2026-12-13", "commitment_due_today", "2026-12-13"},
		{"late", "2026-12-10", "commitment_overdue", "2026-12-13"},
	} {
		items = append(items, Commitment{ID: tc.id, State: "open", Due: tc.due, Version: 3})
		got := reviewTiming(items, now)
		if got.State != tc.state || got.ReviewOn != tc.on || got.CommitmentID != tc.id || got.Version != 3 {
			t.Fatal(got)
		}
		g := withTiming(CommercialGuidance{Action: "review_offer", Recommendation: &ProductRecommendation{}}, got)
		if g.Recommendation != nil || g.ContactAuthorized || g.Action == "review_offer" {
			t.Fatal(g)
		}
	}
}
