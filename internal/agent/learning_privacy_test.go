package agent

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestLearningAggregatesExcludePrivateSourceReviews(t *testing.T) {
	base := setup(t)
	var sharedSource, privateSource string
	for _, stage := range []string{"won", "lost"} {
		for i := 0; i < 6; i++ {
			key := fmt.Sprintf("%s-%d", stage, i)
			deal, err := base.Store.Save(crm.Deal{Title: "Synthetic " + key, Stage: stage, Currency: "BRL", Owner: "alice"})
			if err != nil {
				t.Fatal(err)
			}
			visibility, score := "shared", 0
			if stage == "won" {
				visibility, score = "private", 2
			}
			res, err := base.Store.Execute("alice", base.Brain, crm.Command{Key: "source-" + key, Operation: "record_source", Source: &crm.SourceInput{Kind: "meeting", ExternalRef: key, OpportunityID: deal.ID, OccurredAt: "2026-12-01T12:00:00Z", Visibility: visibility, Text: "Client: Synthetic pain evidence."}})
			if err != nil {
				t.Fatal(err)
			}
			var source crm.Source
			if err := json.Unmarshal(res.Value, &source); err != nil {
				t.Fatal(err)
			}
			criterion := crm.CriterionScore{Criterion: "pain_identified", Score: score}
			if score > 0 {
				criterion.Evidence = []crm.Evidence{{Kind: "source", ID: source.ID, Revision: source.Revision, Quote: "Synthetic pain evidence."}}
			}
			if _, err := base.Store.Execute("alice", base.Brain, crm.Command{Key: "review-" + key, Operation: "save_review", Review: &crm.ReviewInput{SourceID: source.ID, Scores: []crm.CriterionScore{criterion}}}); err != nil {
				t.Fatal(err)
			}
			if visibility == "shared" {
				sharedSource = source.ID
			} else {
				privateSource = source.ID
			}
		}
	}
	alice := Member{Agent: "alice", Person: "alice-person", Team: "sales", Visibility: "team"}
	bob := Member{Agent: "bob", Person: "bob-person", Team: "sales", Visibility: "team"}
	reader := base
	reader.Principal = &Principal{ID: "bob", Person: bob.Person, Team: "sales", Visibility: "team", Scopes: map[string]string{"learning:read": "allow"}, directory: map[string]Member{"alice": alice, "bob": bob}}
	result := reader.Call("crm_learning", []byte(`{"op":"benchmark"}`))
	if !result.OK {
		t.Fatal(result.Error)
	}
	benchmark := result.Data.(crm.Benchmark)
	for _, criterion := range benchmark.Criteria {
		if criterion.Won.N != 0 || criterion.Lost.N != 6 {
			t.Fatalf("private-source aggregate leaked: %+v", criterion)
		}
	}
	result = reader.Call("crm_learning", []byte(`{"op":"weekly"}`))
	if !result.OK {
		t.Fatal(result.Error)
	}
	if drivers := result.Data.(map[string]any)["conversation_drivers"].([]crm.CriterionBenchmark); len(drivers) != 0 {
		t.Fatal("private source drives weekly findings", drivers)
	}
	args, _ := json.Marshal(map[string]string{"op": "coach", "source_id": sharedSource})
	result = reader.Call("crm_learning", args)
	if !result.OK {
		t.Fatal(result.Error)
	}
	if gaps := result.Data.(map[string]any)["gaps"].([]crm.CoachingGap); len(gaps) != 0 {
		t.Fatal("private benchmark informed coaching", gaps)
	}
	args, _ = json.Marshal(map[string]string{"op": "coach", "source_id": privateSource})
	if result = reader.Call("crm_learning", args); result.OK {
		t.Fatal("private source coaching exposed")
	}
	// The author still sees all reviews; protection is source-specific, not a
	// blanket exclusion of an otherwise visible opportunity.
	reader.Principal.ID = "alice"
	reader.Principal.Person = "alice-person"
	result = reader.Call("crm_learning", []byte(`{"op":"benchmark"}`))
	if !result.OK {
		t.Fatal(result.Error)
	}
	if result.Data.(crm.Benchmark).Criteria[0].Won.N != 6 {
		t.Fatal("author lost access to own source")
	}
}
