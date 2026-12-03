package crm

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestCommandRetryRestartIsolationAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	c := Command{Key: "intent-1", Operation: "save_opportunity", Opportunity: &Deal{Title: "Pilot", Stage: "lead", Currency: "USD"}}
	first, e := s.Execute("agent-a", Config{}, c)
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	replay, e := s.Execute("agent-a", Config{}, c)
	if e != nil || !replay.Replayed || !bytes.Equal(first.Value, replay.Value) {
		t.Fatal(replay, e)
	}
	c.Opportunity.Title = "Changed"
	if _, e = s.Execute("agent-a", Config{}, c); !errors.Is(e, ErrKeyReuse) {
		t.Fatal(e)
	}
	c.Opportunity.Title = "Pilot"
	if _, e = s.Execute("agent-b", Config{}, c); e != nil {
		t.Fatal(e)
	}
	events, e := s.Events(0, 100)
	if e != nil || len(events) != 2 || events[0].Actor != "agent-a" || events[1].Actor != "agent-b" {
		t.Fatal(events, e)
	}
	var deal Deal
	json.Unmarshal(first.Value, &deal)
	draft := Command{Key: "draft-1", Operation: "create_draft", Draft: &Draft{DealID: deal.ID, Recipient: "robot@example.test", Body: "Synthetic"}}
	// Simulate failure after the mutation but before audit/ledger commit.
	if _, e = s.DB.Exec(`CREATE TRIGGER fail_audit BEFORE INSERT ON command_events BEGIN SELECT RAISE(ABORT,'injected failure'); END`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Execute("agent-a", Config{}, draft); e == nil {
		t.Fatal("injected failure ignored")
	}
	ds, _ := s.Drafts()
	if len(ds) != 0 {
		t.Fatal("mutation escaped rollback")
	}
	if _, e = s.DB.Exec("DROP TRIGGER fail_audit"); e != nil {
		t.Fatal(e)
	}
	out, e := s.Execute("agent-a", Config{}, draft)
	if e != nil || out.Replayed {
		t.Fatal(out, e)
	}
	again, e := s.Execute("agent-a", Config{}, draft)
	if e != nil || !again.Replayed || !bytes.Equal(out.Value, again.Value) {
		t.Fatal(again, e)
	}
	ds, _ = s.Drafts()
	if len(ds) != 1 {
		t.Fatal(ds)
	}
	// Successful updates replay even though their version precondition is now old.
	deal.Stage = "won"
	update := Command{Key: "update-1", Operation: "save_opportunity", Opportunity: &deal}
	out, e = s.Execute("agent-a", Config{}, update)
	if e != nil {
		t.Fatal(e)
	}
	again, e = s.Execute("agent-a", Config{}, update)
	if e != nil || !again.Replayed || !bytes.Equal(out.Value, again.Value) {
		t.Fatal(again, e)
	}
	update.Key = "stale-update"
	if _, e = s.Execute("agent-a", Config{}, update); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}
func TestConcurrentCommandAcrossConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	a, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.DB.Close()
	b, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer b.DB.Close()
	c := Command{Key: "same-intent", Operation: "save_opportunity", Opportunity: &Deal{Title: "Concurrent", Stage: "lead", Currency: "USD"}}
	var wg sync.WaitGroup
	results := make(chan CommandResult, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := a
			if i%2 == 1 {
				s = b
			}
			out, e := s.Execute("robot", Config{}, c)
			if e != nil {
				t.Error(e)
				return
			}
			results <- out
		}(i)
	}
	wg.Wait()
	close(results)
	fresh := 0
	for out := range results {
		if !out.Replayed {
			fresh++
		}
	}
	ds, _ := a.Deals()
	events, _ := a.Events(0, 100)
	if fresh != 1 || len(ds) != 1 || len(events) != 1 {
		t.Fatal(fresh, len(ds), len(events))
	}
}
func TestMigrationPreservesV1AndRejectsFuture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.Save(Deal{Title: "Existing", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("DROP TABLE commands; DROP TABLE command_events; PRAGMA user_version=1"); e != nil {
		t.Fatal(e)
	}
	s.DB.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	ds, e := s.Deals()
	if e != nil || len(ds) != 1 || ds[0].ID != d.ID {
		t.Fatal(ds, e)
	}
	s.DB.Exec("PRAGMA user_version=99")
	s.DB.Close()
	if s, e = Open(path); e == nil {
		s.DB.Close()
		t.Fatal("future version accepted")
	}
}
