package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestOwnerCommandsGuardrails(t *testing.T) {
	ws := t.TempDir()
	if e := crm.Init(ws); e != nil {
		t.Fatal(e)
	}
	if e := ownerSubject("subject-erase", []string{"--workspace", ws, "--email", "x@y.test"}); e == nil || !strings.Contains(e.Error(), "--confirm") {
		t.Fatal("erase without --confirm", e)
	}
	if e := ownerSubject("subject-export", []string{"--workspace", ws}); e == nil {
		t.Fatal("export without selector")
	}
	if e := ownerData("import-suggest", []string{"--workspace", ws}); e == nil {
		t.Fatal("import-suggest without source")
	}
	if e := ownerData("import", []string{"--workspace", ws}); e == nil {
		t.Fatal("import without plan")
	}
	if e := ownerData("assign-ids", []string{"--workspace", ws}); e != nil {
		t.Fatal("assign-ids dry run on native brain", e)
	}
	if e := runRemote("mcp", "http://127.0.0.1:7331", "", ""); e == nil || !strings.Contains(e.Error(), "token-file") {
		t.Fatal("remote without token file", e)
	}
	loose := filepath.Join(t.TempDir(), "t.token")
	os.WriteFile(loose, []byte("secret"), 0644)
	if _, e := readPrivateTokenFile(loose); e == nil {
		t.Fatal("world-readable token accepted")
	}
	if e := runRemote("mcp", "http://example.com:7331", loose, ""); e == nil {
		t.Fatal("remote accepted a loose token or public http")
	}
	tight := filepath.Join(t.TempDir(), "t.token")
	os.WriteFile(tight, []byte("secret\n"), 0600)
	if tok, e := readPrivateTokenFile(tight); e != nil || tok != "secret" {
		t.Fatal(tok, e)
	}
	if e := runRemote("serve", "http://127.0.0.1:7331", tight, ""); e == nil {
		t.Fatal("remote accepted an unsupported command")
	}
}
