package crm

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func revenueConfig() Config {
	c := catalogConfig()
	c.Products = []Product{
		{ID: "keynote", Name: "Keynote", PriceMin: 100000, Currency: "BRL"},
		{ID: "license", Name: "License", PriceMin: 12000, Currency: "BRL", Recurring: true, Interval: "year"},
		{ID: "seat", Name: "Seat", PriceMin: 1000, Currency: "BRL", Recurring: true},
	}
	return c
}

func TestLineItemsQuotesAndApproval(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	d, e := exec[Deal](t, s, "sales", c, Command{Key: "d", Operation: "save_opportunity", Opportunity: &Deal{Title: "Acme", Stage: "proposal", Currency: "BRL",
		LineItems: []LineItem{{Product: "keynote", DiscountBps: 1000}, {Product: "seat", Quantity: 10}}, CloseDate: "2999-01-15", ForecastCategory: "commit"}})
	if e != nil {
		t.Fatal(e)
	}
	if d.Amount != 90000+10000 || len(d.Products) != 2 || d.LineItems[0].Total != 90000 {
		t.Fatalf("pricing wrong: %+v", d)
	}
	if _, e = exec[Deal](t, s, "sales", c, Command{Key: "bad", Operation: "save_opportunity", Opportunity: &Deal{Title: "X", Stage: "lead", Currency: "USD", LineItems: []LineItem{{Product: "keynote"}}}}); e == nil {
		t.Fatal("currency mismatch accepted")
	}
	if _, e = exec[Deal](t, s, "sales", c, Command{Key: "bad2", Operation: "save_opportunity", Opportunity: &Deal{Title: "X", Stage: "lead", Currency: "BRL", ForecastCategory: "maybe"}}); e == nil {
		t.Fatal("bad forecast category accepted")
	}
	q, e := exec[Quote](t, s, "sales", c, Command{Key: "q1", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID, Terms: "50% upfront"}})
	if e != nil || q.State != "approved" || q.Total != d.Amount || q.Monthly != 10000 || q.Version != 1 {
		t.Fatalf("%+v %v", q, e)
	}
	if _, e = exec[Quote](t, s, "sales", c, Command{Key: "acc-early", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q.ID, Status: "accepted", ReceiptRef: "x"}}); e == nil {
		t.Fatal("accepted before sent")
	}
	// A deeper discount needs a recorded human approval of this exact version.
	d.LineItems[0].DiscountBps = 3000
	if d, e = exec[Deal](t, s, "sales", c, Command{Key: "d2", Operation: "save_opportunity", Opportunity: &d}); e != nil {
		t.Fatal(e)
	}
	q2, e := exec[Quote](t, s, "sales", c, Command{Key: "q2", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID}})
	if e != nil || q2.State != "awaiting_approval" || q2.Version != 2 {
		t.Fatalf("%+v %v", q2, e)
	}
	if old, _ := s.Quote(q.ID); old.State != "superseded" {
		t.Fatal("previous version not superseded", old.State)
	}
	if _, e = exec[Quote](t, s, "sales", c, Command{Key: "send-early", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q2.ID, Status: "sent"}}); e == nil {
		t.Fatal("sent without approval")
	}
	if _, e = exec[Quote](t, s, "sales", c, Command{Key: "ap0", Operation: "decide_quote", QuoteDecision: &QuoteApprovalInput{QuoteID: q2.ID, PayloadHash: "x", Decision: "approve", Note: "ok"}}); e == nil {
		t.Fatal("wrong hash accepted")
	}
	if _, e = exec[Quote](t, s, "sales", c, Command{Key: "ap1", Operation: "decide_quote", QuoteDecision: &QuoteApprovalInput{QuoteID: q2.ID, PayloadHash: q2.PayloadHash, Decision: "approve", Note: "Gus said yes in chat"}}); e != nil {
		t.Fatal(e)
	}
	exec[Quote](t, s, "sales", c, Command{Key: "s", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q2.ID, Status: "sent", ReceiptRef: "mail:1"}})
	if _, e = exec[Quote](t, s, "sales", c, Command{Key: "a-noproof", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q2.ID, Status: "accepted"}}); e == nil {
		t.Fatal("acceptance without proof")
	}
	acc, e := exec[Quote](t, s, "sales", c, Command{Key: "a", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q2.ID, Status: "accepted", ReceiptRef: "sign:42"}})
	if e != nil || acc.State != "accepted" {
		t.Fatal(acc, e)
	}
	// Separate approver mode forbids self-approval.
	c.Execution.RequireSeparateApprover = true
	q3, _ := exec[Quote](t, s, "sales", c, Command{Key: "q3", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID}})
	if _, e = exec[Quote](t, s, "sales", c, Command{Key: "ap3", Operation: "decide_quote", QuoteDecision: &QuoteApprovalInput{QuoteID: q3.ID, PayloadHash: q3.PayloadHash, Decision: "approve", Note: "me"}}); !errors.Is(e, ErrOwnership) {
		t.Fatal("self approval allowed in strict mode", e)
	}
}

