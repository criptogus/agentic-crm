package crm

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestRevenueExactArithmeticAndOverflow(t *testing.T) {
	c := revenueConfig()
	price := int64(2000000000000000)
	d := Deal{Currency: "BRL", LineItems: []LineItem{{Product: "keynote", Quantity: 1, UnitPrice: &price}}}
	if err := c.priceLineItems(&d); err != nil || d.Amount != price {
		t.Fatalf("amount %d: %v", d.Amount, err)
	}
	price = math.MaxInt64
	d.LineItems = []LineItem{{Product: "keynote", Quantity: 2, UnitPrice: &price, DiscountBps: 5000}}
	if err := c.priceLineItems(&d); err != nil || d.Amount != price {
		t.Fatalf("discounted amount %d: %v", d.Amount, err)
	}
	d.LineItems[0].DiscountBps = 0
	if err := c.priceLineItems(&d); err == nil {
		t.Fatal("accepted overflowing line")
	}
	d.LineItems = []LineItem{{Product: "keynote", Quantity: 1, UnitPrice: &price}, {Product: "keynote", Quantity: 1, UnitPrice: &price}}
	if err := c.priceLineItems(&d); err == nil {
		t.Fatal("accepted overflowing sum")
	}
	if _, err := c.monthlyRecurring(Deal{LineItems: []LineItem{{Product: "seat", Total: math.MaxInt64}, {Product: "seat", Total: 1}}}); err == nil {
		t.Fatal("accepted recurring overflow")
	}
	s, _, _ := ftStore(t)
	now := time.Now().UTC()
	for _, name := range []string{"one", "two"} {
		_, err := s.SaveWith(c.Effective(), Deal{Title: name, Stage: "proposal", Amount: math.MaxInt64, Currency: "BRL", CloseDate: now.Format("2006-01-02")})
		if err != nil {
			t.Fatal(err)
		}
		if name == "one" {
			f, err := s.Forecast(c, nil, 1, "", now)
			if err != nil || len(f.Months) != 1 || f.Months[0].Weighted <= 0 || f.Months[0].Pipeline != math.MaxInt64 {
				t.Fatalf("large valid forecast: %+v %v", f, err)
			}
		}
	}
	if _, err := s.Forecast(c, nil, 1, "", now); err == nil {
		t.Fatal("accepted overflowing forecast aggregate")
	}
}

func TestRevenueAccuracyVisibilityAndUnassigned(t *testing.T) {
	s, c, _ := ftStore(t)
	now := time.Now().UTC()
	d, err := s.SaveWith(c.Effective(), Deal{Title: "Unassigned win", Stage: "won", Amount: 100, Currency: "BRL"})
	if err != nil {
		t.Fatal(err)
	}
	wonMonth := month(s.wonAt(d))
	_, err = s.DB.Exec("INSERT INTO forecast_snapshots(week,month,owner,currency,pipeline,weighted,best_case,commit_amount,at) VALUES(?,?,?,?,?,?,?,?,?)", "2000-W01", wonMonth, "", "BRL", 100, 100, 100, 100, now.Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	future := now.AddDate(0, 2, 0)
	rows, err := s.ForecastAccuracy(nil, future)
	if err != nil || len(rows) != 1 || rows[0].Won != 100 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	for _, visible := range []bool{false, true} {
		if _, err := s.ForecastAccuracy(func(string) bool { return visible }, future); err == nil {
			t.Fatal("restricted caller received historical aggregates")
		}
	}
}

func TestQuoteTransactionalVisibilityAndEvidence(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	d, err := exec[Deal](t, s, "north", c, Command{Key: "deal", Operation: "save_opportunity", Opportunity: &Deal{Title: "Quote", Owner: "north", Stage: "proposal", Currency: "BRL", LineItems: []LineItem{{Product: "keynote", DiscountBps: 3000}}}})
	if err != nil {
		t.Fatal(err)
	}
	q, err := exec[Quote](t, s, "north", c, Command{Key: "quote", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID}})
	if err != nil {
		t.Fatal(err)
	}
	deny := func(string) bool { return false }
	commands := []Command{
		{Key: "hidden-new", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID}},
		{Key: "hidden-decide", Operation: "decide_quote", QuoteDecision: &QuoteApprovalInput{QuoteID: q.ID, PayloadHash: q.PayloadHash, Decision: "approve", Note: "confirmed"}},
		{Key: "hidden-status", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q.ID, Status: "sent"}},
	}
	for _, cmd := range commands {
		if _, err = s.ExecuteVisible("north", c, cmd, false, deny, nil); !errors.Is(err, ErrNotVisible) {
			t.Fatalf("%s: %v", cmd.Operation, err)
		}
	}
	_, err = exec[Quote](t, s, "north", c, Command{Key: "approve", Operation: "decide_quote", QuoteDecision: &QuoteApprovalInput{QuoteID: q.ID, PayloadHash: q.PayloadHash, Decision: "approve", Note: "confirmed"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = exec[Quote](t, s, "north", c, Command{Key: "sent", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q.ID, Status: "sent"}})
	if err != nil {
		t.Fatal(err)
	}
	src, err := exec[Source](t, s, "south", c, Command{Key: "private", Operation: "record_source", Source: &SourceInput{Kind: "message", ExternalRef: "private-quote", Visibility: "private", OccurredAt: time.Now().UTC().Format(time.RFC3339), Text: "Synthetic acceptance"}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := Command{Key: "accept", Operation: "update_quote", QuoteUpdate: &QuoteUpdateInput{QuoteID: q.ID, Status: "accepted", SourceID: src.ID}}
	if _, err = s.ExecuteVisible("north", c, cmd, false, func(string) bool { return true }, func(Source) bool { return false }); !errors.Is(err, ErrNotVisible) {
		t.Fatal("private source accepted", err)
	}
	persisted, _ := s.Quote(q.ID)
	if persisted.State != "sent" {
		t.Fatal("rejected update changed quote")
	}
}

func TestForecastQuotasRespectOpportunityVisibility(t *testing.T) {
	s, c, _ := ftStore(t)
	now := time.Now().UTC()
	d, err := s.SaveWith(c.Effective(), Deal{Title: "Visible", Owner: "north", Stage: "lead", Currency: "USD", Amount: 100, CloseDate: now.Format("2006-01-02")})
	if err != nil {
		t.Fatal(err)
	}
	c.Revenue.Quotas = []Quota{{Owner: "north", Month: month(now), Currency: "USD", Amount: 200}, {Owner: "south", Month: month(now), Currency: "USD", Amount: 999}, {Month: month(now), Currency: "USD", Amount: 1199}}
	f, err := s.Forecast(c, func(id string) bool { return id == d.ID }, 1, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := f.ByOwner["south"]; exists {
		t.Fatal("hidden owner quota exposed")
	}
	if len(f.Months) != 1 || f.Months[0].Quota != 0 || f.ByOwner["north"][0].Quota != 200 {
		t.Fatalf("partial pipeline quota: %+v", f)
	}
}
