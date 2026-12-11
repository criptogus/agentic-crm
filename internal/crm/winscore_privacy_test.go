package crm

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestWinDataFiltersHiddenStageHistory(t *testing.T) {
	s, c, _ := ftStore(t)
	for i := 0; i < 3; i++ {
		d := saveRaw(t, s, c, Deal{Title: fmt.Sprint(i), Stage: "proposal", Currency: "BRL"})
		d.Stage = "won"
		saveRaw(t, s, c, d)
	}
	w, err := s.loadWinData(func(string) bool { return false }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.stages) != 0 || len(w.medianDays) != 0 {
		t.Fatalf("hidden stage history entered model: %+v", w)
	}
	all, err := s.loadWinData(nil, nil, nil)
	if err != nil || len(all.medianDays) == 0 {
		t.Fatalf("fixture did not supply median: %+v %v", all.medianDays, err)
	}
}

func TestWinSignalsOnlyCurrentlyOverduePromises(t *testing.T) {
	ref := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	for _, state := range []string{"fulfilled", "cancelled", "open"} {
		t.Run(state, func(t *testing.T) {
			cm := Commitment{Owner: "us", State: state, Due: "2026-12-01", Created: "2026-11-01T00:00:00Z", Updated: "2026-12-02T00:00:00Z", FulfilledAt: "2026-12-02T00:00:00Z"}
			w := winData{cms: map[string][]Commitment{"d": {cm}}}
			if got := w.signals(Deal{ID: "d"}, ref).ourOverdue; got != (state == "open") {
				t.Fatalf("state %s overdue=%v", state, got)
			}
			beforeResolution := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)
			cm.Due = "2026-11-30"
			w.cms["d"] = []Commitment{cm}
			if !w.signals(Deal{ID: "d"}, beforeResolution).ourOverdue {
				t.Fatal("historical overdue status lost")
			}
		})
	}
}

func TestWinDataFiltersResponseEvidence(t *testing.T) {
	s, _, _ := ftStore(t)
	_, err := s.DB.Exec("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES('r','a','synthetic','meeting','private-source','test','2026-12-01T00:00:00Z')")
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.loadWinData(nil, func(string) bool { return false }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.resp) != 0 {
		t.Fatal("hidden response source influenced signals")
	}
}

func TestOffersDoesNotExposeHiddenNPS(t *testing.T) {
	s, _, _ := ftStore(t)
	c := catalogConfig()
	for _, d := range []Deal{
		{Title: "both", Stage: "won", Currency: "BRL", EntityID: "customer-both", Products: []string{"keynote"}},
		{Title: "later", Stage: "won", Currency: "BRL", EntityID: "customer-both", Products: []string{"workshop"}},
		{Title: "target", Stage: "won", Currency: "BRL", EntityID: "customer-target", Products: []string{"keynote"}},
		{Title: "other", Stage: "won", Currency: "BRL", EntityID: "customer-other", Products: []string{"advisory"}},
	} {
		saveRaw(t, s, c, d)
	}
	hidden := saveRaw(t, s, c, Deal{Title: "private", Stage: "won", Currency: "BRL", EntityID: "customer-target"})
	_, err := s.DB.Exec("INSERT INTO nps(id,entity_id,opportunity_id,recipient_key,product,score,source_id,actor,at) VALUES('hidden','customer-target',?,'synthetic','',4,'','test',?)", hidden.ID, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	report, err := s.Offers(c, func(id string) bool { return id != hidden.ID }, "customer-target", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Offers) != 1 {
		t.Fatalf("expected supported offer: %+v", report)
	}
	if report.Offers[0].LastNPS != nil || report.Offers[0].Blocked == "detractor" {
		t.Fatalf("hidden NPS exposed: %+v", report.Offers[0])
	}
}

func TestWinDataAuthorizationCanQuerySingleConnection(t *testing.T) {
	s, c, _ := ftStore(t)
	s.DB.SetMaxOpenConns(1)
	saveRaw(t, s, c, Deal{Title: "visible", Stage: "proposal", Currency: "BRL"})
	_, err := s.DB.Exec("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES('callback','a','synthetic','meeting','source','test','2026-12-01T00:00:00Z')")
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	check := func(string) bool {
		checks++
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		var n int
		if err := s.DB.QueryRowContext(ctx, "SELECT 1").Scan(&n); err != nil {
			t.Errorf("authorization cannot query DB: %v", err)
			return false
		}
		return true
	}
	if _, err := s.loadWinData(check, check, nil); err != nil {
		t.Fatal(err)
	}
	if checks < 2 {
		t.Fatalf("expected source and opportunity checks, got %d", checks)
	}
}
