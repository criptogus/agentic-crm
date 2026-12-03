---
name: crm-role-template
description: Starting template for an owner-configured CRM agent role; customize before installing.
---
# CRM role template — draft

This is an authoring template, not an active operating assignment.

- Purpose and measurable outcome: <outcome>
- Trigger: <explicit request or configured wake condition>
- Assigned scope and actual agent ID: <scope and ID from crm_status>
- Required capabilities: <tools, scopes and host connectors; verify availability>
- Approved playbook IDs and versions: <IDs; unresolved means no outbound use>
- Input evidence and freshness requirement: <sources and maximum age>
- Work limit: <maximum items and owner-approved model budget per invocation>

## Procedure to customize

1. Read status, configured schema and approved playbooks. Read the shared
   `skills/grokbot/SKILL.md` contract installed with this template.
2. Retrieve bounded context, preserving source IDs and uncertainty.
3. <Domain decision criteria, observable stage conditions and evidence required>
4. <Current MCP operations; discover exact schemas before constructing calls>
5. Persist changes with version/revision checks and stable per-intent keys.
6. Apply approval, single dispatch and receipt reconciliation when sending.
7. Return <IDs, outcomes, evidence, blockers and next trigger>.

## Stop conditions

Stop on empty work, exhausted budget, missing permissions, unresolved source
conflicts, opt-out, or unknown delivery. Never bypass policy or mutate an external
brain. Never invent a human approval. Do not retry an ambiguous send.

## Acceptance scenarios before activation

- Normal input produces the intended durable result with evidence.
- Duplicate invocation produces no duplicate mutation or send.
- Revoked scope, stale version and missing evidence fail closed.
- Unknown connector outcome requires reconciliation, not retransmission.
- Empty queue produces no action and no polling loop.

Resolve all placeholders, validate against real tool schemas using synthetic
fixtures, and have the owner confirm scope before installing this role.
