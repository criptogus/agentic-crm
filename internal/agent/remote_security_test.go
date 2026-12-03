package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteRejectsUnsafeURLsAndRedirects(t *testing.T) {
	for _, u := range []string{"http://crm.sock", "http://10.0.0.1", "http://user:pass@localhost", "http://localhost?token=x", "https://example.test/#fragment"} {
		if _, err := RemoteCaller(u, "synthetic", nil); err == nil {
			t.Fatalf("accepted %s", u)
		}
	}
	hits := 0
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.Write([]byte(`{"ok":true}`)) }))
	defer dest.Close()
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	call, err := RemoteCaller(redirect.URL, "synthetic", redirect.Client())
	if err != nil {
		t.Fatal(err)
	}
	if r := call(context.Background(), "crm_status", []byte(`{}`)); r.OK || hits != 0 {
		t.Fatalf("redirect followed: %+v hits=%d", r, hits)
	}
}
