// Shared bits of the Vault UI (Settings → Vault, and the "Passwords & keys"
// block on an agent's room and an app's Secrets tab).

// The sandboxd agent on Home is not an agent instance; the engine knows it by this id.
export const SANDBOXD_AGENT_ID = 'sandboxd-assistant'
export const SANDBOXD_AGENT_NAME = 'sandboxd agent'

// The sandboxd agent's own hidden project (Home) is tagged like this; it is not one of the user's apps.
export const ASSISTANT_TAG = 'sandboxd:assistant'

export const NAME_RE = /^[A-Z0-9_]+$/
export const NAME_HELP = 'Use capital letters, numbers and underscores only, like OPENAI_API_KEY.'

// Typing "my api key" gives MY_API_KEY: what apps expect, without explaining it.
export function tidyName(raw: string) {
  return raw.toUpperCase().replace(/[\s-]+/g, '_')
}
