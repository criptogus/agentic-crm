package crm

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

// Aggregate cells describe disjoint customers with identical acquisition-time
// value and fixed-horizon contribution. No identity or customer profile is stored.
type LTVHistory struct {
	Currency                  string    `json:"currency"`
	PopulationRef             string    `json:"population_ref"`
	HorizonDays               int       `json:"horizon_days"`
	ObservedThrough           string    `json:"observed_through" jsonschema:"Exclusive UTC observation cutoff, no later than today"`
	TrainBefore               string    `json:"train_before"`
	CalibrateBefore           string    `json:"calibrate_before"`
	Complete                  bool      `json:"complete"`
	DisjointCustomers         bool      `json:"disjoint_customers"`
	FeatureKnownAtAcquisition bool      `json:"feature_known_at_acquisition"`
	CustomerTotal             *int      `json:"customer_total" jsonschema:"Independent exporter count including immature customers"`
	Cells                     []LTVCell `json:"cells" jsonschema:"1..1000 aggregate cells, no identities; include zero/negative outcomes and censored customers"`
}
type LTVCell struct {
	AcquiredOn   string `json:"acquired_on"`
	InitialValue *int64 `json:"initial_value_minor"`
	Contribution *int64 `json:"contribution_minor" jsonschema:"Net contribution through exactly horizon_days, including refunds/delivery costs; null until mature"`
	Customers    *int   `json:"customers"`
}

func validateLTVHistory(in LTVHistory, now time.Time) error {
	asof, e1 := time.Parse("2006-01-02", in.ObservedThrough)
	train, e2 := time.Parse("2006-01-02", in.TrainBefore)
	cal, e3 := time.Parse("2006-01-02", in.CalibrateBefore)
	if e1 != nil || e2 != nil || e3 != nil || !train.Before(cal) || !cal.Before(asof) || asof.After(now.UTC().Truncate(24*time.Hour)) {
		return errors.New("ordered UTC train/calibration/observation cutoffs required, not in the future")
	}
	if !in.Complete || !in.DisjointCustomers || !in.FeatureKnownAtAcquisition || !economicRef(in.PopulationRef) || in.HorizonDays < 1 || in.HorizonDays > 730 || in.CustomerTotal == nil || *in.CustomerTotal < 1 || *in.CustomerTotal > 1000000 || len(in.Cells) < 1 || len(in.Cells) > 1000 {
		return errors.New("complete disjoint population, acquisition-time feature, horizon 1..730, customer control 1..1000000 and 1..1000 cells required")
	}
	if len(in.Currency) != 3 {
		return errors.New("currency must be three uppercase letters")
	}
	for _, c := range in.Currency {
		if c < 'A' || c > 'Z' {
			return errors.New("currency must be three uppercase letters")
		}
	}
	seen := map[string]bool{}
	total := 0
	for _, c := range in.Cells {
		at, e := time.Parse("2006-01-02", c.AcquiredOn)
		if e != nil || !at.Before(asof) || c.InitialValue == nil || *c.InitialValue < 0 || *c.InitialValue > 1000000000000 || c.Customers == nil || *c.Customers < 1 || *c.Customers > 1000000 {
			return errors.New("valid acquisition date, initial value 0..1e12 and positive cell count required")
		}
		mature := !at.AddDate(0, 0, in.HorizonDays).After(asof)
		if mature != (c.Contribution != nil) {
			return errors.New("mature cells require complete horizon contribution; immature cells must have null contribution")
		}
		value := "censored"
		if c.Contribution != nil {
			if *c.Contribution < -1000000000000 || *c.Contribution > 1000000000000 {
				return errors.New("contribution must be within +/-1e12 minor units")
			}
			value = fmt.Sprint(*c.Contribution)
		}
		key := fmt.Sprintf("%s/%d/%s", c.AcquiredOn, *c.InitialValue, value)
		if seen[key] {
			return errors.New("duplicate aggregate cell; consolidate counts in the source export")
		}
		seen[key] = true
		total += *c.Customers
		if total > 1000000 {
			return errors.New("customer control exceeded")
		}
	}
	if total != *in.CustomerTotal {
		return errors.New("customer control mismatch")
	}
	return nil
}

