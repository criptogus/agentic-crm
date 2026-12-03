package crm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMarketingIdentityConflictAndURLPrivacy(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	run := func(key, recipient string) error {
		_, e := s.Execute("mkt", c, Command{Key: key, Operation: "capture_lead", Capture: &CaptureInput{Recipient: recipient, Title: "Synthetic", ExternalIDs: []ExternalID{{Platform: "ga4", ID: "shared-device"}}, Touch: Touch{Page: "/pricing?email=private@example.test&token=secret&utm_source=demo&gclid=raw-click", ClickID: "raw-click"}}})
		return e
	}
	if e := run("first", "one@example.test"); e != nil {
		t.Fatal(e)
	}
	if e := run("conflict", "two@example.test"); e == nil {
		t.Fatal("identity reassignment accepted")
	}
	var owner, payload string
	if e := s.DB.QueryRow("SELECT lead_key FROM identities").Scan(&owner); e != nil {
		t.Fatal(e)
	}
	if owner != recipientKey("one@example.test") {
		t.Fatal("identity owner changed")
	}
	if e := s.DB.QueryRow("SELECT payload FROM touches").Scan(&payload); e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"private@example.test", "secret", "raw-click"} {
		if strings.Contains(payload, secret) {
			t.Fatalf("persisted %s: %s", secret, payload)
		}
	}
	if !strings.Contains(payload, "utm_source=demo") {
		t.Fatal("UTM removed", payload)
	}
	if got := stripQuery("https://host/%zz?token=secret"); got != "" {
		t.Fatal("malformed URL retained", got)
	}
}

func TestMarketingEntitySubjectCoverage(t *testing.T) {
	ws := t.TempDir()
	if e := Init(ws); e != nil {
		t.Fatal(e)
	}
	c, e := LoadConfig(filepath.Join(ws, "config.json"))
	if e != nil {
		t.Fatal(e)
	}
	s, e := Open(filepath.Join(ws, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	dir := filepath.Join(c.Root, "people")
	if e = os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "person.md"), []byte("---\ntype: person\ntitle: Synthetic\nid: synthetic\nemail: person@example.test\n---\n"), 0600); e != nil {
		t.Fatal(e)
	}
	run := func(key, op string, cmd Command) {
		t.Helper()
		cmd.Key, cmd.Operation = key, op
		if _, e = s.Execute("mkt", c, cmd); e != nil {
			t.Fatal(e)
		}
	}
	run("capture", "capture_lead", Command{Capture: &CaptureInput{Recipient: "person@example.test", Title: "Synthetic", EntityID: "native:synthetic", Consent: &Consent{Marketing: true}, ExternalIDs: []ExternalID{{Platform: "ga4", ID: "device"}}}})
	run("later", "record_touches", Command{Touches: &TouchesInput{Touches: []Touch{{Recipient: "person@example.test", Kind: "visit"}}}})
	run("journey", "save_journey", Command{Journey: &Journey{ID: "nurture", Name: "Nurture", Steps: []JourneyStep{{Channel: "email", Purpose: "Follow up"}}}})
	run("enroll", "enroll_journey", Command{Enroll: &EnrollInput{JourneyID: "nurture", Recipient: "person@example.test"}})
	report, e := SubjectExport(s, c, SubjectSelector{EntityID: "native:synthetic"})
	if e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"touches", "consents", "identities", "journey_enrollments"} {
		if len(report.RelatedRecords[table]) == 0 {
			t.Fatal("missing export", table)
		}
	}
	if _, e = SubjectErase(s, c, SubjectSelector{EntityID: "native:synthetic"}); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"touches", "consents", "identities", "enrollments"} {
		var n int
		if e = s.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil {
			t.Fatal(e)
		}
		if n != 0 {
			t.Fatal("surviving rows", table, n)
		}
	}
}

