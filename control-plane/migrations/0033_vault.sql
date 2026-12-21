-- 0033 — the Vault: one place for the person's passwords and API keys,
-- used only where they allow it (docs/vault.md).
--
-- vault_items: owner-scoped (the API tenant, like git_credential). The value
-- is stored ENCRYPTED AT REST only: AES-256-GCM ciphertext + nonce sealed by
-- the API layer with the instance secrets key. The plaintext is never stored,
-- never returned by the API, never logged or written to events or audit rows.
-- name is env-var style (A-Z, 0-9, _) so an app can get it as NAME=value.
--
-- vault_grants: the allow list per item. principal_kind is 'app' (an app's
-- web and worker processes get the value injected) or 'agent' (an agent
-- instance id, or 'sandboxd-assistant' for the sandboxd agent, may read it
-- with vault_get). Default: nobody.
CREATE TABLE vault_items (
    id               TEXT PRIMARY KEY,            -- ULID
    owner_token      TEXT NOT NULL,               -- tenant scope (= tenantToken)
    name             TEXT NOT NULL,               -- e.g. OPENAI_API_KEY
    description      TEXT NOT NULL DEFAULT '',
    username         TEXT NOT NULL DEFAULT '',    -- optional, for logins
    url              TEXT NOT NULL DEFAULT '',    -- optional website
    value_ciphertext BLOB NOT NULL,
    value_nonce      BLOB NOT NULL,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    UNIQUE (owner_token, name)
);
CREATE INDEX idx_vault_items_owner ON vault_items(owner_token);

CREATE TABLE vault_grants (
    item_id        TEXT NOT NULL,                 -- vault_items.id
    principal_kind TEXT NOT NULL,                 -- 'app' | 'agent'
    principal_id   TEXT NOT NULL,                 -- app id, agent instance id, or 'sandboxd-assistant'
    created_at     INTEGER NOT NULL,
    PRIMARY KEY (item_id, principal_kind, principal_id)
);
CREATE INDEX idx_vault_grants_principal ON vault_grants(principal_kind, principal_id);
