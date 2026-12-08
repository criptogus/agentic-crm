package crm

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// LTVMonitor evaluates an unchanged, evidence-addressed model on later cohorts.
// It never fits on monitoring outcomes or asserts that predictions were served.
type LTVMonitor struct {
	ModelID                   string   `json:"model_id"`
	EvidenceID                string   `json:"evidence_id"`
	EvaluationEvidenceID      string   `json:"evaluation_evidence_id"`
	Status                    string   `json:"status"`
	BaselineStatus            string   `json:"baseline_status"`
	EvaluationMode            string   `json:"evaluation_mode"`
	Currency                  string   `json:"currency"`
	HorizonDays               int      `json:"horizon_days"`
	ObservedThrough           string   `json:"observed_through"`
	ModelAgeDays              int      `json:"model_age_days"`
	ObservationAgeDays        int      `json:"observation_age_days"`
	EligibleCustomers         int      `json:"eligible_customers"`
	EvaluatedCustomers        int      `json:"evaluated_customers"`
	CensoredCustomers         int      `json:"censored_customers"`
	OverlapExcludedCustomers  int      `json:"overlap_excluded_customers"`
	OutsideSupportCustomers   int      `json:"outside_support_customers"`
	PostRegistrationCustomers int      `json:"post_registration_customers"`
	MAE                       *float64 `json:"mae_minor"`
	BaselineMAE               *float64 `json:"baseline_mae_minor"`
	Coverage                  *float64 `json:"coverage"`
	CoverageLower95           *float64 `json:"coverage_lower_95"`
	RelativeBias              *float64 `json:"relative_bias"`
	Alerts                    []string `json:"alerts"`
	Note                      string   `json:"note"`
}

