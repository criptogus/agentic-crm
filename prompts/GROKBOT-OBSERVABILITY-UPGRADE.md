# Upgrade an existing GrokBot CRM to usage observability

Use this prompt in the host that already runs the CRM. Execute the upgrade and
acceptance steps; do not merely describe them. Preserve the existing second brain,
task authority, agent identities, disabled modules, permissions and approval mode.

Target: https://github.com/criptogus/agentic-crm/releases/tag/v0.20.0
Read the release's `docs/USAGE-OBSERVABILITY.md` and `docs/AGENT-FULL-PROFILE.md`.
This is an existing-workspace upgrade, not a new setup.

1. Discover the actual workspace, active per-agent MCP configurations, executable
   paths and any external scheduler/worker. Record the current build and rollback
   paths privately. Use the existing authorized backup workflow and confirm its
   result before changing the running executable. Never read an owner/private key
   or overwrite an existing backup/configuration copy.
2. Download the v0.20.0 `scripts/install.sh` from the pinned GitHub tag to a temporary
   file. Run it with `CRM_VERSION=v0.20.0 CRM_INSTALL_ONLY=1`. Remove inherited
   download-base overrides. Check its successful exit and checksum verification.
   The default binary is `$HOME/.local/share/agentic-crm-release/v0.20.0/crm`.
   Do not compile and do not run `setup` over the existing workspace.
3. Download and checksum-verify the matching release archive to obtain its scripts,
   skills and documentation. Linux/macOS use the released tarball; Windows x64
   uses the ZIP. Do not change platforms or versions silently.
4. Stop only the existing CRM processes you need to replace. Point the actual MCP
   registrations and scheduler wrappers to the verified new binary, preserving
   arguments and token files. Check the default workspace `mcp.json` as well as
   per-agent files for stale paths. Restart the existing services once; do not
   add a worker where an external scheduler is the intended operating mode.
5. On the extracted package, run `python3 scripts/verify.py --binary ./crm` in
   disposable fixtures. Report actual results. These tests do not validate the
   live second brain or its host connectors.
6. Reconnect the live GrokBot MCP client and call `crm_status` once. With its own
   agent identity, call `crm_status` using:

   ```json
   {"section":"usage","usage_hours":24}
   ```

   Make one authorized read (for example a focused `crm_search`) and verify that
   its successful call count increases by one. A usage-report call is excluded
   from usage counters. Do not create synthetic production contacts or tasks.
7. If the existing manager has `health:read` and `audit:read`, collect a workspace
   report using the packaged helper:

   ```sh
   python3 scripts/export_usage.py --binary "$CRM_BIN" \
     --workspace "$CRM_WORKSPACE" --token-file "$MANAGER_TOKEN_FILE" \
     --hours 24 --all --output "$NEW_PRIVATE_REPORT"
   ```

   Resolve all variables to actual paths. Use a new private output file. The helper
   exits 0 for nonempty complete collection, 2 for empty/truncated observations,
   and 1 for failure. Do not grant new scopes merely to pass this step. Individual
   agents can collect their own reports without `--all`.
8. Confirm the original brain mapping and task provider still work, source notes
   were not changed by the upgrade, and existing scheduled jobs still use the
   intended binary. For external scheduling, distinguish a successful monitor call
   from `worker_cycle`. Do not report an absent long-running worker as an outage
   when a scheduled monitor is the intended deployment.
9. Preserve sanitized evidence privately. Usage starts with the new binary, has
   no historical backfill and includes retries. Old per-record read audit counts
   are not call counts. Do not infer organic traffic from bursts, business success
   from read calls, or task completion from tool discovery. Label missing evidence.
10. Report the installed release and checksum, live MCP acceptance, E2E results,
    metric coverage start, existing process/scheduler status, report path, rollback
    path and blockers. Never claim live acceptance based only on fixture tests.

No external sends, module activation, identity changes or public log uploads are
part of this upgrade. Keep report-local agent aliases local to each export.
