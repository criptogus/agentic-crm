package crm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestWebhookDeliverySerializesIndependentStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crm.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.DB.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.DB.Close()
	for _, key := range []string{"one", "two", "three"} {
		if _, err := first.Execute("test", Config{}, Command{Key: key, Operation: "save_opportunity", Opportunity: &Deal{Title: key, Stage: "lead", Currency: "USD"}}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := first.Events(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var want []int64
	for _, event := range events {
		want = append(want, event.ID)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var mu sync.Mutex
	var got []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Event Event `json:"event"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		got = append(got, payload.Event.ID)
		initial := len(got) == 1
		mu.Unlock()
		if initial {
			close(entered)
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	defer unblock()
	config := Config{Webhooks: []Webhook{{URL: server.URL}}}
	type result struct {
		sent int
		err  error
	}
	results := make(chan result, 2)
	deliver := func(s *Store) {
		n, e := s.DeliverWebhooks(config, &http.Client{Timeout: 2 * time.Second})
		results <- result{n, e}
	}
	go deliver(first)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first delivery did not start")
	}
	go deliver(second)
	// The first request holds the transaction while another independent connection
	// attempts delivery. Without database serialization it can send the same batch.
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	beforeRelease := len(got)
	mu.Unlock()
	unblock()
	total := 0
	for i := 0; i < 2; i++ {
		select {
		case result := <-results:
			if result.err != nil {
				t.Fatal(result.err)
			}
			total += result.sent
		case <-time.After(4 * time.Second):
			t.Fatal("concurrent delivery stalled")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if beforeRelease != 1 || !reflect.DeepEqual(got, want) || total != len(want) {
		t.Fatalf("deliveries not serialized: while blocked=%d got=%v want=%v total=%d", beforeRelease, got, want, total)
	}
	var cursor int64
	if err := second.DB.QueryRow("SELECT after FROM webhook_cursors WHERE url=?", server.URL).Scan(&cursor); err != nil || cursor != want[len(want)-1] {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
}

func TestWebhookDuplicateURLsRejected(t *testing.T) {
	if err := validateWebhooks([]Webhook{
		{URL: "http://127.0.0.1:12345/hooks", Operations: []string{"save_opportunity"}},
		{URL: "http://127.0.0.1:12345/hooks", Operations: []string{"plan_action"}},
	}); err == nil {
		t.Fatal("duplicate URLs with independent filters would share and skip cursor events")
	}
}
