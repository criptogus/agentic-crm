package crm

import (
	"strings"
	"testing"
	"time"
)

func TestFollowUpTaskClosureRequiresEvidenceOrReason(t *testing.T) {
	s, c, _ := ftStore(t)
	save := func(key string, task Task) (Task, error) {
		return exec[Task](t, s, "sales", c, Command{Key: key, Operation: "save_task", Task: &task})
	}
	open, e := save("fu1", Task{Title: "Call Ana Example back", State: "open", Owner: "sales", Kind: "follow_up", Due: "2026-12-01T12:00:00Z"})
	if e != nil {
		t.Fatal(e)
	}
	// Done without date+evidence is refused; archived without reason too;
	// canceled is not a follow-up closure at all.
	for name, task := range map[string]Task{
		"done-no-evidence":  {ID: open.ID, Revision: open.Revision, Title: open.Title, State: "done", Owner: "sales", Kind: "follow_up", CompletedAt: "2026-12-02T12:00:00Z"},
		"done-no-date":      {ID: open.ID, Revision: open.Revision, Title: open.Title, State: "done", Owner: "sales", Kind: "follow_up", EvidenceRef: "msg-1"},
		"archived-no-why":   {ID: open.ID, Revision: open.Revision, Title: open.Title, State: "archived", Owner: "sales", Kind: "follow_up", ArchivedAt: "2026-12-02T12:00:00Z"},
		"canceled":          {ID: open.ID, Revision: open.Revision, Title: open.Title, State: "canceled", Owner: "sales", Kind: "follow_up"},
		"done-future":       {ID: open.ID, Revision: open.Revision, Title: open.Title, State: "done", Owner: "sales", Kind: "follow_up", CompletedAt: "2999-01-01T00:00:00Z", EvidenceRef: "msg-1"},
		"general-archived":  {Title: "General", State: "archived", Owner: "sales"},
		"open-with-closure": {ID: open.ID, Revision: open.Revision, Title: open.Title, State: "open", Owner: "sales", Kind: "follow_up", EvidenceRef: "msg-1"},
	} {
		if _, e := save("bad-"+name, task); e == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	done, e := save("fu1-done", Task{ID: open.ID, Revision: open.Revision, Title: open.Title, State: "done", Owner: "sales", Kind: "follow_up", CompletedAt: "2026-12-02T12:00:00Z", EvidenceRef: "source:meeting-1"})
	if e != nil || done.State != "done" {
		t.Fatal(done, e)
	}
	second, e := save("fu2", Task{Title: "Send catalog", State: "open", Owner: "sales", Kind: "follow_up", Due: "2026-11-01T12:00:00Z"})
	if e != nil {
		t.Fatal(e)
	}
	archived, e := save("fu2-archive", Task{ID: second.ID, Revision: second.Revision, Title: second.Title, State: "archived", Owner: "sales", Kind: "follow_up", ArchivedAt: "2026-12-03T12:00:00Z", ArchiveReason: "Contact asked to pause until next quarter"})
	if e != nil || archived.ArchiveReason == "" {
		t.Fatal(archived, e)
	}
	// Legacy general tasks keep working unchanged.
	if _, e := save("general", Task{Title: "General", State: "canceled", Owner: "sales"}); e != nil {
		t.Fatal(e)
	}
	tasks, e := s.Tasks(c)
	if e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	stats := SummarizeFollowUps(tasks, at, 7)
	if stats.Done != 1 || stats.Archived != 1 || stats.Open != 0 || stats.CompletionRate == nil || *stats.CompletionRate != 0.5 {
		t.Fatalf("stats %+v", stats)
	}
	if empty := SummarizeFollowUps(nil, at, 7); empty.CompletionRate != nil {
		t.Fatal("empty queue must not report a completion rate")
	}
}

func TestTriageQueueOwnerSLAAndNoSilentMerge(t *testing.T) {
	s, c, _ := ftStore(t)
	c.Triage = &TriagePolicy{SLAHours: 24, DefaultOwner: "ops"}
	c.Mode = "native"
	c.Root = t.TempDir()
	c.Namespace = "native"
	c.Mappings = []Mapping{{Folder: "people", Kind: "person", NameField: "title", IDField: "id"}}
	first, err := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Alex First"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveEntity(c, SaveEntityInput{Kind: "person", Name: "Alex Second"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(key string, in TriageInput) (TriageItem, error) {
		return exec[TriageItem](t, s, "sdr", c, Command{Key: key, Operation: "add_triage", Triage: &in})
	}
	if _, e := add("no-question", TriageInput{Ref: "src:1", Name: "Alex Example"}); e == nil || !strings.Contains(e.Error(), "question") {
		t.Fatal("uncertain identity without a recorded question accepted", e)
	}
	item, e := add("t1", TriageInput{Ref: "src:1", Name: "Alex Example", Hint: "Acme, met at a fair", CandidateEntityIDs: []string{first.ID, second.ID}, Question: "Is this the Alex from Acme or the Alex from Beta?"})
	if e != nil {
		t.Fatal(e)
	}
	if item.Owner != "ops" || item.State != "open" || item.DueAt == "" {
		t.Fatalf("owner/SLA not assigned: %+v", item)
	}
	again, e := add("t1-again", TriageInput{Ref: "src:1", Name: "Alex Example", Question: "Same person?"})
	if e != nil || !again.Deduped || again.ID != item.ID {
		t.Fatal("same ref forked the queue", again, e)
	}
	// SLA breach is derived at read time.
	items, e := s.TriageItems("open", time.Now().UTC().Add(25*time.Hour))
	if e != nil || len(items) != 1 || !items[0].SLABreached {
		t.Fatal(items, e)
	}
	// Reassign, then resolve as duplicate: records the decision, merges nothing.
	assigned, e := exec[TriageItem](t, s, "ops", c, Command{Key: "assign", Operation: "assign_triage", TriageAssign: &TriageAssignInput{ID: item.ID, ExpectedVersion: item.Version, Owner: "sales"}})
	if e != nil || assigned.Owner != "sales" {
		t.Fatal(assigned, e)
	}
	if _, e := exec[TriageItem](t, s, "sales", c, Command{Key: "resolve-bad", Operation: "resolve_triage", TriageResolve: &TriageResolveInput{ID: item.ID, ExpectedVersion: assigned.Version, Outcome: "duplicate", Resolution: "same person"}}); e == nil {
		t.Fatal("duplicate outcome without resolved_entity_id accepted")
	}
	resolved, e := exec[TriageItem](t, s, "sales", c, Command{Key: "resolve", Operation: "resolve_triage", TriageResolve: &TriageResolveInput{ID: item.ID, ExpectedVersion: assigned.Version, Outcome: "duplicate", ResolvedEntityID: first.ID, Resolution: "Confirmed by work email domain and company"}})
	if e != nil || resolved.State != "resolved" || resolved.ResolvedAt == "" {
		t.Fatal(resolved, e)
	}
	if merges, e := s.Merges(); e != nil || len(merges) != 0 {
		t.Fatal("triage resolution merged entities by itself", merges, e)
	}
	stats := SummarizeTriage(mustTriage(t, s), c.TriageSLAHours())
	if stats.Open != 0 || stats.Resolved != 1 || stats.SLAHours != 24 {
		t.Fatalf("stats %+v", stats)
	}
}

func mustTriage(t *testing.T, s *Store) []TriageItem {
	t.Helper()
	items, e := s.TriageItems("", time.Now().UTC())
	if e != nil {
		t.Fatal(e)
	}
	return items
}
