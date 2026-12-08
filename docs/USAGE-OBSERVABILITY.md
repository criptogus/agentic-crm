# Usage and adoption evidence

Available in v0.20.0; requires the new binary.
There is no telemetry upload, connector or model in this feature.
For an existing GrokBot installation, use the [upgrade and acceptance prompt](../prompts/GROKBOT-OBSERVABILITY-UPGRADE.md).

Call `crm_status` with `{"section":"usage","usage_hours":24}`. It requires
`health:read` and returns only the authenticated caller's usage. Add
`"usage_all":true` for workspace metrics; this additionally requires `audit:read`.
Workspace actors are replaced with report-local aliases. Default session discovery
stays compact; it does not compute a usage report.

The report records completed tool invocations through CLI, MCP and HTTP at the
shared service boundary. Direct `crm work` cycles have a separate `worker_cycle`
series. Rows contain tool, allowlisted operation, outcome code, call count, mean
and maximum processing time, and last completion time. Unknown input labels are
bucketed, never copied into telemetry. No arguments, queries, message bodies,
record IDs, tokens, exception text or source paths are stored. Actor IDs are kept
locally for authorization; protect the database like other workspace data.

Data is aggregated by UTC hour and retained for 30 days, pruned on successful
recording. `usage_hours` accepts 1..720 and includes the current partial hour.
The actual start/end and instrumentation initialization time are returned.
Reports return at most 1,000 grouped rows and mark truncation explicitly; totals
then cover only the returned rows. The standard response byte budget still applies.
An unavailable metrics store produces an error, never an empty success.

## Collect evidence with one command

```sh
python3 scripts/export_usage.py --binary /absolute/path/crm \
  --workspace /absolute/private/workspace \
  --token-file /absolute/private/manager.token --hours 72 --all \
  --output /absolute/private/new-usage-report.json
```

`--remote http://127.0.0.1:7331` can replace `--workspace` for isolated agents.
Use a manager token with the required scopes, never the owner key. The exporter
creates a new mode-0600 file, refuses overwrite, and exits 0 for a nonempty complete
report, 2 for empty/truncated observations, or 1 for failure. Keep reports private
and review them before sharing. No automatic publication is performed.

## Interpret adoption honestly

Each tool is `disabled`, `success_observed`, `no_success_observed`, or
`unknown_truncated`. Enabled modules do not grant scopes. A disabled feature is
not an adoption defect. Review role permissions and an authorized workflow before
recommending activation. A successful read is not a completed sale or task.

1. Collect the same explicit window for each agent or use an authorized workspace
   report. Report-local aliases must not be joined across exports as stable IDs.
2. Investigate repeated error codes and unused tools that the agent's actual job
   needs; do not require every agent to call every tool.
3. Match task completions, action receipts and source checkpoints separately.
   Calls include idempotent retries, so call counts are not unique business events.
4. Confirm scheduled routines actually ran. `worker_cycle` observations prove a
   cycle executed, not that a host wake was delivered or acted on.
5. Compare a later window after an approved routine change; retain evidence of
   outcomes and avoid idle model polling just to increase usage.

## Limits and failure policy

There is no historical backfill. Older binaries, external scripts, pre-authentication
transport failures, MCP resource reads and other direct owner commands are not
covered. Initialization time does not prove continuous coverage; mixed versions,
database restoration or missing tables can create gaps. The current binary does
not attest the version of another process or detect all configuration drift.

Recording is best effort and does not turn a committed business mutation into a
failure. `process_recording_failures` is process-local, resets on restart and does
not aggregate other CLI/server processes. Latency excludes telemetry writes,
transport and model processing; no p95, token cost or uptime is inferred.
Usage-report calls are excluded to avoid monitoring feedback loops. The existing
per-record read audit remains independent and retains its required-audit policy.

Hourly metrics are additive auxiliary tables, compatible with schema-14 workspaces;
old binaries can still operate but do not record metrics. Full source verification
includes `scripts/e2e_usage.py` with synthetic CLI/HTTP/MCP and worker executions.

## Next measurement increments

The first increment does not classify traffic as test, manual or scheduled. Keep
acceptance fixtures in separate workspaces; request volume alone cannot identify
organic adoption. Future work should add host-declared run provenance, effective
build identity, routine completion/freshness evidence, and task completion history.
Do not infer these from bursts, scheduled configuration or the current task state.

For installations using an external scheduler, verify the scheduler's successful
monitor runs separately from `worker_cycle`. A missing long-running worker is not
proof that an external daily monitor failed. Reconcile idempotent call replays with
unique committed operations before reporting automation throughput.
