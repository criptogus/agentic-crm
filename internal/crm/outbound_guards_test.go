package crm

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContactPlanAndDispatcherGuards(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	c.Contact = &ContactPolicy{Timezone: "UTC", StartHour: 9, EndHour: 18, DailyPerAgent: 1}
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	input := ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "a@example.test", Body: "hello"}
	tx, _ := s.DB.Begin()
	defer tx.Rollback()
	if _, err := planAction(tx, c, "planner", input, at.Add(12*time.Hour)); !errors.Is(err, ErrContactRule) {
		t.Fatalf("night plan: %v", err)
	}
	a, err := planAction(tx, c, "planner", input, at)
	if err != nil {
		t.Fatal(err)
	}
	input.Recipient = "b@example.test"
	b, err := planAction(tx, c, "planner", input, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = beginDispatch(tx, c, "dispatcher", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, at); err != nil {
		t.Fatal(err)
	}
	if _, err = beginDispatch(tx, c, "dispatcher", DispatchInput{ActionID: b.ID, PayloadHash: b.PayloadHash}, at); !errors.Is(err, ErrContactRule) {
		t.Fatalf("dispatcher cap: %v", err)
	}
	if _, err = planAction(tx, c, "dispatcher", input, at); !errors.Is(err, ErrContactRule) {
		t.Fatalf("plan cap: %v", err)
	}
	input.ScheduledFor = at.Add(24 * time.Hour).Format(time.RFC3339)
	if _, err = planAction(tx, c, "dispatcher", input, at); err != nil {
		t.Fatalf("scheduled recovery: %v", err)
	}
}

func TestMeetingCannotBypassPermanentContactGuards(t *testing.T) {
	for _, guard := range []string{"optout", "takeover"} {
		t.Run(guard, func(t *testing.T) {
			s, c, d := ftStore(t)
			c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
			tx, _ := s.DB.Begin()
			defer tx.Rollback()
			at := time.Now().UTC()
			in := ActionInput{OpportunityID: d.ID, Channel: "meeting", Recipient: "person@example.test", Body: "invite"}
			a, err := planAction(tx, c, "agent", in, at)
			if err != nil {
				t.Fatal(err)
			}
			want := ErrTakeover
			if guard == "optout" {
				want = ErrOptedOut
				_, err = recordOptOut(tx, "owner", OptOutInput{Recipient: in.Recipient}, at)
			} else {
				_, err = recordTakeover(tx, "owner", TakeoverInput{OpportunityID: d.ID}, at)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = planAction(tx, c, "agent", in, at); !errors.Is(err, want) {
				t.Fatalf("plan guard: %v", err)
			}
			if err = checkBeforeDispatch(tx, c, "agent", a, at); !errors.Is(err, want) {
				t.Fatalf("dispatch guard: %v", err)
			}
		})
	}
}

func TestExperimentTagsRequireStickyAssignment(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	tx, _ := s.DB.Begin()
	defer tx.Rollback()
	at := time.Now().UTC()
	x, err := createExperiment(tx, c, "agent", ExperimentInput{Name: "Test", Variants: []string{"a", "b"}, Metric: "reply"}, at)
	if err != nil {
		t.Fatal(err)
	}
	in := ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "person@example.test", Body: "hello", Tags: &MessageTags{ExperimentID: x.ID, Variant: "a"}}
	if _, err = planAction(tx, c, "agent", in, at); err == nil {
		t.Fatal("accepted missing assignment")
	}
	assigned, err := assignVariant(tx, AssignInput{ExperimentID: x.ID, Recipient: in.Recipient})
	if err != nil {
		t.Fatal(err)
	}
	variant := assigned["variant"].(string)
	other := "a"
	if variant == other {
		other = "b"
	}
	in.Tags.Variant = other
	if _, err = planAction(tx, c, "agent", in, at); err == nil {
		t.Fatal("accepted forged variant")
	}
	in.Tags.Variant = variant
	a, err := planAction(tx, c, "agent", in, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = decideExperiment(tx, x.ID, "", true, at); err != nil {
		t.Fatal(err)
	}
	if _, err = beginDispatch(tx, c, "agent", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, at); err == nil {
		t.Fatal("dispatched stopped experiment")
	}
}

func TestLearningMutationVisibilityAndReplay(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	a := planSend(t, s, c, "agent", "plan", d.ID, "person@example.test", nil)
	if _, err := s.Execute("agent", c, Command{Key: "dispatch", Operation: "begin_dispatch", Dispatch: &DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}}); err != nil {
		t.Fatal(err)
	}
	src, err := exec[Source](t, s, "agent", c, Command{Key: "source", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "guard-source", Text: "Customer: urgent", OccurredAt: time.Now().UTC().Format(time.RFC3339), OpportunityID: d.ID}})
	if err != nil {
		t.Fatal(err)
	}
	commands := []Command{
		{Key: "takeover", Operation: "takeover", Takeover: &TakeoverInput{OpportunityID: d.ID}},
		{Key: "response", Operation: "record_response", Response: &ResponseInput{ActionID: a.ID, Kind: "reply", SourceID: src.ID}},
		{Key: "review", Operation: "save_review", Review: &ReviewInput{SourceID: src.ID, Scores: []CriterionScore{{Criterion: "pain_identified", Score: 0}}}},
	}
	allowed := true
	owner := func(string) bool { return allowed }
	source := func(Source) bool { return allowed }
	for _, cmd := range commands {
		allowed = false
		if _, err = s.ExecuteVisible("agent", c, cmd, false, owner, source); !errors.Is(err, ErrNotVisible) {
			t.Fatalf("%s hidden: %v", cmd.Operation, err)
		}
		allowed = true
		if _, err = s.ExecuteVisible("agent", c, cmd, false, owner, source); err != nil {
			t.Fatalf("%s allowed: %v", cmd.Operation, err)
		}
		allowed = false
		if _, err = s.ExecuteVisible("agent", c, cmd, false, owner, source); !errors.Is(err, ErrNotVisible) {
			t.Fatalf("%s replay: %v", cmd.Operation, err)
		}
	}
}