type LTVForecast struct {
	InitialValue              int64    `json:"initial_value_minor"`
	PopulationRef             string   `json:"population_ref"`
	EvidenceID                string   `json:"evidence_id"`
	ModelID                   string   `json:"model_id"`
	Algorithm                 string   `json:"algorithm"`
	Currency                  string   `json:"currency"`
	HorizonDays               int      `json:"horizon_days"`
	ObservedThrough           string   `json:"observed_through"`
	TrainBefore               string   `json:"train_before"`
	CalibrateBefore           string   `json:"calibrate_before"`
	Status                    string   `json:"status"`
	Value                     *float64 `json:"value_minor"`
	Lower                     *float64 `json:"lower_minor"`
	Upper                     *float64 `json:"upper_minor"`
	TargetCoverage            float64  `json:"target_coverage"`
	TestCoverage              *float64 `json:"test_coverage"`
	CoverageLower95           *float64 `json:"coverage_lower_95"`
	MAE                       *float64 `json:"test_mae_minor"`
	BaselineMAE               *float64 `json:"baseline_mae_minor"`
	RelativeBias              *float64 `json:"relative_bias"`
	TrainCustomers            int      `json:"train_customers"`
	CalibrationCustomers      int      `json:"calibration_customers"`
	TestCustomers             int      `json:"test_customers"`
	CensoredCustomers         int      `json:"censored_customers"`
	BoundaryExcludedCustomers int      `json:"boundary_excluded_customers"`
	Note                      string   `json:"note"`
}

type ltvModel struct {
	MeanX, MeanY, Slope, Radius float64
	Min, Max                    int64
}

func (m ltvModel) predict(x int64) float64 { return m.MeanY + m.Slope*(float64(x)-m.MeanX) }

