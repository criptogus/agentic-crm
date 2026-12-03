# GrokBot integration

Start with the current [deployment and activation guide](../GROKBOT.md).


Use the CRM as a tool service for the bot, not as a web application the bot must
operate through browser automation.

On an authorized host, build `crm`, configure the external brain or initialize a
native workspace, then register `crm mcp --workspace /private/crm --config
/private/brain.json` as a stdio MCP server. Omit --config for a native workspace.
Keep stdout reserved for MCP; process errors go to stderr.

Start with `crm_capabilities`, then `crm_search` and `crm_get_entity`. Use current
IDs/versions with `crm_execute_command` to save opportunities and prepare drafts. External
execution is unavailable. The agent must respect the returned capability contract.

If the runtime has shell tools but no MCP, use `crm call --tool TOOL` with a JSON
object on stdin. If it supports trusted local HTTP, run `crm serve` and call
`POST /api/tools/TOOL`. All three use the same domain validation. No remote HTTP
transport or hosted GrokBot installation is included yet. Optional local token
authentication and scoped policy are documented in [Commands and policy](COMMANDS-AND-POLICY.md).

Compatibility evidence: automated tests perform MCP initialization, tools/list,
schema validation and tool calls against the official SDK client/server. This does
not establish that a particular GrokBot VM has the needed access or configuration.
Do not weaken host access or expose loopback HTTP publicly to bypass that limitation.

For scheduled work, the runtime must poll `claim_job`, then finish/retry using its
current lease token. Configure a canonical task provider explicitly for connected
brains. The snapshot bridge does not install or synchronize the existing host task
system. [Scheduler contract](TASKS-AND-SCHEDULER.md).
