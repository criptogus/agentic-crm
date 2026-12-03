# GrokBot installation and validation prompt

Copy the prompt below into GrokBot:

---

Install, configure and validate Agentic CRM for me from
https://github.com/criptogus/agentic-crm (`main`). You are its primary AI operator.

1. **Discover environment safely**:
   - Inspect Go (`1.27+`), filesystem paths, existing MCP servers and any authorized
     Markdown second brain. Never overwrite existing workspaces or publish private
     paths, notes or tokens to Git.
   - Read `README.md`, `GROKBOT.md`, `docs/STATUS.md` and `skills/grokbot/SKILL.md`.

2. **Build and run native setup**:
   - Clone or fast-forward `https://github.com/criptogus/agentic-crm` into a stable
     local directory and build `./bin/crm`:
     ```sh
     go build -trimpath -o bin/crm ./cmd/crm
     ```
   - Run `python3 scripts/verify.py` first to verify all unit, race and E2E suites
     pass on this machine.
   - If I have a Markdown second brain, create a private read-only `brain.json`
     mapping outside Git, verify `./bin/crm doctor --config "$BRAIN_CONFIG"`, and
     choose task authority (`tasks.mode="json"` or `--native-tasks` if no external
     task system exists).
   - Provision the private workspace with `./bin/crm setup --workspace "$CRM_WORKSPACE"`
     (adding `--brain-config`, `--agents`, `--wake-url` for event-driven wake-ups, and
     `--backup-dir` / `--backup-recipient` if I have a sync folder or age key).

3. **Register MCP & event-driven loop**:
   - Merge the generated `mcp.json` (which invokes `$CRM_WORKSPACE/bin/crm mcp` with
     `--token-file`) into your MCP configuration without removing existing tools.
   - Verify `crm_status` and `crm://playbooks` through your live MCP connection.
   - Configure an event-driven wake routine (or low-frequency check if loopback wake
     hooks are unavailable in your host) following `skills/grokbot/SKILL.md` — never
     run a 60-second idle LLM polling loop.
   - Remember: when an outbound action enters `awaiting_approval`, ask me directly
     here in chat before calling `crm_actions` `op=approve`.

4. **Report**:
   - Summarize commit SHA, workspace path, brain/task mode, worker heartbeat status,
     `verify.py` check count, live MCP discovery result, and any optional decisions
     (such as `auto_approve` channels or backup `age` public key).
