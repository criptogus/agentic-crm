package crm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubjectExportAndErase(t *testing.T) {
	ws := t.TempDir()
	if e := Init(ws); e != nil {
		t.Fatal(e)
	}
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	note := filepath.Join(c.Root, "people", "maria.md")
	os.MkdirAll(filepath.Dir(note), 0700)
	os.WriteFile(note, []byte("---\ntype: person\ntitle: Maria Silva\nid: maria\nemail: Maria@Example.test\nphone: \"+55 (31) 98888-7777\"\n---\nNotes\n"), 0600)
	os.WriteFile(filepath.Join(c.Root, "people", "joao.md"), []byte("---\ntype: person\ntitle: Joao\nid: joao\n---\n"), 0600)
	d, e := s.SaveWith(c.Effective(), Deal{Title: "Deal", Stage: "lead", Currency: "BRL", EntityID: "native:maria", ContactIDs: []string{"native:joao", "native:maria"}})
	if e != nil {
		t.Fatal(e)
	}
	run := func(key, op string, cmd Command) []byte {
		cmd.Key, cmd.Operation = key, op
		r, e := s.Execute("sales", c, cmd)
		if e != nil {
			t.Fatal(op, e)
		}
		return r.Value
	}
	run("s1", "record_source", Command{Source: &SourceInput{Kind: "message", ExternalRef: "wa:1", OccurredAt: "2026-12-01T10:00:00Z", Text: "Maria wrote from 31988887777: send the proposal", EntityIDs: []string{"native:maria"}}})
	run("s2", "record_source", Command{Source: &SourceInput{Kind: "message", ExternalRef: "wa:2", OccurredAt: "2026-12-01T10:00:00Z", Text: "Unrelated chat with Joao"}})
	run("a1", "plan_action", Command{Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "maria@example.test", Body: "Hi Maria"}})
	s.AuditRead(c, "sales", "crm_get_entity", "native:maria", "allow", "")

	rep, e := SubjectExport(s, c, SubjectSelector{Email: "MARIA@example.test"})
	if e != nil || len(rep.Entities) != 1 || len(rep.Opportunities) != 1 || len(rep.Sources) != 1 || len(rep.Actions) != 1 || len(rep.ReadAudit) != 1 {
		b, _ := json.Marshal(rep)
		t.Fatal(e, string(b))
	}
	if _, e = SubjectErase(s, c, SubjectSelector{}); e == nil {
		t.Fatal("empty selector accepted")
	}
	res, e := SubjectErase(s, c, SubjectSelector{Phone: "31 98888-7777"})
	if e != nil || res.NativeNotesDeleted != 1 || res.OpportunitiesUnlinked != 1 || res.SourcesRedacted != 1 || res.ActionsRedacted != 1 || res.AuditRowsDeleted != 1 {
		t.Fatalf("%+v %v", res, e)
	}
	if _, err := os.Stat(note); !os.IsNotExist(err) {
		t.Fatal("native note not deleted")
	}
	deals, _ := s.Deals()
	if deals[0].EntityID != "" || len(deals[0].ContactIDs) != 1 || deals[0].ContactIDs[0] != "native:joao" {
		t.Fatal("opportunity not unlinked", deals[0])
	}
	var body string
	s.DB.QueryRow("SELECT body FROM sources WHERE external_ref='wa:1'").Scan(&body)
	var raw string
	s.DB.QueryRow("SELECT payload FROM actions").Scan(&raw)
	if strings.Contains(body, "98888") || strings.Contains(strings.ToLower(raw), "maria") {
		t.Fatal("personal data left behind", body, raw)
	}
	s.DB.QueryRow("SELECT body FROM sources WHERE external_ref='wa:2'").Scan(&body)
	if !strings.Contains(body, "Joao") {
		t.Fatal("unrelated source erased")
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM subject_requests WHERE summary NOT LIKE '%maria%'").Scan(&n)
	if n != 1 {
		t.Fatal("erasure not recorded without PII")
	}
}

