package crm

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Volume test, opt-in: CRM_VOLUME=1 go test ./internal/crm -run Volume -v
// Sizes can be changed with CRM_VOLUME_ENTITIES and CRM_VOLUME_DEALS.
func TestVolume(t *testing.T) {
	if os.Getenv("CRM_VOLUME") == "" {
		t.Skip("set CRM_VOLUME=1 to run the volume test")
	}
	n := envInt("CRM_VOLUME_ENTITIES", 50000)
	m := envInt("CRM_VOLUME_DEALS", 20000)
	ws := t.TempDir()
	if err := Init(ws); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.Root, "people")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		body := fmt.Sprintf("---\ntype: person\ntitle: Person %d\nid: p%d\nemail: p%d@example.test\nrole: role%d\n---\nNotes about person %d.\n", i, i, i, i%40, i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%06d.md", i)), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(filepath.Join(ws, "crm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	start := time.Now()
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 0; i < m; i++ {
		stage := []string{"lead", "qualified", "proposal", "won", "lost"}[i%5]
		if _, e := saveDeal(tx, Deal{Title: fmt.Sprintf("Deal %d", i), Stage: stage, Currency: "BRL", Amount: int64(i * 100), EntityID: fmt.Sprintf("native:p%d", i%n)}); e != nil {
			t.Fatal(e)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	insert := time.Since(start)
	measure := func(name string, f func() error) time.Duration {
		st := time.Now()
		if e := f(); e != nil {
			t.Fatal(name, e)
		}
		d := time.Since(st)
		t.Logf("%-28s %v", name, d.Round(time.Millisecond))
		return d
	}
	t.Logf("%d entities, %d opportunities; insert %v", n, m, insert.Round(time.Millisecond))
	scan := func() error {
		v, err := ScanBrain(c)
		if err != nil {
			return err
		}
		if len(v.Entities) != n || len(v.Issues) != 0 {
			return fmt.Errorf("scan: got %d entities, %d issues; want %d entities, no issues", len(v.Entities), len(v.Issues), n)
		}
		return nil
	}
	cold := measure("brain scan (cold)", scan)
	warm := measure("brain scan (cached)", scan)
	measure("list opportunities", func() error {
		v, err := s.Deals()
		if err != nil {
			return err
		}
		if len(v) != m {
			return fmt.Errorf("list: got %d opportunities, want %d", len(v), m)
		}
		return nil
	})
	measure("analytics", func() error {
		v, err := s.Analytics()
		if err != nil {
			return err
		}
		if v["total_opportunities"] != m {
			return fmt.Errorf("analytics: got %v opportunities, want %d", v["total_opportunities"], m)
		}
		return nil
	})
	measure("fulfillment report", func() error { _, e := s.Fulfillment(time.Now()); return e })
	subject := min(123, n-1)
	expectedDeals := 0
	for i := subject; i < m; i += n {
		expectedDeals++
	}
	measure("subject export by email", func() error {
		v, err := SubjectExport(s, c, SubjectSelector{Email: fmt.Sprintf("p%d@example.test", subject)})
		if err != nil {
			return err
		}
		if len(v.Entities) != 1 || len(v.Opportunities) != expectedDeals {
			return fmt.Errorf("subject export: got %d entities, %d opportunities; want 1, %d", len(v.Entities), len(v.Opportunities), expectedDeals)
		}
		return nil
	})
	brainCacheMu.Lock()
	used, budget := brainCache.used, brainCache.budget
	brainCacheMu.Unlock()
	t.Logf("cache accounting: %.1f MiB / %.1f MiB budget; cold/cached speed ratio %.2f", float64(used)/(1<<20), float64(budget)/(1<<20), float64(cold)/float64(warm))
	// Relative timings are diagnostic: scheduler noise alone must not fail a run.
	if warm > 10*time.Second {
		t.Fatalf("cached scan too slow: %v", warm)
	}
	if used > budget {
		t.Fatal("cache exceeded its byte budget")
	}
}

func envInt(k string, d int) int {
	if v, e := strconv.Atoi(os.Getenv(k)); e == nil && v > 0 {
		return v
	}
	return d
}
