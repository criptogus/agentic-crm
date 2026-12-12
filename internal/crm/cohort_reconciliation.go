package crm

import (
	"fmt"
	"sort"
	"time"
)

// CohortControl is exported independently of the LTV cells, in the currency
// and acquisition window of its CAC close. It excludes acquisition costs.
type CohortControl struct {
	PopulationRef string `json:"population_ref"`
	LedgerRef     string `json:"ledger_ref"`
	HorizonDays   int    `json:"horizon_days"`
	Total         *int64 `json:"contribution_minor"`
}

type CohortBridge struct {
	CACID        string   `json:"evidence_id"`
	LTVID        string   `json:"evaluation_evidence_id"`
	Status       string   `json:"status"`
	Differences  []string `json:"differences"`
	Currency     string   `json:"currency"`
	Start        string   `json:"period_start"`
	End          string   `json:"period_end"`
	Horizon      int      `json:"horizon_days"`
	Acquired     int      `json:"acquired_customers"`
	Observed     int      `json:"history_customers"`
	Censored     int      `json:"immature_customers"`
	Allocated    int64    `json:"allocated_cost_minor"`
	Contribution *int64   `json:"observed_contribution_minor"`
	Control      *int64   `json:"ledger_contribution_minor"`
	CAC          *float64 `json:"cac_minor"`
	LTV          *float64 `json:"horizon_ltv_minor"`
	Net          *float64 `json:"net_per_customer_minor"`
	Basis        string   `json:"basis"`
}

func (s *Store) ReconcileCohort(cacID, ltvID string, now time.Time) (CohortBridge, error) {
	close, err := s.economicsEvidence(cacID)
	if err != nil {
		return CohortBridge{}, err
	}
	history, err := s.economicsEvidence(ltvID)
	if err != nil {
		return CohortBridge{}, err
	}
	if close.Input.CAC == nil || history.Input.LTV == nil {
		return CohortBridge{}, fmt.Errorf("%w: CAC close and LTV history required", ErrEconomicsInput)
	}
	costs, err := validateCACClose(*close.Input.CAC, close.Input.SourceRef, now)
	if err != nil {
		return CohortBridge{}, fmt.Errorf("%w: %v", ErrEconomicsInput, err)
	}
	if err = validateLTVHistory(*history.Input.LTV, now); err != nil {
		return CohortBridge{}, fmt.Errorf("%w: %v", ErrEconomicsInput, err)
	}
	r := matchCohort(*close.Input.CAC, *history.Input.LTV, costs.AllocatedCosts)
	r.CACID, r.LTVID = cacID, ltvID
	return r, nil
}

// Both inputs must have passed their original import checks. The maximum
// contribution magnitude is 1e12 per customer across at most 1e6 customers.
func matchCohort(c CACClose, h LTVHistory, allocated int64) CohortBridge {
	r := CohortBridge{Status: "withheld", Differences: []string{}, Currency: c.Currency, Start: c.PeriodStart, End: c.PeriodEnd, Horizon: h.HorizonDays, Acquired: *c.CensusTotal, Allocated: allocated, Basis: "Fixed-horizon contribution before acquisition costs. Imported controls and daily counts do not prove individual identity, provider authenticity or causal impact."}
	gap := func(code string) { r.Differences = append(r.Differences, code) }
	if c.Currency != h.Currency {
		gap("currency_mismatch")
	}
	if h.ObservedThrough < c.PeriodEnd {
		gap("incomplete_period")
	}
	if c.Cohort == nil {
		gap("missing_cohort_control")
	} else {
		if c.Cohort.PopulationRef != h.PopulationRef {
			gap("population_mismatch")
		}
		if c.Cohort.HorizonDays != h.HorizonDays {
			gap("horizon_mismatch")
		}
		r.Control = c.Cohort.Total
	}
	if r.Acquired == 0 {
		gap("empty_cohort")
	}
	counts := map[string]int{}
	var sum int64
	for _, cell := range h.Cells {
		if cell.AcquiredOn < c.PeriodStart || cell.AcquiredOn >= c.PeriodEnd {
			continue
		}
		n := *cell.Customers
		counts[cell.AcquiredOn] += n
		r.Observed += n
		if cell.Contribution == nil {
			r.Censored += n
			continue
		}
		sum += int64(n) * (*cell.Contribution)
	}
	for _, day := range c.Census {
		if counts[day.Day] != *day.Customers {
			gap("daily_census_mismatch:" + day.Day)
		}
	}
	if r.Censored > 0 {
		gap("immature_outcomes")
	}
	if len(r.Differences) == 0 {
		r.Contribution = &sum
		if sum != *r.Control {
			gap("contribution_mismatch")
		} else {
			r.Status = "reconciled"
			n := float64(r.Acquired)
			cac, ltv := float64(allocated)/n, float64(sum)/n
			net := ltv - cac
			// Preserve small differences between large, nearly equal totals.
			// Subtraction in int64 is safe when both totals are nonnegative.
			if sum >= 0 {
				net = float64(sum-allocated) / n
			}
			r.CAC, r.LTV, r.Net = &cac, &ltv, &net
		}
	}
	sort.Strings(r.Differences)
	return r
}
