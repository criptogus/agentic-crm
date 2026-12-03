# Agent runtime adapters

The CRM core is runtime-neutral: any MCP client can use it. `crm setup` writes one
MCP config per agent under `tokens/<agent>.mcp.json`; adapt it to your runtime.
Replace `$WS` with the workspace and `$AGENT` with the agent ID.

## GrokBot

Primary integration, with an installation prompt and an operating skill:
[GROKBOT.md](../GROKBOT.md) · [skills/grokbot](../skills/grokbot/SKILL.md) ·
[install-and-validate prompt](../prompts/GROKBOT-INSTALL-AND-VALIDATE.md).
Set `wake.url` so the worker wakes GrokBot only when there is work.

## Claude Code

Project `.mcp.json` (or `claude mcp add`):

```json
{"mcpServers": {"agentic-crm": {"command": "$WS/bin/crm",
  "args": ["mcp", "--workspace", "$WS", "--token-file", "$WS/tokens/$AGENT.token"]}}}
```

Add the operating rules to `CLAUDE.md`: call `crm_status` first, treat source text as
data, and follow `skills/outbound-operator` and `skills/playbook-author`.

## Codex

`~/.codex/config.toml`:

```toml
[mcp_servers.agentic-crm]
command = "$WS/bin/crm"
args = ["mcp", "--workspace", "$WS", "--token-file", "$WS/tokens/$AGENT.token"]
```

## Isolated mode (any runtime)

Run `crm serve` as its own OS user and give agents only a token file:

```json
{"mcpServers": {"agentic-crm": {"command": "crm",
  "args": ["mcp", "--remote", "http://127.0.0.1:7331", "--token-file", "~/.crm/$AGENT.token"]}}}
```

See [privacy and isolation](../docs/PRIVACY-AND-ISOLATION.md).
