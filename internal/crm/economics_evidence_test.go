package crm

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func intRef(n int) *int { return &n }
func cacEvidenceFixture() EconomicsEvidenceInput {
	base := economicsFixture()
	close := &CACClose{PeriodStart: base.PeriodStart, PeriodEnd: base.PeriodEnd, Currency: base.Currency, Complete: true, FirstEverOnly: true, Costs: base.Costs, CensusTotal: intRef(2), CategoryTotals: map[string]*int64{"advertising": economicsAmount(1000), "payroll": economicsAmount(2000), "commissions": economicsAmount(0), "agencies": economicsAmount(0), "tools": economicsAmount(0), "events": economicsAmount(0), "other": economicsAmount(0)}}
	start, _ := time.Parse("2006-01-02", close.PeriodStart)
	for i := 0; i < 31; i++ {
		n := 0
		if i == 0 {
			n = 2
		}
		close.Census = append(close.Census, AcquisitionDay{start.AddDate(0, 0, i).Format("2006-01-02"), intRef(n)})
	}
	return EconomicsEvidenceInput{SourceRef: "synthetic-close", Revision: "1", CAC: close}
}
func saveEvidence(t *testing.T, s *Store, c Config, in EconomicsEvidenceInput, key string) EvidenceReceipt {
	t.Helper()
	result, e := s.Execute("finance", c, Command{Key: key, Operation: "record_economics_evidence", EconomicsEvidence: &in})
	if e != nil {
		t.Fatal(e)
	}
	var receipt EvidenceReceipt
	if e = json.Unmarshal(result.Value, &receipt); e != nil {
		t.Fatal(e)
	}
	return receipt
}
func TestCACReconciliationImportControlsAndSnapshotDifferences(t *testing.T) {
	s, c, _ := ftStore(t)
	in := cacEvidenceFixture()
	receipt := saveEvidence(t, s, c, in, "close")
	r, e := s.ReconcileCAC(receipt.ID, "", time.Now())
	if e != nil || r.Status != "import_reconciled" || *r.ImportedCAC.Value != 1000 {
		t.Fatal(r, e)
	}
	snap := economicsFixture()
	raw, e := s.Execute("finance", c, Command{Key: "snapshot", Operation: "record_economics", Economics: &snap})
	if e != nil {
		t.Fatal(e)
	}
	var snapshot EconomicsSnapshot
	json.Unmarshal(raw.Value, &snapshot)
	r, e = s.ReconcileCAC(receipt.ID, snapshot.ID, time.Now())
	if e != nil || len(r.Differences) != 0 {
		t.Fatal(r, e)
	}
	snap.Costs[0].Amount = economicsAmount(3000)
	snap.AcquiredCustomers = intRef(4)
	raw, e = s.Execute("finance", c, Command{Key: "changed", Operation: "record_economics", Economics: &snap})
	if e != nil {
		t.Fatal(e)
	}
	json.Unmarshal(raw.Value, &snapshot)
	r, e = s.ReconcileCAC(receipt.ID, snapshot.ID, time.Now())
	if e != nil || r.Status != "mismatch" || len(r.Differences) != 2 || *r.ImportedCAC.Value != 1000 {
		t.Fatal(r, e)
	}
	duplicate := saveEvidence(t, s, c, in, "same-content")
	if duplicate.ID != receipt.ID {
		t.Fatal(duplicate)
	}
	in.CAC.Census[0].Customers = intRef(3)
	in.CAC.CensusTotal = intRef(3)
	if _, e = s.Execute("finance", c, Command{Key: "changed-source", Operation: "record_economics_evidence", EconomicsEvidence: &in}); e != ErrKeyReuse {
		t.Fatal(e)
	}
}
func TestCACInvalidImports(t *testing.T) {
	cases := map[string]func(*CACClose){
		"truncated census":      func(c *CACClose) { c.Census = c.Census[:30] },
		"duplicate day":         func(c *CACClose) { c.Census[1].Day = c.Census[0].Day },
		"wrong census control":  func(c *CACClose) { c.CensusTotal = intRef(3) },
		"wrong expense control": func(c *CACClose) { c.CategoryTotals["payroll"] = economicsAmount(3000) },
		"missing control":       func(c *CACClose) { delete(c.CategoryTotals, "other") },
		"unknown control":       func(c *CACClose) { c.CategoryTotals["bogus"] = economicsAmount(0) },
		"missing census amount": func(c *CACClose) { c.Census[0].Customers = nil },
		"repeat customers":      func(c *CACClose) { c.FirstEverOnly = false },
		"incomplete":            func(c *CACClose) { c.Complete = false },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := cacEvidenceFixture()
			mutate(in.CAC)
			if _, e := validateCACClose(*in.CAC, in.SourceRef, time.Now()); e == nil {
				t.Fatal("invalid close accepted")
			}
		})
	}
}
func ltvEvidenceFixture(now time.Time) EconomicsEvidenceInput {
	date := func(days int) string { return now.UTC().AddDate(0, 0, days).Format("2006-01-02") }
	h := &LTVHistory{Currency: "USD", PopulationRef: "synthetic-generic-customers", HorizonDays: 30, ObservedThrough: date(0), TrainBefore: date(-120), CalibrateBefore: date(-60), Complete: true, DisjointCustomers: true, FeatureKnownAtAcquisition: true, CustomerTotal: intRef(70)}
	for fold, day := range []int{-180, -100, -50} {
		for i := 0; i < 10; i++ {
			x := int64((i + 1) * 100)
			noise := int64(0)
			count := 3
			if fold > 0 {
				count = 2
				noise = int64(20 / fold)
				if i%2 == 0 {
					noise = -noise
				}
			}
			h.Cells = append(h.Cells, LTVCell{date(day), economicsAmount(x), economicsAmount(2*x + 500 + noise), intRef(count)})
		}
	}
	return EconomicsEvidenceInput{SourceRef: "synthetic-history", Revision: "1", LTV: h}
}
func TestLTVTemporalCalibrationAndAbstention(t *testing.T) {
	now := time.Now().UTC()
	s, c, _ := ftStore(t)
	in := ltvEvidenceFixture(now)
	receipt := saveEvidence(t, s, c, in, "ltv")
	r, e := s.ForecastLTV(receipt.ID, 550, now)
	if e != nil || r.Status != "calibrated_holdout" || *r.Value != 1600 || *r.Lower != 1580 || *r.Upper != 1620 || *r.MAE != 10 || *r.TestCoverage != 1 || r.TrainCustomers != 30 || r.TestCustomers != 20 {
		t.Fatal(r, e)
	}
	r, e = s.ForecastLTV(receipt.ID, 1001, now)
	if e != nil || r.Status != "outside_feature_support" || r.Value != nil {
		t.Fatal(r, e)
	}
	r, e = s.ForecastLTV(receipt.ID, 550, now.AddDate(0, 0, 91))
	if e != nil || r.Status != "stale_evidence" || r.Value != nil {
		t.Fatal(r, e)
	}
	// Future test outcomes never refit the model; drift blocks its publication.
	drift := ltvEvidenceFixture(now)
	drift.Revision = "drift"
	for i := 20; i < 30; i++ {
		*drift.LTV.Cells[i].Contribution += 100000
	}
	receipt = saveEvidence(t, s, c, drift, "drift")
	r, e = s.ForecastLTV(receipt.ID, 550, now)
	if e != nil || r.Status != "calibration_failed" || r.Value != nil || *r.TestCoverage != 0 {
		t.Fatal(r, e)
	}
	small := ltvEvidenceFixture(now)
	small.Revision = "small"
	small.LTV.Cells = small.LTV.Cells[:29]
	small.LTV.CustomerTotal = intRef(68)
	receipt = saveEvidence(t, s, c, small, "small")
	r, e = s.ForecastLTV(receipt.ID, 550, now)
	if e != nil || r.Status != "insufficient_data" || r.Value != nil {
		t.Fatal(r, e)
	}
	overlap := ltvEvidenceFixture(now)
	overlap.Revision = "overlap"
	for i := 0; i < 10; i++ {
		overlap.LTV.Cells[i].AcquiredOn = now.AddDate(0, 0, -140).Format("2006-01-02")
	}
	receipt = saveEvidence(t, s, c, overlap, "overlap")
	r, e = s.ForecastLTV(receipt.ID, 550, now)
	if e != nil || r.TrainCustomers != 0 || r.BoundaryExcludedCustomers != 30 || r.Value != nil {
		t.Fatal(r, e)
	}
	censored := ltvEvidenceFixture(now)
	censored.Revision = "censored"
	censored.LTV.Cells = append(censored.LTV.Cells, LTVCell{now.AddDate(0, 0, -10).Format("2006-01-02"), economicsAmount(500), nil, intRef(2)})
	censored.LTV.CustomerTotal = intRef(72)
	receipt = saveEvidence(t, s, c, censored, "censored")
	r, e = s.ForecastLTV(receipt.ID, 550, now)
	if e != nil || r.CensoredCustomers != 2 || r.Status != "calibrated_holdout" {
		t.Fatal(r, e)
	}
}
func TestLTVImportRejectsLeakageAndMissingOutcomes(t *testing.T) {
	now := time.Now()
	cases := map[string]func(*LTVHistory){
		"unavailable feature":   func(h *LTVHistory) { h.FeatureKnownAtAcquisition = false },
		"bad count":             func(h *LTVHistory) { h.CustomerTotal = intRef(1) },
		"missing outcome":       func(h *LTVHistory) { h.Cells[0].Contribution = nil },
		"duplicate cell":        func(h *LTVHistory) { h.Cells[1] = h.Cells[0] },
		"future cutoff":         func(h *LTVHistory) { h.ObservedThrough = now.AddDate(0, 0, 1).Format("2006-01-02") },
		"invalid boundaries":    func(h *LTVHistory) { h.TrainBefore = h.CalibrateBefore },
		"missing initial value": func(h *LTVHistory) { h.Cells[0].InitialValue = nil },
		"incomplete":            func(h *LTVHistory) { h.Complete = false },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := ltvEvidenceFixture(now)
			mutate(in.LTV)
			if e := validateLTVHistory(*in.LTV, now); e == nil {
				t.Fatal("invalid history accepted")
			}
		})
	}
}

