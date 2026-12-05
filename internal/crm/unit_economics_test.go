package crm

import (
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func economicsAmount(v int64) *int64 { return &v }

func economicsFixture() EconomicsInput {
	bps, n, revenue, margin, retention, discount := 10000, 2, int64(10000), 5000, 5000, 0
	in := EconomicsInput{PeriodStart: "2026-01-01", PeriodEnd: "2026-02-01", Currency: "USD", CoverageComplete: true, AcquiredCustomers: &n, CensusRef: "census-1", ReconciliationRef: "close-1", LTV: &LTVAssumptions{RevenuePerPeriod: &revenue, MarginBPS: &margin, RetentionBPS: &retention, DiscountBPS: &discount, PeriodMonths: 1, HorizonPeriods: 3, EvidenceRef: "model-1"}}
	for _, cat := range []string{"advertising", "payroll", "commissions", "agencies", "tools", "events", "other"} {
		in.Costs = append(in.Costs, AcquisitionCost{ID: cat, Category: cat, Amount: economicsAmount(0), AcquisitionBPS: &bps, EvidenceRef: "ledger-" + cat})
	}
	in.Costs[0].Amount = economicsAmount(1000)
	in.Costs[1].Amount = economicsAmount(2000)
	allocation := 5000
	in.Costs[1].AcquisitionBPS = &allocation
	return in
}

func TestEconomicsCalculationsAndImmutableCorrections(t *testing.T) {
	s, c, _ := ftStore(t)
	in := economicsFixture()
	r, e := calculateEconomics(in, time.Now().UTC())
	if e != nil {
		t.Fatal(e)
	}
	if r.AllocatedCosts != 2000 || *r.CAC.Value != 1000 || r.CAC.Status != "declared_complete" || *r.LTV.Value != 8750 || *r.LTVToCAC != 8.75 {
		t.Fatal(r)
	}
	cmd := Command{Key: "economics-1", Operation: "record_economics", Economics: &in}
	out, e := s.Execute("manager", c, cmd)
	if e != nil {
		t.Fatal(e)
	}
	var saved EconomicsSnapshot
	if e = json.Unmarshal(out.Value, &saved); e != nil {
		t.Fatal(e)
	}
	replay, e := s.Execute("manager", c, cmd)
	if e != nil || !replay.Replayed {
		t.Fatal(replay, e)
	}
	// The same content with a different command key returns the original snapshot.
	cmd.Key = "economics-2"
	same, e := s.Execute("manager", c, cmd)
	if e != nil || string(same.Value) != string(out.Value) {
		t.Fatal(same, e)
	}
	in.Supersedes = saved.ID
	in.Costs[0].Amount = economicsAmount(3000)
	cmd.Key = "economics-correction"
	corrected, e := s.Execute("manager", c, cmd)
	if e != nil {
		t.Fatal(e)
	}
	var next EconomicsSnapshot
	json.Unmarshal(corrected.Value, &next)
	prior, e := s.EconomicsSnapshot(saved.ID)
	if e != nil || prior.AllocatedCosts != 2000 || next.AllocatedCosts != 4000 || next.ID == saved.ID {
		t.Fatal(prior, next, e)
	}
	// Reusing a retry key with a different economic intent must fail.
	*cmd.Economics.Costs[0].Amount++
	if _, e = s.Execute("manager", c, cmd); e != ErrKeyReuse {
		t.Fatal(e)
	}
}

func TestEconomicsRejectsAmbiguousAndInvalidInputs(t *testing.T) {
	now := time.Now().UTC()
	cases := map[string]func(*EconomicsInput){
		"missing category":   func(in *EconomicsInput) { in.Costs = in.Costs[:6] },
		"duplicate cost":     func(in *EconomicsInput) { in.Costs[1].ID = in.Costs[0].ID },
		"missing amount":     func(in *EconomicsInput) { in.Costs[0].Amount = nil },
		"missing allocation": func(in *EconomicsInput) { in.Costs[0].AcquisitionBPS = nil },
		"negative cost":      func(in *EconomicsInput) { in.Costs[0].Amount = economicsAmount(-1) },
		"missing census":     func(in *EconomicsInput) { in.AcquiredCustomers = nil },
		"incomplete":         func(in *EconomicsInput) { in.CoverageComplete = false },
		"missing evidence":   func(in *EconomicsInput) { in.ReconciliationRef = "" },
		"currency":           func(in *EconomicsInput) { in.Currency = "US$" },
		"future period":      func(in *EconomicsInput) { in.PeriodEnd = now.AddDate(0, 0, 1).Format("2006-01-02") },
		"empty period":       func(in *EconomicsInput) { in.PeriodEnd = in.PeriodStart },
		"missing retention":  func(in *EconomicsInput) { in.LTV.RetentionBPS = nil },
		"invalid margin":     func(in *EconomicsInput) { n := 10001; in.LTV.MarginBPS = &n },
		"long horizon":       func(in *EconomicsInput) { in.LTV.HorizonPeriods = 121 },
		"cost overflow": func(in *EconomicsInput) {
			bps := 10000
			in.Costs[0].Amount = economicsAmount(math.MaxInt64)
			in.Costs[1].Amount = economicsAmount(math.MaxInt64)
			in.Costs[1].AcquisitionBPS = &bps
		},
		"ltv overflow": func(in *EconomicsInput) {
			v := int64(math.MaxInt64)
			bps := 10000
			in.LTV.RevenuePerPeriod = &v
			in.LTV.RetentionBPS = &bps
			in.LTV.MarginBPS = &bps
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := economicsFixture()
			mutate(&in)
			if _, e := calculateEconomics(in, now); e == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
	in := economicsFixture()
	zero := 0
	in.AcquiredCustomers = &zero
	in.LTV.RetentionBPS = &zero
	r, e := calculateEconomics(in, now)
	if e != nil || r.CAC.Value != nil || r.LTVToCAC != nil || *r.LTV.Value != 5000 {
		t.Fatal(r, e)
	}
	in = economicsFixture()
	for i := range in.Costs {
		in.Costs[i].Amount = economicsAmount(0)
	}
	in.LTV = nil
	r, e = calculateEconomics(in, now)
	if e != nil || *r.CAC.Value != 0 || r.LTV.Value != nil || r.LTVToCAC != nil {
		t.Fatal(r, e)
	}
	in = economicsFixture()
	bps := 10000
	in.LTV.RetentionBPS = &bps
	in.LTV.DiscountBPS = &bps
	r, e = calculateEconomics(in, now)
	if e != nil || *r.LTV.Value != 8750 {
		t.Fatal(r, e)
	}
}

func TestEconomicsMigrationFrom14(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, e := s.DB.Exec("DROP TABLE economics_snapshots; PRAGMA user_version=14"); e != nil {
		t.Fatal(e)
	}
	// Reopen exercises the real transactional migration on an existing database.
	s.DB.Close()
	reopened, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.DB.Close()
	var version int
	if e = reopened.DB.QueryRow("PRAGMA user_version").Scan(&version); e != nil || version != SchemaVersion {
		t.Fatal(version, e)
	}
	if _, e = reopened.DB.Exec("SELECT id FROM economics_snapshots"); e != nil {
		t.Fatal(e)
	}
}
