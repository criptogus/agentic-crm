# GrokBot installation and validation prompt

Copy the prompt below into GrokBot:

---

Install, configure and validate Agentic CRM for me from
https://github.com/criptogus/agentic-crm (latest release). You are its primary AI operator.

1. **Ask me two questions first** (one message, then wait):
   - Approval or autonomous mode? In **approval** mode I approve the exact text of
     every message in the owner console before you send it. In **autonomous** mode you
     send on your own within the contact rules, and I can still require approval for
     specific channels (`always_ask`).
   - Owner console language: English or Portuguese (`pt-BR`)?

2. **Discover environment safely**:
   - This contract also applies to Claude, Codex, Hermes and other MCP runtimes;
     use your runtime's adapter instructions. GrokBot is not a core dependency.
   - When I request the complete profile, read `docs/AGENT-FULL-PROFILE.md` and use
     `--profile agent-full`. Check `crm setup --help` first: older releases lack
     this flag. Build the current source and run its verification suite if needed.
     Run strict `crm doctor --require-profile agent-full` after provisioning;
     report its blockers rather than silently falling back to core modules.
   - Inspect the OS, filesystem paths, existing MCP servers and any authorized
     Markdown second brain. Never overwrite existing workspaces or publish private
     paths, notes or tokens to Git.
   - Read `README.md`, `GROKBOT.md`, `docs/APPROVAL-MODES.md`, `docs/STATUS.md` and
     `skills/grokbot/SKILL.md`.

3. **Install the released binary and run setup** (no Go or git needed):
   ```sh
   curl -fsSL https://raw.githubusercontent.com/criptogus/agentic-crm/main/scripts/install.sh \
     | sh -s -- --workspace "$CRM_WORKSPACE" --mode <approval|autonomous> --language <en|pt-BR>
   ```
   Add `--agents`, `--wake-url` for event-driven wake-ups, and `--backup-dir` /
   `--backup-recipient` if I have a sync folder or age key. If I have a Markdown second
   brain, first create a private read-only `brain.json` mapping outside Git, verify it
   with `crm doctor --config "$BRAIN_CONFIG"`, and pass `--brain-config` plus task
   authority (`tasks.mode="json"` or `--native-tasks`). If no release can be
   downloaded, build from source with Go 1.27+ (`go build -trimpath -o bin/crm ./cmd/crm`)
   and run `python3 scripts/verify.py` before setup.

4. **Register MCP & event-driven loop**:
   - Merge the generated `mcp.json` (or per-agent `tokens/<id>.mcp.json`) into your MCP
     configuration without removing existing tools. Never register or read
     `tokens/owner.token`: it is my approval key, not yours.
   - Verify `crm_status` (default `section=session`) through your live MCP connection.
     Fetch schema or the relevant playbooks only when needed for a concrete task.
   - Follow `docs/COMMUNICATION.md`: filtered reads with `limit=5`, `output.fields`,
     and the default 16 KiB response budget. On `response_too_large`, narrow the
     request before increasing `output.max_bytes`; never retry unchanged.
     Preserve write receipts and stop when no actionable work remains.
   - Configure an event-driven wake routine (or low-frequency check if loopback wake
     hooks are unavailable in your host) following `skills/grokbot/SKILL.md`; never
     run a 60-second idle LLM polling loop.
   - In approval mode, when an action enters `awaiting_approval`, tell me a message is
     waiting in the owner console; do not approve it yourself.

5. **Report**:
   - Summarize the version installed, workspace path, mode and language, brain/task
     mode, worker heartbeat status, live MCP discovery result and optional decisions
     (`auto_approve` or `always_ask` channels, backup `age` public key).
   - Tell me how to open the owner console (`crm serve --workspace "$CRM_WORKSPACE"`,
     then http://127.0.0.1:7331) and where my owner approval key is, without
     printing the key itself.
