package crm

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestOpportunityPatchPreservesClearsAndFences(t *testing.T) {
	s, c, d := ftStore(t)
	c.Schema = &Schema{Fields: []FieldDef{{Key: "segment", Type: "text"}}}
	d.Fields = map[string]any{"segment": "enterprise"}
	d.NextAction = "Keep this"
	d.Due = "2030-01-01"
	d.Owner = "sales"
	d.ExternalRef = "fixture:1"
	d.Amount = 500
	d, err := s.SaveWith(c.Effective(), d)
	if err != nil {
		t.Fatal(err)
	}
	changes := map[string]json.RawMessage{"stage": json.RawMessage(`"proposal"`)}
	cmd := Command{Key: "patch-stage", Operation: "save_opportunity", Opportunity: &Deal{ID: d.ID, Version: d.Version}, OpportunityChanges: changes}
	got, err := exec[Deal](t, s, "sales", c, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if got.Owner != d.Owner || got.NextAction != d.NextAction || got.ExternalRef != d.ExternalRef || got.Amount != 500 || got.Due != d.Due || got.Fields["segment"] != "enterprise" {
		t.Fatal(got)
	}
	if r, err := s.Execute("sales", c, cmd); err != nil || !r.Replayed {
		t.Fatal(r, err)
	}
	cmd.Key = "stale"
	if _, err = s.Execute("sales", c, cmd); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	cmd.Key = "clear"
	cmd.Opportunity.Version = got.Version
	cmd.OpportunityChanges = map[string]json.RawMessage{"next_action": json.RawMessage(`""`), "amount_minor": json.RawMessage(`0`)}
	got, err = exec[Deal](t, s, "sales", c, cmd)
	if err != nil || got.NextAction != "" || got.Amount != 0 || got.Owner != "sales" {
		t.Fatal(got, err)
	}
	for _, field := range []string{"owner", "id", "version", "updated_at", "AMOUNT_MINOR"} {
		cmd.Key = "bad-" + field
		cmd.Opportunity.Version = got.Version
		cmd.OpportunityChanges = map[string]json.RawMessage{field: json.RawMessage(`null`)}
		if _, err = s.Execute("sales", c, cmd); err == nil {
			t.Fatal(field)
		}
	}
}

func TestPatchCollectionsAndLineItems(t *testing.T) {
	s, c, d := ftStore(t)
	c.Products = []Product{{ID: "seat", Name: "Seat", PriceMin: 100, Currency: "BRL"}}
	cmd := Command{Operation: "save_opportunity", Key: "lines", Opportunity: &Deal{ID: d.ID, Version: d.Version}, OpportunityChanges: map[string]json.RawMessage{"line_items": json.RawMessage(`[{"product":"seat","quantity":2}]`)}}
	got, err := exec[Deal](t, s, "sales", c, cmd)
	if err != nil || got.Amount != 200 || len(got.Products) != 1 {
		t.Fatal(got, err)
	}
	cmd.Key = "preserve-lines"
	cmd.Opportunity.Version = got.Version
	cmd.OpportunityChanges = map[string]json.RawMessage{"next_action": json.RawMessage(`"Follow up"`)}
	got, err = exec[Deal](t, s, "sales", c, cmd)
	if err != nil || got.Amount != 200 || len(got.LineItems) != 1 {
		t.Fatal(got, err)
	}
	cmd.Key = "clear-lines"
	cmd.Opportunity.Version = got.Version
	cmd.OpportunityChanges = map[string]json.RawMessage{"line_items": json.RawMessage(`[]`), "products": json.RawMessage(`[]`), "amount_minor": json.RawMessage(`0`), "contact_ids": json.RawMessage(`[]`), "fields": json.RawMessage(`{}`)}
	got, err = exec[Deal](t, s, "sales", c, cmd)
	if err != nil || got.Amount != 0 || len(got.LineItems) != 0 || len(got.Products) != 0 {
		t.Fatal(got, err)
	}
}

func TestPatchRejectsDuplicateKeys(t *testing.T) {
	for _, raw := range []string{`{"amount_minor":1,"amount_minor":0}`, `null`, `[]`} {
		var changes OpportunityChanges
		if err := json.Unmarshal([]byte(raw), &changes); err == nil {
			t.Fatal(raw)
		}
	}
}
