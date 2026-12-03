# Reusable workflow templates

These are draft patterns. Select relevant plays into `_template/PLAYBOOK.md`,
replace parameters with owner-approved values, and validate before activation.
All operations use the current MCP schemas; no connector is supplied by the CRM.

| Play | Trigger / evidence | Agent operations | Stop / escalation | Measure |
|---|---|---|---|---|
| Qualify inbound | Permitted inbound source linked to a visible opportunity | Read context; evaluate configured qualification criteria; save insight; update stage only with evidence | Unknown fit stays unknown; no contact without approved cadence | Evidence-complete qualifications / reviewed opportunities |
| Meeting to commitment | Verbatim meeting source | Record source; extract exact-quote promises; plan recap and promised deliverable separately | Unstated dates remain unknown; conflicting dates require clarification | Commitments fulfilled on time / commitments with measurable due dates |
| Due promise | Open commitment approaching its explicit deadline | Check canonical task and recent actions; prepare deliverable; plan or schedule action | Already completed, revoked authority, opt-out or unknown prior send | Overdue commitments owned by us |
| Stalled opportunity | Configured stale rule emits signal | Read current context; identify evidence gap; save assessment and bounded next action | Stop after <maximum touches> across all agents in <window>; no automatic lost status without evidence | Reactivated opportunities / reviewed stale opportunities |
| Ownership handoff | Observable stage exit criteria or explicit reassignment | Read directory; record evidence, open commitments, pending actions and unknown outcomes; update owner with current version | Missing recipient scope or identity; do not repeat an in-flight send after handoff | Handoffs accepted with complete context / total handoffs |
| Account renewal | Owner-configured account pipeline and evidence-backed renewal date | Review outcomes, open promises and stakeholder changes; prepare authorized check-in | No fabricated renewal date, discount or contract term | Renewals with confirmed next steps / due renewals |
| Weekly learning | Explicit review with adequate sample | Reports by currency, stage, scope and time; propose one play change with supporting evidence | Insufficient sample stays inconclusive; owner approves guardrail changes | Chosen metric before/after, with sample and confounders |

For every selected play specify actual agent IDs, approved channels, local timezone,
cadence ceiling, work/budget limit, source freshness and escalation destination.
Targets are hypotheses until measured. Deduplicate against existing actions and
commitments before creating work. Installation does not configure worker rules,
wake endpoints, timers or host connectors.
