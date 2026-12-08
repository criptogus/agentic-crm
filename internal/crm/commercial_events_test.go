package crm

import (
	"testing"
	"time"
)

func commercialFixture(t *testing.T) (*Store, Config, CommercialEventInput) {
	t.Helper()
	s, _, _ := ftStore(t)
	c, id := relationshipFixture(t)
	c.Products = []Product{{ID: "equipment", Name: "Synthetic equipment", PriceMin: 500, Currency: "USD", Attributes: map[string]string{"version": "1"}}}
	d := saveRaw(t, s, c, Deal{Title: "Synthetic purchase", EntityID: id, Stage: "won", Currency: "USD", Owner: "sales"})
	src, err := exec[Source](t, s, "sales", c, Command{Key: "source", Operation: "record_source", Source: &SourceInput{Kind: "note", ExternalRef: "synthetic-order-1", OpportunityID: d.ID, EntityIDs: []string{id}, OccurredAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), Text: "Synthetic paid order for two units, 200 minor units each."}})
	if err != nil {
		t.Fatal(err)
	}
	return s, c, CommercialEventInput{OpportunityID: d.ID, ExpectedVersion: d.Version, Customer: id, Product: "equipment", Kind: "paid", Quantity: 2, UnitPrice: economicsAmount(200), Currency: "USD", OccurredAt: src.OccurredAt, SourceRef: "synthetic-orders", ExternalRef: "paid-1", Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "Synthetic paid order for two units, 200 minor units each."}}}
}
func recordEventFixture(t *testing.T, s *Store, c Config, in CommercialEventInput, key string) CommercialEvent {
	t.Helper()
	out, err := exec[CommercialEvent](t, s, "sales", c, Command{Key: key, Operation: "record_commercial_event", CommercialEvent: &in})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestCommercialImmutablePricesReversalsCorrectionsAndErasure(t *testing.T) {
	s, c, in := commercialFixture(t)
	original := recordEventFixture(t, s, c, in, "paid")
	c.Products[0].Name = "Changed catalog"
	c.Products[0].PriceMin = 999
	c.Products[0].Attributes["version"] = "2"
	retry := recordEventFixture(t, s, c, in, "same-source")
	if retry.ID != original.ID || retry.ProductSnapshot.Name != "Synthetic equipment" || *retry.Input.UnitPrice != 200 {
		t.Fatal(retry)
	}
	correction := in
	correction.ExternalRef = "corrected"
	correction.Supersedes = original.ID
	correction.UnitPrice = economicsAmount(190)
	current := recordEventFixture(t, s, c, correction, "correction")
	if current.ProductSnapshot.Attributes["version"] != "1" {
		t.Fatal(current)
	}
	history, err := s.CommercialHistory(in.Customer, nil, nil, nil)
	if err != nil || len(history.Events) != 2 {
		t.Fatal(history, err)
	}
	c.Products = nil // Retired offerings remain refundable through their immutable snapshot.
	refund := in
	refund.ExternalRef = "refund"
	refund.Kind = "refunded"
	refund.RelatedEvent = current.ID
	refund.UnitPrice = economicsAmount(190)
	refund.Quantity = 1
	recordEventFixture(t, s, c, refund, "refund")
	refund.ExternalRef = "excess-refund"
	refund.Quantity = 2
	if _, err := exec[CommercialEvent](t, s, "sales", c, Command{Key: "excess", Operation: "record_commercial_event", CommercialEvent: &refund}); err == nil {
		t.Fatal("excess refund accepted")
	}
	correction.ExternalRef = "duplicate-correction"
	if _, err := exec[CommercialEvent](t, s, "sales", c, Command{Key: "duplicate-correction", Operation: "record_commercial_event", CommercialEvent: &correction}); err == nil {
		t.Fatal("second correction accepted")
	}
	report, err := SubjectExport(s, c, SubjectSelector{EntityID: in.Customer})
	if err != nil || len(report.RelatedRecords["commercial_events"]) != 3 {
		t.Fatal(report, err)
	}
	if _, err = SubjectErase(s, c, SubjectSelector{EntityID: in.Customer}); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow("SELECT COUNT(*) FROM commercial_events").Scan(&n)
	if n != 0 {
		t.Fatal("subject events survived erasure", n)
	}
}
func TestCommercialReplaysAndHistoryRespectRevokedEvidence(t *testing.T) {
	s, c, in := commercialFixture(t)
	original := recordEventFixture(t, s, c, in, "paid")
	input := Command{Key: "paid", Operation: "record_commercial_event", CommercialEvent: &in}
	if _, err := s.ExecuteVisible("sales", c, input, false, func(string) bool { return true }, func(Source) bool { return false }); err == nil {
		t.Fatal("cached source leaked")
	}
	history, err := s.CommercialHistory(in.Customer, nil, func(Source) bool { return false }, nil)
	if err != nil || len(history.Events) != 0 {
		t.Fatal(history, err)
	}
	if _, err := s.ExecuteVisible("sales", c, input, false, func(string) bool { return false }, func(Source) bool { return true }); err == nil {
		t.Fatal("cached opportunity leaked")
	}
	src, err := s.Source(in.Evidence[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	updated, updateErr := exec[Source](t, s, "sales", c, Command{Key: "revise-source", Operation: "record_source", Source: &SourceInput{Kind: src.Kind, ExternalRef: src.ExternalRef, OpportunityID: src.OpportunityID, EntityIDs: src.EntityIDs, OccurredAt: src.OccurredAt, Text: "Corrected source content"}})
	if updateErr != nil {
		t.Fatal(updateErr)
	}
	if _, err = s.Execute("sales", c, input); err == nil {
		t.Fatal("stale evidence replay accepted")
	}
	history, err = s.CommercialHistory(in.Customer, nil, nil, nil)
	if err != nil || len(history.Events) != 0 {
		t.Fatal(history, err)
	}
	corrected := in
	corrected.Supersedes = original.ID
	corrected.ExternalRef = "fresh-correction"
	corrected.Evidence = []Evidence{{Kind: "source", ID: updated.ID, Revision: updated.Revision, Quote: "Corrected source content"}}
	recordEventFixture(t, s, c, corrected, "fresh-correction")
	history, err = s.CommercialHistory(in.Customer, nil, nil, nil)
	if err != nil || len(history.Events) != 2 {
		t.Fatal(history, err)
	}

}
func TestCommercialSchema16MigrationPreservesEvidence(t *testing.T) {
	s, c, in := commercialFixture(t)
	srcID := in.Evidence[0].ID
	if _, err := s.DB.Exec("DROP TABLE commercial_events; PRAGMA user_version=16"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(s.DB); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Source(srcID); err != nil {
		t.Fatal(err)
	}
	recordEventFixture(t, s, c, in, "after-migration")
}

func TestCommercialReplayChecksHistoricalBuyerSnapshot(t *testing.T) {
	s, c, in := commercialFixture(t)
	buyer, err := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Synthetic buyer"})
	if err != nil {
		t.Fatal(err)
	}
	deal, err := dealFrom(s.DB, in.OpportunityID)
	if err != nil {
		t.Fatal(err)
	}
	deal.ContactIDs = []string{buyer.ID}
	deal = saveRaw(t, s, c, deal)
	in.ExpectedVersion = deal.Version
	recordEventFixture(t, s, c, in, "buyer-event")
	deal.ContactIDs = nil
	saveRaw(t, s, c, deal)
	c.View = func(e Entity) (Entity, bool) { return e, e.ID != buyer.ID }
	for _, key := range []string{"buyer-event", "buyer-other-key"} {
		if _, err := s.Execute("sales", c, Command{Key: key, Operation: "record_commercial_event", CommercialEvent: &in}); err != ErrNotVisible {
			t.Fatal("historical buyer replay was not blocked", err)
		}
	}
}

func TestCommercialHistoryPreservesOriginalIdentityAcrossMerge(t *testing.T) {
	s, c, in := commercialFixture(t)
	original := recordEventFixture(t, s, c, in, "paid")
	survivor, err := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Surviving purchaser"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Execute("owner", c, Command{Key: "merge", Operation: "merge_entities", Merge: &MergeInput{SurvivorID: survivor.ID, DuplicateID: in.Customer, Reason: "Synthetic duplicate"}}); err != nil {
		t.Fatal(err)
	}
	c.View = func(e Entity) (Entity, bool) { return e, e.ID != in.Customer }
	history, err := s.CommercialHistory(survivor.ID, nil, nil, func(id string) bool { return id != in.Customer })
	if err != nil || len(history.Events) != 1 || history.Events[0].Input.Customer != in.Customer {
		t.Fatal(history, err)
	}
	d, err := dealFrom(s.DB, in.OpportunityID)
	if err != nil {
		t.Fatal(err)
	}
	correction := in
	correction.Customer = survivor.ID
	correction.ExpectedVersion = d.Version
	correction.Supersedes = original.ID
	correction.ExternalRef = "merged-correction"
	recordEventFixture(t, s, c, correction, "merged-correction")
}
