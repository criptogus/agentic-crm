# Upgrade an existing CRM to v0.21.1

Follow the complete [existing-installation upgrade procedure](upgrade-v0.21.0-and-validate.md),
substituting **v0.21.1** for the version in every tag, archive, checksum, installer
and binary path. Use the artifacts and scripts from this exact release. Do not run
fresh setup over an existing workspace. Preserve current source mappings, native
canonical tasks, identities, scopes, owner approval and scheduler authority.

This patch fixes the MCP version advertised by both local and isolated proxy
servers. `initialize.serverInfo.version` must now equal `v0.21.1`. It also packages
an offline agent-evaluation scorer; it does not execute models or enable new access.
There is no schema change from v0.21.0 (schema 18). Retain a verified matching
pre-upgrade database/config backup rather than relying on binary-only rollback.

Run the packaged `scripts/verify.py --binary ...` with
`CRM_EXPECTED_RELEASE_VERSION=v0.21.1` and a private output report. Then confirm
identity, capabilities, canonical entity/task reads and actual usage metric deltas
through the installed agent path. Package fixtures and live runtime acceptance are
separate. Never label a direct stdio probe as native runtime registration.

If the owner's current request explicitly requires `agent-full`, reconcile that
request with any existing restricted-profile guard before activation. Inspect the
actual owner instruction behind a restriction; preserve explicit security holds.
Prepare and validate the config/guard delta in an isolated copy. Module activation
must not widen scopes, weaken approvals, authorize sends/spend, add source access
or start new timers. Report `doctor --require-profile agent-full` and the actual
runtime tool discovery. Missing catalog/financial source data remains unknown.

For model comparisons, see [evaluation records](../docs/AGENT-EVALUATION.md).
Use actual authorized runtime/model versions, isolated synthetic cases, bounded
existing model budgets and truthful cost/provenance. Do not relabel deterministic
fixtures as model trials, fabricate human review, or call a new paid provider.
An empty trial template fails intentionally. Start with available evidence; report
missing model configurations/reviewers instead of claiming the roadmap is complete.

Return a sanitized report with tag/commit/checksums, backup recovery, package E2E,
actual MCP version, profile readiness, runtime registration state, preserved brain
bindings and usage deltas. Keep encrypted restore dependent on the owner's key;
do not recreate or disclose a deliberately removed key under an upgrade task.
