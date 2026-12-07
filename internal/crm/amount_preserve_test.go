package crm

import (
	"encoding/json"
	"errors"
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

func TestAmountPresenceParticipatesInCommandIdentity(t *testing.T) {
	s, c, d := ftStore(t)
	d.Amount = 500
	saved, err := exec[Deal](t, s, "sales", c, Command{Key: "amount-start", Operation: "save_opportunity", Opportunity: &d})
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"id": saved.ID, "version": saved.Version, "title": saved.Title, "stage": saved.Stage, "currency": saved.Currency}
	decode := func(key string) Command {
		raw, _ := json.Marshal(map[string]any{"key": key, "operation": "save_opportunity", "opportunity": data})
		var cmd Command
		if e := json.Unmarshal(raw, &cmd); e != nil {
			t.Fatal(e)
		}
		return cmd
	}
	omitted := decode("presence")
	kept, err := s.Execute("sales", c, omitted)
	if err != nil {
		t.Fatal(err)
	}
	var out Deal
	if err = json.Unmarshal(kept.Value, &out); err != nil || out.Amount != 500 {
		t.Fatal(out, err)
	}
	native := *omitted.Opportunity
	native.amountDecoded = false
	if _, err := s.Execute("sales", c, Command{Key: "presence", Operation: "save_opportunity", Opportunity: &native}); !errors.Is(err, ErrKeyReuse) {
		t.Fatal("native zero collided with JSON omission", err)
	}
	data["amount_minor"] = 0
	if _, err = s.Execute("sales", c, decode("presence")); !errors.Is(err, ErrKeyReuse) {
		t.Fatal("omitted and explicit zero shared key", err)
	}
	data["version"] = out.Version
	zero := decode("zero-new")
	if _, err = s.Execute("sales", c, zero); err != nil {
		t.Fatal(err)
	}
	if replay, err := s.Execute("sales", c, zero); err != nil || !replay.Replayed {
		t.Fatal(replay, err)
	}
	for _, raw := range []string{`{"amount_minor":null}`, `{"amount_minor":1,"unexpected":true}`, `{"AMOUNT_MINOR":0}`, `{"Amount_minor":null}`, `{"amount_minor":1,"amount_minor":0}`} {
		var invalid Deal
		if json.Unmarshal([]byte(raw), &invalid) == nil {
			t.Fatal("invalid financial payload accepted", raw)
		}
	}
}
