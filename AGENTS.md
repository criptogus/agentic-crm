# Agentic CRM

Read README.md and docs/STATUS.md before changing behavior. No private vault data,
absolute personal paths, credentials, logs or databases may enter Git.

Use `python3 scripts/verify.py` for changes. Fixtures belong in examples/ and must
be synthetic. External brains are read-only in alpha. Do not add a sender without
payload-bound approvals, idempotency/reconciliation and failure tests.

Keep domain behavior in internal/crm and transport/UI in internal/web. Do not
change external task authority or implement silent entity merges. Never describe
fixture tests as validation of a user's live GrokBot environment.