func TestConfigurableConfidentialityAndQuotedType(t *testing.T) {
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	os.MkdirAll(filepath.Join(c.Root, "people"), 0700)
	os.WriteFile(filepath.Join(c.Root, "people", "a.md"), []byte("---\ntype: \"'person'\"\ntitle: Quoted\n---\n"), 0600)
	os.WriteFile(filepath.Join(c.Root, "people", "b.md"), []byte("---\ntype: person\ntitle: Family\nconfidentiality: family\n---\n"), 0600)
	os.WriteFile(filepath.Join(c.Root, "people", "c.md"), []byte("---\ntype: person\ntitle: Old\nstatus: inactive\n---\n"), 0600)
	scan, _ := ScanBrain(c)
	if len(scan.Entities) != 3 {
		t.Fatal("defaults should keep all three", len(scan.Entities))
	}
	c.Access = AccessPolicy{BlockedLevels: []string{"family"}, HiddenStatuses: []string{"inactive"}}
	scan, _ = ScanBrain(c)
	if len(scan.Entities) != 1 || scan.Entities[0].Name != "Quoted" {
		t.Fatal(scan.Entities)
	}
	if validateAccess(AccessPolicy{BlockedLevels: []string{"x"}, ConfidentialLevels: []string{"x"}}) == nil {
		t.Fatal("contradictory access accepted")
	}
}

