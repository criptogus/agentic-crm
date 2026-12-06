# Agentic CRM

Read README.md and docs/STATUS.md before changing behavior. No private vault data,
absolute personal paths, credentials, logs or databases may enter Git.

Use `python3 scripts/verify.py` for changes. Fixtures belong in examples/ and must
be synthetic. External brains are read-only in alpha. Do not add a sender without
payload-bound authorization, idempotency/reconciliation and failure tests.

Keep domain behavior in internal/crm and transport/UI in internal/web. Do not
change external task authority or implement silent entity merges. Never describe
fixture tests as validation of a user's live GrokBot environment.

The primary users are AI agents, not human CRM operators. English is mandatory for
product-owned code-facing descriptions, examples and documentation. Owner-facing
surfaces (the owner console and agent recovery guidance) follow config.json
`language`: English by default, pt-BR as an option; tool names and error codes stay
English. Approval mode is the default; never let an agent role approve its own work.
Preserve the language/content of external sources. New core flows must be possible
through structured tools without browser interaction. The console is optional.
Authorization is explicit policy; do not assume every operation requires a human
click, and do not interpret agent-first as permission to bypass existing controls.

User requirement: continue validating end to end for every implementation increment.
Run the real-binary CLI/MCP/HTTP journeys through scripts/verify.py; unit tests alone
are insufficient. Use isolated synthetic fixtures, report actual outcomes and
keep runtime installation claims separate from protocol E2E evidence.

## Unbreakable operating rules

These rules bind every agent that operates or extends this CRM, in any
deployment. The full operating contract is in
[docs/AGENT-OPERATIONS.md](docs/AGENT-OPERATIONS.md); adoption guidance for a
new business is in [docs/ADOPTION.md](docs/ADOPTION.md).

1. Do not delete operational records without a per-item recorded reason.
   Prefer supersession with a canonical reference for redundant records. Explicitly
   authorized privacy erasure remains supported; retain only permitted audit data,
   never personal data that must be erased. External sources remain read-only.
2. Never merge identities on a similar name alone. Verify that source evidence
   identifies the same person or company; matching email or phone is supporting
   evidence, not proof when shared or conflicting. Use the explicit audited merge.
3. Respect the owner-selected approval mode. In approval mode the owner approves
   the exact payload; in autonomous mode agents act only within configured contact
   rules, and `always_ask` channels still wait. An agent never approves its own work
   or receives the owner credential.
4. Keep message excerpts, phone numbers and conversation bodies out of operational
   digests, heartbeats and summary mirrors; use authorized counts, dates and safe
   references. Authorized structured contact fields and exact-quote evidence stay
   in their scoped CRM/source records under privacy and retention policy. Do not
   copy raw conversations into canonical notes merely to produce a summary.
5. Never invent numbers. Label unverified results with the reason; unknown outcomes
   remain unknown until reconciled and block blind resends.
6. Never hide operational failure. Configure a host-owned deadline and authorized
   alert route for each required digest/heartbeat, and report a missed run the same
   day. Without that route, report monitoring as not configured. Missing required
   data is an error or explicit unknown, not fabricated zeros; a verified empty
   result may legitimately contain zero counts.

Nothing specific to one deployment — its people, companies, agent names,
schedules or folder layout — belongs in this repository. Examples are
fictional or generic; instance configuration lives in the operator's private
workspace.
