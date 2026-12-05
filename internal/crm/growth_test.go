package crm

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func catalogConfig() Config {
	return Config{Mode: "native", Execution: ExecutionPolicy{AutoApprove: []string{"*"}}, Products: []Product{
		{ID: "keynote", Name: "Keynote"}, {ID: "workshop", Name: "Workshop"}, {ID: "advisory", Name: "Advisory"}, {ID: "license", Name: "License", Recurring: true},
	}}
}

func saveRaw(t *testing.T, s *Store, c Config, d Deal) Deal {
	t.Helper()
	if d.EntityID != "" { // synthetic customers without brain notes
		r, e := s.SaveWith(c.Effective(), d)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	r, e := exec[Deal](t, s, "sales", c, Command{Key: newID(), Operation: "save_opportunity", Opportunity: &d})
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestProductsOffersAndNPS(t *testing.T) {
	s, _, _ := ftStore(t)
	c := catalogConfig()
	if _, e := exec[Deal](t, s, "sales", c, Command{Key: "bad", Operation: "save_opportunity", Opportunity: &Deal{Title: "x", Stage: "lead", Currency: "BRL", Products: []string{"nope"}}}); e == nil {
		t.Fatal("unknown product accepted")
	}
	old := time.Now().UTC().AddDate(0, -6, 0).Format(time.RFC3339Nano)
	// 10 customers bought keynote; 7 of them also bought workshop (later).
	for i := 0; i < 10; i++ {
		ent := fmt.Sprintf("native:c%d", i)
		saveRaw(t, s, c, Deal{Title: "K", Stage: "won", Currency: "BRL", EntityID: ent, Products: []string{"keynote"}})
		if i < 7 {
			saveRaw(t, s, c, Deal{Title: "W", Stage: "won", Currency: "BRL", EntityID: ent, Products: []string{"workshop"}})
		}
	}
	// Backdate keynote purchases so workshop follows ~180 days later.
	s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id IN (SELECT id FROM deals WHERE json_extract(payload,'$.title')='K')", old)
	// 5 customers bought only advisory (no rule from them).
	for i := 0; i < 5; i++ {
		saveRaw(t, s, c, Deal{Title: "A", Stage: "won", Currency: "BRL", EntityID: fmt.Sprintf("native:a%d", i), Products: []string{"advisory"}})
	}
	rep, e := s.Offers(c, nil, "", 5)
	if e != nil || len(rep.Rules) == 0 || rep.Rules[0].From != "keynote" || rep.Rules[0].To != "workshop" {
		t.Fatalf("%+v %v", rep.Rules, e)
	}
	got := map[string]Offer{}
	for _, o := range rep.Offers {
		got[o.Customer] = o
	}
	o, ok := got["native:c8"]
	if !ok || o.Product != "workshop" || o.Score != 70 || !o.Ready || o.PurchaseProbability != nil || o.SupportingCustomers != 7 || o.EligibleCustomers != 10 || o.ScoreBasis == "" {
		t.Fatalf("customer with keynote only should get workshop, ready: %+v", o)
	}
	if _, ok := got["native:c1"]; ok {
		t.Fatal("offered a product the customer already has")
	}
	if _, ok := got["native:a1"]; ok {
		t.Fatal("offer without supporting rule")
	}
	// NPS: detractor blocks offers and hands open deals to a human.
	open := saveRaw(t, s, c, Deal{Title: "Renewal", Stage: "lead", Currency: "BRL", EntityID: "native:c9"})
	r, e := exec[map[string]any](t, s, "cs", c, Command{Key: "n1", Operation: "record_nps", NPS: &NPSInput{Recipient: "c9@x.test", Score: 4, EntityID: "native:c9"}})
	if e != nil || r["category"] != "detractor" {
		t.Fatal(r, e)
	}
	if blocked, e := takenOver(s.DB, open.ID); e != nil || !blocked {
		t.Fatal("detractor did not trigger human takeover")
	}
	if _, e = s.Execute("sdr", c, Command{Key: "p", Operation: "plan_action", Action: &ActionInput{OpportunityID: open.ID, Channel: "email", Recipient: "c9@x.test", Body: "Buy more"}}); !errors.Is(e, ErrTakeover) {
		t.Fatal("agent could message a detractor", e)
	}
	exec[map[string]any](t, s, "cs", c, Command{Key: "n2", Operation: "record_nps", NPS: &NPSInput{Recipient: "c8@x.test", Score: 10, EntityID: "native:c8"}})
	exec[map[string]any](t, s, "cs", c, Command{Key: "n3", Operation: "record_nps", NPS: &NPSInput{Recipient: "c7@x.test", Score: 8, EntityID: "native:c7"}})
	rep, _ = s.Offers(c, nil, "", 5)
	for _, o := range rep.Offers {
		if o.Customer == "native:c9" && o.Blocked != "detractor" {
			t.Fatal("offer to detractor not blocked")
		}
		if o.Customer == "native:c8" && o.Score != 80 {
			t.Fatal("promoter boost missing", o)
		}
	}
	nps, _ := s.NPSReport(nil, 30, "")
	ov := nps["overall"].(NPSGroup)
	if ov.Responses != 3 || ov.Promoters != 1 || ov.Detractors != 1 || ov.NPS != 0 || ov.Margin95 <= 0 {
		t.Fatal(ov)
	}
	if _, e = s.Execute("cs", c, Command{Key: "bad", Operation: "record_nps", NPS: &NPSInput{Recipient: "x", Score: 11, EntityID: "x"}}); e == nil {
		t.Fatal("score 11 accepted")
	}
	due, _ := s.SurveysDue(c, nil, time.Now().UTC().AddDate(0, 0, 40))
	dueSet := map[string]bool{}
	for _, d := range due {
		dueSet[d.Customer] = true
	}
	if dueSet["native:c8"] || !dueSet["native:a1"] {
		t.Fatal("survey due list wrong", due)
	}
}

func TestWinScoreUsesStageAndSignals(t *testing.T) {
	s, c, _ := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	past := time.Now().UTC().AddDate(0, 0, -30)
	mk := func(i int, won, engaged bool) {
		d := saveRaw(t, s, c, Deal{Title: fmt.Sprint(i), Stage: "proposal", Currency: "BRL"})
		if engaged {
			tx, err := s.DB.Begin()
			if err != nil {
				t.Fatal(err)
			}
			a, err := planAction(tx, c, "sdr", ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: fmt.Sprintf("x%d@x.test", i), Body: "Synthetic historical message"}, past.Add(-49*time.Hour))
			if err != nil {
				tx.Rollback()
				t.Fatal(err)
			}
			if _, err = beginDispatch(tx, c, "sdr", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, past.Add(-48*time.Hour)); err != nil {
				tx.Rollback()
				t.Fatal(err)
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Execute("sdr", c, Command{Key: fmt.Sprintf("r%d", i), Operation: "record_response", Response: &ResponseInput{ActionID: a.ID, Kind: "meeting", At: past.Add(-24 * time.Hour).Format(time.RFC3339)}}); err != nil {
				t.Fatal(err)
			}
		}
		d.Stage = "lost"
		if won {
			d.Stage = "won"
		}
		saveRaw(t, s, c, d)
		if _, err := s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=? AND category<>'open'", past.Format(time.RFC3339Nano), d.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=? AND category='open'", past.Add(-72*time.Hour).Format(time.RFC3339Nano), d.ID); err != nil {
			t.Fatal(err)
		}
	}
	// Engaged deals mostly win, cold ones mostly lose.
	for i := 0; i < 20; i++ {
		mk(i, i%10 < 8, true)
		mk(100+i, i%10 < 2, false)
	}
	rep, e := s.WinScores(c, nil, "", time.Now().UTC())
	if e != nil || rep.ClosedDeals != 40 || rep.Brier == nil || *rep.Brier >= 0.25 {
		t.Fatal(rep.ClosedDeals, rep.Brier, e)
	}
	hot := saveRaw(t, s, c, Deal{Title: "hot", Stage: "proposal", Currency: "BRL"})
	a := planSend(t, s, c, "sdr", "hot", hot.ID, "hot@x.test", nil)
	tx, _ := s.DB.Begin()
	beginDispatch(tx, c, "sdr", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, time.Now().UTC())
	tx.Commit()
	s.Execute("sdr", c, Command{Key: "rh", Operation: "record_response", Response: &ResponseInput{ActionID: a.ID, Kind: "meeting"}})
	cold := saveRaw(t, s, c, Deal{Title: "cold", Stage: "proposal", Currency: "BRL"})
	rep, _ = s.WinScores(c, nil, "", time.Now().UTC())
	scores := map[string]WinScore{}
	for _, w := range rep.Scores {
		scores[w.OpportunityID] = w
	}
	h, k := scores[hot.ID], scores[cold.ID]
	if h.Score <= k.Score || h.Score < 60 || k.Score > 40 || h.Base != k.Base || len(h.Reasons) < 2 {
		t.Fatalf("hot %+v\ncold %+v", h, k)
	}
	if rep.Scores[0].OpportunityID != hot.ID {
		t.Fatal("hot deal not ranked first")
	}
}
