# Privacy, LGPD and isolation

Alpha 0.11 lets an owner give different agents different slices of the same brain,
records who read what, answers data subject requests and runs agents without file
access to the CRM. Everything here is configured by the owner; agents cannot change it.

## 1. Which records exist at all (`config.json` → `access`)

```json
"access": {
  "blocked_levels": ["restricted", "secret", "family"],
  "confidential_levels": ["confidential"],
  "hidden_statuses": ["archived", "superseded", "inactive"],
  "read_audit_days": 180,
  "read_audit_required": false
}
```

- `blocked_levels`: notes with these `confidentiality` values never reach any agent.
- `confidential_levels`: visible only to agents with the `brain:read_confidential`
  scope. Default `confidential`. The trusted local owner (no policy) still sees them.
- `hidden_statuses`: notes with these `status` values are skipped.
- `type` values written with or without quotes (`person`, `"person"`) are accepted.

## 2. What each agent sees (`policy.json` → principal `brain`)

```json
{"id": "marketing", "role": "sdr", "token_sha256": "...",
 "brain": {"allow_folders": ["Companies"], "deny_tags": ["board", "family"],
           "deny_folders": ["Companies/Private"], "deny_ids": ["native:example"],
           "deny_values": {"relationship": ["family", "board"], "company": ["Acme Holdings"]},
           "fields": ["role", "company", "tier"]}}
```

- `allow_folders`: brain-relative folders this agent may read (empty = all mapped).
- `deny_folders`: excluded brain-relative folders and their descendants; takes precedence over `allow_folders`. Absolute paths and traversal are rejected for both lists.
- `deny_ids`: exact entity IDs, as returned by `crm_search`, that are invisible.
- `deny_values`: hide entities when a scalar or list frontmatter value matches a listed value, ignoring case, surrounding whitespace and quotes. Up to 20 fields and 50 values per field; field names contain 1–64 ASCII letters, digits, underscores or hyphens.
- `deny_tags`: entities with any of these tags are invisible.
- `fields`: metadata returned; add `"body"` to include note text. Name and type are
  always returned. Empty = the default safe set plus body.

The projection is applied where the brain is read, so search, entity reads,
`crm_get_context`, briefs, insights, events, the playbooks resource and link validation all
obey it. No copy of the data is made. Hidden entities answer `not_found`.

## 3. Read audit

Every successful read of records (search, entity, context, sources, commitments,
insights, opportunity lists, reports, events) and every refusal (`forbidden`,
`not_found`, `approval_required`) is recorded with actor, tool, record ID, decision
and time. No content, query text or payload is stored. Read it with
`crm_reports {kind: "access_audit", audit: {actor?, record_id?, decision?: allow|denied, since?}}`
(scope `audit:read`). Rows older than `read_audit_days` are pruned.

Set `access.read_audit_required` to `true` to withhold successful audited tool
results if any audit row fails to write. The tool returns retryable
`audit_unavailable`; retry later or ask the owner to restore auditing. Refusals
remain refusals. The playbooks resource also withholds its documents on an audit
write failure. The default is `false`, which returns results despite audit failures.
`crm_status` readiness reports `read_audit.required` and
`read_audit.failures_since_start`: a process-wide count of failed row writes since
startup, without record content. This counter resets on process restart.

## 4. Data subject requests (owner CLI)

```sh
crm subject-export --workspace ~/crm --email maria@example.com --out maria.json
crm subject-erase  --workspace ~/crm --email maria@example.com --confirm
```

Select exactly one of `--entity`, `--email` or `--phone`. Phone matching requires
at least ten local digits and rejects ambiguous country-prefix matches. Owner
discovery includes archived and blocked mapped notes; unreadable notes fail closed.
Export returns the entity notes, linked opportunities, sources that link or mention
the person, commitments of those opportunities, actions addressed to them and the
read audit of their records. Erase, in one transaction: unlinks the person from
opportunities, redacts sources and actions that link or mention them, deletes their
read-audit rows and records the request without personal data; then deletes native
notes. Failed native deletions return an error and partial result; review and retry.
Coverage is identifier-based, not a guarantee of finding name-only references.
Review remaining notes, unmapped files, external systems and backups separately.
Pending matched actions are canceled and cached replay results invalidated without
freeing their idempotency keys. Already dispatched messages cannot be recalled.
External brains are read-only: the result lists the notes to erase at their
source. Encrypted backups keep data until they rotate out.

## 5. Isolated mode

By default agents run as the same OS user as the CRM and could read its files; scopes
protect the tool contract, not the disk. For real isolation:

1. Create a dedicated user and give it the workspace (mode 700):
   `sudo useradd --system crm && sudo chown -R crm: /srv/crm && sudo chmod 700 /srv/crm`.
2. Run the service as that user on loopback: `sudo -u crm crm serve --workspace /srv/crm`
   (systemd: `User=crm`, `ProtectHome=yes`, `NoNewPrivileges=yes`).
3. Give each agent only its token file (0600, owned by the agent's user) and register:
   `crm mcp --remote http://127.0.0.1:7331 --token-file ~/.crm/sales.token`.
   One-off calls: `crm call --remote ... --token-file ... --tool crm_status`.

The remote client reads nothing but the token file. Plain HTTP is accepted only on
literal loopback (localhost is pinned to 127.0.0.1); redirects and HTTP environment
proxies are disabled. Use HTTPS (a reverse proxy) for anything else. Tested in
`internal/web/remote_test.go`.

## 6. Proof

`TestScopeMatrixNoScopesNoData` calls every tool and operation with an identity that
has no scopes and fails if any answers or leaks data; new tools are covered
automatically. `TestConfidentialAndProjectionHoldAcrossEveryReadPath` checks that
confidential, tagged and out-of-folder records never appear through search, entity,
context, insights or status.

Run `python3 scripts/verify.py` for the privacy CLI, authenticated HTTP and remote
stdio MCP journey, in addition to existing E2E suites. This tests protocol
boundaries with synthetic data, not OS-user isolation on a live host.
