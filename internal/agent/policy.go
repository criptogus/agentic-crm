package agent

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os"
)

// Policy files are owner-controlled. Tokens identify a principal; tool arguments
// cannot choose an identity. This is not isolation from the host OS owner.
type Principal struct {
	ID          string           `json:"id"`
	TokenSHA256 string           `json:"token_sha256"`
	Role        string           `json:"role,omitempty"`
	Person      string           `json:"person,omitempty"`
	Team        string           `json:"team,omitempty"`
	Visibility  string           `json:"visibility,omitempty"`
	Brain       *BrainProjection `json:"brain,omitempty"`
	directory   map[string]Member
	Scopes      map[string]string `json:"scopes"`
}

type Policy struct {
	Principals []Principal `json:"principals"`
}

var scopeNames = map[string]bool{
	"brain:read": true, "brain:write": true, "brain:read_confidential": true,
	"opportunities:read": true, "opportunities:write": true, "opportunities:manage": true,
	"audit:read": true, "events:read": true,
	"tasks:read": true, "tasks:write": true,
	"intelligence:read": true, "intelligence:write": true,
	"analytics:read":   true,
	"automation:write": true, "signals:read": true,
	"health:read":  true,
	"sources:read": true, "sources:write": true,
	"commitments:read": true, "commitments:write": true,
	"actions:read": true, "actions:plan": true, "actions:work": true, "actions:dispatch": true,
	"approvals:grant": true,
	"backups:read":    true, "backups:write": true, "backups:run": true,
	"contacts:read": true, "contacts:write": true, "learning:read": true, "learning:write": true,
	"marketing:read": true, "marketing:write": true, "revenue:read": true, "revenue:write": true,
}

func LoadPolicy(path string) (*Policy, error) {
	raw, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	var p Policy
	if e = decode(raw, &p); e != nil {
		return nil, e
	}
	if len(p.Principals) == 0 {
		return nil, errors.New("policy must contain principals")
	}
	ids := map[string]bool{}
	hashes := map[string]bool{}
	for i := range p.Principals {
		if e := validateProjection(p.Principals[i].Brain); e != nil {
			return nil, errors.New(p.Principals[i].ID + ": " + e.Error())
		}
		if !expandRole(&p.Principals[i]) {
			return nil, errors.New("unknown role: " + p.Principals[i].Role)
		}
		if e := normalizeVisibility(&p.Principals[i]); e != nil {
			return nil, e
		}
		v := p.Principals[i]
		b, e := hex.DecodeString(v.TokenSHA256)
		if v.ID == "" || v.ID == "local-owner" || ids[v.ID] || e != nil || len(b) != 32 || hashes[string(b)] {
			return nil, errors.New("invalid or duplicate principal identity/token digest")
		}
		ids[v.ID] = true
		hashes[string(b)] = true
		for scope, decision := range v.Scopes {
			if !scopeNames[scope] || (decision != "allow" && decision != "deny" && decision != "require_approval") {
				return nil, errors.New("invalid scope or decision: " + scope)
			}
		}
	}
	return &p, nil
}

func (p *Policy) Authenticate(token string) (*Principal, error) {
	if token == "" {
		return nil, errors.New("agent token required")
	}
	sum := sha256.Sum256([]byte(token))
	for _, v := range p.Principals {
		b, _ := hex.DecodeString(v.TokenSHA256)
		if subtle.ConstantTimeCompare(sum[:], b) == 1 {
			copy := v
			copy.directory = map[string]Member{}
			for i := range p.Principals {
				copy.directory[p.Principals[i].ID] = p.Principals[i].member()
			}
			return &copy, nil
		}
	}
	return nil, errors.New("invalid agent token")
}

func (s Service) actor() string {
	if s.Principal != nil {
		return s.Principal.ID
	}
	return "local-owner"
}

func (s Service) authorize(scope string) *Result {
	if s.Principal == nil {
		return nil
	}
	decision := s.Principal.Scopes[scope]
	if decision == "allow" {
		return nil
	}
	r := failure("forbidden", "scope denied: "+scope, "Use an identity granted this scope by the workspace owner.")
	if decision == "require_approval" {
		r = failure("approval_required", "scope requires approval: "+scope, "Tool scopes are fixed by the owner. Outbound approval flows through crm_actions op=plan and op=approve.")
	}
	return &r
}

func (s Service) authorizeAll(scopes ...string) *Result {
	for _, scope := range scopes {
		if denied := s.authorize(scope); denied != nil {
			return denied
		}
	}
	return nil
}

func (s Service) scopes() map[string]string {
	if s.Principal != nil {
		return s.Principal.Scopes
	}
	return nil
}

// AllScopes lists operational scopes for owner-provisioned agents. Confidential
// brain access remains a separate explicit grant.
var AllScopes = []string{
	"brain:read", "brain:write",
	"opportunities:read", "opportunities:write", "opportunities:manage",
	"audit:read", "events:read",
	"tasks:read", "tasks:write",
	"intelligence:read", "intelligence:write",
	"analytics:read",
	"automation:write", "signals:read",
	"health:read",
	"sources:read", "sources:write",
	"commitments:read", "commitments:write",
	"actions:read", "actions:plan", "actions:work", "actions:dispatch",
	"approvals:grant",
	"backups:read", "backups:write", "backups:run",
	"contacts:read", "contacts:write", "learning:read", "learning:write",
	"marketing:read", "marketing:write", "revenue:read", "revenue:write",
}