func TestJourneyAdvanceRejectsUnrelatedAction(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	_, e := s.Execute("mkt", c, Command{Key: "capture", Operation: "capture_lead", Capture: &CaptureInput{Recipient: "one@example.test", Title: "One", Consent: &Consent{Marketing: true}}})
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.Execute("mkt", c, Command{Key: "j", Operation: "save_journey", Journey: &Journey{ID: "j", Name: "J", Steps: []JourneyStep{{Channel: "email", Purpose: "Follow up"}}}})
	if e != nil {
		t.Fatal(e)
	}
	en, e := exec[map[string]any](t, s, "mkt", c, Command{Key: "e", Operation: "enroll_journey", Enroll: &EnrollInput{JourneyID: "j", Recipient: "one@example.test"}})
	if e != nil {
		t.Fatal(e)
	}
	d, e := exec[Deal](t, s, "mkt", c, Command{Key: "d", Operation: "save_opportunity", Opportunity: &Deal{Title: "Other", Stage: "lead", Currency: "USD"}})
	if e != nil {
		t.Fatal(e)
	}
	a, e := exec[Action](t, s, "mkt", c, Command{Key: "a", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Recipient: "other@example.test", Channel: "email", Body: "Synthetic"}})
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.Execute("mkt", c, Command{Key: "advance", Operation: "advance_journey", Advance: &AdvanceInput{EnrollmentID: en["enrollment_id"].(string), ActionID: a.ID}})
	if e == nil {
		t.Fatal("unrelated action advanced journey")
	}
	due, e := s.JourneySteps(nil, time.Now().Add(time.Minute))
	if e != nil || len(due["due"].([]DueStep)) != 1 {
		t.Fatal("journey mutated", due, e)
	}
}

func TestJourneyConsentRevocation(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	run := func(key, op string, cmd Command) {
		t.Helper()
		cmd.Key, cmd.Operation = key, op
		if _, e := s.Execute("mkt", c, cmd); e != nil {
			t.Fatal(e)
		}
	}
	run("capture", "capture_lead", Command{Capture: &CaptureInput{Recipient: "one@example.test", Title: "One", Consent: &Consent{Marketing: true}}})
	run("j", "save_journey", Command{Journey: &Journey{ID: "j", Name: "J", Steps: []JourneyStep{{Channel: "email", Purpose: "Follow up"}}}})
	run("e", "enroll_journey", Command{Enroll: &EnrollInput{JourneyID: "j", Recipient: "one@example.test"}})
	run("revoke", "capture_lead", Command{Capture: &CaptureInput{Recipient: "one@example.test", Consent: &Consent{Marketing: false}}})
	due, e := s.JourneyStepsWithPolicy(c, nil, time.Now().Add(time.Minute))
	if e != nil {
		t.Fatal(e)
	}
	if len(due["due"].([]DueStep)) != 0 || len(due["must_exit"].([]map[string]string)) != 1 {
		t.Fatal("revoked consent still due", due)
	}
	noConsent := false
	c.Marketing.RequireConsent = &noConsent
	due, e = s.JourneyStepsWithPolicy(c, nil, time.Now().Add(time.Minute))
	if e != nil || len(due["due"].([]DueStep)) != 1 {
		t.Fatal("policy override ignored", due, e)
	}
}

func TestSegmentDoesNotInferHiddenPurchasesOrProjectedEntities(t *testing.T) {
	s, _, _ := ftStore(t)
	c := revenueConfig()
	// Shared customer keys can exist without a mapped brain entity in imported data.
	visible, e := s.SaveWith(c.Effective(), Deal{Title: "Visible", Stage: "lead", Currency: "BRL", EntityID: "native:customer"})
	if e != nil {
		t.Fatal(e)
	}
	hidden, e := s.SaveWith(c.Effective(), Deal{Title: "Hidden", Stage: "won", Currency: "BRL", EntityID: "native:customer", Products: []string{"seat"}})
	if e != nil {
		t.Fatal(e)
	}
	allow := func(id string) bool { return id != hidden.ID }
	members, e := s.RunSegment(c, allow, SegmentFilter{Bought: []string{"seat"}}, time.Now())
	if e != nil || len(members) != 0 {
		t.Fatal("hidden purchase affects membership", members, e)
	}
	members, e = s.RunSegment(c, nil, SegmentFilter{}, time.Now(), func(string) bool { return false })
	if e != nil {
		t.Fatal(e)
	}
	for _, member := range members {
		if member.OpportunityID == visible.ID || member.OpportunityID == hidden.ID {
			t.Fatal("entity projection ignored", members)
		}
	}
}
