package crm

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestSaveOpportunityOmitsAmountKeepsPrevious(t *testing.T) {
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	cfg, _ := LoadConfig(filepath.Join(dir, "config.json"))
	s, e := Open(filepath.Join(dir, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()

	create := Command{}
	if e := json.Unmarshal([]byte(`{"key":"create","operation":"save_opportunity","opportunity":{"title":"Keep amount","stage":"lead","currency":"USD","amount_minor":6100000}}`), &create); e != nil {
		t.Fatal(e)
	}
	first, e := s.Execute("agent", cfg, create)
	if e != nil {
		t.Fatal(e)
	}
	var deal Deal
	if e := json.Unmarshal(first.Value, &deal); e != nil || deal.Amount != 6100000 {
		t.Fatalf("created amount: %+v %v", deal, e)
	}

	omit := Command{}
	raw, _ := json.Marshal(map[string]any{
		"key":       "omit",
		"operation": "save_opportunity",
		"opportunity": map[string]any{
			"id": deal.ID, "version": deal.Version, "title": "Keep amount (updated)",
			"stage": "lead", "currency": "USD",
		},
	})
	if e := json.Unmarshal(raw, &omit); e != nil {
		t.Fatal(e)
	}
	if omit.Opportunity.amountPresent {
		t.Fatal("omitted amount_minor should not be marked present")
	}
	out, e := s.Execute("agent", cfg, omit)
	if e != nil {
		t.Fatal(e)
	}
	var kept Deal
	if e := json.Unmarshal(out.Value, &kept); e != nil || kept.Amount != 6100000 || kept.Title != "Keep amount (updated)" {
		t.Fatalf("omitted amount cleared or title lost: %+v %v", kept, e)
	}

	zero := Command{}
	raw, _ = json.Marshal(map[string]any{
		"key":       "zero",
		"operation": "save_opportunity",
		"opportunity": map[string]any{
			"id": kept.ID, "version": kept.Version, "title": kept.Title,
			"stage": "lead", "currency": "USD", "amount_minor": 0,
		},
	})
	if e := json.Unmarshal(raw, &zero); e != nil {
		t.Fatal(e)
	}
	if !zero.Opportunity.amountPresent {
		t.Fatal("explicit 0 must be marked present")
	}
	out, e = s.Execute("agent", cfg, zero)
	if e != nil {
		t.Fatal(e)
	}
	var cleared Deal
	if e := json.Unmarshal(out.Value, &cleared); e != nil || cleared.Amount != 0 {
		t.Fatalf("explicit 0 should clear: %+v %v", cleared, e)
	}

	set := Command{}
	raw, _ = json.Marshal(map[string]any{
		"key":       "set",
		"operation": "save_opportunity",
		"opportunity": map[string]any{
			"id": cleared.ID, "version": cleared.Version, "title": cleared.Title,
			"stage": "lead", "currency": "USD", "amount_minor": 100,
		},
	})
	if e := json.Unmarshal(raw, &set); e != nil {
		t.Fatal(e)
	}
	out, e = s.Execute("agent", cfg, set)
	if e != nil {
		t.Fatal(e)
	}
	var updated Deal
	if e := json.Unmarshal(out.Value, &updated); e != nil || updated.Amount != 100 {
		t.Fatalf("explicit amount should replace: %+v %v", updated, e)
	}
}
