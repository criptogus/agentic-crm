package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var ErrEconomicsInput = errors.New("invalid economics input")

// EconomicsInput is a period-close declaration, never a claim that imported
// costs or the acquisition census have been independently audited by the CRM.
// Cost categories must be explicit even when their recorded expense is zero.
type EconomicsInput struct {
	PeriodStart       string            `json:"period_start" jsonschema:"Inclusive UTC date YYYY-MM-DD"`
	PeriodEnd         string            `json:"period_end" jsonschema:"Exclusive UTC date, no later than today; maximum 730 days"`
	Currency          string            `json:"currency" jsonschema:"One reporting currency for every amount; no automatic FX"`
	Costs             []AcquisitionCost `json:"costs" jsonschema:"1..500 unique ledger items; cover advertising, payroll, commissions, agencies, tools, events and other, including explicit zero rows"`
	CoverageComplete  bool              `json:"coverage_complete" jsonschema:"Caller attests all period sales/marketing costs are included exactly once and allocated to acquisition"`
	AcquiredCustomers *int              `json:"acquired_customers" jsonschema:"Deduplicated first-ever customers acquired within this period, excluding renewals and reactivations; 0 means no acquisitions"`
	CensusRef         string            `json:"census_ref" jsonschema:"Opaque reconciliation reference for the acquisition census; no personal data"`
	ReconciliationRef string            `json:"reconciliation_ref" jsonschema:"Opaque accounting close reference covering expense completeness, allocations and any explicit FX conversion"`
	LTV               *LTVAssumptions   `json:"ltv,omitempty"`
	Supersedes        string            `json:"supersedes,omitempty" jsonschema:"Previous snapshot ID being corrected; old snapshots remain immutable"`
}

type AcquisitionCost struct {
	ID             string `json:"id"`
	Category       string `json:"category"`
	Amount         *int64 `json:"amount_minor"`
	AcquisitionBPS *int   `json:"acquisition_bps" jsonschema:"Required acquisition allocation, 0..10000; remainder is excluded"`
	EvidenceRef    string `json:"evidence_ref" jsonschema:"Opaque ledger evidence reference, not source text or a credential"`
}

type LTVAssumptions struct {
	RevenuePerPeriod *int64 `json:"revenue_per_customer_period_minor"`
	MarginBPS        *int   `json:"contribution_margin_bps" jsonschema:"0..10000 after delivery/service costs; excludes acquisition cost"`
	RetentionBPS     *int   `json:"retention_bps" jsonschema:"0..10000 per period; constant survival/repeat-business assumption, not inferred"`
	DiscountBPS      *int   `json:"discount_bps" jsonschema:"0..10000 per period"`
	PeriodMonths     int    `json:"period_months" jsonschema:"1..12; every rate and revenue input uses this same period"`
	HorizonPeriods   int    `json:"horizon_periods" jsonschema:"1..120, total horizon no more than 120 months"`
	EvidenceRef      string `json:"evidence_ref" jsonschema:"Opaque reference documenting assumptions for the same acquisition population"`
}

type EconomicsSnapshot struct {
	ID             string          `json:"id"`
	CreatedAt      string          `json:"created_at"`
	CreatedBy      string          `json:"created_by"`
	Input          EconomicsInput  `json:"input"`
	AllocatedCosts int64           `json:"allocated_acquisition_cost_minor"`
	CAC            AnalyticsMetric `json:"cac"`
	LTV            AnalyticsMetric `json:"ltv"`
	LTVToCAC       *float64        `json:"ltv_to_cac"`
	Basis          string          `json:"basis"`
}

func economicRef(v string) bool {
	return len(v) > 0 && len(v) <= 200 && strings.TrimSpace(v) == v && !strings.ContainsAny(v, "\r\n\t")
}

