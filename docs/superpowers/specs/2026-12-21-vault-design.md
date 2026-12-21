# The Vault: one place for passwords and keys, used only where you allow it

Status: approved by the maintainer (goal set 2026-12-21: "a centralized vault
so apps or agents, if we decide to, can have access"). Phase 1 of the "one
vault" part of the hub design (2026-11-21).

## What exists today, and the gap

- Per-app **Secrets & variables** (Slice 1, 2026): stored by the control plane,
  AES-256-GCM at rest, write-only over the API, with an `access_policy`
  (`control_plane_only`, `agent_access`, `runtime_access`, `both`).
- **Nothing delivers them.** There is no broker, no injection into the app's
  processes, and no tool for agents. The console's own text says the policy
  "records the intended broker access". A secret saved in sandboxd cannot be
  used by anything.
- Other secrets live in their own places: AI connections and provider keys
  (encrypted, injected on the wire by the auth proxy so no key enters a
  sandbox), Git credentials, each agent's own `SANDBOXD_AGENT_SECRET`.

## Options considered

1. **Hand everything to a password manager (Bitwarden, 1Password, Apple
   Passwords).** They keep secrets well, but they can't decide *which app or
   agent in sandboxd* may use what, and agents would need each manager's CLI
   and a master credential inside their container. That moves the problem
   into the sandbox, which is the one place secrets must never be.
2. **A sandboxd Vault with grants** (chosen): secrets stay in the control
   plane, encrypted with the key sandboxd already has; the person decides per
   item who may use it; apps get it injected, agents ask through sandboxd and
   get it only if allowed; every use is logged. Password managers become an
   **import source** later (Bitwarden CSV/JSON, 1Password, browser exports),
   not the store of record.
3. **Per-app secrets only, made to work.** Necessary but not enough: the same
   key copied into five apps, and nothing for agents.

## Design (phase 1, built now)

### Items
Settings → **Vault**. An item has a `NAME` (env-var style, so it can be
injected as a setting), a write-only value, a description, and optional
username and website for logins. Encrypted at rest with the instance secrets
key; the value is never returned by the API, never logged, never in events,
audit rows, task results or error messages.

### Who can use it
Each item has an allow list of **apps** and **agents** (including the sandboxd
agent on Home). Default: nobody. Changed in Settings → Vault → *item* → **Who
can use it**.

### Apps: injected
An app on the list gets `NAME=value` in the environment of its web and worker
processes, never in coding-agent task processes, never on disk. The control
plane pushes the app's environment to its runtimed (`PUT /env` over the
workspace socket) when the sandbox becomes ready, after a wake, and whenever
the list or a runtime-access config entry changes; runtimed keeps it in memory
and restarts the web process when it changes. The same push finally honours
the per-app `runtime_access` policy.

### Agents: revealed
Three tools on both MCP servers (agents and the sandboxd agent):
- `vault_list`: names and descriptions, each with `allowed` for the caller;
- `vault_get {name}`: the value only when the calling agent is on the list,
  otherwise a plain refusal that tells the agent what the user must do;
- `vault_store {name, value, description}`: saves what the user just gave the
  agent in chat, without granting the agent read access.
Each read is audited (`vault.read`: item name and agent name).

The sandboxd agent's guide tells it to store a pasted key in the Vault instead
of repeating it, and to explain Settings → Vault when something needs access.

### API
`GET /v1/vault`, `POST /v1/vault`, `PATCH|DELETE /v1/vault/{name}`,
`PUT /v1/vault/{name}/access {apps, agents}`; `capabilities.vault` in
`/v1/settings`. Migration `0033_vault.sql` (additive).

## Later (own approvals)
- **Import** from Bitwarden, 1Password, Chrome/Safari exports and CSV.
- **Ask each time**: a grant mode where the agent's tool call waits for the
  person's yes in chat/inbox (hub design, section 3).
- Per-app secrets that reference a Vault item instead of a copy.
- Connected accounts (OAuth) re-exposed as tools (hub design, sections 1 and 4).

## Testing
Go: store, write-only API, grants and tenant isolation, agent A cannot read
agent B's item, runtimed env merge (tasks excluded, restart on change). Console:
list, add, who-can-use-it, remove. Real machine: add a key on Windows, allow it
for an app and see it in the app's environment; allow it for Hermes and see
`vault_get` succeed, then revoke and see the refusal.
