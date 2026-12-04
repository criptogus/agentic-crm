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
