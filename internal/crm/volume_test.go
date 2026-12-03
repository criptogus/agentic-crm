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
	Init(ws)
	c, _ := LoadConfig(filepath.Join(ws, "config.json"))
	dir := filepath.Join(c.Root, "people")
	os.MkdirAll(dir, 0700)
	for i := 0; i < n; i++ {
		body := fmt.Sprintf("---\ntype: person\ntitle: Person %d\nid: p%d\nemail: p%d@example.test\nrole: role%d\n---\nNotes about person %d.\n", i, i, i, i%40, i)
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%06d.md", i)), []byte(body), 0600)
	}
	s, _ := Open(filepath.Join(ws, "crm.db"))
	defer s.DB.Close()
	start := time.Now()
	tx, _ := s.DB.Begin()
	for i := 0; i < m; i++ {
		stage := []string{"lead", "qualified", "proposal", "won", "lost"}[i%5]
		if _, e := saveDeal(tx, Deal{Title: fmt.Sprintf("Deal %d", i), Stage: stage, Currency: "BRL", Amount: int64(i * 100), EntityID: fmt.Sprintf("native:p%d", i%n)}); e != nil {
			t.Fatal(e)
		}
	}
	tx.Commit()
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
	cold := measure("brain scan (cold)", func() error { _, e := ScanBrain(c); return e })
	warm := measure("brain scan (cached)", func() error { _, e := ScanBrain(c); return e })
	measure("list opportunities", func() error { _, e := s.Deals(); return e })
	measure("analytics", func() error { _, e := s.Analytics(); return e })
	measure("fulfillment report", func() error { _, e := s.Fulfillment(time.Now()); return e })
	measure("subject export by email", func() error { _, e := SubjectExport(s, c, SubjectSelector{Email: "p123@example.test"}); return e })
	if warm > cold || warm > 10*time.Second {
		t.Fatalf("cached scan too slow: %v", warm)
	}
}

func envInt(k string, d int) int {
	if v, e := strconv.Atoi(os.Getenv(k)); e == nil && v > 0 {
		return v
	}
	return d
}
