package crm

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebhookRedirectCannotForwardEvents(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	_, e = s.Execute("test", Config{}, Command{Key: "create", Operation: "save_opportunity", Opportunity: &Deal{Title: "Test", Stage: "lead", Currency: "USD"}})
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		n, e := s.DeliverWebhooks(Config{Webhooks: []Webhook{{URL: redirect.URL}}}, &http.Client{})
		if e != nil || n != 0 {
			t.Fatal(n, e)
		}
	}
	if forwarded.Load() != 0 {
		t.Fatal("redirect leaked event")
	}
	var count int
	if e = s.DB.QueryRow("SELECT count(*) FROM webhook_cursors").Scan(&count); e != nil || count != 0 {
		t.Fatal("failed delivery advanced cursor", count, e)
	}
}

func TestPipelineHistoryCountsLaterWinsAndWindowedExits(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	stages := []struct{ stage, cat string }{{"initial", "open"}, {"won", "won"}, {"qualified", "open"}, {"lead", "open"}, {"qualified", "open"}, {"lead", "open"}, {"lost", "lost"}}
	for i, v := range stages {
		_, e = s.DB.Exec("INSERT INTO stage_history(deal_id,pipeline,from_stage,to_stage,category,at) VALUES('deal','default','',?,?,?)", v.stage, v.cat, start.AddDate(0, 0, i).Format(time.RFC3339))
		if e != nil {
			t.Fatal(e)
		}
	}
	history, e := s.PipelineHistory(start)
	if e != nil {
		t.Fatal(e)
	}
	for _, h := range history {
		if h.Stage == "lead" && (h.Entered != 1 || h.Exited != 1 || h.ReachedWon != 0) {
			t.Fatal("repeat visits counted as distinct opportunities", h)
		}
		if h.Stage != "initial" && h.ReachedWon != 0 {
			t.Fatal("earlier win counted as later", h)
		}
	}
	history, e = s.PipelineHistory(start.AddDate(0, 0, 1))
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, h := range history {
		if h.Stage == "initial" {
			found = true
		}
		if h.Stage == "initial" && (h.Entered != 0 || h.Exited != 1 || h.AvgDaysInStage == nil || *h.AvgDaysInStage != 1) {
			t.Fatal("window must include completed old stay", h)
		}
	}

	if !found {
		t.Fatal("pre-window stage omitted")
	}
}