func calculateEconomics(in EconomicsInput, now time.Time) (EconomicsSnapshot, error) {
	r := EconomicsSnapshot{Input: in, Basis: "Declared complete period acquisition costs and census; no independent completeness verification, no ad_spend auto-addition and no aggregation across snapshots. LTV is a finite-horizon constant-retention contribution scenario, not a calibrated prediction. No automatic spending or contact authorization."}
	start, e1 := time.Parse("2006-01-02", in.PeriodStart)
	end, e2 := time.Parse("2006-01-02", in.PeriodEnd)
	today := now.UTC().Truncate(24 * time.Hour)
	if e1 != nil || e2 != nil || !start.Before(end) || end.After(today) || end.Sub(start) > 730*24*time.Hour {
		return r, errors.New("closed UTC period required: start < end <= today, max 730 days")
	}
	if len(in.Currency) != 3 || strings.Trim(in.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return r, errors.New("currency must be three uppercase letters")
	}
	if !in.CoverageComplete || !economicRef(in.CensusRef) || !economicRef(in.ReconciliationRef) || in.AcquiredCustomers == nil || *in.AcquiredCustomers < 0 || *in.AcquiredCustomers > 1000000000 {
		return r, errors.New("complete coverage attestation, census/reconciliation references and acquired_customers 0..1000000000 required")
	}
	if len(in.Costs) == 0 || len(in.Costs) > 500 {
		return r, errors.New("costs must contain 1..500 rows")
	}
	categories := map[string]bool{"advertising": false, "payroll": false, "commissions": false, "agencies": false, "tools": false, "events": false, "other": false}
	seen := map[string]bool{}
	var arithmetic revenueArithmetic
	for _, cost := range in.Costs {
		if _, ok := categories[cost.Category]; !ok {
			return r, fmt.Errorf("unsupported acquisition cost category %q", cost.Category)
		}
		if !economicRef(cost.ID) || seen[cost.ID] || !economicRef(cost.EvidenceRef) || cost.Amount == nil || *cost.Amount < 0 || cost.AcquisitionBPS == nil || *cost.AcquisitionBPS < 0 || *cost.AcquisitionBPS > 10000 {
			return r, errors.New("unique cost IDs, evidence, nonnegative amounts and explicit allocation 0..10000 required")
		}
		seen[cost.ID] = true
		categories[cost.Category] = true
		// Exact quotient and remainder avoid multiplication overflow; each ledger
		// allocation is rounded down to a minor unit before summing.
		bps := int64(*cost.AcquisitionBPS)
		allocated := (*cost.Amount/10000)*bps + (*cost.Amount%10000)*bps/10000
		r.AllocatedCosts = arithmetic.add(r.AllocatedCosts, allocated)
	}
	for category, present := range categories {
		if !present {
			return r, fmt.Errorf("explicit cost category %s required, including zero if none", category)
		}
	}
	if arithmetic.err != nil {
		return r, arithmetic.err
	}
	r.CAC = analyticsRatio(r.AllocatedCosts, *in.AcquiredCustomers, "minor_currency_per_customer", "sum of acquisition-allocated period sales/marketing costs / declared first-ever acquired customer census; per-row allocation rounded down to minor units")
	if r.CAC.Value != nil {
		r.CAC.Status = "declared_complete"
	}
	r.LTV = AnalyticsMetric{Unit: "minor_currency_per_customer", Status: "unavailable_assumptions", Basis: "sum for t=0..horizon-1 of revenue * contribution_margin * retention^t / (1+discount)^t; first period at t=0, no terminal value"}
	if m := in.LTV; m != nil {
		if m.RevenuePerPeriod == nil || m.MarginBPS == nil || m.RetentionBPS == nil || m.DiscountBPS == nil || *m.RevenuePerPeriod < 0 || *m.MarginBPS < 0 || *m.MarginBPS > 10000 || *m.RetentionBPS < 0 || *m.RetentionBPS > 10000 || *m.DiscountBPS < 0 || *m.DiscountBPS > 10000 || m.PeriodMonths < 1 || m.PeriodMonths > 12 || m.HorizonPeriods < 1 || m.HorizonPeriods > 120 || m.PeriodMonths*m.HorizonPeriods > 120 || !economicRef(m.EvidenceRef) {
			return r, errors.New("invalid LTV assumptions: nonnegative revenue, rates 0..10000, period 1..12 months, horizon 1..120 periods and <=120 months, evidence required")
		}
		contribution := float64(*m.RevenuePerPeriod) * float64(*m.MarginBPS) / 10000
		factor := float64(*m.RetentionBPS) / float64(10000+*m.DiscountBPS)
		value := 0.0
		for i := 0; i < m.HorizonPeriods; i++ {
			value += contribution
			contribution *= factor
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || value >= float64(math.MaxInt64) {
			return r, errors.New("LTV scenario overflow")
		}
		r.LTV.Value = &value
		r.LTV.Status = "assumption_scenario"
		if r.CAC.Value != nil && *r.CAC.Value > 0 {
			ratio := value / *r.CAC.Value
			r.LTVToCAC = &ratio
		}
	}
	return r, nil
}

func recordEconomics(tx *sql.Tx, actor string, in EconomicsInput, now time.Time) (EconomicsSnapshot, error) {
	r, e := calculateEconomics(in, now)
	if e != nil {
		return r, fmt.Errorf("%w: %v", ErrEconomicsInput, e)
	}
	if in.Supersedes != "" {
		var raw []byte
		if e = tx.QueryRow("SELECT payload FROM economics_snapshots WHERE id=?", in.Supersedes).Scan(&raw); e != nil {
			return r, e
		}
		var prior EconomicsSnapshot
		if e = json.Unmarshal(raw, &prior); e != nil {
			return r, e
		}
		if prior.Input.Currency != in.Currency || prior.Input.PeriodStart != in.PeriodStart || prior.Input.PeriodEnd != in.PeriodEnd {
			return r, fmt.Errorf("%w: correction must preserve currency and period", ErrEconomicsInput)
		}
	}
	raw, e := json.Marshal(in)
	if e != nil {
		return r, e
	}
	r.ID = "economics:" + digest(string(raw))
	r.CreatedAt = now.UTC().Format(time.RFC3339Nano)
	r.CreatedBy = actor
	var previous []byte
	e = tx.QueryRow("SELECT payload FROM economics_snapshots WHERE id=?", r.ID).Scan(&previous)
	if e == nil {
		e = json.Unmarshal(previous, &r)
		return r, e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return r, e
	}
	raw, e = json.Marshal(r)
	if e != nil {
		return r, e
	}
	_, e = tx.Exec("INSERT INTO economics_snapshots(id,payload) VALUES(?,?)", r.ID, raw)
	return r, e
}

func (s *Store) EconomicsSnapshot(id string) (EconomicsSnapshot, error) {
	var r EconomicsSnapshot
	var raw []byte
	e := s.DB.QueryRow("SELECT payload FROM economics_snapshots WHERE id=?", id).Scan(&raw)
	if e != nil {
		return r, e
	}
	e = json.Unmarshal(raw, &r)
	return r, e
}