func (s *Store) MonitorLTV(baselineID, evaluationID string, now time.Time) (LTVMonitor, error) {
	r := LTVMonitor{EvidenceID: baselineID, EvaluationEvidenceID: evaluationID, Status: "insufficient_data", EvaluationMode: "retrospective", Alerts: []string{}, Note: "Frozen model evaluation on cohorts after the baseline observation cutoff. No evaluation-label refit. Retrospective imports are not production prediction receipts. Coverage bounds are descriptive under customer independence; drift, correlated outcomes and repeated monitoring limit interpretation. No automatic retraining or activation."}
	if baselineID == evaluationID || evaluationID == "" {
		return r, fmt.Errorf("%w: distinct baseline and evaluation evidence required", ErrEconomicsInput)
	}
	base, err := s.economicsEvidence(baselineID)
	if err != nil {
		return r, err
	}
	eval, err := s.economicsEvidence(evaluationID)
	if err != nil {
		return r, err
	}
	if base.Input.LTV == nil || eval.Input.LTV == nil {
		return r, fmt.Errorf("%w: both imports must contain LTV history", ErrEconomicsInput)
	}
	b, v := base.Input.LTV, eval.Input.LTV
	if b.PopulationRef != v.PopulationRef || b.Currency != v.Currency || b.HorizonDays != v.HorizonDays || v.ObservedThrough <= b.ObservedThrough {
		return r, fmt.Errorf("%w: same population, currency and horizon and a later observation cutoff required", ErrEconomicsInput)
	}
	if err := validateLTVHistory(*v, now); err != nil {
		return r, fmt.Errorf("%w: %s", ErrEconomicsInput, err)
	}
	cutoff, _ := time.Parse("2006-01-02", b.ObservedThrough)
	observed, _ := time.Parse("2006-01-02", v.ObservedThrough)
	assessment, model, err := assessLTV(base, nil, cutoff)
	if err != nil {
		return r, err
	}
	r.ModelID, r.BaselineStatus = assessment.ModelID, assessment.Status
	r.Currency, r.HorizonDays, r.ObservedThrough = v.Currency, v.HorizonDays, v.ObservedThrough
	r.ModelAgeDays = int(now.UTC().Truncate(24*time.Hour).Sub(cutoff).Hours() / 24)
	r.ObservationAgeDays = int(now.UTC().Truncate(24*time.Hour).Sub(observed).Hours() / 24)
	if model == nil {
		r.Status = "baseline_not_qualified"
		r.Alerts = append(r.Alerts, r.Status)
		return r, nil
	}
	cells := append([]LTVCell(nil), v.Cells...)
	sort.Slice(cells, func(i, j int) bool {
		a, b := cells[i], cells[j]
		if a.AcquiredOn != b.AcquiredOn {
			return a.AcquiredOn < b.AcquiredOn
		}
		if *a.InitialValue != *b.InitialValue {
			return *a.InitialValue < *b.InitialValue
		}
		if a.Contribution == nil || b.Contribution == nil {
			return a.Contribution == nil && b.Contribution != nil
		}
		return *a.Contribution < *b.Contribution
	})
	mae, meanMAE, bias, absY, covered := 0.0, 0.0, 0.0, 0.0, 0
	// Acquisition dates have day precision. Only the day after registration can
	// establish that all acquisitions in a cell followed registration.
	registered, err := time.Parse(time.RFC3339Nano, base.CreatedAt)
	if err != nil {
		return r, fmt.Errorf("invalid evidence registration time")
	}
	for _, c := range cells {
		count := *c.Customers
		if c.AcquiredOn < b.ObservedThrough {
			r.OverlapExcludedCustomers += count
			continue
		}
		r.EligibleCustomers += count
		at, _ := time.Parse("2006-01-02", c.AcquiredOn)
		if at.After(registered) {
			r.PostRegistrationCustomers += count
		}
		if *c.InitialValue < model.Min || *c.InitialValue > model.Max {
			r.OutsideSupportCustomers += count
			continue
		}
		if c.Contribution == nil {
			r.CensoredCustomers += count
			continue
		}
		r.EvaluatedCustomers += count
		pred, y, n := model.predict(*c.InitialValue), float64(*c.Contribution), float64(count)
		delta := math.Abs(pred - y)
		mae += delta * n
		meanMAE += math.Abs(model.MeanY-y) * n
		bias += (pred - y) * n
		absY += math.Abs(y) * n
		if delta <= model.Radius+1e-7 {
			covered += count
		}
	}
	if r.EligibleCustomers > 0 && r.PostRegistrationCustomers == r.EligibleCustomers {
		r.EvaluationMode = "post_registration_cohorts"
	} else if r.PostRegistrationCustomers > 0 {
		r.EvaluationMode = "mixed_registration_cohorts"
	}
	if r.EvaluatedCustomers > 0 {
		n := float64(r.EvaluatedCustomers)
		mae /= n
		meanMAE /= n
		coverage := float64(covered) / n
		lower := wilsonLower95(coverage, n)
		relativeBias := math.Abs(bias) / math.Max(n, absY)
		r.MAE, r.BaselineMAE, r.Coverage, r.CoverageLower95, r.RelativeBias = &mae, &meanMAE, &coverage, &lower, &relativeBias
	}
	if r.EvaluatedCustomers < 20 {
		r.Alerts = append(r.Alerts, "insufficient_mature_outcomes")
	} else if *r.MAE > *r.BaselineMAE+1e-7 || *r.Coverage < .9 || *r.CoverageLower95 < .7 || *r.RelativeBias > .1 {
		r.Alerts = append(r.Alerts, "quality_degraded")
	}
	if r.EligibleCustomers > 0 && float64(r.OutsideSupportCustomers)/float64(r.EligibleCustomers) > .2 {
		r.Alerts = append(r.Alerts, "feature_support_shift")
	}
	if r.ModelAgeDays > 90 {
		r.Alerts = append(r.Alerts, "stale_model")
	}
	if r.ObservationAgeDays > 90 {
		r.Alerts = append(r.Alerts, "stale_evaluation")
	}
	if len(r.Alerts) == 0 {
		r.Status = "within_gates"
	} else {
		r.Status = "attention_required"
	}
	return r, nil
}

func wilsonLower95(proportion, n float64) float64 {
	const z = 1.96
	return (proportion + z*z/(2*n) - z*math.Sqrt(proportion*(1-proportion)/n+z*z/(4*n*n))) / (1 + z*z/n)
}
