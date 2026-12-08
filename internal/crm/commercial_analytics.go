package crm

import (
	"errors"
	"sort"
	"strings"
	"time"
)

type AnalyticsMetric struct {
	Value       *float64 `json:"value"`
	Unit        string   `json:"unit"`
	Status      string   `json:"status"`
	Numerator   int64    `json:"numerator"`
	Denominator int      `json:"denominator"`
	Basis       string   `json:"basis"`
}

func analyticsRatio(n int64, d int, unit, basis string) AnalyticsMetric {
	m := AnalyticsMetric{Unit: unit, Status: "insufficient_data", Numerator: n, Denominator: d, Basis: basis}
	if d > 0 {
		v := float64(n) / float64(d)
		m.Value = &v
		m.Status = "observed"
	}
	return m
}

type CustomerEconomics struct {
	Currency            string          `json:"currency"`
	RecordedWonRevenue  int64           `json:"recorded_won_revenue_minor"`
	WindowWonRevenue    int64           `json:"window_won_revenue_minor"`
	Customers           int             `json:"customers"`
	NewCustomers        int             `json:"new_customers"`
	RepeatCustomers     int             `json:"repeat_customers"`
	ObservedValue       AnalyticsMetric `json:"observed_revenue_per_customer"`
	PaidAcquisitionCost AnalyticsMetric `json:"recorded_ad_spend_per_new_customer"`
	CAC                 AnalyticsMetric `json:"cac"`
	LTV                 AnalyticsMetric `json:"ltv"`
}
type FunnelAnalytics struct {
	Entrants          int             `json:"observed_entrants"`
	ReachedWon        int             `json:"later_reached_won"`
	Conversion        AnalyticsMetric `json:"observed_stage_to_win"`
	Pipeline          string          `json:"pipeline"`
	Stage             string          `json:"stage"`
	Open              int             `json:"open"`
	MissingNextAction int             `json:"missing_next_action"`
	Overdue           int             `json:"overdue"`
	Stale             int             `json:"stale"`
}
type AnalyticsInsight struct {
	Code        string `json:"code"`
	Area        string `json:"area"`
	Pipeline    string `json:"pipeline,omitempty"`
	Stage       string `json:"stage,omitempty"`
	Affected    int    `json:"affected"`
	Denominator int    `json:"denominator"`
	Suggestion  string `json:"suggestion"`
	Basis       string `json:"basis"`
}
type AdSpendSummary struct {
	Platform string `json:"platform"`
	Campaign string `json:"campaign,omitempty"`
	Currency string `json:"currency"`
	Spend    int64  `json:"spend_minor"`
}
type CommercialAnalytics struct {
	Customer    string              `json:"customer,omitempty"`
	WindowStart string              `json:"window_start"`
	WindowEnd   string              `json:"window_end"`
	CohortSize  int                 `json:"cohort_size"`
	CohortOpen  int                 `json:"cohort_open"`
	CohortWon   int                 `json:"cohort_won"`
	CohortLost  int                 `json:"cohort_lost"`
	Conversion  AnalyticsMetric     `json:"opportunity_cohort_conversion"`
	Economics   []CustomerEconomics `json:"economics"`
	Funnel      []FunnelAnalytics   `json:"funnel"`
	Ads         []AdSpendSummary    `json:"ads"`
	AdsStatus   string              `json:"ads_status"`
	Insights    []AnalyticsInsight  `json:"insights"`
	Truncated   bool                `json:"truncated"`
	Limitations []string            `json:"limitations"`
}

