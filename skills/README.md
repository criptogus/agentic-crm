# Agent skill kit

Start with [the GrokBot operating contract](grokbot/SKILL.md), then load only the
skill relevant to the current task. These portable Markdown skills work with a host
that can read instructions and call the CRM MCP tools; they do not install models,
connectors, permissions or automation by themselves.

| Skill | Use when |
|---|---|
| [Incremental intake](crm-ingest/SKILL.md) | Reconcile new authorized source items before processing CRM queues; checkpoint committed batches |
| [Qualify](crm-qualify/SKILL.md) | Assess fit, record unknowns and hand off qualified opportunities |
| [Meeting follow-through](crm-meeting-follow-through/SKILL.md) | Extract promises and track actions through receipts |
| [Pipeline review](crm-pipeline-review/SKILL.md) | Prioritize work, report metrics and improve plays |
| [Playbook author](playbook-author/SKILL.md) | Tailor company plays, guardrails and voice |
| [Backup operator](backup-operator/SKILL.md) | Operate encrypted backups with granted authority |
| [Verify CRM](verify-crm/SKILL.md) | Run isolated CLI/MCP/HTTP regression journeys |
| [Role template](_template/SKILL.md) | Author a new bounded role; customize before installing |

## Adoption

1. Keep this directory structure in the host's skill workspace so relative links
   resolve. Install/select skills using the host's own skill mechanism.
2. Discover `crm_status`, `crm://schema`, `crm://playbooks` and actual MCP schemas.
   Match needed operations to existing caller scopes; missing capability is a blocker,
   not permission to edit policy or switch identities.
3. Tailor the [company templates](../playbooks/README.md) and select
   [workflow patterns](../playbooks/WORKFLOWS.md). Leave unknown business rules explicit.
4. In native mode publish approved playbook content through `crm_save_entity`
   (`kind: "playbook"`) with revision checks. In connected mode prepare drafts in a
   separate writable workspace; the owner publishes through the canonical source
   system. Confirm configured mapping and discoverability before activation.
5. Evaluate [guardrail scenarios](../playbooks/GUARDRAIL-SCENARIOS.md), run the E2E
   suite, and separately validate host inference, approvals and connector behavior.

Templates remain drafts until tailored and owner-approved. Textual business rules
are host-agent instructions, not new server enforcement. Existing runtime policy
continues to govern every call. Never claim that installing this kit enables live
sending or validates a user's second brain.
