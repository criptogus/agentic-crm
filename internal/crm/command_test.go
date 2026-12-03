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
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	cfg, _ := LoadConfig(filepath.Join(dir, "config.json"))
	path := filepath.Join(dir, "crm.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	c := Command{Key: "intent-1", Operation: "save_opportunity", Opportunity: &Deal{Title: "Pilot", Stage: "lead", Currency: "USD"}}
	first, e := s.Execute("agent-a", cfg, c)
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	replay, e := s.Execute("agent-a", cfg, c)
	if e != nil || !replay.Replayed || !bytes.Equal(first.Value, replay.Value) {
		t.Fatal(replay, e)
	}
	c.Opportunity.Title = "Changed"
	if _, e = s.Execute("agent-a", cfg, c); !errors.Is(e, ErrKeyReuse) {
		t.Fatal(e)
	}
	c.Opportunity.Title = "Pilot"
	if _, e = s.Execute("agent-b", cfg, c); e != nil {
		t.Fatal(e)
	}
	events, e := s.Events(0, 100)
	if e != nil || len(events) != 2 || events[0].Actor != "agent-a" || events[1].Actor != "agent-b" {
		t.Fatal(events, e)
	}
	var deal Deal
	json.Unmarshal(first.Value, &deal)

	plan := Command{Key: "action-1", Operation: "plan_action", Action: &ActionInput{OpportunityID: deal.ID, Channel: "x", Recipient: "@prospect", Body: "Synthetic DM"}}
	if _, e = s.DB.Exec(`CREATE TRIGGER fail_audit BEFORE INSERT ON command_events BEGIN SELECT RAISE(ABORT,'injected failure'); END`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Execute("agent-a", cfg, plan); e == nil {
		t.Fatal("injected failure ignored")
	}
	acts, _ := s.Actions()
	if len(acts) != 0 {
		t.Fatal("mutation escaped rollback")
	}
	// Native entity creation must also clean up its file if SQLite audit commit fails.
	entCmd := Command{Key: "ent-1", Operation: "save_entity", Entity: &SaveEntityInput{Kind: "person", Name: "Rollback Person"}}
	if _, e = s.Execute("agent-a", cfg, entCmd); e == nil {
		t.Fatal("injected entity audit failure ignored")
	}
	if scan, _ := ScanBrain(cfg); len(scan.Entities) != 0 {
		t.Fatal("native entity file escaped SQLite rollback", scan.Entities)
	}
	if _, e = s.DB.Exec("DROP TRIGGER fail_audit"); e != nil {
		t.Fatal(e)
	}
	entOut, e := s.Execute("agent-a", cfg, entCmd)
	if e != nil || entOut.Replayed {
		t.Fatal(entOut, e)
	}
	entReplay, e := s.Execute("agent-a", cfg, entCmd)
	if e != nil || !entReplay.Replayed || !bytes.Equal(entOut.Value, entReplay.Value) {
		t.Fatal("entity creation was not idempotent", entReplay, e)
	}
	if scan, _ := ScanBrain(cfg); len(scan.Entities) != 1 {
		t.Fatal("expected single native entity after replay", scan.Entities)
	}

	out, e := s.Execute("agent-a", cfg, plan)
	if e != nil || out.Replayed {
		t.Fatal(out, e)
	}
	again, e := s.Execute("agent-a", cfg, plan)
	if e != nil || !again.Replayed || !bytes.Equal(out.Value, again.Value) {
		t.Fatal(again, e)
	}
	acts, _ = s.Actions()
	if len(acts) != 1 {
		t.Fatal(acts)
	}

	deal.Stage = "won"
	update := Command{Key: "update-1", Operation: "save_opportunity", Opportunity: &deal}
	out, e = s.Execute("agent-a", cfg, update)
	if e != nil {
		t.Fatal(e)
	}
	again, e = s.Execute("agent-a", cfg, update)
	if e != nil || !again.Replayed || !bytes.Equal(out.Value, again.Value) {
		t.Fatal(again, e)
	}
	update.Key = "stale-update"
	if _, e = s.Execute("agent-a", cfg, update); !errors.Is(e, ErrConflict) {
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

func TestMigrationUpgradesV8SourcesAndRejectsFuture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.Save(Deal{Title: "Existing", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	// Simulate a v8 database with inline $.text inside sources.payload.
	if _, e = s.DB.Exec(`
		DROP TABLE sources;
		CREATE TABLE sources(id TEXT PRIMARY KEY,external_ref TEXT NOT NULL,revision TEXT NOT NULL,payload BLOB NOT NULL,UNIQUE(external_ref,revision));
		INSERT INTO sources VALUES('s1','ref1','rev1','{"id":"s1","kind":"meeting","external_ref":"ref1","occurred_at":"2026-12-01T00:00:00Z","revision":"rev1","bytes":5,"actor":"a","visibility":"team","created_at":"2026-12-01T00:00:00Z","text":"hello"}');
		PRAGMA user_version=8;
	`); e != nil {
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
	metaList, e := s.Sources()
	if e != nil || len(metaList) != 1 || metaList[0].Text != "" {
		t.Fatal("upgraded source list should omit text", metaList, e)
	}
	fullSrc, e := s.Source("s1")
	if e != nil || fullSrc.Text != "hello" {
		t.Fatal("upgraded source lost body text", fullSrc, e)
	}
	s.DB.Exec("PRAGMA user_version=99")
	s.DB.Close()
	if s, e = Open(path); e == nil {
		s.DB.Close()
		t.Fatal("future version accepted")
	}
}