func TestForecastSnapshotsAndAccuracy(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	now := time.Now().UTC()
	this := now.Format("2006-01") + "-28"
	next := now.AddDate(0, 1, 0).Format("2006-01") + "-10"
	c.Revenue.Quotas = []Quota{{Month: now.Format("2006-01"), Currency: "BRL", Amount: 400000}}
	mk := func(key, title, close, fc string, amt int64) Deal {
		d, e := exec[Deal](t, s, "sales", c, Command{Key: key, Operation: "save_opportunity", Opportunity: &Deal{Title: title, Owner: "sales", Stage: "proposal", Currency: "BRL", Amount: amt, CloseDate: close, ForecastCategory: fc}})
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	a := mk("a", "A", this, "commit", 200000)
	mk("b", "B", next, "best_case", 100000)
	mk("c", "C", "", "", 50000)
	won := mk("w", "W", this, "", 100000)
	won.Stage = "won"
	exec[Deal](t, s, "sales", c, Command{Key: "w2", Operation: "save_opportunity", Opportunity: &won})
	// Push A's close date twice.
	for i, dt := range []string{now.AddDate(0, 0, 40).Format("2006-01-02"), now.AddDate(0, 0, 50).Format("2006-01-02")} {
		a.CloseDate = dt
		var e error
		if a, e = exec[Deal](t, s, "sales", c, Command{Key: "push" + string(rune('0'+i)), Operation: "save_opportunity", Opportunity: &a}); e != nil {
			t.Fatal(e)
		}
	}
	a.CloseDate = this
	a, _ = exec[Deal](t, s, "sales", c, Command{Key: "pull", Operation: "save_opportunity", Opportunity: &a})
	f, e := s.Forecast(c, nil, 2, "", now)
	if e != nil {
		t.Fatal(e)
	}
	if len(f.Months) != 2 || f.Months[0].Commit != 200000 || f.Months[0].Won != 100000 || f.Months[0].Quota != 400000 || *f.Months[0].Attainment != 25 || f.Months[0].Gap != 300000 {
		t.Fatalf("%+v", f.Months)
	}
	if f.Months[1].BestCase != 100000 || f.Months[1].Weighted != 50000 || len(f.Unscheduled) != 1 {
		t.Fatalf("%+v %+v", f.Months[1], f.Unscheduled)
	}
	reasons := map[string]bool{}
	for _, r := range f.Risks {
		reasons[r.Title+":"+r.Reason[:8]] = true
	}
	if !reasons["A:close_da"] || !reasons["C:no close"] {
		t.Fatalf("risks %+v", f.Risks)
	}
	if len(f.ByOwner["sales"]) == 0 {
		t.Fatal("no owner breakdown")
	}
	r, e := exec[map[string]any](t, s, "mgr", c, Command{Key: "snap", Operation: "snapshot_forecast", Snapshot: &SnapshotInput{Months: 2}})
	if e != nil || r["rows_saved"].(float64) < 2 {
		t.Fatal(r, e)
	}
	r, _ = exec[map[string]any](t, s, "mgr", c, Command{Key: "snap2", Operation: "snapshot_forecast", Snapshot: &SnapshotInput{Months: 2}})
	if r["rows_saved"].(float64) != 0 {
		t.Fatal("second snapshot in the same week saved rows")
	}
	// Accuracy: pretend the snapshot belongs to a finished month with known wins.
	s.DB.Exec("UPDATE forecast_snapshots SET month='2000-01' WHERE month=?", now.Format("2006-01"))
	acc, e := s.ForecastAccuracy(nil, now)
	if e != nil || len(acc) == 0 || acc[0].Month != "2000-01" {
		t.Fatal(acc, e)
	}
}

func TestChannelClassification(t *testing.T) {
	cases := map[string]Touch{
		"paid_search":    {Kind: "visit", Source: "google", Medium: "cpc"},
		"paid_social":    {Kind: "visit", Source: "facebook", Medium: "paid_social"},
		"organic_search": {Kind: "visit", Referrer: "https://www.google.com/"},
		"organic_social": {Kind: "visit", Referrer: "https://www.linkedin.com/feed"},
		"email":          {Kind: "visit", Source: "newsletter", Medium: "email"},
		"referral":       {Kind: "visit", Referrer: "https://blog.example.com/post"},
		"direct":         {Kind: "visit"},
		"display":        {Kind: "visit", Medium: "display"},
	}
	for want, tc := range cases {
		if got := Channel(tc); got != want {
			t.Errorf("%s: got %s for %+v", want, got, tc)
		}
	}
	if Channel(Touch{Kind: "visit", ClickID: "fb.1.abc", Platform: "meta"}) != "paid_social" || Channel(Touch{Kind: "visit", ClickID: "Cj0KCQ", Platform: "google_ads"}) != "paid_search" {
		t.Error("click ids misclassified")
	}
}

func TestCaptureStitchingAttributionAndErase(t *testing.T) {
	ws := t.TempDir()
	if e := Init(ws); e != nil {
		t.Fatal(e)
	}
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	c.Products = revenueConfig().Products
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	ga := &ExternalID{Platform: "ga4", ID: "123.456"}
	// Anonymous history from Google Analytics before the form.
	if _, e := exec[map[string]any](t, s, "lead", c, Command{Key: "t0", Operation: "record_touches", Touches: &TouchesInput{Touches: []Touch{
		{ExternalID: ga, Kind: "ad_click", At: "2026-11-01T10:00:00Z", Source: "google", Medium: "cpc", Campaign: "brand", AdID: "ad-7", ClickID: "Cj0", LandingPage: "https://site.test/?utm_source=google&email=ana@x.test"},
		{ExternalID: ga, Kind: "pricing_view", At: "2026-11-02T10:00:00Z"},
	}}}); e != nil {
		t.Fatal(e)
	}
	out, e := exec[map[string]any](t, s, "lead", c, Command{Key: "cap", Operation: "capture_lead", Capture: &CaptureInput{Recipient: "Ana@X.test", Title: "Acme demo", Currency: "BRL",
		Consent: &Consent{Marketing: true, Text: "I agree to receive emails"}, ExternalIDs: []ExternalID{*ga},
		Touch: Touch{Kind: "demo_request", At: "2026-11-03T10:00:00Z", Source: "linkedin", Medium: "social"}}})
	if e != nil || out["status"] != "new_opportunity" || out["touches"].(float64) != 3 {
		t.Fatal(out, e)
	}
	first := out["first_touch"].(map[string]any)
	if first["channel"] != "paid_search" || first["ad_id"] != "ad-7" || first["landing_page"] != "https://site.test/?utm_source=google" {
		t.Fatalf("first touch %+v", first)
	}
	opp := out["opportunity"].(map[string]any)["id"].(string)
	// Same person again: no duplicate opportunity.
	out2, _ := exec[map[string]any](t, s, "lead", c, Command{Key: "cap2", Operation: "capture_lead", Capture: &CaptureInput{Recipient: "ana@x.test", Title: "again", Touch: Touch{At: "2026-11-04T10:00:00Z"}}})
	if out2["status"] != "existing_opportunity" {
		t.Fatal(out2)
	}
	path, _ := s.OpportunityPath(opp)
	if len(path.Touches) != 4 || path.First.Channel != "paid_search" || path.Last.Kind != "form" {
		t.Fatalf("%+v", path)
	}
	// Spend and attribution after the deal is won.
	exec[map[string]any](t, s, "mkt", c, Command{Key: "sp", Operation: "record_spend", Spend: &SpendInput{Rows: []SpendRow{{Day: time.Now().UTC().Format("2006-01-02"), Platform: "google_ads", Campaign: "brand", AdID: "ad-7", Currency: "BRL", Amount: 20000}}}})
	d, _ := dealFrom(s.DB, opp)
	d.Stage, d.Amount = "won", 100000
	if _, e = exec[Deal](t, s, "lead", c, Command{Key: "win", Operation: "save_opportunity", Opportunity: &d}); e != nil {
		t.Fatal(e)
	}
	now, _ := time.Parse(time.RFC3339, "2026-11-04T12:00:00Z")
	rep, e := s.Attribution(nil, "first", "channel", 365, time.Now().UTC())
	if e != nil {
		t.Fatal(e)
	}
	row := map[string]AttributionRow{}
	for _, r := range rep.Rows {
		row[r.Group] = r
	}
	if row["paid_search"].Won != 1 || row["paid_search"].Revenue["BRL"] != 100000 || row["paid_search"].Spend["BRL"] != 20000 || row["paid_search"].ROAS["BRL"] != 5 {
		t.Fatalf("%+v", rep.Rows)
	}
	lin, _ := s.Attribution(nil, "linear", "channel", 365, time.Now().UTC())
	sum := 0.0
	for _, r := range lin.Rows {
		sum += r.Revenue["BRL"]
	}
	if sum < 99999 || sum > 100001 {
		t.Fatalf("linear credit must add up: %v %+v", sum, lin.Rows)
	}
	eng, _ := s.Engagement(c, nil, false, 10, now)
	leads := eng["leads"].([]LeadScore)
	if len(leads) != 1 || !leads[0].MQL || !leads[0].Consent {
		t.Fatalf("%+v", leads)
	}
	// Erasure removes every marketing row of the person.
	res, e := SubjectErase(s, c, SubjectSelector{Email: "ana@x.test"})
	if e != nil || res.MarketingRowsDeleted < 5 {
		t.Fatal(res, e)
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM touches").Scan(&n)
	if n != 0 {
		t.Fatal("touches survived erasure", n)
	}
}

func TestSegmentsAndJourneys(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	exec[map[string]any](t, s, "lead", c, Command{Key: "c1", Operation: "capture_lead", Capture: &CaptureInput{Recipient: "a@x.test", Title: "A", Consent: &Consent{Marketing: true}, Touch: Touch{Source: "google", Medium: "cpc"}}})
	exec[map[string]any](t, s, "lead", c, Command{Key: "c2", Operation: "capture_lead", Capture: &CaptureInput{Recipient: "b@x.test", Title: "B", Touch: Touch{Referrer: "https://news.test/"}}})
	if _, e := exec[SavedSegment](t, s, "mkt", c, Command{Key: "sg", Operation: "save_segment", Segment: &SavedSegment{ID: "paid_open", Name: "Paid leads", Filter: SegmentFilter{Categories: []string{"open"}, FirstChannels: []string{"paid_search"}}}}); e != nil {
		t.Fatal(e)
	}
	segs, _ := s.Segments()
	m, e := s.RunSegment(c, nil, segs[0].Filter, time.Now())
	if e != nil || len(m) != 1 || m[0].Title != "A" {
		t.Fatal(m, e)
	}
	if _, e = exec[Journey](t, s, "mkt", c, Command{Key: "j", Operation: "save_journey", Journey: &Journey{ID: "nurture", Name: "Nurture", Steps: []JourneyStep{{WaitDays: 0, Channel: "email", Purpose: "Send the case study"}, {WaitDays: 3, Channel: "email", Purpose: "Offer a call"}}}}); e != nil {
		t.Fatal(e)
	}
	if _, e = exec[map[string]any](t, s, "mkt", c, Command{Key: "e-b", Operation: "enroll_journey", Enroll: &EnrollInput{JourneyID: "nurture", Recipient: "b@x.test"}}); !errors.Is(e, ErrNoConsent) {
		t.Fatal("enrolled without consent", e)
	}
	en, e := exec[map[string]any](t, s, "mkt", c, Command{Key: "e-a", Operation: "enroll_journey", Enroll: &EnrollInput{JourneyID: "nurture", Recipient: "a@x.test"}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = exec[map[string]any](t, s, "mkt", c, Command{Key: "e-a2", Operation: "enroll_journey", Enroll: &EnrollInput{JourneyID: "nurture", Recipient: "a@x.test"}}); e == nil {
		t.Fatal("double enrollment")
	}
	due, _ := s.JourneySteps(nil, time.Now().Add(time.Minute))
	steps := due["due"].([]DueStep)
	if len(steps) != 1 || steps[0].Step != 1 || steps[0].Recipient != "a@x.test" {
		t.Fatal(steps)
	}
	adv, e := exec[map[string]any](t, s, "mkt", c, Command{Key: "adv", Operation: "advance_journey", Advance: &AdvanceInput{EnrollmentID: en["enrollment_id"].(string), Skip: true}})
	if e != nil || adv["next_step"].(float64) != 2 {
		t.Fatal(adv, e)
	}
	if due, _ = s.JourneySteps(nil, time.Now().Add(time.Minute)); len(due["due"].([]DueStep)) != 0 {
		t.Fatal("step 2 due before its wait")
	}
	// An opt-out forces exit.
	exec[map[string]any](t, s, "mkt", c, Command{Key: "oo", Operation: "record_optout", OptOut: &OptOutInput{Recipient: "a@x.test"}})
	due, _ = s.JourneySteps(nil, time.Now().AddDate(0, 0, 4))
	if len(due["must_exit"].([]map[string]string)) != 1 {
		t.Fatal(due)
	}
}
