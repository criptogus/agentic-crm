package crm

import (
	"math"
	"testing"
	"time"
)

func TestCommercialAnalyticsDenominatorsWindowsAndCurrencies(t *testing.T) {
	s, c, _ := ftStore(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	allowedIDs := map[string]bool{}
	save := func(id, customer, stage, cur string, amount int64, at time.Time) Deal {
		d, e := s.SaveWith(c.Effective(), Deal{Title: "Synthetic", EntityID: customer, Stage: stage, Currency: cur, Amount: amount})
		if e != nil {
			t.Fatal(e)
		}
		allowedIDs[d.ID] = true
		_, e = s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=?", at.Format(time.RFC3339Nano), d.ID)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	save("old", "native:a", "won", "USD", 10000, now.AddDate(0, 0, -100))
	save("repeat", "native:a", "won", "USD", 20000, now.AddDate(0, 0, -2))
	save("new", "native:b", "won", "USD", 30000, now.AddDate(0, 0, -1))
	save("today", "native:c", "won", "USD", 40000, now.Add(-time.Hour))
	save("eur", "native:e", "won", "EUR", 50000, now.AddDate(0, 0, -1))
	save("lost", "native:l", "lost", "USD", 1, now.AddDate(0, 0, -1))
	d := save("open", "native:o", "proposal", "USD", 60000, now.AddDate(0, 0, -10))
	d.Due = "2026-12-01"
	// Keep expected version; updating fields does not create a stage transition.
	_, e := s.SaveWith(c.Effective(), d)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	_, e = recordSpend(tx, SpendInput{Rows: []SpendRow{{Day: "2026-12-04", Platform: "meta", Currency: "USD", Amount: 6000}, {Day: "2026-12-05", Platform: "meta", Currency: "USD", Amount: 999}, {Day: "2026-12-06", Platform: "meta", Currency: "USD", Amount: 999}}})
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	allow := func(id string) bool { return allowedIDs[id] }
	r, e := s.CommercialReport("", 30, now, allow, "available")
	if e != nil {
		t.Fatal(e)
	}
	if r.CohortSize != 6 || r.CohortWon != 4 || r.CohortOpen != 1 || r.CohortLost != 1 || math.Abs(*r.Conversion.Value-4.0/6) > 1e-9 {
		t.Fatal(r)
	}
	if len(r.Ads) != 1 || r.Ads[0].Spend != 6000 {
		t.Fatal(r.Ads)
	}
	usd := r.Economics[1]
	eur := r.Economics[0]
	if usd.Currency != "USD" || usd.Customers != 3 || usd.NewCustomers != 2 || usd.RepeatCustomers != 1 || usd.RecordedWonRevenue != 100000 || usd.WindowWonRevenue != 90000 {
		t.Fatal(usd)
	}
	if usd.PaidAcquisitionCost.Denominator != 1 || *usd.PaidAcquisitionCost.Value != 6000 || usd.CAC.Value != nil || usd.LTV.Value != nil {
		t.Fatal(usd)
	}
	if eur.Currency != "EUR" || eur.PaidAcquisitionCost.Value != nil || eur.PaidAcquisitionCost.Status != "no_observations" {
		t.Fatal(eur)
	}
	if len(r.Funnel) != 1 || r.Funnel[0].Stale != 1 || r.Funnel[0].MissingNextAction != 1 || r.Funnel[0].Overdue != 1 {
		t.Fatal(r.Funnel)
	}
	r, e = s.CommercialReport("native:a", 30, now, allow, "available")
	if e != nil || len(r.Ads) != 0 || len(r.Economics) != 1 || r.Economics[0].PaidAcquisitionCost.Value != nil || r.Economics[0].Customers != 1 {
		t.Fatal(r, e)
	}
	r, e = s.CommercialReport("", 30, now, func(string) bool { return false }, "unavailable_partial_visibility")
	if e != nil || r.CohortSize != 0 || r.Conversion.Value != nil || len(r.Economics) != 0 || len(r.Ads) != 0 || len(r.Insights) != 0 {
		t.Fatal(r, e)
	}
}

func TestCommercialAnalyticsFailsOnOverflowAndInvalidWindow(t *testing.T) {
	s, c, _ := ftStore(t)
	now := time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		_, e := s.SaveWith(c.Effective(), Deal{Title: "Synthetic", EntityID: "native:" + id, Stage: "won", Currency: "USD", Amount: math.MaxInt64})
		if e != nil {
			t.Fatal(e)
		}
	}
	if _, e := s.CommercialReport("", 30, now.Add(time.Minute), nil, "not_requested"); e == nil {
		t.Fatal("overflow accepted")
	}
	for _, days := range []int{-1, 731} {
		if _, e := s.CommercialReport("", days, now, nil, "not_requested"); e == nil {
			t.Fatal("invalid window accepted")
		}
	}
}

func TestCommercialStageConversionDeduplicatesAndExcludesFuture(t *testing.T) {
	s, c, _ := ftStore(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	d, e := s.SaveWith(c.Effective(), Deal{Title: "Synthetic stage journey", Stage: "won", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.DB.Exec("DELETE FROM stage_history WHERE deal_id=?", d.ID)
	if e != nil {
		t.Fatal(e)
	}
	for i, v := range []struct{ stage, cat string }{{"lead", "open"}, {"proposal", "open"}, {"lead", "open"}, {"won", "won"}, {"future", "open"}} {
		at := now.AddDate(0, 0, i-4)
		if i == 4 {
			at = now.Add(time.Hour)
		}
		_, e = s.DB.Exec("INSERT INTO stage_history(deal_id,pipeline,from_stage,to_stage,category,at) VALUES(?,?,?,?,?,?)", d.ID, "custom", "", v.stage, v.cat, at.Format(time.RFC3339))
		if e != nil {
			t.Fatal(e)
		}
	}
	r, e := s.CommercialReport("", 30, now, func(id string) bool { return id == d.ID }, "not_requested")
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Funnel) != 2 {
		t.Fatal(r.Funnel)
	}
	for _, stage := range r.Funnel {
		if stage.Entrants != 1 || stage.ReachedWon != 1 || stage.Open != 0 || stage.Conversion.Value == nil || *stage.Conversion.Value != 1 {
			t.Fatal(stage)
		}
	}
}

func TestAcquisitionCurrencyUsesFirstWinEvent(t *testing.T) {
	s, c, _ := ftStore(t)
	now := time.Now().UTC()
	for i, cur := range []string{"USD", "EUR"} {
		d, e := s.SaveWith(c.Effective(), Deal{Title: "Multi currency", EntityID: "native:customer", Stage: "won", Currency: cur, Amount: 100})
		if e != nil {
			t.Fatal(e)
		}
		at := now.AddDate(0, 0, -2+i)
		if _, e = s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=?", at.Format(time.RFC3339Nano), d.ID); e != nil {
			t.Fatal(e)
		}
	}
	_, err := s.DB.Exec("INSERT INTO ad_spend(id,day,platform,campaign,ad_id,currency,amount) VALUES('synthetic',?,'meta','','','EUR',100)", now.AddDate(0, 0, -1).Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	r, e := s.CommercialReport("", 30, now, nil, "available")
	if e != nil {
		t.Fatal(e)
	}
	if r.Economics[0].PaidAcquisitionCost.Value != nil || r.Economics[0].PaidAcquisitionCost.Denominator != 0 {
		t.Fatal(r.Economics)
	}
	if len(r.Economics) != 2 || r.Economics[0].NewCustomers != 0 || r.Economics[1].NewCustomers != 1 {
		t.Fatal(r.Economics)
	}
}
