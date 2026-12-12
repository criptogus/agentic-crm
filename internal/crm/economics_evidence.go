package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

// Imports contain financial aggregates only, never customer identities or source
// text. Control totals are independently exported headers, not computed by the
// importing agent from the rows it happens to have received.
type EconomicsEvidenceInput struct {
	SourceRef string      `json:"source_ref"`
	Revision  string      `json:"revision"`
	CAC       *CACClose   `json:"cac,omitempty"`
	LTV       *LTVHistory `json:"ltv,omitempty"`
}
type CACClose struct {
	Cohort         *CohortControl    `json:"cohort_control,omitempty" jsonschema:"Separate ledger control for the same first-ever acquisition cohort and currency"`
	PeriodStart    string            `json:"period_start"`
	PeriodEnd      string            `json:"period_end"`
	Currency       string            `json:"currency"`
	Complete       bool              `json:"complete"`
	FirstEverOnly  bool              `json:"first_ever_only"`
	Costs          []AcquisitionCost `json:"costs"`
	CategoryTotals map[string]*int64 `json:"category_totals_minor" jsonschema:"Independent gross expense controls for all seven categories, including zeros"`
	CensusTotal    *int              `json:"census_total"`
	Census         []AcquisitionDay  `json:"census" jsonschema:"Exactly one row per UTC day in the closed period, including zero days; distinct first-ever customers only"`
}
type AcquisitionDay struct {
	Day       string `json:"day"`
	Customers *int   `json:"customers"`
}
type EconomicsEvidence struct {
	ID        string                 `json:"id"`
	CreatedAt string                 `json:"created_at"`
	CreatedBy string                 `json:"created_by"`
	Input     EconomicsEvidenceInput `json:"input"`
}
type EvidenceReceipt struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Kind      string `json:"kind"`
}

func validateCACClose(in CACClose, ref string, now time.Time) (EconomicsSnapshot, error) {
	r := EconomicsInput{PeriodStart: in.PeriodStart, PeriodEnd: in.PeriodEnd, Currency: in.Currency, Costs: in.Costs, CoverageComplete: in.Complete, AcquiredCustomers: in.CensusTotal, CensusRef: ref, ReconciliationRef: ref}
	if c := in.Cohort; c != nil && (!economicRef(c.PopulationRef) || !economicRef(c.LedgerRef) || c.HorizonDays < 1 || c.HorizonDays > 730 || c.Total == nil) {
		return EconomicsSnapshot{}, errors.New("cohort control requires population_ref, ledger_ref, horizon_days 1..730 and contribution_minor")
	}
	calculated, e := calculateEconomics(r, now)
	if e != nil {
		return calculated, e
	}
	if !in.FirstEverOnly || len(in.CategoryTotals) != 7 {
		return calculated, errors.New("first-ever census and seven independent category controls required")
	}
	sums := map[string]int64{}
	var arithmetic revenueArithmetic
	for _, c := range in.Costs {
		sums[c.Category] = arithmetic.add(sums[c.Category], *c.Amount)
	}
	if arithmetic.err != nil {
		return calculated, arithmetic.err
	}
	for cat, total := range sums {
		if control, ok := in.CategoryTotals[cat]; !ok || control == nil || *control != total {
			return calculated, fmt.Errorf("category control mismatch: %s", cat)
		}
	}
	start, _ := time.Parse("2006-01-02", in.PeriodStart)
	end, _ := time.Parse("2006-01-02", in.PeriodEnd)
	if len(in.Census) != int(end.Sub(start)/(24*time.Hour)) {
		return calculated, errors.New("census must cover every day exactly once")
	}
	seen := map[string]bool{}
	total := int64(0)
	for _, day := range in.Census {
		at, e := time.Parse("2006-01-02", day.Day)
		if e != nil || at.Before(start) || !at.Before(end) || seen[day.Day] || day.Customers == nil || *day.Customers < 0 || *day.Customers > 1000000000 {
			return calculated, errors.New("invalid, duplicate or out-of-period census day")
		}
		seen[day.Day] = true
		total += int64(*day.Customers)
	}
	if total != int64(*in.CensusTotal) {
		return calculated, errors.New("census control mismatch")
	}
	calculated.CAC.Status = "import_reconciled"
	if calculated.CAC.Value == nil {
		calculated.CAC.Status = "insufficient_data"
	}
	calculated.CAC.Basis = "acquisition-allocated imported costs / imported daily first-ever customer census, exactly matched to independent export controls; not provider-confirmed completeness"
	return calculated, nil
}

