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
	id, err := recordSalesDecision(tx, catalogConfig(), "sales", SalesDecisionInput{OpportunityID: d.ID, QuoteID: q.ID, Product: "license", Action: "offer"})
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
		if rollback && rows[0].Reconciliation != "unconfirmed" || !rollback && (rows[0].Reconciliation != "matched" || rows[0].QuoteOutcome != "rejected") {
			t.Fatal(rows)
		}
	}
	rows, err := s.SalesDecisions(d.ID, nil, false)
	if err != nil || len(rows) != 1 || rows[0].QuoteID != "" || rows[0].QuoteOutcome != "" || rows[0].Reconciliation != "" || rows[0].QuoteAnsweredAt != "" {
		t.Fatal(rows, err)
	}
}