// CommercialReport uses persisted facts only. allow must already include both
// opportunity and entity visibility. Workspace ad costs require a complete view.
func (s *Store) CommercialReport(customer string, days int, now time.Time, allow func(string) bool, adsStatus string) (CommercialAnalytics, error) {
	if days == 0 {
		days = 90
	}
	if days < 1 || days > 730 {
		return CommercialAnalytics{}, errors.New("days 1..730")
	}
	end := now.UTC()
	start := end.AddDate(0, 0, -days)
	r := CommercialAnalytics{Customer: customer, WindowStart: start.Format(time.RFC3339Nano), WindowEnd: end.Format(time.RFC3339Nano), Economics: []CustomerEconomics{}, Funnel: []FunnelAnalytics{}, Ads: []AdSpendSummary{}, Insights: []AnalyticsInsight{}, AdsStatus: adsStatus, Limitations: []string{
		"Current visible opportunity state; amounts are booked won values, not collected revenue, margin or immutable contract/delivery facts.",
		"Cohort = opportunities first observed in stage history within the window. Open outcomes are unresolved, not failures; this is not lead or next-stage conversion.",
		"Observed customer value is recorded won revenue per linked customer, not predicted LTV. Unlinked won opportunities are excluded from customer economics.",
		"Ad costs use complete UTC days from the window start date through yesterday. No automatic provider collection, completeness assertion, currency conversion or customer-level ad allocation.",
		"Paid acquisition proxy excludes salaries, commissions and other sales/marketing costs. CAC and projected LTV remain unavailable without complete costs, retention and margin data.",
		"Stage alerts are deterministic review suggestions, not causal diagnoses or automatic budget changes. Stale means at least seven days since the latest recorded stage entry.",
	}}
	deals, e := s.Deals()
	if e != nil {
		return r, e
	}
	visible := map[string]Deal{}
	for _, d := range deals {
		if allow != nil && !allow(d.ID) {
			continue
		}
		if customer != "" && d.EntityID != customer {
			continue
		}
		visible[d.ID] = d
	}
	type history struct{ first, last, won time.Time }
	hs := map[string]history{}
	type step struct {
		pipeline, stage, category string
		at                        time.Time
	}
	paths := map[string][]step{}
	rows, e := s.DB.Query("SELECT deal_id,category,at,pipeline,to_stage FROM stage_history ORDER BY id")
	if e != nil {
		return r, e
	}
	for rows.Next() {
		var id, cat, at, pipeline, stage string
		if e = rows.Scan(&id, &cat, &at, &pipeline, &stage); e != nil {
			rows.Close()
			return r, e
		}
		if _, ok := visible[id]; !ok {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, at)
		if err != nil || t.After(end) {
			continue
		}
		t = t.UTC()
		paths[id] = append(paths[id], step{pipeline, stage, cat, t})
		h := hs[id]
		if h.first.IsZero() || t.Before(h.first) {
			h.first = t
		}
		if t.After(h.last) {
			h.last = t
		}
		if cat == "won" && (h.won.IsZero() || t.Before(h.won)) {
			h.won = t
		}
		hs[id] = h
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return r, e
	}
	firstWin := map[string]time.Time{}
	for id, d := range visible {
		h := hs[id]
		if d.EntityID != "" && !h.won.IsZero() {
			t, ok := firstWin[d.EntityID]
			if !ok || h.won.Before(t) {
				firstWin[d.EntityID] = h.won
			}
		}
	}
	type currencyAcc struct {
		CustomerEconomics
		counts  map[string]int
		new     map[string]bool
		paidNew map[string]bool
	}
	currencies := map[string]*currencyAcc{}
	get := func(cur string) *currencyAcc {
		if currencies[cur] == nil {
			currencies[cur] = &currencyAcc{CustomerEconomics: CustomerEconomics{Currency: cur}, counts: map[string]int{}, new: map[string]bool{}, paidNew: map[string]bool{}}
		}
		return currencies[cur]
	}
	stages := map[string]*FunnelAnalytics{}
	var arithmetic revenueArithmetic
	for id, d := range visible {
		h := hs[id]
		cat := categoryOf(d)
		if !h.first.IsZero() && !h.first.Before(start) {
			r.CohortSize++
			switch cat {
			case "won":
				r.CohortWon++
			case "lost":
				r.CohortLost++
			default:
				r.CohortOpen++
			}
		}
		if cat == "won" && d.EntityID != "" && !h.won.IsZero() {
			a := get(d.Currency)
			a.RecordedWonRevenue = arithmetic.add(a.RecordedWonRevenue, d.Amount)
			a.counts[d.EntityID]++
			if !h.won.Before(start) {
				a.WindowWonRevenue = arithmetic.add(a.WindowWonRevenue, d.Amount)
			}
			if t := firstWin[d.EntityID]; !t.IsZero() && h.won.Equal(t) && !t.Before(start) {
				a.new[d.EntityID] = true
			}
			if t := firstWin[d.EntityID]; !t.IsZero() && h.won.Equal(t) && t.Format("2006-01-02") >= start.Format("2006-01-02") && t.Format("2006-01-02") < end.Format("2006-01-02") {
				a.paidNew[d.EntityID] = true
			}
		}
		if cat != "open" {
			continue
		}
		key := pipelineOf(d) + "\x00" + d.Stage
		if stages[key] == nil {
			stages[key] = &FunnelAnalytics{Pipeline: pipelineOf(d), Stage: d.Stage}
		}
		st := stages[key]
		st.Open++
		if strings.TrimSpace(d.NextAction) == "" {
			st.MissingNextAction++
		}
		if due, err := time.Parse("2006-01-02", d.Due); err == nil && due.Format("2006-01-02") < end.Format("2006-01-02") {
			st.Overdue++
		}
		if !h.last.IsZero() && end.Sub(h.last) >= 7*24*time.Hour {
			st.Stale++
		}
	}
	for _, path := range paths {
		sort.SliceStable(path, func(i, j int) bool { return path[i].at.Before(path[j].at) })
		entered, won := map[string]bool{}, map[string]bool{}
		for i, entry := range path {
			if entry.category != "open" || entry.at.Before(start) {
				continue
			}
			key := entry.pipeline + "\x00" + entry.stage
			if stages[key] == nil {
				stages[key] = &FunnelAnalytics{Pipeline: entry.pipeline, Stage: entry.stage}
			}
			if !entered[key] {
				stages[key].Entrants++
				entered[key] = true
			}
			if !won[key] {
				for _, later := range path[i+1:] {
					if later.category == "won" {
						stages[key].ReachedWon++
						won[key] = true
						break
					}
				}
			}
		}
	}
	spend := map[string]int64{}
	spendPresent := map[string]bool{}
	if adsStatus == "available" && customer == "" {
		ads := map[string]*AdSpendSummary{}
		rows, e = s.DB.Query("SELECT platform,campaign,currency,amount FROM ad_spend WHERE day>=? AND day<? ORDER BY day,id", start.Format("2006-01-02"), end.Format("2006-01-02"))
		if e != nil {
			return r, e
		}
		for rows.Next() {
			var platform, camp, cur string
			var amount int64
			if e = rows.Scan(&platform, &camp, &cur, &amount); e != nil {
				rows.Close()
				return r, e
			}
			key := platform + "\x00" + camp + "\x00" + cur
			if ads[key] == nil {
				ads[key] = &AdSpendSummary{Platform: platform, Campaign: camp, Currency: cur}
			}
			ads[key].Spend = arithmetic.add(ads[key].Spend, amount)
			spend[cur] = arithmetic.add(spend[cur], amount)
			spendPresent[cur] = true
			get(cur)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return r, e
		}
		for _, a := range ads {
			r.Ads = append(r.Ads, *a)
		}
		if len(r.Ads) == 0 {
			r.AdsStatus = "no_observations"
		}
	}
	if customer != "" {
		r.AdsStatus = "unavailable_customer_cost_allocation"
	}
	if arithmetic.err != nil {
		return r, arithmetic.err
	}
	for _, a := range currencies {
		a.Customers = len(a.counts)
		a.NewCustomers = len(a.new)
		for _, n := range a.counts {
			if n > 1 {
				a.RepeatCustomers++
			}
		}
		a.ObservedValue = analyticsRatio(a.RecordedWonRevenue, a.Customers, "minor_currency_per_customer", "current won opportunities, full recorded history, distinct linked customers per currency")
		a.PaidAcquisitionCost = AnalyticsMetric{Unit: "minor_currency_per_customer", Status: r.AdsStatus, Basis: "recorded ad spend / first observed won customers in the same currency and completed UTC-day window; partial-cost period proxy, not full CAC"}
		if r.AdsStatus == "available" && spendPresent[a.Currency] {
			a.PaidAcquisitionCost = analyticsRatio(spend[a.Currency], len(a.paidNew), "minor_currency_per_customer", a.PaidAcquisitionCost.Basis)
			a.PaidAcquisitionCost.Status = "partial_cost_proxy"
			if len(a.paidNew) == 0 {
				a.PaidAcquisitionCost.Status = "insufficient_data"
			}
		}
		if r.AdsStatus == "available" && !spendPresent[a.Currency] {
			a.PaidAcquisitionCost.Status = "no_observations"
		}
		a.CAC = AnalyticsMetric{Unit: "minor_currency_per_customer", Status: "unavailable_complete_acquisition_costs", Basis: "requires complete sales and marketing costs and validated acquisition cohort"}
		a.LTV = AnalyticsMetric{Unit: "minor_currency_per_customer", Status: "unavailable_retention_and_margin", Basis: "projected lifetime contribution requires retention/churn, margin and horizon assumptions"}
		r.Economics = append(r.Economics, a.CustomerEconomics)
	}
	r.Conversion = analyticsRatio(int64(r.CohortWon), r.CohortSize, "ratio", "current won / first-observed opportunity cohort; unresolved open opportunities included")
	for _, st := range stages {
		st.Conversion = analyticsRatio(int64(st.ReachedWon), st.Entrants, "ratio", "distinct visible opportunities entering this open stage in the window and later recorded won by window end; unresolved outcomes remain in denominator, not a causal stage effect")
		if st.Entrants >= 10 && st.ReachedWon*5 < st.Entrants {
			r.Insights = append(r.Insights, AnalyticsInsight{Code: "review_stage_conversion", Area: "sales", Pipeline: st.Pipeline, Stage: st.Stage, Affected: st.ReachedWon, Denominator: st.Entrants, Suggestion: "Review qualification, objections and stage exit criteria; compare cohort age and open outcomes before changing the process.", Basis: "observed stage-to-win share below 20% with at least 10 entrants; right-censored, not a failure rate"})
		}
		r.Funnel = append(r.Funnel, *st)
		for _, v := range []struct {
			code       string
			n          int
			suggestion string
		}{{"missing_next_action", st.MissingNextAction, "Review qualification and agree a concrete next step with an owner."}, {"overdue_follow_up", st.Overdue, "Review overdue follow-ups and workload before scheduling contact."}, {"stale_stage", st.Stale, "Review exit criteria, unresolved objections and stakeholder alignment; verify whether the stage is current."}} {
			if v.n > 0 {
				r.Insights = append(r.Insights, AnalyticsInsight{Code: v.code, Area: "sales", Pipeline: st.Pipeline, Stage: st.Stage, Affected: v.n, Denominator: st.Open, Suggestion: v.suggestion, Basis: "current visible open opportunities; inspect evidence before acting"})
			}
		}
	}
	if r.AdsStatus == "no_observations" {
		r.Insights = append(r.Insights, AnalyticsInsight{Code: "missing_ad_spend", Area: "marketing", Suggestion: "Import authorized provider spend and verify date/currency coverage before comparing acquisition costs.", Basis: "no spend rows in the completed-day window; does not prove no advertising"})
	}
	if len(r.Ads) > 0 {
		r.Insights = append(r.Insights, AnalyticsInsight{Code: "validate_paid_attribution", Area: "marketing", Affected: len(r.Ads), Denominator: len(r.Ads), Suggestion: "Compare campaigns with crm_marketing attribution and verify touches, provider coverage and outcomes before changing budgets.", Basis: "recorded spend exists; spend alone cannot diagnose creative, audience or landing-page performance"})
	}
	sort.Slice(r.Economics, func(i, j int) bool { return r.Economics[i].Currency < r.Economics[j].Currency })
	sort.Slice(r.Funnel, func(i, j int) bool {
		return r.Funnel[i].Pipeline+"\x00"+r.Funnel[i].Stage < r.Funnel[j].Pipeline+"\x00"+r.Funnel[j].Stage
	})
	sort.Slice(r.Ads, func(i, j int) bool {
		a, b := r.Ads[i], r.Ads[j]
		return a.Platform+"\x00"+a.Campaign+"\x00"+a.Currency < b.Platform+"\x00"+b.Campaign+"\x00"+b.Currency
	})
	sort.Slice(r.Insights, func(i, j int) bool {
		a, b := r.Insights[i], r.Insights[j]
		return a.Area+a.Pipeline+"\x00"+a.Stage+a.Code < b.Area+b.Pipeline+"\x00"+b.Stage+b.Code
	})
	if len(r.Ads) > 100 {
		r.Ads = r.Ads[:100]
		r.Truncated = true
	}
	if len(r.Funnel) > 100 {
		r.Funnel = r.Funnel[:100]
		r.Truncated = true
	}
	if len(r.Insights) > 100 {
		r.Insights = r.Insights[:100]
		r.Truncated = true
	}
	return r, nil
}
