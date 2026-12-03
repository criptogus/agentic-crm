package agent

import (
	"strings"
	"testing"
)

func TestPortugueseScopeApprovalDoesNotSuggestOutboundApproval(t *testing.T) {
	s := setup(t)
	s.Brain.Language = "pt-BR"
	s.Principal = &Principal{ID: "reader", Scopes: map[string]string{"brain:read": "require_approval"}}
	r := s.Call("crm_search", []byte(`{}`))
	if r.OK || r.Error.Code != "approval_required" || r.Error.Message != "scope requires approval: brain:read" {
		t.Fatal(r)
	}
	if !strings.Contains(r.Error.Recovery, "policy.json") || strings.Contains(r.Error.Recovery, "payload_hash") || strings.Contains(r.Error.Recovery, "nova aprovação") {
		t.Fatal("misleading scope remedy", r.Error.Recovery)
	}
	// Genuine outbound approval retains payload-bound guidance.
	out := s.localize(failure("approval_required", "outbound approval required", "Ask the owner to approve."))
	if !strings.Contains(out.Error.Recovery, "payload_hash") {
		t.Fatal(out.Error.Recovery)
	}
}

func TestPortugueseRetainsContextualRecoveryAndEnglishIsUnchanged(t *testing.T) {
	s := setup(t)
	for original, translated := range recoveryContextPT {
		in := failure("forbidden", "synthetic stable message", original)
		if got := s.localize(in); got.Error.Recovery != original {
			t.Fatal("English recovery changed")
		}
		s.Brain.Language = "pt-BR"
		got := s.localize(in)
		if got.Error.Recovery != translated || got.Error.Message != in.Error.Message || got.Error.Code != in.Error.Code {
			t.Fatal(got)
		}
		if in.Error.Recovery != original {
			t.Fatal("localization mutated original failure")
		}
		s.Brain.Language = ""
	}
}
