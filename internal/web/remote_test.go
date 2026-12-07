package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
)

// Isolated mode: the agent side holds only a token and talks HTTP to crm serve.
func TestRemoteCallerIsolatedMode(t *testing.T) {
	s, e := crm.Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	h := sha256.Sum256([]byte("agent-token"))
	policy := &agent.Policy{Principals: []agent.Principal{{ID: "sales", TokenSHA256: hex.EncodeToString(h[:]), Scopes: map[string]string{"opportunities:read": "allow", "opportunities:write": "allow", "health:read": "allow"}}}}
	srv := httptest.NewServer(HandlerWithPolicy(s, crm.Config{Root: t.TempDir()}, policy))
	defer srv.Close()
	call, e := agent.RemoteCaller(srv.URL, "agent-token", nil)
	if e != nil {
		t.Fatal(e)
	}
	r := call(context.Background(), "crm_save_opportunity", []byte(`{"key":"k","opportunity":{"title":"Remote","stage":"lead","currency":"BRL"}}`))
	if !r.OK {
		t.Fatal(r.Error)
	}
	if r = call(context.Background(), "crm_backups", []byte(`{}`)); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("scope not enforced remotely", r)
	}
	bad, _ := agent.RemoteCaller(srv.URL, "wrong", nil)
	if r = bad(context.Background(), "crm_status", []byte(`{}`)); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("bad token accepted", r)
	}
	if _, e = agent.RemoteCaller("http://10.0.0.5:7331", "t", nil); e == nil {
		t.Fatal("plain http to a non-loopback host accepted")
	}
}
