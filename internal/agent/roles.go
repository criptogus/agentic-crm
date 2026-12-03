package agent

// Role presets let one GrokBot deployment run several specialized agents
// (lead generation, SDR, sales, CRM manager) against the same workspace, each
// with its own token, audit identity and least-privilege scopes. A principal's
// explicit scopes override its role preset. Approval is a separate role so that
// no agent can authorize its own outbound action.

type Role struct {
	Name        string   `json:"name"`
	Purpose     string   `json:"purpose"`
	Allow       []string `json:"allow"`
	Description string   `json:"description"`
}

var readCore = []string{"brain:read", "opportunities:read", "tasks:read", "intelligence:read", "signals:read", "health:read", "commitments:read", "actions:read", "sources:read", "events:read"}

func with(extra ...string) []string { return append(append([]string{}, readCore...), extra...) }

var Roles = map[string]Role{
	"lead_gen": {Name: "lead_gen", Purpose: "Find and register new accounts and contacts",
		Allow:       with("brain:write", "opportunities:write", "sources:write"),
		Description: "Creates entities and lead-stage opportunities with itself as owner and records the sources it used. Cannot plan outbound actions."},
	"sdr": {Name: "sdr", Purpose: "Qualify leads and run first-touch outreach",
		Allow:       with("opportunities:write", "sources:write", "commitments:write", "intelligence:write", "drafts:read", "drafts:write", "actions:plan", "actions:dispatch", "automation:write"),
		Description: "Qualifies, extracts commitments, plans and dispatches approved outreach, hands qualified opportunities to sales by changing owner."},
	"sales": {Name: "sales", Purpose: "Run meetings, proposals and closing",
		Allow:       with("opportunities:write", "sources:write", "commitments:write", "intelligence:write", "drafts:read", "drafts:write", "tasks:write", "jobs:read", "jobs:write", "actions:plan", "actions:dispatch", "analytics:read", "automation:write"),
		Description: "Owns opportunities from qualified onward, records meetings, follows through on commitments with receipts."},
	"crm_manager": {Name: "crm_manager", Purpose: "Keep the pipeline healthy and accountable",
		Allow:       with("opportunities:write", "opportunities:manage", "commitments:write", "intelligence:write", "drafts:read", "drafts:write", "tasks:write", "jobs:read", "jobs:write", "jobs:work", "analytics:read", "audit:read", "automation:write", "backups:read", "backups:write", "backups:run"),
		Description: "Reassigns owners, resolves stale commitments, reviews fulfillment and audit. Does not send messages."},
	"approver": {Name: "approver", Purpose: "Approve or reject outbound actions for the workspace owner",
		Allow:       []string{"actions:read", "approvals:grant", "opportunities:read", "commitments:read", "health:read"},
		Description: "Held by a deterministic relay of the owner's decision (e.g. a WhatsApp yes/no handler), never by a reasoning agent that also plans actions."},
	"worker": {Name: "worker", Purpose: "Background monitor and local draft worker",
		Allow:       []string{"automation:write", "opportunities:read", "jobs:work", "tasks:read", "drafts:write", "health:read", "backups:run"},
		Description: "Runs `crm work`; no reasoning, no sending."},
}

// expandRole applies a preset under explicit scopes. Unknown roles are rejected.
func expandRole(p *Principal) bool {
	if p.Role == "" {
		return true
	}
	r, ok := Roles[p.Role]
	if !ok {
		return false
	}
	merged := map[string]string{}
	for _, s := range r.Allow {
		merged[s] = "allow"
	}
	for k, v := range p.Scopes {
		merged[k] = v
	}
	p.Scopes = merged
	return true
}
