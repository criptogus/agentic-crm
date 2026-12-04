# Approval modes

The owner decides how much the agents may do on their own, the way a coding agent
asks before acting or runs on its own. The choice lives in `config.json` and agents
cannot change it.

| Mode | What agents do | What the owner does |
|---|---|---|
| `approval` (default) | Plan each outbound message; it waits in `awaiting_approval` | Approves or rejects the exact text in the owner console |
| `autonomous` | Plan and send on their own, within the outbound guards | Reads what was sent; approves only channels listed in `always_ask` |

```json
{
  "execution": {
    "mode": "approval",
    "auto_approve": ["call"],
    "always_ask": [],
    "approval_hours": 72
  }
}
```

- `auto_approve` (approval mode): channels that skip the owner, for example `call`.
- `always_ask` (autonomous mode): channels that still wait for the owner, for example
  `linkedin`, or `"*"` for everything.
- Outbound guards apply in both modes: contact hours, caps, spacing, opt-outs and
  human takeover are enforced at dispatch. Every send is still single-dispatch with a
  receipt or an honest `unknown`.
- Choose the mode at install time with `crm setup --mode approval|autonomous`, or
  change `execution.mode` in `config.json` and restart the CRM processes.

## Why the approval is verifiable

`crm setup` creates one extra credential, `tokens/owner.token`, with the `approver`
role. It has no MCP configuration, so no agent is wired to it. In a workspace with a
policy file:

- only a principal with the `approver` role can call `crm_actions` `op=approve`;
  every agent role gets `forbidden`, even `crm_manager`;
- the approval is bound to the exact `payload_hash`; any change to the text needs a
  new plan and a new approval;
- the approval records who approved it (`approval.actor`), so the audit shows the
  owner's credential, not an agent.

The credential is a file on the host. An agent with a shell on the same machine and
user could read it, so for a hard guarantee run the agents in isolated mode
(`crm mcp --remote`, see [PRIVACY-AND-ISOLATION](PRIVACY-AND-ISOLATION.md)) so they
hold only their own token and never open the workspace.

## The owner console

```sh
crm serve --workspace ~/crm          # then open http://127.0.0.1:7331
```

Paste the owner key once; it stays in that browser tab only. The console shows the
messages waiting for approval with recipient, channel, opportunity, the agent's reason
and the exact text, plus the pipeline, the message history and the owner report
(`crm_reports` `kind=owner`). It follows
`config.json` `language` (`en` or `pt-BR`; `crm setup --language pt-BR`).

The console listens on loopback only. To approve from another computer, reach that
port through a trusted tunnel (for example SSH port forwarding); do not expose it on
a public interface.

Without a policy file the process trusts the local OS owner: the console works
without a key and every caller is the owner.

## Legacy: approval relayed through chat

`"allow_chat_approval": true` lets an agent show the human the exact text in chat and
record the answer itself with a non-empty `note`. The CRM cannot prove that a person
said yes in that flow, so keep it off unless that trade-off is acceptable.
`require_separate_approver: true` then also stops the planning identity from
approving its own action.
