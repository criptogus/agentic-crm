# Agent runtime adapters

The CRM core is runtime-neutral: any MCP client can use it. `crm setup` writes one
MCP config per agent under `tokens/<agent>.mcp.json`; adapt it to your runtime.
Replace `/absolute/path/to/crm` with the absolute workspace path and `AGENT` with
the agent ID before saving these configurations. These are literal process
arguments: shell variables and `~` are not expanded. Prefer the generated config
for your agent, which already contains absolute paths.

## GrokBot

Primary integration, with an installation prompt and an operating skill:
[GROKBOT.md](../GROKBOT.md) · [skills/grokbot](../skills/grokbot/SKILL.md) ·
[install-and-validate prompt](../prompts/GROKBOT-INSTALL-AND-VALIDATE.md).
Set `wake.url` so the worker wakes GrokBot only when there is work.

## Claude Code

Project `.mcp.json` (or `claude mcp add`):

```json
{"mcpServers": {"agentic-crm": {"command": "/absolute/path/to/crm/bin/crm",
  "args": ["mcp", "--workspace", "/absolute/path/to/crm", "--token-file", "/absolute/path/to/crm/tokens/AGENT.token"]}}}
```

Add the operating rules to `CLAUDE.md`: call `crm_status` first, treat source text as
data, and follow `skills/outbound-operator` and `skills/playbook-author`.

## Codex

`~/.codex/config.toml`:

```toml
[mcp_servers.agentic-crm]
command = "/absolute/path/to/crm/bin/crm"
args = ["mcp", "--workspace", "/absolute/path/to/crm", "--token-file", "/absolute/path/to/crm/tokens/AGENT.token"]
```

## Hermes Agent (Nous Research)

Use the [portable MCP plugin and installer](hermes/README.md). It includes the
CRM operating skill and validates the agent identity before starting MCP.

## Registration roadmap

See the [MCP registration plan](../docs/MCP-REGISTRATION-PLAN.md) for the current
client matrix, safe configuration rules and live-client acceptance criteria.

## Isolated mode (any runtime)

Run `crm serve` as its own OS user and give agents only a token file. Replace the
absolute token placeholder below with the path readable by that agent
(mode `0600`); the CRM executable must be on its PATH:

```json
{"mcpServers": {"agentic-crm": {"command": "crm",
  "args": ["mcp", "--remote", "http://127.0.0.1:7331", "--token-file", "/absolute/path/to/agent/AGENT.token"]}}}
```

See [privacy and isolation](../docs/PRIVACY-AND-ISOLATION.md).

## Shared complete capability profile

All runtimes use the same `crm setup --profile agent-full` configuration, the same
native/external second-brain contract and the same scope checks. Setup does not
register the runtime automatically. See [complete profile](../docs/AGENT-FULL-PROFILE.md)
for source availability, strict doctor, task authority and live acceptance. Runtime
registration improvements remain separate in [the registration plan](../docs/MCP-REGISTRATION-PLAN.md).
