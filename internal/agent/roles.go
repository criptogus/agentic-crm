package agent

// Role presets let one GrokBot deployment run specialized agents (lead_gen,
// sdr, sales, crm_manager) against the same workspace, each with its own token,
// audit identity and least-privilege scopes. In execution mode "approval" an
// outbound action waits for the owner's approver credential (owner console or
// CLI); agents cannot record a human's yes unless execution.allow_chat_approval
// is set. In mode "autonomous" agents send on their own within outbound guards.

type Role struct {
	Name        string   `json:"name"`
	Purpose     string   `json:"purpose"`
	Allow       []string `json:"allow"`
	Description string   `json:"description"`
}

var readCore = []string{
	"brain:read", "opportunities:read", "tasks:read", "intelligence:read",
	"signals:read", "health:read", "commitments:read", "actions:read",
	"sources:read", "events:read", "contacts:read", "learning:read", "marketing:read", "revenue:read",
}

func with(extra ...string) []string { return append(append([]string{}, readCore...), extra...) }

var Roles = map[string]Role{
	"lead_gen": {
		Name:        "lead_gen",
		Purpose:     "Find and register new accounts and contacts",
		Allow:       with("brain:write", "opportunities:write", "sources:write", "contacts:write", "marketing:write"),
		Description: "Creates/updates native entities and lead-stage opportunities with itself as owner and records sources. Cannot plan or send outbound actions.",
	},
	"sdr": {
		Name:        "sdr",
		Purpose:     "Qualify leads and run first-touch outreach",
		Allow:       with("opportunities:write", "sources:write", "commitments:write", "intelligence:write", "actions:plan", "approvals:grant", "actions:dispatch", "automation:write", "contacts:write", "learning:write", "marketing:write"),
		Description: "Qualifies leads, extracts commitments, plans actions, asks the human in GrokBot for approval when required, dispatches once and hands off to sales.",
	},
	"sales": {
		Name:        "sales",
		Purpose:     "Run meetings, proposals and closing",
		Allow:       with("opportunities:write", "sources:write", "commitments:write", "intelligence:write", "tasks:write", "actions:plan", "approvals:grant", "actions:dispatch", "analytics:read", "automation:write", "contacts:write", "learning:write", "marketing:write", "revenue:write"),
		Description: "Owns opportunities from qualified onward, records meetings, schedules or plans actions, sends approved or autonomous actions once and follows through with receipts.",
	},
	"crm_manager": {
		Name:        "crm_manager",
		Purpose:     "Keep the pipeline healthy and accountable",
		Allow:       with("opportunities:write", "opportunities:manage", "commitments:write", "intelligence:write", "tasks:write", "actions:plan", "actions:work", "approvals:grant", "analytics:read", "audit:read", "automation:write", "backups:read", "backups:write", "backups:run", "contacts:write", "learning:write", "marketing:write", "revenue:write"),
		Description: "Reassigns owners, resolves stale commitments, activates due scheduled actions, reviews fulfillment/audit and manages backup uploads. Does not dispatch messages.",
	},
	"approver": {
		Name:        "approver",
		Purpose:     "The owner's approval credential, used by a person in the owner console or CLI",
		Allow:       []string{"actions:read", "approvals:grant", "opportunities:read", "commitments:read", "health:read"},
		Description: "Held by a person, never given to an agent. Approves or rejects the exact text of outbound actions in execution mode approval. Cannot plan or dispatch.",
	},
	"worker": {
		Name:        "worker",
		Purpose:     "Background monitor, scheduled-action activator and wake-up trigger",
		Allow:       []string{"automation:write", "opportunities:read", "actions:work", "tasks:read", "health:read", "backups:run"},
		Description: "Runs `crm work`; activates due scheduled actions, emits signals/wakes and rotates backups. No LLM, no sending.",
	},
}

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
