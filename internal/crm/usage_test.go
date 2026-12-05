package crm

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageWindowIsolationAndTruncation(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	now := time.Now().UTC().Truncate(time.Hour)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1001; i++ {
		if _, err = tx.Exec("INSERT INTO tool_usage VALUES(?,?,?,?,?,1,2,2,?)", now.Unix(), fmt.Sprintf("agent-%04d", i), "crm_search", "default", "ok", now.Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	rows, truncated, err := s.Usage("agent-0000", false, now, now.Add(time.Minute))
	if err != nil || truncated || len(rows) != 1 || rows[0].Calls != 1 {
		t.Fatalf("caller isolation: %v %v %v", rows, truncated, err)
	}
	rows, truncated, err = s.Usage("", true, now, now.Add(time.Minute))
	if err != nil || !truncated || len(rows) != 1000 {
		t.Fatalf("bounded report: %d %v %v", len(rows), truncated, err)
	}
	rows, truncated, err = s.Usage("", true, now.Add(time.Hour), now.Add(2*time.Hour))
	if err != nil || truncated || len(rows) != 0 {
		t.Fatal("window filter", err)
	}
	if _, _, err = s.Usage("", false, now, now); err == nil {
		t.Fatal("empty caller was accepted")
	}
}
