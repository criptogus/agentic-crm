package crm

import (
	"testing"
	"time"
)

func TestDecisionDeclineVisibilityAndRollback(t *testing.T) {
	s, _, d := ftStore(t)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	q := Quote{ID: "q", OpportunityID: d.ID, State: "approved", Items: []LineItem{{Product: "license"}}, ValidUntil: "2099-01-01"}
	if err = putQuote(tx, q, true); err != nil {
		t.Fatal(err)
	}
	cost := int64(321)
	id, err := recordSalesDecision(tx, catalogConfig(), "sales", SalesDecisionInput{OpportunityID: d.ID, PolicyVersion: "sales-v3", CostMicroUSD: &cost, QuoteID: q.ID, Product: "license", Action: "offer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recordSalesDecision(tx, catalogConfig(), "sales", SalesDecisionInput{OpportunityID: d.ID, DecisionID: id, Outcome: "rejected"}); err != nil {
		t.Fatal(err)
	}
	if _, err = updateQuote(tx, QuoteUpdateInput{QuoteID: q.ID, Status: "sent"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	answer := QuoteUpdateInput{QuoteID: q.ID, Status: "declined", ReceiptRef: "synthetic"}
	for _, rollback := range []bool{true, false} {
		tx, err := s.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = updateQuote(tx, answer, time.Now()); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if rollback {
			err = tx.Rollback()
		} else {
			err = tx.Commit()
		}
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.SalesDecisions(d.ID, nil, true)
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		if rows[0].CostMicroUSD == nil || *rows[0].CostMicroUSD != cost {
			t.Fatal(rows)
		}
		if rollback && rows[0].Reconciliation != "unconfirmed" || !rollback && (rows[0].Reconciliation != "matched" || rows[0].QuoteOutcome != "rejected") {
			t.Fatal(rows)
		}
	}
	rows, err := s.SalesDecisions(d.ID, nil, false)
	if err != nil || len(rows) != 1 || rows[0].CostMicroUSD != nil || rows[0].PolicyVersion != "sales-v3" || rows[0].QuoteID != "" || rows[0].QuoteOutcome != "" || rows[0].Reconciliation != "" || rows[0].QuoteAnsweredAt != "" {
		t.Fatal(rows, err)
	}
}

func TestDecisionPolicyUpgrade(t *testing.T) {
	s, _, d := ftStore(t)
	_, err := s.DB.Exec("INSERT INTO sales_decisions VALUES('legacy',?,'wait','','sales','2026-01-01','lead')", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec("DROP TABLE decision_policy; PRAGMA user_version=20"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = migrate(s.DB); err != nil {
			t.Fatal(err)
		}
		rows, err := s.SalesDecisions(d.ID, nil, true)
		if err != nil || len(rows) != 1 || rows[0].ID != "legacy" || rows[0].CostMicroUSD != nil || rows[0].PolicyVersion != "" {
			t.Fatal(rows, err)
		}
	}
}

func TestResultCorrectionReporterAndHistory(t *testing.T) {
	s, _, d := ftStore(t)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	record := func(actor string, in SalesDecisionInput) (string, error) {
		return recordSalesDecision(tx, catalogConfig(), actor, in)
	}
	id, err := record("agent", SalesDecisionInput{OpportunityID: d.ID, Action: "wait"})
	if err != nil {
		t.Fatal(err)
	}
	in := SalesDecisionInput{OpportunityID: d.ID, DecisionID: id, Outcome: "accepted"}
	if _, err = record("reporter", in); err != nil {
		t.Fatal(err)
	}
	rev := int64(1)
	in.CorrectsRevision = &rev
	in.Outcome = "rejected"
	in.CorrectionReason = "entry_error"
	if _, err = record("agent", in); err == nil {
		t.Fatal("different reporter")
	}
	in.OpportunityID = "different"
	if _, err = record("reporter", in); err == nil {
		t.Fatal("different opportunity")
	}
	in.OpportunityID = d.ID
	if _, err = record("reporter", in); err != nil {
		t.Fatal(err)
	}
	rev++
	in.Outcome = "no_response"
	if _, err = record("reporter", in); err != nil {
		t.Fatal(err)
	}
	var original, previous string
	err = tx.QueryRow("SELECT r.outcome,x.outcome FROM sales_results r JOIN result_corrections x USING(decision_id) WHERE decision_id=? AND revision=2", id).Scan(&original, &previous)
	if err != nil || original != "accepted" || previous != "rejected" {
		t.Fatal(err, original, previous)
	}
}
