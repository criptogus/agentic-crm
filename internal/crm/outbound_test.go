package crm

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func planSend(t *testing.T, s *Store, c Config, actor, key, dealID, to string, tags *MessageTags) Action {
	t.Helper()
	a, e := exec[Action](t, s, actor, c, Command{Key: key, Operation: "plan_action", Action: &ActionInput{OpportunityID: dealID, Channel: "email", Recipient: to, Body: "Hello " + key, Tags: tags}})
	if e != nil {
		t.Fatal(e)
	}
	return a
}

func TestContactRulesOptOutAndTakeover(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	c.Contact = &ContactPolicy{Timezone: "America/Sao_Paulo", StartHour: 9, EndHour: 18, DailyPerAgent: 2, MinHoursPerContact: 48}
	if validateContact(&ContactPolicy{StartHour: 18, EndHour: 9}) == nil || validateContact(&ContactPolicy{Timezone: "Mars/Base"}) == nil {
		t.Fatal("invalid contact policy accepted")
	}
	// Dispatch-only fixture setup: plan with policy disabled, then enforce the
	// configured policy at the explicit dispatch clock. Plan checks have a separate test.
	planning := c
	planning.Contact = nil
	monday10 := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC) // 10:00 in São Paulo
	night := time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC)   // 20:30 in São Paulo
	sunday := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	dispatch := func(a Action, at time.Time) error {
		tx, _ := s.DB.Begin()
		defer tx.Rollback()
		_, e := beginDispatch(tx, c, "sdr", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, at)
		if e == nil {
			tx.Commit()
		}
		return e
	}
	a1 := planSend(t, s, planning, "sdr", "a1", d.ID, "Ana@Acme.test", nil)
	if e := dispatch(a1, night); !errors.Is(e, ErrContactRule) || !strings.Contains(e.Error(), "contact hours") {
		t.Fatal("night send allowed", e)
	}
	if e := dispatch(a1, sunday); !errors.Is(e, ErrContactRule) {
		t.Fatal("sunday send allowed", e)
	}
	if e := dispatch(a1, monday10); e != nil {
		t.Fatal(e)
	}
	a2 := planSend(t, s, planning, "sdr", "a2", d.ID, "ana@acme.test", nil)
	if e := dispatch(a2, monday10.Add(time.Hour)); !errors.Is(e, ErrContactRule) || !strings.Contains(e.Error(), "spacing") {
		t.Fatal("spacing not enforced (case-insensitive recipient)", e)
	}
	b := planSend(t, s, planning, "sdr", "b", d.ID, "+55 (31) 98888-1111", nil)
	if e := dispatch(b, monday10.Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	x := planSend(t, s, planning, "sdr", "x", d.ID, "x@other.test", nil)
	if e := dispatch(x, monday10.Add(2*time.Hour)); !errors.Is(e, ErrContactRule) || !strings.Contains(e.Error(), "daily limit") {
		t.Fatal("daily cap not enforced", e)
	}
	// Opt-out by phone in another format blocks planning and cancels pending.
	pending := planSend(t, s, planning, "sales", "p", d.ID, "31988881111", nil)
	if _, e := s.Execute("sdr", c, Command{Key: "o", Operation: "record_optout", OptOut: &OptOutInput{Recipient: "+55 31 98888-1111", Reason: "asked to stop"}}); e != nil {
		t.Fatal(e)
	}
	if got, _ := actionFrom(s.DB, pending.ID); got.State != "cancelled" {
		t.Fatal("pending action not cancelled", got.State)
	}
	if _, e := s.Execute("sales", c, Command{Key: "again", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "whatsapp", Recipient: "5531988881111", Body: "hi"}}); !errors.Is(e, ErrOptedOut) {
		t.Fatal("opted-out recipient planned", e)
	}
	var stored string
	s.DB.QueryRow("SELECT recipient_key FROM contact_optouts").Scan(&stored)
	if strings.Contains(stored, "9888") {
		t.Fatal("opt-out stored in clear")
	}
	// Human takeover blocks agents until released.
	s.Execute("owner", c, Command{Key: "t", Operation: "takeover", Takeover: &TakeoverInput{OpportunityID: d.ID, Person: "Gus"}})
	if _, e := s.Execute("sdr", c, Command{Key: "t1", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "new@acme.test", Body: "hi"}}); !errors.Is(e, ErrTakeover) {
		t.Fatal("takeover ignored", e)
	}
	s.Execute("owner", c, Command{Key: "r", Operation: "takeover", Takeover: &TakeoverInput{OpportunityID: d.ID, Release: true}})
	planSend(t, s, planning, "sdr", "after", d.ID, "new@acme.test", nil)
}

