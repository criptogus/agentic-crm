package crm

import (
	"errors"
	"testing"
	"time"
)

func TestNPSAuthorizationConsistencyAndReplay(t *testing.T) {
	s, c, _ := ftStore(t)
	north, e := s.SaveWith(c.Effective(), Deal{Title: "North", Stage: "lead", Currency: "BRL", Owner: "north", EntityID: "native:customer"})
	if e != nil {
		t.Fatal(e)
	}
	south, e := s.SaveWith(c.Effective(), Deal{Title: "South", Stage: "lead", Currency: "BRL", Owner: "south", EntityID: "native:customer"})
	if e != nil {
		t.Fatal(e)
	}
	owner := func(o string) bool { return o == "north" }
	cmd := Command{Key: "nps-hidden", Operation: "record_nps", NPS: &NPSInput{EntityID: "native:customer", Recipient: "synthetic@example.test", Score: 4}}
	if _, e = s.ExecuteVisible("north", c, cmd, false, owner, nil); !errors.Is(e, ErrNotVisible) {
		t.Fatal("cross-team takeover allowed", e)
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM nps").Scan(&n)
	northTaken, _ := takenOver(s.DB, north.ID)
	southTaken, _ := takenOver(s.DB, south.ID)
	if n != 0 || northTaken || southTaken {
		t.Fatal("failed request mutated state")
	}
	// Promote the own purchase, then transfer it. The same key must not disclose
	// its cached response after the caller loses access.
	cmd.Key = "nps-promoter"
	cmd.NPS.Score = 10
	cmd.NPS.OpportunityID = north.ID
	if _, e = s.ExecuteVisible("north", c, cmd, false, owner, nil); e != nil {
		t.Fatal(e)
	}
	north.Owner = "south"
	if north, e = s.SaveWith(c.Effective(), north); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteVisible("north", c, cmd, false, owner, nil); !errors.Is(e, ErrNotVisible) {
		t.Fatal("replay bypassed handoff", e)
	}
	mismatch := cmd
	mismatch.Key = "mismatch"
	copy := *cmd.NPS
	mismatch.NPS = &copy
	mismatch.NPS.EntityID = "native:other"
	if _, e = s.Execute("owner", c, mismatch); e == nil {
		t.Fatal("mismatched customer accepted")
	}
	future := cmd
	future.Key = "future"
	copy = *cmd.NPS
	future.NPS = &copy
	future.NPS.At = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if _, e = s.Execute("owner", c, future); e == nil {
		t.Fatal("future answer accepted")
	}
}

func TestNPSPrivateSourceAndReports(t *testing.T) {
	s, c, _ := ftStore(t)
	own, e := s.SaveWith(c.Effective(), Deal{Title: "Own", Stage: "won", Currency: "BRL", Owner: "north", EntityID: "native:n"})
	if e != nil {
		t.Fatal(e)
	}
	hidden, e := s.SaveWith(c.Effective(), Deal{Title: "Hidden", Stage: "won", Currency: "BRL", Owner: "south", EntityID: "native:s"})
	if e != nil {
		t.Fatal(e)
	}
	source, e := exec[Source](t, s, "south", c, Command{Key: "private-source", Operation: "record_source", Source: &SourceInput{Kind: "message", ExternalRef: "synthetic-private", OpportunityID: own.ID, Visibility: "private", OccurredAt: time.Now().UTC().Format(time.RFC3339), Text: "Synthetic rating"}})
	if e != nil {
		t.Fatal(e)
	}
	cmd := Command{Key: "private-nps", Operation: "record_nps", NPS: &NPSInput{Recipient: "synthetic@example.test", Score: 10, OpportunityID: own.ID, SourceID: source.ID}}
	if _, e = s.ExecuteVisible("north", c, cmd, false, func(o string) bool { return o == "north" }, func(Source) bool { return false }); !errors.Is(e, ErrNotVisible) {
		t.Fatal("private evidence accepted", e)
	}
	// Owner can record both; own-team read cannot see entity-only hidden answers
	// or answers backed by source content that it cannot read.
	if _, e = s.Execute("owner", c, cmd); e != nil {
		t.Fatal(e)
	}
	cmd.Key = "entity-hidden"
	cmd.NPS = &NPSInput{Recipient: "hidden@example.test", Score: 2, EntityID: hidden.EntityID}
	if _, e = s.Execute("owner", c, cmd); e != nil {
		t.Fatal(e)
	}
	if blocked, e := takenOver(s.DB, hidden.ID); e != nil || blocked {
		t.Fatal("won deal incorrectly taken over")
	}
	allow := func(id string) bool { return id == own.ID }
	r, e := s.NPSReport(allow, 30, "", nil, func(string) bool { return false })
	if e != nil {
		t.Fatal(e)
	}
	if r["overall"].(NPSGroup).Responses != 0 {
		t.Fatal("hidden response leaked", r)
	}
	// Defensive reads ignore future legacy/imported rows.
	s.DB.Exec("INSERT INTO nps(id,entity_id,opportunity_id,recipient_key,product,score,source_id,actor,at) VALUES('future','native:n',?,'r','',0,'','owner','2099-01-01T00:00:00Z')", own.ID)
	latest, e := s.latestNPS(nil)
	if e != nil || latest["native:n"] != 10 {
		t.Fatal("future answer used", latest, e)
	}
}

func TestNPSSurveyPrivacyAndUnanimousUncertainty(t *testing.T) {
	s, c, _ := ftStore(t)
	d, e := s.SaveWith(c.Effective(), Deal{Title: "Survey", Stage: "won", Currency: "BRL", Owner: "north", EntityID: "native:n"})
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -60).Format(time.RFC3339Nano)
	if _, e = s.DB.Exec("UPDATE stage_history SET at=? WHERE deal_id=?", old, d.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("INSERT INTO nps(id,entity_id,opportunity_id,recipient_key,product,score,source_id,actor,at) VALUES('private-survey','native:n',?,'hash','',10,'private-source','north',?)", d.ID, now.Format(time.RFC3339Nano)); e != nil {
		t.Fatal(e)
	}
	// A database-querying source callback also guards against single-connection deadlocks.
	sourceDenied := func(string) bool {
		var n int
		if e = s.DB.QueryRow("SELECT count(*) FROM nps").Scan(&n); e != nil {
			t.Fatal(e)
		}
		return false
	}
	allow := func(id string) bool { return id == d.ID }
	due, e := s.SurveysDue(c, allow, now, func(string) bool { return true }, sourceDenied)
	if e != nil || len(due) != 1 {
		t.Fatal("private survey suppressed visible due item", due, e)
	}
	due, e = s.SurveysDue(c, allow, now, func(string) bool { return false }, sourceDenied)
	if e != nil || len(due) != 0 {
		t.Fatal("hidden customer exposed", due, e)
	}
	report, e := s.NPSReport(allow, 30, "", nil, sourceDenied)
	if e != nil || report["overall"].(NPSGroup).Responses != 0 {
		t.Fatal(report, e)
	}
	latest, e := s.latestNPS(allow, nil, sourceDenied)
	if e != nil || len(latest) != 0 {
		t.Fatal(latest, e)
	}
	for _, scores := range [][]int{{10}, {0}, {8}, {10, 10, 10}} {
		g := npsGroup("synthetic", scores)
		if g.Margin95 <= 0 || g.Lower95 >= g.Upper95 || g.Lower95 < -100 || g.Upper95 > 100 {
			t.Fatal("false certainty", g)
		}
	}
}

func TestNPSEventUsesActualRecordID(t *testing.T) {
	s, c, d := ftStore(t)
	result, e := exec[map[string]any](t, s, "owner", c, Command{Key: "nps-event", Operation: "record_nps", NPS: &NPSInput{Recipient: "synthetic@example.test", Score: 10, OpportunityID: d.ID}})
	if e != nil {
		t.Fatal(e)
	}
	var id string
	if e = s.DB.QueryRow("SELECT record_id FROM command_events WHERE command_key='nps-event'").Scan(&id); e != nil || id != result["id"] {
		t.Fatal(id, result, e)
	}
	visible, e := s.NPSRecordVisible(id, func(string) bool { return false })
	if e != nil || visible {
		t.Fatal("hidden NPS event visible", visible, e)
	}
}
