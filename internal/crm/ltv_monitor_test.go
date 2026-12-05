package crm

import (
	"testing"
	"time"
)

func monitorHistory(now time.Time) EconomicsEvidenceInput {
	h := ltvEvidenceFixture(now.AddDate(0, 0, -60))
	h.Revision = "later"
	h.LTV.ObservedThrough = now.Format("2006-01-02")
	h.LTV.CustomerTotal = intRef(94)
	h.LTV.Cells = append(h.LTV.Cells,
		LTVCell{now.AddDate(0, 0, -40).Format("2006-01-02"), economicsAmount(550), economicsAmount(1610), intRef(20)},
		LTVCell{now.AddDate(0, 0, -5).Format("2006-01-02"), economicsAmount(550), nil, intRef(2)},
		LTVCell{now.AddDate(0, 0, -40).Format("2006-01-02"), economicsAmount(1100), economicsAmount(2700), intRef(2)})
	return h
}
func TestLTVMonitoringFrozenModelLaterOutcomes(t *testing.T) {
	now := time.Now().UTC()
	s, c, _ := ftStore(t)
	b := saveEvidence(t, s, c, ltvEvidenceFixture(now.AddDate(0, 0, -60)), "base")
	in := monitorHistory(now)
	e := saveEvidence(t, s, c, in, "later")
	r, err := s.MonitorLTV(b.ID, e.ID, now)
	if err != nil || r.Status != "within_gates" || r.EvaluationMode != "retrospective" || r.EvaluatedCustomers != 20 || r.CensoredCustomers != 2 || r.OverlapExcludedCustomers != 70 || r.OutsideSupportCustomers != 2 || *r.MAE != 10 || *r.Coverage != 1 {
		t.Fatal(r, err)
	}
	// Monitoring labels must never refit the original model or widen its interval.
	in.Revision = "drift"
	in.LTV.Cells[30].Contribution = economicsAmount(5000)
	drift := saveEvidence(t, s, c, in, "drift-monitor")
	r, err = s.MonitorLTV(b.ID, drift.ID, now)
	if err != nil || r.Status != "attention_required" || *r.MAE != 3400 || *r.Coverage != 0 || len(r.Alerts) != 1 || r.Alerts[0] != "quality_degraded" {
		t.Fatal(r, err)
	}
	before, _ := s.ForecastLTV(b.ID, 550, now)
	if before.Status != "calibrated_holdout" || *before.Value != 1600 || *before.Upper != 1620 {
		t.Fatal(before)
	}
	// A historical qualified model remains evaluable when old, but warns explicitly.
	r, err = s.MonitorLTV(b.ID, e.ID, now.AddDate(0, 0, 100))
	if err != nil || r.Status != "attention_required" || len(r.Alerts) != 2 {
		t.Fatal(r, err)
	}
}
func TestLTVMonitoringRejectsIncompatibleAndAbstains(t *testing.T) {
	now := time.Now().UTC()
	s, c, _ := ftStore(t)
	b := saveEvidence(t, s, c, ltvEvidenceFixture(now.AddDate(0, 0, -60)), "base")
	if _, err := s.MonitorLTV(b.ID, b.ID, now); err == nil {
		t.Fatal("same evidence accepted")
	}
	for _, field := range []string{"currency", "population", "horizon", "cutoff"} {
		in := monitorHistory(now)
		in.Revision = field
		switch field {
		case "currency":
			in.LTV.Currency = "EUR"
		case "population":
			in.LTV.PopulationRef = "different"
		case "horizon":
			in.LTV.HorizonDays = 31
		case "cutoff":
			in = ltvEvidenceFixture(now.AddDate(0, 0, -60))
			in.Revision = field
		}
		e := saveEvidence(t, s, c, in, "mismatch-"+field)
		if _, err := s.MonitorLTV(b.ID, e.ID, now); err == nil {
			t.Fatal(field)
		}
	}
	in := monitorHistory(now)
	in.Revision = "small"
	in.LTV.Cells[30].Customers = intRef(1)
	in.LTV.CustomerTotal = intRef(75)
	e := saveEvidence(t, s, c, in, "small-monitor")
	r, err := s.MonitorLTV(b.ID, e.ID, now)
	if err != nil || r.Status != "attention_required" || r.Alerts[0] != "insufficient_mature_outcomes" {
		t.Fatal(r, err)
	}
	in.Revision = "shift"
	in.LTV.Cells[32].Customers = intRef(40)
	in.LTV.CustomerTotal = intRef(113)
	e = saveEvidence(t, s, c, in, "shift-monitor")
	r, err = s.MonitorLTV(b.ID, e.ID, now)
	if err != nil || len(r.Alerts) != 2 || r.Alerts[1] != "feature_support_shift" {
		t.Fatal(r, err)
	}
}