func TestCheckListBeforeOutbound(t *testing.T) {
	s, c, _ := ftStore(t)
	ws := t.TempDir()
	Init(ws)
	nc, _ := LoadConfig(filepath.Join(ws, "config.json"))
	c.Mode, c.Root, c.Namespace, c.Mappings = nc.Mode, nc.Root, nc.Namespace, nc.Mappings
	SaveEntity(c, SaveEntityInput{Kind: "organization", Name: "Customer Corp"})
	p, _ := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Paula", Metadata: map[string]string{"email": "paula@open.test"}})
	won, _ := s.Save(Deal{Title: "Customer Corp Ltda", Stage: "won", Currency: "BRL", Owner: "sales"})
	_ = won
	open, _ := s.Save(Deal{Title: "Open deal", Stage: "lead", Currency: "BRL", Owner: "hunter", ContactIDs: []string{p.ID}})
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	a := planSend(t, s, c, "sdr", "r", open.ID, "recent@x.test", nil)
	tx, _ := s.DB.Begin()
	beginDispatch(tx, c, "sdr", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, time.Now().UTC())
	tx.Commit()
	s.Execute("sdr", c, Command{Key: "o", Operation: "record_optout", OptOut: &OptOutInput{Recipient: "stop@x.test"}})
	res, e := s.CheckList(c, []ListContact{
		{Ref: "1", Email: "fresh@new.test", Company: "Brand New"},
		{Ref: "2", Company: "customer corp"},
		{Ref: "3", Email: "PAULA@open.test"},
		{Ref: "4", Email: "recent@x.test"},
		{Ref: "5", Email: "stop@x.test", Company: "Customer Corp"},
	}, func(id string) bool { return id != open.ID })
	if e != nil {
		t.Fatal(e)
	}
	want := map[string]string{"1": "ok", "2": "customer", "3": "open_opportunity", "4": "recently_contacted", "5": "opted_out"}
	for _, v := range res {
		if v.Status != want[v.Ref] {
			t.Fatalf("row %s: got %s want %s (%v)", v.Ref, v.Status, want[v.Ref], v.Reasons)
		}
		if v.Ref == "3" && v.Owner != "" {
			t.Fatal("owner of an invisible opportunity leaked")
		}
	}
}

func sendAndRespond(t *testing.T, s *Store, c Config, dealID string, i int, tags *MessageTags, kind string) {
	t.Helper()
	a := planSend(t, s, c, "sdr", fmt.Sprintf("m%d", i), dealID, fmt.Sprintf("p%d@x.test", i), tags)
	tx, _ := s.DB.Begin()
	if _, e := beginDispatch(tx, c, "sdr", DispatchInput{ActionID: a.ID, PayloadHash: a.PayloadHash}, time.Now().UTC().Add(-time.Hour)); e != nil {
		t.Fatal(e)
	}
	tx.Commit()
	if kind != "" {
		if _, e := s.Execute("sdr", c, Command{Key: fmt.Sprintf("r%d", i), Operation: "record_response", Response: &ResponseInput{ActionID: a.ID, Kind: kind}}); e != nil {
			t.Fatal(e)
		}
	}
}

