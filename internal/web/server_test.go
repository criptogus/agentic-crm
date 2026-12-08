package web

import (
	"github.com/criptogus/agentic-crm/internal/crm"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginAndJSONProtection(t *testing.T) {
	s, e := crm.Open(filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	h := Handler(s, crm.Config{Root: t.TempDir()})
	for _, c := range []struct {
		host, origin, ct string
		want             int
	}{{"evil.test", "", "application/json", 403}, {"127.0.0.1:7331", "https://evil.test", "application/json", 403}, {"127.0.0.1:7331", "", "text/plain", 415}, {"127.0.0.1:7331", "http://127.0.0.1:7331", "application/json", 200}} {
		r := httptest.NewRequest("POST", "http://"+c.host+"/api/tools/crm_save_opportunity", strings.NewReader(`{"opportunity":{"title":"Pilot","stage":"lead","currency":"BRL"}}`))
		r.Header.Set("Origin", c.origin)
		r.Header.Set("Content-Type", c.ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatal(w.Code, c, w.Body.String())
		}
	}
}

func TestLegacyRoutesRemoved(t *testing.T) {
	s, e := crm.Open(filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	h := Handler(s, crm.Config{Root: t.TempDir()})
	for _, path := range []string{"/api/deals", "/api/brain", "/api/actions", "/api/schema", "/api/export"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:7331"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatalf("%s still served: %d", path, w.Code)
		}
	}
}