func recordEconomicsEvidence(tx *sql.Tx, actor string, in EconomicsEvidenceInput, now time.Time) (EvidenceReceipt, error) {
	var receipt EvidenceReceipt
	if !economicRef(in.SourceRef) || !economicRef(in.Revision) || (in.CAC == nil) == (in.LTV == nil) {
		return receipt, fmt.Errorf("%w: source_ref, revision and exactly one of cac/ltv required", ErrEconomicsInput)
	}
	kind := "cac"
	var e error
	if in.CAC != nil {
		_, e = validateCACClose(*in.CAC, in.SourceRef, now)
	} else {
		kind = "ltv"
		e = validateLTVHistory(*in.LTV, now)
	}
	if e != nil {
		return receipt, fmt.Errorf("%w: %v", ErrEconomicsInput, e)
	}
	raw, e := json.Marshal(in)
	if e != nil {
		return receipt, e
	}
	id := "economic-evidence:" + digest(string(raw))
	var oldID string
	var previous []byte
	e = tx.QueryRow("SELECT id,payload FROM economics_evidence WHERE source_ref=? AND revision=?", in.SourceRef, in.Revision).Scan(&oldID, &previous)
	if e == nil {
		if oldID != id {
			return receipt, ErrKeyReuse
		}
		var old EconomicsEvidence
		if e = json.Unmarshal(previous, &old); e != nil {
			return receipt, e
		}
		return EvidenceReceipt{old.ID, old.CreatedAt, kind}, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return receipt, e
	}
	record := EconomicsEvidence{ID: id, CreatedAt: now.UTC().Format(time.RFC3339Nano), CreatedBy: actor, Input: in}
	raw, e = json.Marshal(record)
	if e != nil {
		return receipt, e
	}
	_, e = tx.Exec("INSERT INTO economics_evidence(id,source_ref,revision,payload) VALUES(?,?,?,?)", id, in.SourceRef, in.Revision, raw)
	return EvidenceReceipt{id, record.CreatedAt, kind}, e
}
func (s *Store) economicsEvidence(id string) (EconomicsEvidence, error) {
	var out EconomicsEvidence
	var raw []byte
	e := s.DB.QueryRow("SELECT payload FROM economics_evidence WHERE id=?", id).Scan(&raw)
	if e != nil {
		return out, e
	}
	e = json.Unmarshal(raw, &out)
	return out, e
}

type CACReconciliation struct {
	EvidenceID  string          `json:"evidence_id"`
	SnapshotID  string          `json:"snapshot_id,omitempty"`
	Currency    string          `json:"currency"`
	PeriodStart string          `json:"period_start"`
	PeriodEnd   string          `json:"period_end"`
	Status      string          `json:"status"`
	ImportedCAC AnalyticsMetric `json:"imported_cac"`
	Differences []string        `json:"differences"`
	Note        string          `json:"note"`
}

func (s *Store) ReconcileCAC(evidenceID, snapshotID string, now time.Time) (CACReconciliation, error) {
	r := CACReconciliation{EvidenceID: evidenceID, SnapshotID: snapshotID, Differences: []string{}, Note: "Exact reconciliation against a versioned import, not independent confirmation by the provider. No currency conversion, no snapshot rewrite and no cross-version aggregation."}
	evidence, e := s.economicsEvidence(evidenceID)
	if e != nil {
		return r, e
	}
	if evidence.Input.CAC == nil {
		return r, fmt.Errorf("%w: CAC evidence required", ErrEconomicsInput)
	}
	in := *evidence.Input.CAC
	calc, e := validateCACClose(in, evidence.Input.SourceRef, now)
	if e != nil {
		return r, e
	}
	r.Currency, r.PeriodStart, r.PeriodEnd = in.Currency, in.PeriodStart, in.PeriodEnd
	r.ImportedCAC = calc.CAC
	r.Status = "import_reconciled"
	if snapshotID == "" {
		return r, nil
	}
	snapshot, e := s.EconomicsSnapshot(snapshotID)
	if e != nil {
		return r, e
	}
	if snapshot.Input.Currency != in.Currency {
		r.Differences = append(r.Differences, "currency_mismatch")
	}
	if snapshot.Input.PeriodStart != in.PeriodStart || snapshot.Input.PeriodEnd != in.PeriodEnd {
		r.Differences = append(r.Differences, "period_mismatch")
	}
	if *snapshot.Input.AcquiredCustomers != *in.CensusTotal {
		r.Differences = append(r.Differences, "acquired_customers_mismatch")
	}
	costs := map[string]AcquisitionCost{}
	for _, c := range in.Costs {
		costs[c.ID] = c
	}
	for _, c := range snapshot.Input.Costs {
		other, ok := costs[c.ID]
		if !ok {
			r.Differences = append(r.Differences, "snapshot_only_cost:"+c.ID)
			continue
		}
		if c.Category != other.Category || *c.Amount != *other.Amount || *c.AcquisitionBPS != *other.AcquisitionBPS {
			r.Differences = append(r.Differences, "cost_mismatch:"+c.ID)
		}
		delete(costs, c.ID)
	}
	for id := range costs {
		r.Differences = append(r.Differences, "import_only_cost:"+id)
	}
	sort.Strings(r.Differences)
	if len(r.Differences) > 0 {
		r.Status = "mismatch"
	}
	return r, nil
}