func TestExperimentsMessageStatsAndWeekly(t *testing.T) {
	s, c, d := ftStore(t)
	c.Execution = ExecutionPolicy{AutoApprove: []string{"*"}}
	c.Learning = LearningPolicy{MinSample: 30}
	x, e := exec[Experiment](t, s, "sdr", c, Command{Key: "x", Operation: "create_experiment", Experiment: &ExperimentInput{Name: "Hook test", Hypothesis: "data beats case", Variants: []string{"case_study", "data_point"}, Metric: "reply", Segment: "hr"}})
	if e != nil {
		t.Fatal(e)
	}
	// Assignment is sticky and decided by the CRM.
	v1, _ := exec[map[string]any](t, s, "sdr", c, Command{Key: "a1", Operation: "assign_variant", Assign: &AssignInput{ExperimentID: x.ID, Recipient: "Same@x.test"}})
	v2, _ := exec[map[string]any](t, s, "sdr", c, Command{Key: "a2", Operation: "assign_variant", Assign: &AssignInput{ExperimentID: x.ID, Recipient: "same@x.test"}})
	if v1["variant"] != v2["variant"] {
		t.Fatal("assignment not sticky")
	}
	// Collect 60 CRM-assigned recipients per variant; outcomes are synthetic.
	counts := map[string]int{}
	for i := 0; counts["case_study"] < 60 || counts["data_point"] < 60; i++ {
		assigned, err := exec[map[string]any](t, s, "sdr", c, Command{Key: fmt.Sprintf("assign-%d", i), Operation: "assign_variant", Assign: &AssignInput{ExperimentID: x.ID, Recipient: fmt.Sprintf("p%d@x.test", i)}})
		if err != nil {
			t.Fatal(err)
		}
		variant := assigned["variant"].(string)
		if counts[variant] >= 60 {
			continue
		}
		counts[variant]++
		kind := ""
		if variant == "data_point" && counts[variant]%2 == 0 || variant == "case_study" && counts[variant]%10 == 0 {
			kind = "reply"
		}
		hook := map[string]string{"case_study": "case", "data_point": "data"}[variant]
		sendAndRespond(t, s, c, d.ID, i, &MessageTags{Hook: hook, Segment: "hr", ExperimentID: x.ID, Variant: variant}, kind)
	}
	res, e := s.ExperimentResults(c, nil, x.ID)
	if e != nil || res[0].Decision != "winner" || res[0].Experiment.Winner != "data_point" {
		b, _ := json.Marshal(res)
		t.Fatal(e, string(b))
	}
	groups, total, _ := s.MessageStats(c, nil, 30, "")
	if total.N != 120 {
		t.Fatal(total)
	}
	findings := map[string]string{}
	for _, g := range groups {
		if g.Dimension == "hook" {
			findings[g.Value] = g.Finding
			if g.Replies.Low95 > g.Replies.Rate || g.Replies.High95 < g.Replies.Rate {
				t.Fatal("interval does not contain the rate", g)
			}
		}
	}
	if findings["data"] != "leading" || findings["case"] != "lagging" {
		t.Fatal(findings)
	}
	w, e := s.WeeklyLearning(c, nil, time.Now().UTC())
	if e != nil || len(w["keep_doing"].([]GroupStat)) == 0 || len(w["stop_doing"].([]GroupStat)) == 0 {
		t.Fatal("weekly report misses findings", e)
	}
	// Small samples never produce findings.
	c.Learning.MinSample = 1000
	if g, _, _ := s.MessageStats(c, nil, 30, ""); len(g) != 0 {
		t.Fatal("groups below min_sample reported")
	}
	// A reply that asks to stop opts the recipient out.
	if _, e = s.Execute("sdr", c, Command{Key: "stop", Operation: "record_response", Response: &ResponseInput{ActionID: firstSent(t, s), Kind: "optout"}}); e != nil {
		t.Fatal(e)
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM contact_optouts").Scan(&n)
	if n != 1 {
		t.Fatal("optout reply not recorded as opt-out")
	}
}

func firstSent(t *testing.T, s *Store) string {
	var id string
	s.DB.QueryRow("SELECT id FROM actions WHERE state='dispatched' LIMIT 1").Scan(&id)
	return id
}

func TestICPFitAndConversationCoaching(t *testing.T) {
	s, c, _ := ftStore(t)
	c.Learning = LearningPolicy{MinSample: 10, ICPAttributes: []string{"segment"}, OurSpeakers: []string{"Gus"}}
	if validateLearning(LearningPolicy{ICPAttributes: []string{"religion"}}) == nil {
		t.Fatal("protected attribute accepted for ICP")
	}
	c.Schema = &Schema{Fields: []FieldDef{{Key: "segment", Type: "text"}}}
	mk := func(seg, stage string, n int) []Deal {
		out := []Deal{}
		for i := 0; i < n; i++ {
			d, e := s.SaveWith(c.Effective(), Deal{Title: seg, Stage: stage, Currency: "BRL", Fields: map[string]any{"segment": seg}})
			if e != nil {
				t.Fatal(e)
			}
			out = append(out, d)
		}
		return out
	}
	wonRetail := mk("retail", "won", 16)
	mk("retail", "lost", 4)
	mk("industry", "won", 3)
	lostIndustry := mk("industry", "lost", 17)
	icp, e := s.ICP(c, nil)
	if e != nil || len(icp.ICP) != 1 || icp.ICP[0].Value != "retail" || len(icp.AntiICP) != 1 || icp.AntiICP[0].Value != "industry" {
		b, _ := json.Marshal(icp)
		t.Fatal(e, string(b))
	}
	if fit, _ := s.Fit(c, nil, map[string]string{"segment": "retail"}, ""); fit.Score <= 50 || len(fit.Reasons) == 0 {
		t.Fatal(fit)
	}
	if fit, _ := s.Fit(c, nil, map[string]string{"segment": "industry"}, ""); fit.Score >= 50 {
		t.Fatal(fit)
	}
	// Conversations: won deals end with a dated next step, lost ones do not.
	review := func(i int, d Deal, withNext bool) string {
		text := "Gus: What happens if nothing changes?\nAna: We lose the Q3 window.\n"
		if withNext {
			text += "Gus: Next step: demo on Friday 12/12 with your CFO.\n"
		} else {
			text += "Gus: I will send some material.\n"
		}
		src, e := exec[Source](t, s, "sales", c, Command{Key: fmt.Sprintf("s%d", i), Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: fmt.Sprintf("m%d", i), OccurredAt: "2026-12-01T10:00:00Z", Text: text, OpportunityID: d.ID}})
		if e != nil {
			t.Fatal(e)
		}
		scores := []CriterionScore{{Criterion: "pain_identified", Score: 2, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "We lose the Q3 window."}}}}
		if withNext {
			scores = append(scores, CriterionScore{Criterion: "next_step_with_date", Score: 2, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "demo on Friday 12/12"}}})
		} else {
			scores = append(scores, CriterionScore{Criterion: "next_step_with_date", Score: 0})
		}
		if _, e = s.Execute("sales", c, Command{Key: fmt.Sprintf("v%d", i), Operation: "save_review", Review: &ReviewInput{SourceID: src.ID, Scores: scores}}); e != nil {
			t.Fatal(e)
		}
		return src.ID
	}
	for i := 0; i < 8; i++ {
		review(i, wonRetail[i], true)
		review(100+i, lostIndustry[i], false)
	}
	// Invented quote rejected.
	src, _ := exec[Source](t, s, "sales", c, Command{Key: "bad-src", Operation: "record_source", Source: &SourceInput{Kind: "meeting", ExternalRef: "bad", OccurredAt: "2026-12-01T10:00:00Z", Text: "Gus: hi\nAna: bye\n", OpportunityID: wonRetail[9].ID}})
	if _, e = s.Execute("sales", c, Command{Key: "bad", Operation: "save_review", Review: &ReviewInput{SourceID: src.ID, Scores: []CriterionScore{{Criterion: "pain_identified", Score: 2, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "they said budget is approved"}}}}}}); !errors.Is(e, ErrEvidence) {
		t.Fatal("invented quote accepted", e)
	}
	b, _ := s.ConversationBenchmark(c, nil)
	sep := map[string]bool{}
	for _, cb := range b.Criteria {
		sep[cb.Criterion] = cb.Separates
	}
	if !sep["next_step_with_date"] || sep["pain_identified"] {
		t.Fatal(b)
	}
	weak := review(200, wonRetail[10], false)
	coach, e := s.Coach(c, nil, weak)
	if e != nil {
		t.Fatal(e)
	}
	gaps := coach["gaps"].([]CoachingGap)
	if len(gaps) == 0 || gaps[0].Criterion != "next_step_with_date" || gaps[0].Suggest == "" {
		t.Fatal(gaps)
	}
	m := coach["review"].(*Review).Metrics
	if m.OurQuestions != 1 || m.OurTalkShare == nil || m.Turns != 3 {
		t.Fatal(m)
	}
}
