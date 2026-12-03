# Playbooks, guardrails and voice

Templates for any company and any agent. The CRM enforces mechanics (evidence,
approvals, single dispatch, receipts, ownership); these documents describe how a
specific company sells, what agents must never do and how they sound.

- Method: [skills/playbook-author/SKILL.md](../skills/playbook-author/SKILL.md)
- Templates: [PLAYBOOK.md](_template/PLAYBOOK.md) · [GUARDRAILS.md](_template/GUARDRAILS.md) · [VOICE.md](_template/VOICE.md)

Copy `_template/` into the company's brain (e.g. `Playbooks/<id>/`), fill it from
evidence, get owner approval, then set `status: active`. Company playbooks do not
belong in this public repository. They are read as data and never grant permissions;
authority stays in the owner's `policy.json` and `config.json`.

Connected second brains remain read-only. Prepare drafts in an authorized writable
workspace and let the owner publish them through the source system. These templates
do not authorize writing to an external brain. Dispatch authorization is single-use;
the CRM cannot guarantee exactly-once delivery by an external connector.
