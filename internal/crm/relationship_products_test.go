package crm

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestRelationshipEvidenceWindowAndRevocation(t *testing.T) {
	s, _, _ := ftStore(t)
	c, id := relationshipFixture(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	var visibleID string
	for i := 0; i < 103; i++ {
		at := now.Add(-time.Hour)
		if i == 101 {
			at = now.Add(time.Hour)
		}
		if i == 102 {
			at = now.AddDate(0, 0, -91)
		}
		src, e := exec[Source](t, s, "sales", c, Command{Key: fmt.Sprint(i), Operation: "record_source", Source: &SourceInput{Kind: "email", ExternalRef: fmt.Sprint(i), EntityIDs: []string{id}, OccurredAt: at.Format(time.RFC3339), Text: "Synthetic evidence"}})
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			visibleID = src.ID
		}
	}
	r, e := s.RelationshipBrief(id, 90, now, nil)
	if e != nil || r.ObservedSources != 101 || !r.Truncated || len(r.Evidence) != 100 || r.PreferredChannel != nil {
		t.Fatal(r, e)
	}
	r, e = s.RelationshipBrief(id, 90, now, func(src Source) bool { return src.ID == visibleID })
	if e != nil || r.ObservedSources != 1 || r.Truncated || r.ByChannel["email"] != 1 {
		t.Fatal(r, e)
	}
	r, e = s.RelationshipBrief(id, 90, now, func(Source) bool { return false })
	if e != nil || r.ObservedSources != 0 || len(r.Evidence) != 0 || len(r.ByChannel) != 0 {
		t.Fatal(r, e)
	}
}

func TestGenericCatalogAndHistorySnapshots(t *testing.T) {
	s, _, _ := ftStore(t)
	c, id := relationshipFixture(t)
	c.Products = []Product{{ID: "hardware", Name: "Equipment", Family: "goods", Attributes: map[string]string{"compatibility": "model-a"}, PriceMin: 100, Currency: "USD"}, {ID: "project", Name: "Implementation", Family: "services"}}
	if e := validateProducts(c.Products); e != nil {
		t.Fatal(e)
	}
	bad := []Product{{ID: "bad", Name: "Bad", Attributes: map[string]string{"": "value"}}}
	if validateProducts(bad) == nil {
		t.Fatal("empty attribute accepted")
	}
	d := saveRaw(t, s, c, Deal{Title: "Order", EntityID: id, Stage: "lead", Currency: "USD", LineItems: []LineItem{{Product: "hardware", Quantity: 2}}})
	// saveRaw does not price; use the standard command boundary for quote inputs.
	_, e := s.Execute("sales", c, Command{Key: "priced", Operation: "save_opportunity", Opportunity: &d})
	if e != nil {
		t.Fatal(e)
	}
	q, e := exec[Quote](t, s, "sales", c, Command{Key: "quote", Operation: "save_quote", Quote: &QuoteInput{OpportunityID: d.ID}})
	if e != nil {
		t.Fatal(e)
	}
	c.Products[0].PriceMin = 999
	r, e := s.ProductHistory(id, nil, nil)
	if e != nil || len(r.Rows) != 2 {
		t.Fatal(r, e)
	}
	found := false
	for _, row := range r.Rows {
		if row.QuoteID == q.ID {
			found = true
			if row.Items[0].Total != 200 || row.Basis != "quote_version_snapshot" || row.State != "approved" {
				t.Fatal(row)
			}
		}
	}
	if !found {
		t.Fatal("missing quote")
	}
	r, e = s.ProductHistory(id, func(string) bool { return false }, nil)
	if e != nil || len(r.Rows) != 0 {
		t.Fatal("hidden history", r, e)
	}
}

func relationshipFixture(t *testing.T) (Config, string) {
	t.Helper()
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	c, e := LoadConfig(filepath.Join(dir, "config.json"))
	if e != nil {
		t.Fatal(e)
	}
	person, e := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Synthetic"})
	if e != nil {
		t.Fatal(e)
	}
	c.Execution.AutoApprove = []string{"*"}
	return c, person.ID
}
