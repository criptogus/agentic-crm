# Upgrade an existing Agentic CRM to v0.30.0 and validate

You are the authorized operator of this existing CRM installation. Upgrade from
the published release at https://github.com/criptogus/agentic-crm/releases/tag/v0.30.0
without compiling. Preserve the working second-brain integration and existing
business authority. This prompt works with GrokBot, Claude, Codex or Hermes; use
your installed runtime's supported configuration interfaces.

## Inspect and protect the existing installation

1. Identify the actual binary, workspace, runtime identity, MCP registration,
   worker supervision, approved source mappings and canonical task provider. Do
   not infer these paths from another user's deployment or replace their model.
2. Record current release/commit, effective scopes, enabled modules and approval
   mode. Never expose tokens, approver keys, private customer data or local paths
   in public reports. Do not widen permissions to make a test pass.
3. Take and verify the existing encrypted backup using the deployment's backup
   procedure. Restore it into an isolated private workspace and record the result.
   Preserve config, policy, runtime registration, token files and source mappings.
   Keep the old binary. Database migrations are not a reversible binary downgrade:
   rollback requires the matching pre-upgrade database backup and configuration.
4. Pause only the CRM worker/clients while replacing their binary reference and
   migrating the database; preserve unrelated jobs and runtime configuration.

## Schema and operational changes

The schema number remains 22. On first open the CRM builds the
deals_offer_bucket index under a write transaction. Rehearse using a private
isolated copy and check available disk and lock time before cutover. Older
schemas migrate as well. Stop if space or maintenance time is insufficient.
Preserve weekly manifests, original captures and hashes for the pilot.
Use the portable plugin registry probe in adapters/hermes/README.md for
Hermes. Do not interpret a missing native entry as a missing portable plugin.
Stop every older CRM writer before activating objective bindings. An older
client may ignore these fields. Use the matching host coordinator and pass
both action_binding fields into every coordinated plan. Preserve existing
authority. Do not enable autonomous execution. Preserve the original
source mode, canonical tasks, pilot dates, evidence, approved schedules and scopes.
Do not switch the production brain to JSON for testing. Before cutover, quiesce
the worker and writers and take a final consistent snapshot with no intervening
writes. Verify rollback using the old binary in isolation. After migration check
integrity, record counts, IDs, policy and worker heartbeat. Restart exactly one
supervised worker. Do not replay pending external actions. If writes occurred
after cutover, preserve both states and reconcile before any restoration.

Opening an older
workspace with the new binary migrates storage; verify the pre-upgrade backup and
isolated restore first. Rollback requires the previous database/configuration
snapshot together with its matching binary. Preserve agent-full modules and policy;
never run fresh setup over the existing workspace.

Verify one isolated sales-loop fixture through the packaged verification suite:
call/source linkage, versioned playbook activation, exact-payload proposal approval
and recorded coaching follow-through. These records do not activate provider sends.
Report win-score backtests as retrospective checks, not live calibration evidence.

Historical recording requires a stable `external_ref`; unknown records use
`reconcile_historical` with `expected_updated_at` and supporting evidence. Neither
operation authorizes sending. Omitted opportunity amounts are preserved; explicit
zero clears them. If an old idempotency key conflicts, inspect its stored result
before choosing another key; never blindly replay a financial change.

For partial edits use `crm_save_opportunity op=patch` with `target={id,version}`
and nonempty `changes`; omitted fields are preserved. Clear explicitly with empty
strings, arrays or objects. Null and duplicate change keys are rejected. Default
`save` remains a full replacement except for omitted amount preservation. Adopt
patch for new partial-write intents, never convert/replay an old key blindly.
Reconnect MCP clients after updating so their discovered tool list matches current
permissions. Do not widen permissions to restore tools no longer advertised.
Check `crm --help` and `crm version` outside the workspace.

After the package suite, verify scoped follow-up/triage/panel discovery without
creating fictitious customer records. Test root disappearance only in disposable
fixtures, never by disconnecting the production second brain. For host routine
monitoring, inspect the existing manifest and run `scripts/agent_ops.py health`;
record not_configured if no explicit activation/deadline/authorized route exists.
Do not silently install timers or send a synthetic alert to a real recipient.

The package includes protocol/adapter/pilot/text evaluation helpers. Their synthetic
checks are not live model acceptance. Do not invoke paid evaluation adapters or
claim the pilot completed under this upgrade authorization.

## Download without compilation

Download `scripts/install.sh` from the **v0.30.0 tag**, inspect it, then run it with
`CRM_VERSION=v0.30.0 CRM_INSTALL_ONLY=1` and an explicit private install directory.
This verifies the platform archive against the release's SHA256SUMS and installs
only the binary. Do **not** run fresh `setup` over the existing workspace.

For a shell host, with the operator's existing paths assigned explicitly:

```sh
curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/v0.30.0/scripts/install.sh -o "$CRM_UPGRADE_DIR/install.sh"
CRM_VERSION=v0.30.0 CRM_INSTALL_ONLY=1 CRM_INSTALL_DIR="$CRM_UPGRADE_DIR/binaries" sh "$CRM_UPGRADE_DIR/install.sh"
```

The operator must create `CRM_UPGRADE_DIR` in a private location first. Do not use
a shared or public directory. On Windows use the matching ZIP from the release
and compare its SHA-256 with SHA256SUMS before extraction.

The installer copies the executable only. Download the matching release archive
and SHA256SUMS to obtain the packaged scripts, docs, skills, examples and adapters;
verify that archive's digest independently before extraction. Use the scripts from
this exact release, not a moving `main` checkout. Record archive digest, tag and
release commit. Update only this integration's binary path and restart its clients
and supervised worker using the existing host mechanism.

