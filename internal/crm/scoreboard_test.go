package crm

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestScoreboardAuthorizedGroupsAndStableOrder(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "crm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	fixtures := []Deal{
		{Title: "Hidden", Owner: "hidden", Stage: "won", Currency: "BRL", Amount: 9000},
		{Title: "Z open", Owner: "z", Stage: "lead", Currency: "BRL", Amount: 100},
		{Title: "A won", Owner: "a", Stage: "won", Currency: "USD", Amount: 200},
		{Title: "A lost", Owner: "a", Stage: "lost", Currency: "BRL", Amount: 300},
		{Title: "Other", Owner: "b", Stage: "lead", Currency: "USD", Amount: 400},
	}
	src, err := exec[Source](t, s, "fixture", Config{Mode: "native"}, Command{Key: "source", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "scoreboard", OccurredAt: "2026-12-01T12:00:00Z", Text: "We will send a proposal."}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range fixtures {
		saved, err := s.Save(d)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Execute("fixture", Config{Mode: "native"}, Command{Key: saved.ID, Operation: "save_commitments", Commitments: &CommitmentsInput{OpportunityID: saved.ID, SourceID: src.ID, Items: []CommitmentInput{{Owner: "us", Description: "Send proposal", Confidence: .9, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "send a proposal"}}}}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	group := func(owner string) (string, bool) {
		if owner == "hidden" {
			return "", false
		}
		if owner == "b" {
			return "Other", true
		}
		return "Team", true
	}
	rows, err := s.Scoreboard(at, group)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Group != "Other" || rows[1].Group != "Team" {
		t.Fatalf("groups: %+v", rows)
	}
	team := rows[1]
	if !reflect.DeepEqual(team.Agents, []string{"a", "z"}) || !reflect.DeepEqual(team.Opportunities, map[string]int{"open": 1, "won": 1, "lost": 1}) {
		t.Fatalf("team: %+v", team)
	}
	if !reflect.DeepEqual(team.OpenValue, map[string]int64{"BRL": 100}) || !reflect.DeepEqual(team.WonValue, map[string]int64{"USD": 200}) {
		t.Fatalf("amounts: %+v", team)
	}
	if team.Fulfillment.Commitments["open"] != 3 || rows[0].Fulfillment.Commitments["open"] != 1 {
		t.Fatalf("fulfillment includes hidden or other-group promises: %+v", rows)
	}
	for i := 0; i < 10; i++ {
		again, err := s.Scoreboard(at, group)
		if err != nil || !reflect.DeepEqual(rows, again) {
			t.Fatalf("unstable report: %+v %v", again, err)
		}
	}
	denied, err := s.Scoreboard(at, func(string) (string, bool) { return "", false })
	if err != nil || len(denied) != 0 {
		t.Fatalf("denied report: %+v %v", denied, err)
	}
	if _, err = s.Scoreboard(at, nil); err == nil {
		t.Fatal("missing authorization accepted")
	}
}
