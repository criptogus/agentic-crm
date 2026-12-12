package crm

import (
	"testing"
	"time"
)

func TestOrderedOfferWindows(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.AddDate(0, 0, 100)
	customers := []map[string]time.Time{
		{"a": start, "b": start.AddDate(0, 0, 30)},
		{"a": start, "b": start.AddDate(0, 0, 31)},
		{"a": start},
		{"a": start, "b": start},
		{"a": start, "b": start.AddDate(0, 0, -1)},
		{"a": now.AddDate(0, 0, -2), "b": now},
	}
	w := offerWindows(customers, "a", "b", now)
	if len(w) != 4 || w[0].Eligible != 3 || w[0].Converted != 1 || w[1].Converted != 2 || w[2].Eligible != 3 || w[3].Rate != nil || w[3].Wilson95 != nil {
		t.Fatal(w)
	}
	if ci := w[0].Wilson95; ci == nil || ci[0] < 0.061 || ci[0] > 0.062 || ci[1] < 0.792 || ci[1] > 0.793 {
		t.Fatal(ci)
	}
}

func TestOffersExcludeBundlesAndReverseOrder(t *testing.T) {
	s, _, _ := ftStore(t)
	c := catalogConfig()
	buy := func(customer string, day int, products ...string) {
		d := saveRaw(t, s, c, Deal{Title: "Synthetic", Stage: "won", Currency: "BRL", EntityID: customer, Products: products})
		at := time.Now().UTC().AddDate(0, 0, -day).Format(time.RFC3339Nano)
		if _, err := s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=?", at, d.ID); err != nil {
			t.Fatal(err)
		}
	}
	buy("bundle", 100, "keynote", "workshop")
	buy("reverse", 100, "workshop")
	buy("reverse", 90, "keynote")
	buy("forward", 100, "keynote")
	buy("forward", 90, "workshop")
	buy("forward", 80, "workshop")
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		buy(id, 100, "advisory")
	}
	r, err := s.Offers(c, nil, "", 1)
	if err != nil || len(r.Rules) != 2 {
		t.Fatal(r, err)
	}
	for _, rule := range r.Rules {
		if rule.AlsoBought != 1 || rule.Customers != 3 || rule.Windows[0].Eligible != 1 {
			t.Fatal(rule)
		}
	}
	r, err = s.Offers(c, nil, "", 2)
	if err != nil || len(r.Rules) != 0 {
		t.Fatal(r, err)
	}
}

func TestOfferDepartmentConflictVisibility(t *testing.T) {
	s, _, _ := ftStore(t)
	c := catalogConfig()
	buy := func(customer, product string, days int) {
		deal := saveRaw(t, s, c, Deal{Title: "Sale", Stage: "won", Currency: "BRL", EntityID: customer, Products: []string{product}})
		stamp := time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339Nano)
		if _, err := s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=?", stamp, deal.ID); err != nil {
			t.Fatal(err)
		}
	}
	buy("prior", "keynote", 120)
	buy("prior", "workshop", 90)
	buy("target", "keynote", 110)
	buy("other", "advisory", 80)
	open := func(customer, department string) Deal {
		d := saveRaw(t, s, c, Deal{Title: "Department review", Stage: "lead", Currency: "BRL", EntityID: customer})
		if _, err := s.DB.Exec("UPDATE deals SET payload=json_set(payload,'$.fields.department',?) WHERE id=?", department, d.ID); err != nil {
			t.Fatal(err)
		}
		return d
	}
	unrelated := open("other", "Finance")
	hidden := open("target", "Operations")
	check := func(want string) {
		t.Helper()
		r, err := s.Offers(c, func(id string) bool {
			if id == unrelated.ID {
				t.Fatal("loaded an unrelated open opportunity")
			}
			return id != hidden.ID
		}, "target", 1)
		if err != nil || len(r.Offers) != 1 || r.Offers[0].Blocked != want || r.Customers != 3 {
			t.Fatal(err, r)
		}
	}
	check("")
	visible := open("target", "Finance")
	check("open_opportunity")
	// Rebuild on an existing schema-22 database without modifying deal payloads.
	if _, err := s.DB.Exec("DROP INDEX deals_offer_bucket"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(s.DB); err != nil {
		t.Fatal(err)
	}
	check("open_opportunity")
	if _, err := s.DB.Exec("UPDATE deals SET payload=json_set(payload,'$.category','lost') WHERE id=?", visible.ID); err != nil {
		t.Fatal(err)
	}
	check("")
	if _, err := s.DB.Exec("UPDATE deals SET payload='{bad' WHERE id=?", unrelated.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Offers(c, nil, "target", 1); err == nil {
		t.Fatal("malformed deal silently skipped")
	}
}
