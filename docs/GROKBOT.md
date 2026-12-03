# GrokBot integration

See the primary [GrokBot setup and activation guide](../GROKBOT.md) and the
[operating skill](../skills/grokbot/SKILL.md).

Register `$WORKSPACE/bin/crm mcp --workspace $WORKSPACE --token-file $TOKEN` via the
generated `mcp.json` (or `tokens/<agent>.mcp.json` for multi-agent setups). No Python
wrapper or repository checkout is needed at runtime.

Start with `crm_status` (or MCP resources `crm://status`, `crm://schema`,
`crm://playbooks`), read full opportunity context with `crm_get_context`, and manage
scheduled or immediate outbound messages with `crm_actions`. Configure `wake.url` so
`crm work` wakes GrokBot only when signals or attention items require reasoning.
