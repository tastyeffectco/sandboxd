# The Vault: your passwords and keys, used only where you allow it

The Vault is one place in sandboxd for the passwords and API keys your apps
and agents need: an OpenAI key, a Stripe key, the login of a site an agent
checks for you. You add an item once, then say which apps and which agents
may use it. Nothing can use an item until you allow it.

## Adding an item

**Settings → Vault → Add.** An item has:

- a **name**, written like a setting: capital letters, digits and underscores
  (`OPENAI_API_KEY`). It is unique in your Vault and it is the name an app
  sees the value under. Names an app's own environment relies on (`PATH`,
  `HOME`, `LD_PRELOAD`, `NODE_OPTIONS`, `RUNTIMED_…` and a few more) are
  refused, so an item can never replace them;
- the **value** (the key or password). sandboxd stores it encrypted and never
  shows it again, not in the console, not in the API, not in logs;
- a short **description**, and for a login an optional **username** and
  **website**.

You can also give a key to an agent in chat ("here is my OpenAI key: ...").
The agent saves it in your Vault with its `vault_store` tool instead of
keeping it in its memory, and does not get to read it back by itself.

## Who can use it

Each item has a list of **apps** and **agents** that may use it. By default
the list is empty. You change it in three places, whichever is at hand:

- **Settings → Vault →** the item **→ Who can use it**;
- an agent's own page, under **Passwords & keys → Manage**;
- an app's **Secrets** tab, in the **From your Vault** block.

Removing an app or agent from the list takes effect right away.

## How an app gets it ("injected")

An app on an item's list finds the value in its environment, as a variable
named after the item: `OPENAI_API_KEY=sk-...`. Nothing to copy, nothing in
the app's files. It reaches the app's web and worker processes the moment the
app's workspace starts (also after a wake), and whenever you change the list
or the value; a running app restarts its processes so it picks up the change.

The same path now honours an app's own **Secrets & variables** with the
access policy *runtime_access* or *both*: those entries reach the app's
processes too (an app's own entry wins over a Vault item of the same name).

The coding agent that builds your app never gets these values: they are not
in its environment and not written anywhere in the workspace.

## How an agent gets it ("revealed")

An agent (Hermes, OpenClaw, the sandboxd agent on Home...) has three tools:

- `vault_list`: the items' names and descriptions, and for each whether the
  agent may read it. Never the values.
- `vault_get NAME`: the value, if the agent is on the item's list. Otherwise
  it is told: *"You're not allowed to read NAME. Ask the user to allow it for
  you: on your page in sandboxd under Passwords & keys → Manage, or in
  Settings → Vault."* The agent then asks you; you allow it; it tries again.
- `vault_store NAME VALUE`: saves what you just gave it in chat. Saving grants
  the agent nothing.

Every successful read is recorded (which agent, which item, when) in the
audit log and on your timeline. The value itself is never recorded.

## What sandboxd never does

- It never returns a value from the API, shows it in the console, or writes it
  to a log, an event, an audit row, a task result or an error message.
- It never gives a value to an app or agent that is not on the item's list.
- It never gives a Vault value to the coding agents that build your apps.
- It never writes a value to disk inside a workspace: an app gets it in memory
  only, through its supervisor.

## Later

Import from Bitwarden, 1Password and browser exports; an "ask each time" mode
where an agent's request waits for your yes in chat; per-app secrets that
point at a Vault item instead of a copy.

## API

All endpoints are tenant-scoped and need the usual API token. Values are
write-only. Full schemas: `docs/openapi.yaml`.

| Method and path | Does |
|---|---|
| `GET /v1/vault` | `{"items":[{name, description, username, url, value_set, access:{apps:[ids], agents:[ids]}, created_at, updated_at}]}` |
| `POST /v1/vault` | `{name, value, description?, username?, url?}` → the item, 201. `400` bad name or missing value, `409` name taken, `503` no secrets key |
| `PATCH /v1/vault/{name}` | `{value?, description?, username?, url?}` → the item. Apps on the list get a new value right away |
| `DELETE /v1/vault/{name}` | 204; the allow list goes with it |
| `PUT /v1/vault/{name}/access` | `{apps:[app ids], agents:[agent instance ids or "sandboxd-assistant"]}` replaces the list → the item. `400` for an unknown id |

`GET /v1/settings` reports `capabilities.vault: true` when the engine has a
secrets key (it always does when installed normally).

Audit actions: `vault.create`, `vault.update`, `vault.delete`, `vault.access`
(item name, and for access the ids), `vault.read` (item and agent names).

### Under the hood

- Table `vault_items` (value as AES-256-GCM ciphertext + nonce, sealed with
  the instance secrets key, the same one app secrets use) and `vault_grants`
  (`item_id`, `principal_kind` app|agent, `principal_id`); migration
  `0033_vault.sql`.
- The control plane computes an app's environment (granted items + runtime
  access config) and pushes it to the app's supervisor with
  `PUT /env {"env":{...}}` over the workspace socket: when the sandbox is
  created, after a wake, and on every change to the list, a value or a
  runtime-access config entry. The supervisor keeps it in memory and restarts
  the web and worker processes when it changed; coding-agent tasks build their
  environment from the supervisor's own, which never contains it.
- Agents' tools run on both MCP servers (`/agents/{id}/mcp` and
  `/assistant/mcp`), authenticated by the agent's own secret; the grant check
  is on the calling agent's id.
