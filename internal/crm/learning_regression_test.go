package crm

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestResponsesRejectFutureAndPreDispatchTimes(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	a := planSend(t, s, c, "sales", "response-clock", d.ID, "synthetic@example.test", nil)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	dispatched := now.Add(-time.Hour)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := beginDispatch(tx, c, "sales", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, dispatched); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{now.Add(time.Second), dispatched.Add(-time.Second)} {
		tx, err := s.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		_, err = recordResponse(tx, "sales", ResponseInput{ActionID: a.ID, Kind: "reply", At: at.Format(time.RFC3339)}, now)
		tx.Rollback()
		if err == nil {
			t.Fatalf("invalid response time accepted: %s", at)
		}
	}
	tx, err = s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recordResponse(tx, "sales", ResponseInput{ActionID: a.ID, Kind: "reply", At: dispatched.Format(time.RFC3339)}, now); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.DB.QueryRow("SELECT count(*) FROM responses").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

// This fixture isolates the inference from message dispatch and assignment:
// historical per-variant counts are stored directly, with synthetic recipients.
func experimentCounts(t *testing.T, hits []int) ExperimentResult {
	t.Helper()
	s, c, d := ftStore(t)
	c.Learning.MinSample = 30
	variants := make([]string, len(hits))
	for i := range variants {
		variants[i] = fmt.Sprintf("variant_%d", i)
	}
	experiment, err := exec[Experiment](t, s, "research", c, Command{Key: "experiment", Operation: "create_experiment", Experiment: &ExperimentInput{Name: "Synthetic comparison", Variants: variants, Metric: "reply", MaxSample: 100}})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for variant, won := range hits {
		for i := 0; i < 100; i++ {
			id := fmt.Sprintf("synthetic-%d-%d", variant, i)
			a := Action{ID: id, Actor: "research", State: "delivered", Input: ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: id + "@example.test", Tags: &MessageTags{ExperimentID: experiment.ID, Variant: variants[variant]}}, Attempts: []Attempt{{Started: "2026-12-01T12:00:00Z", Outcome: "delivered"}}}
			raw, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec("INSERT INTO actions(id,payload,state) VALUES(?,?,'delivered')", id, raw); err != nil {
				t.Fatal(err)
			}
			if i < won {
				if _, err := tx.Exec("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES(?,?,?,'reply','','research','2026-12-01T13:00:00Z')", id, id, recipientKey(a.Input.Recipient)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	results, err := s.ExperimentResults(c, nil, experiment.ID)
	if err != nil || len(results) != 1 {
		t.Fatal(results, err)
	}
	return results[0]
}

func TestExperimentWinnerMustOutperformEveryAlternative(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hits   []int
		winner string
	}{
		{"inferior variant cannot crown control", []int{50, 70, 0}, "variant_1"},
		{"strong control wins", []int{90, 30, 20}, "variant_0"},
		{"tied leaders have no winner", []int{20, 80, 80}, ""},
		{"only one inferior variant proves no global winner", []int{50, 51, 0}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := experimentCounts(t, tc.hits)
			if tc.winner == "" {
				if result.Decision == "winner" {
					t.Fatalf("unsupported winner: %+v", result)
				}
			} else if result.Decision != "winner" || result.Experiment.Winner != tc.winner {
				t.Fatalf("wrong winner: %+v", result)
			}
		})
	}
}

func learningDeals(t *testing.T, s *Store, c Config, segment, stage string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := s.SaveWith(c.Effective(), Deal{Title: fmt.Sprintf("Synthetic %s %d", segment, i), Stage: stage, Currency: "BRL", Fields: map[string]any{"segment": segment}}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestICPRequiresComparatorAndFitRetainsZeroWinEvidence(t *testing.T) {
	s, c, _ := ftStore(t)
	c.Learning = LearningPolicy{MinSample: 30, ICPAttributes: []string{"segment"}}
	c.Schema = &Schema{Fields: []FieldDef{{Key: "segment", Type: "text"}}}
	learningDeals(t, s, c, "retail", "won", 30)
	report, err := s.ICP(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ICP) != 0 || len(report.AntiICP) != 0 {
		t.Fatalf("no comparator produced finding: %+v", report)
	}
	learningDeals(t, s, c, "industry", "lost", 29)
	report, err = s.ICP(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.ICP) != 0 {
		t.Fatal("undersized comparator produced finding", report)
	}
	learningDeals(t, s, c, "industry", "lost", 1)
	report, err = s.ICP(c, nil)
	if err != nil || len(report.AntiICP) != 1 {
		t.Fatal(report, err)
	}
	fit, err := s.Fit(c, nil, map[string]string{"segment": "industry"}, "")
	if err != nil || fit.Score >= 50 || fit.Known != 1 || len(fit.Reasons) != 1 {
		t.Fatalf("zero-win segment was discarded: %+v %v", fit, err)
	}
	if fit.Score < 0 || fit.Score > 100 {
		t.Fatal(fit)
	}
}

func TestReviewUpdatePreservesDatabasePayloadAndEventIdentity(t *testing.T) {
	s, c, d := ftStore(t)
	src, err := exec[Source](t, s, "sales", c, Command{Key: "stable-source", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "stable-review", OpportunityID: d.ID, OccurredAt: "2026-12-01T12:00:00Z", Text: "Synthetic conversation."}})
	if err != nil {
		t.Fatal(err)
	}
	var firstID string
	for i := 0; i < 2; i++ {
		review, err := exec[Review](t, s, "sales", c, Command{Key: fmt.Sprintf("review-update-%d", i), Operation: "save_review", Review: &ReviewInput{SourceID: src.ID, Scores: []CriterionScore{{Criterion: "pain_identified", Score: 0}}, Summary: fmt.Sprintf("Revision %d", i)}})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstID = review.ID
		} else if review.ID != firstID {
			t.Fatalf("review identity changed %s -> %s", firstID, review.ID)
		}
		var rowID, payloadID, eventID string
		if err := s.DB.QueryRow("SELECT id,json_extract(payload,'$.id') FROM conversation_reviews WHERE source_id=?", src.ID).Scan(&rowID, &payloadID); err != nil {
			t.Fatal(err)
		}
		if err := s.DB.QueryRow("SELECT record_id FROM command_events WHERE operation='save_review' ORDER BY id DESC LIMIT 1").Scan(&eventID); err != nil {
			t.Fatal(err)
		}
		if rowID != firstID || payloadID != firstID || eventID != firstID {
			t.Fatalf("inconsistent IDs row=%s payload=%s event=%s expected=%s", rowID, payloadID, eventID, firstID)
		}
	}
}
