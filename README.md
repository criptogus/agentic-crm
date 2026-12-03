# Agentic CRM

A local-first, open-source CRM that connects to your second brain—or gives you a
native one. Go + SQLite + plain Markdown. **Early alpha: useful local workflows,
not an autonomous sender.**

## Start with a native brain

Requires Go 1.27+ (development build).

```sh
go build -o bin/crm ./cmd/crm
./bin/crm init --workspace data
./bin/crm serve --workspace data
```

Open http://127.0.0.1:7331. Create people/organizations, add opportunities, track
next steps and prepare drafts. Nothing is sent externally. Native knowledge is
stored in `data/brain/`; commercial state and drafts in `data/crm.db`.

## Connect an existing second brain

Use `examples/second-brain/config.json` as a mapping example. Put your private
configuration **outside the repository**, set `root` to your brain directory and
choose a stable namespace. Map only approved folders. This alpha is owner-local;
it does not provide per-company or multiuser authorization. Review your brain's
corpus/access policy before enabling a mapping.

```sh
./bin/crm doctor --config /private/path/brain.json
./bin/crm serve --workspace /private/path/crm-state --config /private/path/brain.json
```

External sources are strictly read-only. Fields/folders are configurable;
`examples/alternate` demonstrates `Contacts`, `full_name`, and `uid`. Notes need
YAML frontmatter. If `type` exists, it must be `person`, `organization` or
`company` matching the mapping. Set `require_type: true` to skip untyped notes
in mixed-content folders; otherwise the mapped folder defines their kind. IDs are preserved, names are never used to merge people.
Missing IDs fall back to file paths (rename reconciliation is not yet implemented).
Malformed notes produce diagnostics without aborting the entire scan.

The app does not clone, sync, push, modify or send your brain to a model. Its local
API can return context to an authorized local caller; model/provider policy remains
with that caller. Do not expose it via an unauthenticated tunnel.

## Agent integration

See [GrokBot integration](docs/GROKBOT.md). The first seam is CLI and local JSON
HTTP API. MCP and installation on a hosted GrokBot box are not implemented yet.

```sh
./bin/crm search --config /private/path/brain.json --query 'pilot'
./bin/crm export --workspace data > /private/path/export.json
```

API: `GET /api/brain?q=...`, `GET/POST /api/deals`, `POST /api/entities` (native
only), `GET/POST /api/drafts`, `GET /api/export`. POST requires JSON. Deal updates
must include the last observed `id` and `version`; stale writes return 409.
Export includes CRM records, not native Markdown files; it is not a complete backup.
For a backup, stop the service and copy the entire workspace. Restore is manual.

## Verify

```sh
python3 scripts/verify.py
```

Runs race-enabled tests, static analysis, build and native/external adapter checks,
with an aggregate report at `artifacts/verify.json`. Empty integration scans fail.
All mutation tests use temporary synthetic workspaces. See the reusable
[verification skill](skills/verify-crm/SKILL.md).

## Roadmap and contribution

[Status and limitations](docs/STATUS.md) · [PRD](docs/PRD.md) ·
[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

Single-user, loopback-only alpha. No remote authentication, sender, scheduler or
production reliability promise yet. Apache-2.0 licensed.