func (s *Store) ForecastLTV(id string, initialValue int64, now time.Time) (LTVForecast, error) {
	if initialValue < 0 || initialValue > 1000000000000 {
		return LTVForecast{}, fmt.Errorf("%w: initial_value_minor must be 0..1e12", ErrEconomicsInput)
	}
	evidence, e := s.economicsEvidence(id)
	if e != nil {
		return LTVForecast{}, e
	}
	if evidence.Input.LTV == nil {
		return LTVForecast{}, fmt.Errorf("%w: LTV evidence required", ErrEconomicsInput)
	}
	r, _, e := assessLTV(evidence, &initialValue, now)
	return r, e
}
func assessLTV(evidence EconomicsEvidence, initialValue *int64, now time.Time) (LTVForecast, *ltvModel, error) {
	r := LTVForecast{EvidenceID: evidence.ID, Algorithm: "temporal_linear_contribution_v1", Status: "insufficient_data", TargetCoverage: .9, Note: "Finite-horizon net contribution for a new customer in the imported population, conditional on acquisition-time initial value. Empirical temporal holdout calibration, not a guarantee under future distribution shift. No refit on calibration/test, no discount or terminal extrapolation, no causal or purchase-probability claim."}
	if initialValue != nil {
		r.InitialValue = *initialValue
	}
	in := *evidence.Input.LTV
	if e := validateLTVHistory(in, now); e != nil {
		return r, nil, e
	}
	r.PopulationRef = in.PopulationRef
	r.ModelID = "ltv:" + digest(evidence.ID+"/"+r.Algorithm)
	r.Currency, r.HorizonDays, r.ObservedThrough, r.TrainBefore, r.CalibrateBefore = in.Currency, in.HorizonDays, in.ObservedThrough, in.TrainBefore, in.CalibrateBefore
	trainCut, _ := time.Parse("2006-01-02", in.TrainBefore)
	calCut, _ := time.Parse("2006-01-02", in.CalibrateBefore)
	asof, _ := time.Parse("2006-01-02", in.ObservedThrough)
	var train, cal, test []LTVCell
	for _, c := range in.Cells {
		at, _ := time.Parse("2006-01-02", c.AcquiredOn)
		maturity := at.AddDate(0, 0, in.HorizonDays)
		switch {
		case c.Contribution == nil:
			r.CensoredCustomers += *c.Customers
		case !maturity.After(trainCut):
			train = append(train, c)
			r.TrainCustomers += *c.Customers
		case !at.Before(trainCut) && !maturity.After(calCut):
			cal = append(cal, c)
			r.CalibrationCustomers += *c.Customers
		case !at.Before(calCut):
			test = append(test, c)
			r.TestCustomers += *c.Customers
		default:
			r.BoundaryExcludedCustomers += *c.Customers
		}
	}
	if now.UTC().Truncate(24*time.Hour).Sub(asof) > 90*24*time.Hour {
		r.Status = "stale_evidence"
		return r, nil, nil
	}
	if r.TrainCustomers < 30 || r.CalibrationCustomers < 20 || r.TestCustomers < 20 {
		return r, nil, nil
	}
	// Canonical ordering makes floating point reductions independent of import order.
	order := func(cells []LTVCell) {
		sort.Slice(cells, func(i, j int) bool {
			a, b := cells[i], cells[j]
			if a.AcquiredOn != b.AcquiredOn {
				return a.AcquiredOn < b.AcquiredOn
			}
			if *a.InitialValue != *b.InitialValue {
				return *a.InitialValue < *b.InitialValue
			}
			return *a.Contribution < *b.Contribution
		})
	}
	order(train)
	order(cal)
	order(test)
	mx, my := 0.0, 0.0
	for _, c := range train {
		mx += float64(*c.InitialValue) * float64(*c.Customers)
		my += float64(*c.Contribution) * float64(*c.Customers)
	}
	mx /= float64(r.TrainCustomers)
	my /= float64(r.TrainCustomers)
	variance, covariance := 0.0, 0.0
	for _, c := range train {
		dx := float64(*c.InitialValue) - mx
		variance += dx * dx * float64(*c.Customers)
		covariance += dx * (float64(*c.Contribution) - my) * float64(*c.Customers)
	}
	slope := 0.0
	if variance > 0 {
		slope = covariance / variance
	}
	predict := func(x int64) float64 { return my + slope*(float64(x)-mx) }
	type residual struct {
		value float64
		n     int
	}
	scores := []residual{}
	for _, c := range cal {
		scores = append(scores, residual{math.Abs(float64(*c.Contribution) - predict(*c.InitialValue)), *c.Customers})
	}
	sort.Slice(scores, func(i, j int) bool { return scores[i].value < scores[j].value })
	rank := int(math.Ceil(float64(r.CalibrationCustomers+1) * .9))
	count := 0
	q := 0.0
	for _, score := range scores {
		count += score.n
		if count >= rank {
			q = score.value
			break
		}
	}
	covered := 0
	mae, baseline, bias, absY := 0.0, 0.0, 0.0, 0.0
	for _, c := range test {
		pred := predict(*c.InitialValue)
		y := float64(*c.Contribution)
		n := float64(*c.Customers)
		err := math.Abs(y - pred)
		mae += err * n
		baseline += math.Abs(y-my) * n
		bias += (pred - y) * n
		absY += math.Abs(y) * n
		if err <= q+1e-7 {
			covered += *c.Customers
		}
	}
	n := float64(r.TestCustomers)
	mae /= n
	baseline /= n
	relativeBias := math.Abs(bias) / math.Max(n, absY)
	coverage := float64(covered) / n
	lower := wilsonLower95(coverage, n)
	r.MAE, r.BaselineMAE, r.TestCoverage, r.CoverageLower95, r.RelativeBias = &mae, &baseline, &coverage, &lower, &relativeBias
	if mae > baseline+1e-7 || coverage < .9 || lower < .7 || relativeBias > .1 {
		r.Status = "calibration_failed"
		return r, nil, nil
	}
	model := &ltvModel{MeanX: mx, MeanY: my, Slope: slope, Radius: q, Min: 0, Max: 1000000000000}
	// Refuse extrapolation beyond the support observed in any of the three folds.
	for _, fold := range [][]LTVCell{train, cal, test} {
		lo, hi := int64(1000000000000), int64(0)
		for _, c := range fold {
			if *c.InitialValue < lo {
				lo = *c.InitialValue
			}
			if *c.InitialValue > hi {
				hi = *c.InitialValue
			}
		}
		if lo > model.Min {
			model.Min = lo
		}
		if hi < model.Max {
			model.Max = hi
		}
		if initialValue != nil && (*initialValue < lo || *initialValue > hi) {
			r.Status = "outside_feature_support"
			return r, nil, nil
		}
	}
	if model.Min > model.Max {
		r.Status = "outside_feature_support"
		return r, nil, nil
	}
	if initialValue == nil {
		r.Status = "calibrated_holdout"
		return r, model, nil
	}
	value := predict(*initialValue)
	low, high := value-q, value+q
	if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(low) > 1e15 || math.Abs(high) > 1e15 {
		r.Status = "numeric_range_exceeded"
		return r, nil, nil
	}
	r.Status = "calibrated_holdout"
	r.Value, r.Lower, r.Upper = &value, &low, &high
	return r, model, nil
}