func TestCACNullControlRejectedAfterJSONDecode(t *testing.T) {
	in := cacEvidenceFixture()
	raw, e := json.Marshal(in)
	if e != nil {
		t.Fatal(e)
	}
	var obj map[string]any
	if e = json.Unmarshal(raw, &obj); e != nil {
		t.Fatal(e)
	}
	obj["cac"].(map[string]any)["category_totals_minor"].(map[string]any)["other"] = nil
	raw, _ = json.Marshal(obj)
	if e = json.Unmarshal(raw, &in); e != nil {
		t.Fatal(e)
	}
	if _, e = validateCACClose(*in.CAC, in.SourceRef, time.Now()); e == nil {
		t.Fatal("null control accepted as zero")
	}
}
func TestEconomicsEvidenceMigrationFrom15PreservesSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema15.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	snapshot, e := recordEconomics(tx, "owner", economicsFixture(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("DROP TABLE economics_evidence; PRAGMA user_version=15"); e != nil {
		t.Fatal(e)
	}
	s.DB.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	preserved, e := s.EconomicsSnapshot(snapshot.ID)
	if e != nil || *preserved.CAC.Value != 1000 {
		t.Fatal(preserved, e)
	}
	tx, e = s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	receipt, e := recordEconomicsEvidence(tx, "owner", cacEvidenceFixture(), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	r, e := s.ReconcileCAC(receipt.ID, snapshot.ID, time.Now())
	if e != nil || r.Status != "import_reconciled" {
		t.Fatal(r, e)
	}
}
