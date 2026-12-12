package crm

import (
	"slices"
	"testing"
)

func TestCohortReconciliation(t *testing.T) {
	c := *cacEvidenceFixture().CAC
	c.Cohort = &CohortControl{PopulationRef: "buyers", LedgerRef: "returns", HorizonDays: 30, Total: economicsAmount(-100)}
	h := LTVHistory{Currency: c.Currency, PopulationRef: "buyers", HorizonDays: 30, ObservedThrough: "2026-05-01", Cells: []LTVCell{
		{AcquiredOn: c.PeriodStart, Contribution: economicsAmount(-50), Customers: intRef(2)},
		{AcquiredOn: c.PeriodEnd, Contribution: economicsAmount(900), Customers: intRef(3)},
	}}
	got := matchCohort(c, h, 2000)
	if got.Status != "reconciled" || *got.LTV != -50 || *got.CAC != 1000 || *got.Net != -1050 || got.Observed != 2 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		gap    string
		change func(*CACClose, *LTVHistory)
	}{
		{"missing_cohort_control", func(a *CACClose, b *LTVHistory) { a.Cohort = nil }},
		{"currency_mismatch", func(a *CACClose, b *LTVHistory) { b.Currency = "BRL" }},
		{"population_mismatch", func(a *CACClose, b *LTVHistory) { b.PopulationRef = "different" }},
		{"horizon_mismatch", func(a *CACClose, b *LTVHistory) { b.HorizonDays++ }},
		{"incomplete_period", func(a *CACClose, b *LTVHistory) { b.ObservedThrough = a.PeriodStart }},
		{"immature_outcomes", func(a *CACClose, b *LTVHistory) { b.Cells[0].Contribution = nil }},
		{"daily_census_mismatch:2026-01-01", func(a *CACClose, b *LTVHistory) { b.Cells[0].AcquiredOn = "2026-01-02" }},
		{"contribution_mismatch", func(a *CACClose, b *LTVHistory) { b.Cells[0].Contribution = economicsAmount(0) }},
	} {
		a, b := c, h
		b.Cells = slices.Clone(h.Cells)
		tc.change(&a, &b)
		r := matchCohort(a, b, 2000)
		if !slices.Contains(r.Differences, tc.gap) || r.Status != "withheld" || r.Net != nil || r.LTV != nil || r.CAC != nil {
			t.Fatal(tc.gap, r)
		}
	}
}
