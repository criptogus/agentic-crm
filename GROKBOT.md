# Connect GrokBot to Agentic CRM

**Copy-and-paste installation prompt:** [Ask GrokBot to install, integrate your second brain and validate](prompts/GROKBOT-INSTALL-AND-VALIDATE.md).

Agentic CRM is a single-binary headless CRM built for GrokBot. GrokBot provides the
reasoning model, human chat interface and external connectors; the CRM enforces
evidence, state transitions, unified scheduled actions, approvals and receipts.

## One-command setup (zero Python runtime required)

```sh
git clone https://github.com/criptogus/agentic-crm.git "$HOME/agentic-crm"
cd "$HOME/agentic-crm"
go build -trimpath -o bin/crm ./cmd/crm
./bin/crm setup --workspace "$HOME/.local/share/agentic-crm"
```

`crm setup` copies the compiled `crm` binary into the workspace, generates private
mode-`0600` credentials, writes standalone `mcp.json` using `--token-file` (no
dependency on Python or the git checkout path), starts `crm work` and confirms its
heartbeat.

### Existing second brain (read-only)

```sh
./bin/crm setup \
  --workspace "$HOME/.local/share/agentic-crm" \
  --brain-config /private/path/brain.json \
  --native-tasks
```

Omit `--native-tasks` when `brain.json` configures the read-only external JSON task
bridge (`tasks.mode = "json"`).

### Multi-agent & team visibility

```sh
./bin/crm setup \
  --workspace "$HOME/.local/share/agentic-crm" \
  --agents ana_sdr:sdr:Ana:south,ana_sales:sales:Ana:south:own,caio:sales:Caio:north,ops:crm_manager:Gus
```

When `--agents` is supplied, only the requested scoped principals (plus `worker`) are
created — no workspace-wide super-token is generated silently. Register each agent's
`tokens/<id>.mcp.json` with its respective GrokBot teammate.

### Event-driven wake-up (recommended over 60s LLM polling)

Pass `--wake-url http://127.0.0.1:PORT/grokbot/wake` during `crm setup` (or add a
`"wake": {"url": "http://127.0.0.1:PORT/grokbot/wake", "cooldown_seconds": 900}`
block in `config.json`). The zero-LLM `crm work` process monitors conditions every
60 seconds and posts a wake digest **only when open signals, ready actions or
attention items exist**.

## Approval inside GrokBot

By default (`approval_policy.mode = "grokbot_human_in_the_loop"`):

1. GrokBot plans an outbound message with `crm_actions` (`op: "plan"`).
2. Read the current approval policy from `crm_status`. Channels outside
   `execution.auto_approve` require approval. When `require_external_authority` is
   enabled, approval is required even for auto-approved channels; include the
   configured `authority` and its non-secret `authority_ref`. Follow the returned
   action state and exact `payload_hash`.
3. GrokBot shows the recipient, channel and exact message directly to the human in
   chat and waits for confirmation.
4. Once the human approves or rejects, GrokBot calls `crm_actions` (`op: "approve"`)
   with `payload_hash`, `decision` and a mandatory `note` recording the human's
   response.
5. GrokBot calls `crm_actions` (`op: "dispatch"`), sends once on `send_authorized: true`,
   and records `outcome` (`delivered` with `receipt_ref`, `failed`, or `unknown`).

Organizations that require a separate process/agent to grant approvals can set
`"execution": {"require_separate_approver": true}` in `config.json` and provision an
`approver` role principal.

## Discover the installed capabilities

Call `crm_status` and inspect MCP `tools/list` after connecting. With all modules
enabled, this release provides 20 tools, including `crm_contacts`, `crm_learning`, `crm_revenue` and
`crm_marketing`.
Disabled modules reduce the advertised surface. Load the [skill kit](skills/README.md)
and use the [generated reference](docs/REFERENCE.md) for current operation schemas.
External approval authorities are revalidated at dispatch; a prior approval cannot
bypass a revoked authority.

## Validate

```sh
python3 scripts/verify.py
```
