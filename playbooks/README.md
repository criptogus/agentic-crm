# Playbooks, guardrails and voice

Templates for any company and any agent. The CRM enforces mechanics (evidence,
approvals, single dispatch, receipts, ownership); these documents describe how a
specific company sells, what agents must never do and how they sound.

- Method: [skills/playbook-author/SKILL.md](../skills/playbook-author/SKILL.md)
- Templates: [PLAYBOOK.md](_template/PLAYBOOK.md) · [GUARDRAILS.md](_template/GUARDRAILS.md) · [VOICE.md](_template/VOICE.md)

Prepare a copy of `_template/` in an authorized writable workspace, fill it from
evidence, get owner approval, then set `status: active`. Company playbooks do not
belong in this public repository. They are read as data and never grant permissions;
authority stays in the owner's `policy.json` and `config.json`.

Connected second brains remain read-only. Prepare drafts in an authorized writable
workspace and let the owner publish them through the source system. These templates
do not authorize writing to an external brain. Dispatch authorization is single-use;
the CRM cannot guarantee exactly-once delivery by an external connector.

## Operating patterns

Choose [workflow templates](WORKFLOWS.md), test [guardrail scenarios](GUARDRAIL-SCENARIOS.md),
and install the relevant [agent skills](../skills/README.md). Publish approved native
content with `crm_save_entity`; for external brains use the canonical source owner.
Confirm playbook mapping and discovery before use.