func TestSubjectOwnerDiscoveryAndPreciseIdentifiers(t *testing.T) {
	ws := t.TempDir()
	if e := Init(ws); e != nil {
		t.Fatal(e)
	}
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, e := Open(filepath.Join(ws, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	for _, x := range []struct{ id, extra string }{{"archived", "status: archived"}, {"secret", "confidentiality: secret"}} {
		p := filepath.Join(c.Root, "people", x.id+".md")
		os.MkdirAll(filepath.Dir(p), 0700)
		if e = os.WriteFile(p, []byte("---\ntype: person\nid: "+x.id+"\ntitle: Person\nemail: "+x.id+"@example.test\n"+x.extra+"\n---\nPrivate notes\n"), 0600); e != nil {
			t.Fatal(e)
		}
		r, e := SubjectExport(s, c, SubjectSelector{EntityID: "native:" + x.id})
		if e != nil || len(r.Entities) != 1 {
			t.Fatalf("export excluded note: %+v %v", r, e)
		}
		r2, e := SubjectErase(s, c, SubjectSelector{EntityID: "native:" + x.id})
		if e != nil || r2.NativeNotesDeleted != 1 {
			t.Fatalf("erase excluded note: %+v %v", r2, e)
		}
		if _, e = os.Stat(p); !os.IsNotExist(e) {
			t.Fatal("note survived", e)
		}
	}
	for _, text := range []string{"notmaria@example.test", "maria@example.test.evil", "119888877771", "11 98888 and invoice 7777"} {
		if mentions(text, []string{"maria@example.test", "11988887777"}) {
			t.Fatalf("false-positive identifier: %s", text)
		}
	}
	if !mentions("To: Maria@Example.test; phone +55 (11) 98888-7777", []string{"maria@example.test", "5511988887777"}) {
		t.Fatal("exact formatted identifiers not recognized")
	}
	for i, p := range []string{"+55 11 98888 7777", "+1 11 98888 7777"} {
		os.WriteFile(filepath.Join(c.Root, "people", fmt.Sprintf("p%d.md", i)), []byte(fmt.Sprintf("---\ntype: person\nid: p%d\ntitle: Person\nphone: '%s'\n---\n", i, p)), 0600)
	}
	if _, e = SubjectErase(s, c, SubjectSelector{Phone: "11988887777"}); e == nil {
		t.Fatal("ambiguous country suffix accepted")
	}
}

func TestSubjectEraseInvalidatesReplayAndDerivedEvidence(t *testing.T) {
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	note := filepath.Join(c.Root, "people", "maria.md")
	os.MkdirAll(filepath.Dir(note), 0700)
	os.WriteFile(note, []byte("---\ntype: person\nid: maria\ntitle: Maria\nemail: maria@example.test\n---\n"), 0600)
	d, e := s.SaveWith(c.Effective(), Deal{Title: "Deal", Stage: "lead", Currency: "BRL", EntityID: "native:maria"})
	if e != nil {
		t.Fatal(e)
	}
	srcCmd := Command{Key: "source", Operation: "record_source", Source: &SourceInput{Kind: "message", ExternalRef: "mail:maria@example.test", OccurredAt: "2026-12-01T10:00:00Z", Text: "Maria promises delivery", EntityIDs: []string{"native:maria"}}}
	result, e := s.Execute("sales", c, srcCmd)
	if e != nil {
		t.Fatal(e)
	}
	var src Source
	json.Unmarshal(result.Value, &src)
	cmd := Command{Key: "action", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "maria@example.test", Body: "Hello"}}
	result, e = s.Execute("sales", c, cmd)
	if e != nil {
		t.Fatal(e)
	}
	var act Action
	json.Unmarshal(result.Value, &act)
	cm := Commitment{ID: "cm-test", OpportunityID: d.ID, SourceID: src.ID, Description: "Maria promises delivery", Evidence: []Evidence{{Kind: "source", ID: src.ID, Quote: "Maria promises delivery"}}, State: "open", Version: 1}
	b, _ := json.Marshal(cm)
	if _, e = s.DB.Exec("INSERT INTO commitments(id,dedupe,payload,state) VALUES(?,?,?,?)", cm.ID, "synthetic", b, "open"); e != nil {
		t.Fatal(e)
	}
	// More than one audit page, including source/opportunity/commitment identities.
	for i := 0; i < 1001; i++ {
		if e = s.AuditRead(c, "sales", "crm_get_entity", "native:maria", "allow", ""); e != nil {
			t.Fatal(e)
		}
	}
	for _, id := range []string{d.ID, src.ID, cm.ID, act.ID} {
		s.AuditRead(c, "sales", "crm_get_context", id, "allow", "")
	}
	export, e := SubjectExport(s, c, SubjectSelector{Email: "maria@example.test"})
	if e != nil || len(export.ReadAudit) != 1005 {
		t.Fatalf("audit export truncated: %d %v", len(export.ReadAudit), e)
	}
	res, e := SubjectErase(s, c, SubjectSelector{Email: "maria@example.test"})
	if e != nil {
		t.Fatal(e)
	}
	if res.AuditRowsDeleted != 1005 || res.ReplayResultsRedacted < 2 {
		t.Fatalf("missing dependent cleanup: %+v", res)
	}
	var raw, state string
	s.DB.QueryRow("SELECT payload,state FROM actions WHERE id=?", act.ID).Scan(&raw, &state)
	if state != "canceled" || strings.Contains(raw, "maria@example.test") {
		t.Fatalf("pending send survived: %s %s", state, raw)
	}
	s.DB.QueryRow("SELECT payload FROM commitments WHERE id=?", cm.ID).Scan(&raw)
	if strings.Contains(raw, "Maria promises") {
		t.Fatal("derived quote survived", raw)
	}
	if _, e = s.Execute("sales", c, srcCmd); e != ErrKeyReuse {
		t.Fatalf("erased cache replay allowed: %v", e)
	}
}

func TestSubjectEraseMalformedStorageRollsBack(t *testing.T) {
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	s.DB.Exec("INSERT INTO actions(id,payload,state) VALUES('bad','{','ready')")
	if _, e := SubjectErase(s, c, SubjectSelector{Email: "maria@example.test"}); e == nil {
		t.Fatal("malformed action accepted")
	}
	var count int
	s.DB.QueryRow("SELECT count(*) FROM subject_requests").Scan(&count)
	if count != 0 {
		t.Fatal("recorded successful partial erasure")
	}
}

func TestSubjectNativeDeletionFailureIsReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	dir := filepath.Join(c.Root, "people")
	os.MkdirAll(dir, 0700)
	note := filepath.Join(dir, "maria.md")
	os.WriteFile(note, []byte("---\ntype: person\nid: maria\ntitle: Maria\n---\n"), 0600)
	if e := os.Chmod(dir, 0500); e != nil {
		t.Fatal(e)
	}
	defer os.Chmod(dir, 0700)
	if _, e := SubjectErase(s, c, SubjectSelector{EntityID: "native:maria"}); e == nil || !strings.Contains(e.Error(), "native note deletion failed") {
		t.Fatalf("missing deletion failure: %v", e)
	}
	if _, e := os.Stat(note); e != nil {
		t.Fatal("fixture note unexpectedly removed", e)
	}
}

