package crm

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Two agents racing updates to the same deal version: optimistic concurrency
// must let exactly one win and surface ErrConflict to the loser.
func TestConcurrentConflictingDealUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	a, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.DB.Close()
	b, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer b.DB.Close()
	d, e := a.Save(Deal{Title: "Race", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	cmd := func(title, key string) Command {
		return Command{Key: key, Operation: "save_opportunity", Opportunity: &Deal{ID: d.ID, Title: title, Stage: "lead", Currency: "USD", Version: d.Version}}
	}
	var wg sync.WaitGroup
	outs := make(chan error, 2)
	for i, s := range []*Store{a, b} {
		wg.Add(1)
		go func(i int, s *Store) {
			defer wg.Done()
			_, err := s.Execute("agent", Config{}, cmd([]string{"First", "Second"}[i], []string{"k1", "k2"}[i]))
			outs <- err
		}(i, s)
	}
	wg.Wait()
	close(outs)
	ok, conflict := 0, 0
	for err := range outs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrConflict):
			conflict++
		default:
			t.Fatal("unexpected error", err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatal("expected one winner and one conflict", ok, conflict)
	}
	ds, _ := a.Deals()
	if len(ds) != 1 || ds[0].Version != d.Version+1 {
		t.Fatal("deal not updated exactly once", ds)
	}
}

// Same idempotency key with different payloads racing across connections:
// exactly one intent may commit; the other must fail with ErrKeyReuse and
// leave no partial state.
func TestConcurrentSameKeyDifferentPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	a, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.DB.Close()
	b, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer b.DB.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, s := range []*Store{a, b} {
		wg.Add(1)
		go func(i int, s *Store) {
			defer wg.Done()
			_, err := s.Execute("agent", Config{}, Command{Key: "contended", Operation: "save_opportunity",
				Opportunity: &Deal{Title: []string{"Alpha", "Beta"}[i], Stage: "lead", Currency: "USD"}})
			errs <- err
		}(i, s)
	}
	wg.Wait()
	close(errs)
	ok, reuse := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrKeyReuse):
			reuse++
		default:
			t.Fatal("unexpected error", err)
		}
	}
	if ok != 1 || reuse != 1 {
		t.Fatal("expected one commit and one key-reuse", ok, reuse)
	}
	ds, _ := a.Deals()
	if len(ds) != 1 {
		t.Fatal("partial state leaked", ds)
	}
}

// A corrupted row must surface as an error, never a panic or silent skip.
func TestCorruptedPayloadSurfacesError(t *testing.T) {
	s, c, _ := ftStore(t)
	if _, e := s.DB.Exec("UPDATE deals SET payload='{not json' WHERE rowid=(SELECT min(rowid) FROM deals)"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Deals(); e == nil {
		t.Fatal("corrupted deal payload read without error")
	}
	if _, e := s.Execute("agent", c, Command{Key: "after-corrupt", Operation: "save_opportunity", Opportunity: &Deal{Title: "Still works", Stage: "lead", Currency: "USD"}}); e != nil {
		t.Fatal("writes should still work with one corrupt read row", e)
	}
}

// Backtest: closed deals rescored before their close must produce a
// calibration report with real counts, not a vacuous success.
func TestWinCalibrationBacktest(t *testing.T) {
	s, c, _ := ftStore(t)
	c.Learning.MinSample = 4
	base := time.Now().UTC().AddDate(0, 0, -20)
	for i := 0; i < 12; i++ {
		stage := "won"
		if i%2 == 1 {
			stage = "lost"
		}
		d, e := s.Save(Deal{Title: "Closed " + stage, Stage: stage, Category: stage, Currency: "BRL"})
		if e != nil {
			t.Fatal(e)
		}
		at := base.AddDate(0, 0, i).Format(time.RFC3339Nano)
		if _, e = s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=?", at, d.ID); e != nil {
			t.Fatal(e)
		}
	}
	out, e := s.WinCalibration(c, nil, 2, time.Now().UTC())
	if e != nil {
		t.Fatal(e)
	}
	if out["scored"].(int) == 0 {
		t.Fatal("no deals scored", out)
	}
	if _, ok := out["brier"]; !ok {
		t.Fatal("missing brier", out)
	}
	if rel, ok := out["reliability"].([]map[string]any); !ok || len(rel) == 0 {
		t.Fatal("missing reliability buckets", out)
	}
}

// Review follow-through: applied/partial/not_applied round-trips through the
// upsert and feeds the weekly report; invalid values are rejected.
func TestReviewFollowedRoundTrip(t *testing.T) {
	s, c, d, src := loopStore(t)
	in := ReviewInput{SourceID: src.ID, OpportunityID: d.ID, Summary: "Solid discovery",
		Scores:   []CriterionScore{{Criterion: "next_step_with_date", Score: 2, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send the proposal"}}}},
		Followed: "applied", FollowedNote: "Rep sent the deck the same day."}
	r, e := exec[Review](t, s, "sales", c, Command{Key: "rev1", Operation: "save_review", Review: &in})
	if e != nil || r.Followed != "applied" {
		t.Fatal(r, e)
	}
	// Re-saving the same source updates follow-through in place.
	in.Followed, in.FollowedNote = "partial", "Sent deck, missed the date."
	r2, e := exec[Review](t, s, "sales", c, Command{Key: "rev2", Operation: "save_review", Review: &in})
	if e != nil || r2.ID != r.ID || r2.Followed != "partial" {
		t.Fatal(r2, e)
	}
	bad := in
	bad.Followed = "definitely"
	if _, e = s.Execute("sales", c, Command{Key: "rev3", Operation: "save_review", Review: &bad}); e == nil {
		t.Fatal("invalid followed value accepted")
	}
	rs, e := s.reviews(nil)
	if e != nil || len(rs) != 1 || rs[0].Followed != "partial" {
		t.Fatal(rs, e)
	}
}
