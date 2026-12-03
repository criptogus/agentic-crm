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
	ID          string `json:"id"`
	TokenSHA256 string `json:"token_sha256"`
	Role        string `json:"role,omitempty"`
	Person      string `json:"person,omitempty"`
	Team        string `json:"team,omitempty"`
	Visibility  string `json:"visibility,omitempty"`
	directory   map[string]Member
	Scopes      map[string]string `json:"scopes"`
}
type Policy struct {
	Principals []Principal `json:"principals"`
}

var scopeNames = map[string]bool{"brain:read": true, "brain:write": true, "opportunities:read": true, "opportunities:write": true, "drafts:read": true, "drafts:write": true, "audit:read": true, "tasks:read": true, "tasks:write": true, "jobs:read": true, "jobs:write": true, "jobs:work": true, "intelligence:read": true, "intelligence:write": true, "analytics:read": true, "automation:write": true, "signals:read": true, "health:read": true, "sources:read": true, "sources:write": true, "commitments:read": true, "commitments:write": true, "actions:read": true, "actions:plan": true, "actions:dispatch": true, "approvals:grant": true, "opportunities:manage": true, "events:read": true, "backups:read": true, "backups:write": true, "backups:run": true}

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
				return nil, errors.New("invalid scope or decision")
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
		r = failure("approval_required", "scope requires approval: "+scope, "Tool scopes are fixed by the owner. For outbound messages use plan_action, which routes through payload-bound approval.")
	}
	return &r
}
func toolScope(name string) string {
	switch name {
	case "crm_search", "crm_get_entity":
		return "brain:read"
	case "crm_create_entity":
		return "brain:write"
	case "crm_list_opportunities", "crm_save_opportunity":
		if name == "crm_save_opportunity" {
			return "opportunities:write"
		}
		return "opportunities:read"
	case "crm_list_drafts", "crm_create_draft":
		if name == "crm_create_draft" {
			return "drafts:write"
		}
		return "drafts:read"
	case "crm_analytics":
		return "analytics:read"
	case "crm_get_brief", "crm_next_actions", "crm_list_insights":
		return "intelligence:read"
	case "crm_list_signals":
		return "signals:read"
	case "crm_run_cycle":
		return "automation:write"
	case "crm_readiness":
		return "health:read"
	case "crm_list_sources", "crm_get_source":
		return "sources:read"
	case "crm_list_commitments":
		return "commitments:read"
	case "crm_list_actions":
		return "actions:read"
	case "crm_fulfillment":
		return "commitments:read"
	case "crm_backup_status":
		return "backups:read"
	case "crm_run_backup":
		return "backups:run"
	case "crm_directory":
		return "health:read"
	case "crm_scoreboard":
		return "commitments:read"
	case "crm_schema":
		return "health:read"
	case "crm_wait_events":
		return "events:read"
	case "crm_timeline":
		return "opportunities:read"
	case "crm_pipeline_history":
		return "analytics:read"
	case "crm_roles", "crm_whoami":
		return "health:read"
	case "crm_list_tasks":
		return "tasks:read"
	case "crm_list_jobs":
		return "jobs:read"
	case "crm_list_events":
		return "audit:read"
	}
	return ""
}

func (s Service) scopes() map[string]string {
	if s.Principal != nil {
		return s.Principal.Scopes
	}
	return nil
}

// All required scopes are evaluated on every call, including ledger replay.
var CommandScopes = map[string][]string{
	"save_opportunity": {"opportunities:write"}, "create_draft": {"drafts:write"},
	"reserve_reasoning": {"intelligence:write", "opportunities:read"},
	"save_insight":      {"intelligence:write", "brain:read", "opportunities:read"},
	"monitor":           {"automation:write", "opportunities:read"}, "ack_signal": {"automation:write", "signals:read"},
	"save_task": {"tasks:write"}, "schedule_job": {"jobs:write", "tasks:read", "drafts:write"},
	"claim_job": {"jobs:work", "tasks:read"}, "finish_job": {"jobs:work", "tasks:read", "drafts:write"},
	"retry_job": {"jobs:work"}, "cancel_job": {"jobs:write", "jobs:read"},
	"record_source":        {"sources:write"},
	"save_commitments":     {"commitments:write", "sources:read", "opportunities:read"},
	"resolve_commitment":   {"commitments:write"},
	"plan_action":          {"actions:plan", "opportunities:read"},
	"grant_approval":       {"approvals:grant", "actions:read"},
	"begin_dispatch":       {"actions:dispatch"},
	"record_outcome":       {"actions:dispatch"},
	"record_backup_upload": {"backups:write", "backups:read"},
}
var CommandNames = []string{"save_opportunity", "create_draft", "save_task", "schedule_job", "claim_job", "finish_job", "retry_job", "cancel_job", "reserve_reasoning", "save_insight", "monitor", "ack_signal", "record_source", "save_commitments", "resolve_commitment", "plan_action", "grant_approval", "begin_dispatch", "record_outcome", "record_backup_upload"}