## Verify the package and live connection separately

The synthetic email fixture needs an OpenSSL CLI supporting RSA and SHA-256.
Never provision a production verifier key from a test. Leave any existing verifier
under owner control. Keep the optional stall review internal. Preserve all
historical strategy assignments. Run in an isolated temporary synthetic workspace
using the packaged script:

```sh
CRM_EXPECTED_RELEASE_VERSION=v0.30.0 python3 scripts/verify.py --binary /absolute/path/to/v0.30.0/crm --output /private/path/release-e2e.json
```

Also run the packaged `scripts/e2e_console.py` against the downloaded binary in
an isolated synthetic workspace after installing `scripts/browser-requirements.txt`
and Chromium. Inspect desktop/mobile screenshots and record its nonempty report.
This requires Python/browser dependencies, not a Go compiler. Do not use production
customers for approval, patch or failure-injection tests.

No Go compiler is needed. Fail the acceptance if any check fails or none ran.
Preserve the aggregate report and its SHA-256. This validates the package, not the
live second brain. Then verify through the actual runtime's MCP connection:

- Initialize and discover the server; load the compact session.
- Confirm the expected actor/scopes and unchanged approval policy.
- Check `doctor --require-profile agent-full` against the actual workspace. If a
  module was intentionally disabled, report it and preserve that choice; do not
  silently enable additional workflows or permissions.
- Read one known entity and one canonical task through their existing mappings;
  confirm stable IDs, freshness and source authority. External files stay read-only.
- Confirm the existing worker heartbeat, its restart behavior and observability
  registration. Compare actual `crm_status section=usage` before/after authorized
  reads and retain sanitized operation/outcome counts, including error counts.
- Check filtered reads with `output.fields` and the existing byte budget. Do not
  confuse package protocol E2E with a model-driven live runtime acceptance.

## Validate commercial intelligence with isolated synthetic facts

Use the full E2E suite above for mutation/denial/replay fixtures. Do not seed fake
payments, preferences or financial histories in the real customer workspace.
Confirm discovery/documentation of:

- `crm_learning op=record_observation` and `op=relationship`: declared/observed/
  inferred basis, exact evidence, conflicts, expiration and corrections.
- `crm_revenue op=record_event` and `op=commercial_history`: source-backed requests,
  contracts, payments, delivery, refunds and immutable corrections.
- `crm_learning op=recommendations`: owner-defined catalog rules, repeated-product
  intents, missing fit, capacity and coordination blocks. A rule priority is not
  purchase probability and review readiness is not permission to contact.
- Native `profile_fields` are owner-approved `profile_` keys; external metadata
  continues through the current mapping and per-agent projection.
- `crm_reports kind=cac_reconciliation`, `ltv_forecast` and `ltv_monitor`: explicit
  evidence imports, completeness gates, frozen later-cohort evaluation and abstention.

## Real second-brain data readiness

Use `scripts/economics_source.py` and its documentation with an explicit private
manifest pinned to a Git commit and authorized files. First audit without `--apply`.
An operational CRM mirror, open opportunities, quotes or account balances are not
complete acquisition costs, first-ever acquisitions or realized contribution.
Do not import them as such. Report missing authoritative expenses, independent
controls/census, payments/refunds and delivery-cost evidence. Only import validated
structured financial evidence through the ordinary scoped command, with repeatable
keys. Do not publish private source files or the manifest.

A retrospective qualified model is not evidence of serving quality. Keep monitoring
results labeled by their actual evidence dates; no production claim before the
required mature cohorts exist. Do not fabricate values to satisfy a readiness gate.

## Report back and stop conditions

Return a sanitized report with release/commit and archive checksum, backup/restore
result, package E2E pass/fail counts and report hash, actual runtime identity check,
second-brain/canonical-task preservation, worker status, usage metric changes,
financial data gaps, failed commands and next required action. Distinguish verified,
reported, pending and blocked. Keep private artifacts in the authorized private
second brain or another existing private report location; share only safe summaries.

Stop and retain the working backup if migration, identity, source mapping or safety
checks fail. Do not send to customers, alter spend, grant discounts, install a new
provider/model, change scheduler authority or expand access under this update task.

The roadmap is **not complete** merely because this release passes. Remaining
acceptance includes the four-week operational pilot, two real runtime/model trial
configurations, provider-confirmed execution, independent non-Markdown adapter
conformance, fulfillment/consumption evidence and calibrated next-purchase outcome
experiments. Report these honestly; do not mark them passed from synthetic fixtures.

## Commercial acceptance
Read crm_learning next_action and buying_links for an authorized existing customer.
Verify current identity, source visibility, known task and entity, worker heartbeat,
usage counters and unchanged approval policy. No customer contact or synthetic writes
in production. Record actual results separately from isolated tests. Use the
four-week pilot contract in docs/ROADMAP.md for observational measurement.

## Rehearse the v0.26.0 upgrade before touching live data

For a schema 20 installation, also run the following with verified binaries.
This creates disposable synthetic data and checks integrity, idempotent replay,
preservation of a deal and restore using a quiescent workspace copy. The live
encrypted backup must still be restored separately before cutover.

```sh
python3 scripts/verify_upgrade.py --old /path/to/v0.26.0/crm --new /path/to/v0.30.0/crm --before 20 --after 22 --encrypted --require-offer-index
```

For v0.27.0, v0.28.0 or v0.29.0, use its verified binary as --old and set --before 22 --after 22
with --encrypted --require-offer-index. For owner-held keys see docs/BACKUPS.md. The owner can
verify a sealed archive offline on a trusted machine without transferring a
private key. That check alone cannot validate external sources or replace
the isolated runtime restore. Never ask for a key in chat.