func TestContactGuardsFailClosedOnStorageErrors(t *testing.T) {
	for _, table := range []string{"contact_optouts", "takeovers"} {
		t.Run(table, func(t *testing.T) {
			s, _, d := ftStore(t)
			tx, _ := s.DB.Begin()
			defer tx.Rollback()
			if _, err := tx.Exec("DROP TABLE " + table); err != nil {
				t.Fatal(err)
			}
			if err := checkBeforePlan(tx, ActionInput{OpportunityID: d.ID, Recipient: "person@example.test", Channel: "email"}); err == nil {
				t.Fatal("failed open")
			}
		})
	}
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	a := planSend(t, s, c, "agent", "corrupt", d.ID, "person@example.test", nil)
	tx, _ := s.DB.Begin()
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE actions SET state='dispatched',payload='invalid-json' WHERE id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := recentSends(tx, time.Now().Add(-24*time.Hour)); err == nil {
		t.Fatal("corrupt send silently ignored")
	}
}

func TestFutureReplyDoesNotExemptSpacing(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	a := planSend(t, s, c, "agent", "future-reply", d.ID, "person@example.test", nil)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	tx, _ := s.DB.Begin()
	defer tx.Rollback()
	if _, err := beginDispatch(tx, c, "agent", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES(?,?,?,?,?,?,?)", newID(), a.ID, recipientKey(a.Input.Recipient), "reply", "", "agent", at.Add(48*time.Hour).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	c.Contact = &ContactPolicy{Timezone: "UTC", StartHour: 9, EndHour: 18, MinHoursPerContact: 24, ExemptRepliedWithin: 48}
	if err := checkBeforeDispatch(tx, c, "agent", a, at.Add(time.Hour)); !errors.Is(err, ErrContactRule) {
		t.Fatalf("future reply exempted spacing: %v", err)
	}
}

func TestContactSpacingLongerThanOneWeek(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	a := planSend(t, s, c, "agent", "long-spacing", d.ID, "person@example.test", nil)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	tx, _ := s.DB.Begin()
	defer tx.Rollback()
	if _, err := beginDispatch(tx, c, "agent", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, at.Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c.Contact = &ContactPolicy{Timezone: "UTC", StartHour: 9, EndHour: 18, MinHoursPerContact: 10 * 24}
	if err := checkBeforeDispatch(tx, c, "agent", a, at); !errors.Is(err, ErrContactRule) {
		t.Fatalf("old send ignored for long spacing: %v", err)
	}
}

func TestCheckListRejectsUnidentifiableRowsAndStorageFailure(t *testing.T) {
	s, c, _ := ftStore(t)
	ws := t.TempDir()
	if err := Init(ws); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	c.Mode, c.Root, c.Namespace, c.Mappings = config.Mode, config.Root, config.Namespace, config.Mappings
	for _, row := range []ListContact{{}, {Ref: "reference-only"}, {Email: " \t", Phone: "\n", Company: " "}} {
		if _, err := s.CheckList(c, []ListContact{row}, nil); err == nil {
			t.Fatalf("accepted unidentifiable row: %#v", row)
		}
	}
	if _, err := s.DB.Exec("DROP TABLE contact_optouts"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckList(c, []ListContact{{Email: "person@example.test"}}, nil); err == nil || !strings.Contains(err.Error(), "contact_optouts") {
		t.Fatalf("expected opt-out storage failure, got %v", err)
	}
}