func TestSubjectLearningExportEraseAndSuppressionRetention(t *testing.T) {
	ws := t.TempDir()
	if err := Init(ws); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(ws, "crm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	email := "maria@example.test"
	if err = os.WriteFile(filepath.Join(c.Root, "people", "maria.md"), []byte("---\ntype: person\nid: maria\ntitle: Maria\nemail: "+email+"\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := s.SaveWith(c.Effective(), Deal{Title: "Synthetic", Stage: "lead", Currency: "USD", EntityID: "native:maria"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := exec[Source](t, s, "sales", c, Command{Key: "source", Operation: "record_source", Source: &SourceInput{Kind: "message", ExternalRef: "subject-learning", OccurredAt: "2026-12-01T10:00:00Z", Text: "Customer: my confidential requirements", EntityIDs: []string{"native:maria"}}})
	if err != nil {
		t.Fatal(err)
	}
	action := planSend(t, s, c, "sales", "action", d.ID, email, &MessageTags{Hook: email})
	review := Review{ID: "subject-review", SourceID: src.ID, OpportunityID: d.ID, Summary: "confidential requirements", Scores: []CriterionScore{{Criterion: "pain_identified", Score: 2, Evidence: []Evidence{{Kind: "source", ID: src.ID, Quote: "my confidential requirements"}}}}}
	raw, _ := json.Marshal(review)
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := s.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	insert("INSERT INTO conversation_reviews(id,source_id,opportunity_id,payload) VALUES(?,?,?,?)", review.ID, src.ID, d.ID, raw)
	insert("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES(?,?,?,?,?,?,?)", "subject-response", action.ID, recipientKey(email), "reply", src.ID, "sales", "2026-12-01T10:00:00Z")
	insert("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES(?,?,?,?,?,?,?)", "unrelated-response", "unrelated-action", recipientKey("other@example.test"), "reply", "", "sales", "2026-12-01T10:00:00Z")
	insert("INSERT INTO experiment_assignments(experiment_id,contact_key,variant) VALUES(?,?,?)", "experiment", recipientKey(email), "a")
	insert("INSERT INTO nps(id,entity_id,opportunity_id,recipient_key,product,score,source_id,actor,at) VALUES(?,?,?,?,?,?,?,?,?)", "nps-subject", "native:maria", d.ID, recipientKey(email), "", 4, src.ID, "sales", "2026-12-01T10:00:00Z")
	insert("INSERT INTO contact_optouts(recipient_key,kind,reason,source_id,actor,at) VALUES(?,?,?,?,?,?)", recipientKey(email), "e", "my confidential reason", src.ID, "sales", "2026-12-01T10:00:00Z")
	insert("INSERT INTO takeovers(opportunity_id,person,reason,actor,at) VALUES(?,?,?,?,?)", d.ID, "Maria", "private reason", "sales", "2026-12-01T10:00:00Z")
	exp := Experiment{ID: "subject-experiment", State: "running", Input: ExperimentInput{Name: "Discuss " + email, Variants: []string{"a", "b"}, Metric: "reply"}}
	expRaw, _ := json.Marshal(exp)
	insert("INSERT INTO experiments(id,payload,state) VALUES(?,?,?)", exp.ID, expRaw, exp.State)
	insert("INSERT INTO commands(actor,key,request_hash,result) VALUES(?,?,?,?)", "sales", "cached-review", "hash", raw)
	report, err := SubjectExport(s, c, SubjectSelector{Email: email})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"nps", "conversation_reviews", "responses", "experiment_assignments", "contact_optouts", "takeovers", "experiments"} {
		if len(report.RelatedRecords[table]) != 1 {
			t.Fatalf("%s export: %s", table, report.RelatedRecords[table])
		}
	}
	result, err := SubjectErase(s, c, SubjectSelector{Email: email})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Coverage, "suppression hashes are intentionally retained") {
		t.Fatal("retention not disclosed")
	}
	for _, table := range []string{"conversation_reviews", "experiment_assignments"} {
		var n int
		if err = s.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s retained: %d %v", table, n, err)
		}
	}
	var id string
	if err = s.DB.QueryRow("SELECT id FROM responses").Scan(&id); err != nil || id != "unrelated-response" {
		t.Fatalf("response cleanup: %s %v", id, err)
	}
	var npsCount int
	if err = s.DB.QueryRow("SELECT count(*) FROM nps WHERE id='nps-subject'").Scan(&npsCount); err != nil || npsCount != 0 {
		t.Fatal("subject NPS survived erasure", npsCount, err)
	}
	var reason, source, actor string
	if err = s.DB.QueryRow("SELECT reason,source_id,actor FROM contact_optouts WHERE recipient_key=?", recipientKey(email)).Scan(&reason, &source, &actor); err != nil || reason != "" || source != "" || actor != "" {
		t.Fatalf("suppression metadata survived: %q %q %q %v", reason, source, actor, err)
	}
	var person string
	if err = s.DB.QueryRow("SELECT person,reason,actor FROM takeovers WHERE opportunity_id=?", d.ID).Scan(&person, &reason, &actor); err != nil || person != "" || reason != "" || actor != "" {
		t.Fatal("takeover metadata survived", err)
	}
	var cached string
	if err = s.DB.QueryRow("SELECT payload FROM actions WHERE id=?", action.ID).Scan(&cached); err != nil || strings.Contains(cached, email) {
		t.Fatal("action tags retained subject", cached, err)
	}
	if err = s.DB.QueryRow("SELECT result FROM commands WHERE key='cached-review'").Scan(&cached); err != nil || cached != `{"erased":true}` {
		t.Fatal("review cache survived", cached, err)
	}
	if err = s.DB.QueryRow("SELECT payload FROM experiments WHERE id=?", exp.ID).Scan(&cached); err != nil || strings.Contains(cached, email) {
		t.Fatal("experiment personal data survived", cached, err)
	}
	tx, _ := s.DB.Begin()
	defer tx.Rollback()
	if blocked, err := optedOut(tx, email); err != nil || !blocked {
		t.Fatal("erasure lost suppression", blocked, err)
	}
}

func TestSubjectLearningCorruptionRollsBack(t *testing.T) {
	ws := t.TempDir()
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	if _, err := s.DB.Exec("INSERT INTO conversation_reviews(id,source_id,opportunity_id,payload) VALUES('bad','bad','bad','invalid-json')"); err != nil {
		t.Fatal(err)
	}
	if _, err := SubjectExport(s, c, SubjectSelector{Email: "maria@example.test"}); err == nil {
		t.Fatal("export accepted corrupt review")
	}
	if _, err := SubjectErase(s, c, SubjectSelector{Email: "maria@example.test"}); err == nil {
		t.Fatal("erasure accepted corrupt review")
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM subject_requests").Scan(&n)
	if n != 0 {
		t.Fatal("partial erasure recorded")
	}
}
