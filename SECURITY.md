# Security

This alpha binds only to loopback and trusts the local OS owner. It is not
multi-tenant and must not be exposed publicly. No sender is included. Do not put
credentials, personal records or private configs in issues or commits. Use GitHub
private vulnerability reporting when available; otherwise request a private
contact channel without posting exploit data or private information.

Optional policy mode authenticates token-mapped principals and enforces tool scopes.
It disables legacy HTTP routes. It does not sandbox agents with host filesystem
access or provide record-level tenancy. Protect policy files, process environments,
SQLite command results and backups. See [policy limits](docs/COMMANDS-AND-POLICY.md).
