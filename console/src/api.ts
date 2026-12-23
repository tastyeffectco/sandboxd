// Thin client for the public sandboxd /v1 API. The console talks ONLY
// to /v1 (same-origin; proxied to sandboxd by vite in dev and nginx in
// the container). No Go imports, no DB, no workspace access.

export interface App {
  id: string
  name: string
  description: string
  tags: string[]
  runtime_preset?: string
  current_sandbox_id?: string
  git?: { repo_url: string; branch?: string; credential_id?: string }
  created_at: string
  updated_at: string
}

export interface Preset {
  id: string
  label: string
  description: string
  template?: string
  capabilities?: string[]
}

// Read-only instance/settings summary (GET /v1/settings). Safe metadata only —
// the server never includes secrets/tokens/keys here.
export interface Settings {
  version: string
  git_commit?: string
  // Release-checker result (best-effort; cached server-side). update_kind is
  // "release" for an older tagged build and "untagged" for a build with no
  // comparable version (dev / bare commit / describe form); both see updates.
  // latest_notes is the release body (markdown); latest_breaking is its
  // "Breaking changes" section, absent when the release has none.
  update_available: boolean
  update_kind?: 'release' | 'untagged'
  latest_version?: string
  changelog_url?: string
  latest_notes?: string
  latest_breaking?: string
  latest_published_at?: string
  networking: {
    preview_domain: string
    public_http_port?: string
    preview_base: string
    preview_host_style: 'nested' | 'flat'
    preview_host_tag?: string
    preview_tls: boolean
    preview_entrypoint?: string
  }
  auth: { enabled: boolean }
  runtime: { storage_mode: string; base_image: string }
  lifecycle: { idle_reap_enabled: boolean; idle_threshold_seconds: number; keepalive_max_seconds: number }
  egress: { mode: string }
  agents: {
    providers: string[]
    system_prompt?: string
    default_models: Record<string, string>
    time_zone?: string
    // The AI new chats start with (Settings → AI). agent '' is the free AI.
    default_ai?: { agent: string; provider?: string; model?: string }
  }
  presets: Preset[]
  capabilities: Record<string, boolean>
  editable?: string[] // field paths the client may PATCH (e.g. lifecycle.*)
}

// Read-only AI Agents status (GET /v1/agents). No tokens are ever returned.
// `runnable` = runtimed has a task adapter for this provider; a connected but
// not-runnable provider means "credentials imported, runner not enabled yet".
export interface Agent {
  id: string
  label: string
  installed_state: 'installed' | 'not_installed' | 'unknown'
  status: 'connected' | 'needs_login'
  // How the provider is currently connected. '' when not connected.
  method: 'oauth' | 'api_key' | ''
  supports_oauth: boolean
  supports_api_key: boolean
  runnable: boolean
}

export interface SettingsPatch {
  lifecycle?: {
    idle_reap_enabled?: boolean
    idle_threshold_seconds?: number
    keepalive_max_seconds?: number
  }
  // Per-agent default model id (merges; empty value clears one).
  agents?: {
    default_models?: Record<string, string>
    time_zone?: string
    default_ai?: { agent: string; provider?: string; model?: string }
  }
}

// Advisory runtime detection (GET /v1/apps/{id}/runtime-inspect). Suggestions
// only — never applied; the console renders, it owns no detection logic.
export interface ConfigSnippet {
  file: string
  note: string
}
export interface RuntimeSuggestion {
  preset: string
  runnable: boolean
  confidence: 'high' | 'medium' | 'low'
  reasons: string[]
  warnings?: string[]
  suggested_manifest?: string // advisory sandbox.yaml text (detect-only stacks)
  notes?: string[]
  config_snippets?: ConfigSnippet[]
}

// Manifest validation (POST /v1/runtime/manifest/validate) + effective view.
export interface ManifestEffective {
  web?: { command: string; port: number; health_path: string }
  workers: { name: string; command: string }[]
}
export interface ManifestValidation {
  valid: boolean
  errors: string[]
  warnings: string[]
  effective?: ManifestEffective
}
// GET /v1/apps/{id}/runtime/manifest
export interface AppManifest {
  present: boolean
  reason?: string
  source?: 'sandbox.yaml' | 'preset' | 'default'
  manifest?: string
  validation?: ManifestValidation
  effective?: ManifestEffective
}
export interface RuntimeManifestSummary {
  present: boolean
  authoritative?: boolean
  web_command?: string
  web_port?: number
  health_path?: string
}
export interface RuntimeInspect {
  existing_manifest: RuntimeManifestSummary
  suggestions: RuntimeSuggestion[]
  alternatives?: string[]
  default_suggestion?: string
  warnings?: string[]
}

// One row of the task history (GET /v1/sandboxes/{id}/tasks). can_revert means a
// pre-task checkpoint exists to roll the workspace back to.
export interface TaskSummary {
  id: string
  prompt?: string
  agent?: string
  status: string
  agent_message?: string
  error_message?: string
  files_changed?: string[]
  checkpoint_id?: string
  can_revert: boolean
  created_at?: string
  run_settings?: RunSettings
}

// How a task's change to the app's start settings (sandbox.yaml) was handled.
// message is plain language for the user.
export interface RunSettings {
  status: 'applied' | 'next_start' | 'kept_previous'
  message: string
  web_command?: string
  preview_ready?: boolean
}

// Workspace file entry (GET /v1/sandboxes/{id}/files). Paths are relative to the
// app dir; node_modules/.git/dist/.vite are excluded server-side.
export interface FileEntry {
  path: string
  type: 'file' | 'dir'
  size?: number
}

// Read-only Git status/diff (A2). Runs in-sandbox; no network/credentials.
export interface GitFile {
  path: string
  status: string // modified|added|deleted|renamed|copied|untracked|unmerged
  staged: boolean
}
export interface GitStatus {
  available: boolean
  reason?: string
  branch?: string
  head_sha?: string
  clean?: boolean // raw repo clean (no changes at all)
  user_clean?: boolean // clean ignoring runtime-generated files
  ahead?: number | null
  behind?: number | null
  files?: GitFile[] // user/repo changes
  runtime_files?: GitFile[] // sandboxd/runtime-generated (sandbox.yaml, lockfiles, caches)
}
export interface GitDiff {
  available: boolean
  reason?: string
  diff?: string
  truncated?: boolean
}
export interface GitCommitResult {
  committed: boolean
  reason?: string
  sha?: string
  branch?: string
  files_committed?: string[]
}
export interface GitPushResult {
  pushed: boolean
  reason?: string
  branch?: string
  remote_url?: string
  commits?: number
  head_detached?: boolean
}

// Git credential metadata (GET /v1/git-credentials). The token is write-only —
// it is sent on create and never returned.
export interface GitCredential {
  id: string
  name: string
  host: string
  username: string
  token_set: boolean
  created_at: string
}

// API key metadata (GET /v1/api-keys). The plaintext `key` is returned only once
// at creation (POST /v1/api-keys) and never again.
export interface ApiKey {
  id: string
  name: string
  prefix: string
  created_at: string
  last_used_at: string | null
  scopes?: string[] // empty = full access
}

export interface Preview {
  url: string
  status: string
  // The resolved web port the preview URL routes to (Traefik target). Fixed at
  // sandbox create; compare against the effective manifest port to detect drift.
  port?: number
}

export type AccessPolicy = 'control_plane_only' | 'agent_access' | 'runtime_access' | 'both'

export interface ConfigItem {
  key: string
  sensitive: boolean
  access_policy: AccessPolicy
  value_set: boolean
  value?: string // non-sensitive entries only; secrets are never returned
  created_at: string
  updated_at: string
}

// Vault: the user's passwords and API keys, kept once and shared only with
// the apps and agents they pick. Values are write-only: never returned.
export interface VaultAccess {
  apps: string[] // app ids
  agents: string[] // agent-instance ids, plus 'sandboxd-assistant' for the sandboxd agent on Home
}

export interface VaultItem {
  name: string // env-var style: A-Z, 0-9, _
  description: string
  username: string
  url: string
  value_set: boolean
  access: VaultAccess
  created_at: string
  updated_at: string
}

export interface Process {
  name: string
  kind: string // "web" | "worker"
  running: boolean
  pid?: number
  restarts: number
}

export interface Sandbox {
  id: string
  status: string
  preview?: Preview
  processes?: Process[]
}

export interface AppEvent {
  id: string
  type: string
  severity: string
  message: string
  app_id?: string
  sandbox_id?: string
  task_id?: string
  snapshot_id?: string
  payload?: Record<string, unknown>
  created_at: string
}

export interface Snapshot {
  id: string
  name: string
  status: string
  source_app_id?: string
  size_bytes?: number
  created_at: string
}

export interface TaskResult {
  id: string
  status: string
  build_ok?: boolean
  build_status?: 'passed' | 'failed' | 'skipped'
  preview_ok?: boolean // omitted for worker-only apps (no public endpoint)
  app_healthy?: boolean
  files_changed?: string[]
  error_message?: string
  preview_status_after?: string
}

// 401 hook — App registers this to flip auth state back to "logged out" when any
// request comes back Unauthorized (e.g. the session cookie expired).
let onUnauthorized: (() => void) | null = null
export function setOnUnauthorized(fn: () => void) {
  onUnauthorized = fn
}

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body !== undefined ? { 'content-type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  return answer<T>(res)
}

async function answer<T>(res: Response): Promise<T> {
  if (!res.ok) {
    if (res.status === 401 && onUnauthorized) onUnauthorized()
    let message = `${res.status} ${res.statusText}`
    try {
      const e = await res.json()
      if (e?.error?.message) message = e.error.message
    } catch {
      /* non-JSON error body */
    }
    const err = new Error(message) as Error & { status?: number }
    err.status = res.status
    throw err
  }
  const ct = res.headers.get('content-type') || ''
  return (ct.includes('application/json') ? res.json() : (res.text() as unknown)) as Promise<T>
}

export interface DictationStatus {
  status: 'not_downloaded' | 'downloading' | 'ready' | 'failed'
  languages: string[]
  download_bytes: number
  downloaded_bytes?: number
  error?: string
}

export interface ClaudeSignIn {
  logged_in: boolean
  method?: string
}

export type UpgradeState = {
  phase: 'idle' | 'running' | 'succeeded' | 'failed' | 'rolled_back' | 'unavailable'
  target?: string
  from?: string
  started_at?: string
  ended_at?: string
  message?: string
  log_tail?: string
}

export interface ModelProviderInput {
  name: string
  protocol: 'openai-completions' | 'anthropic-messages'
  base_url: string
  models: { id: string; context_window: number; max_tokens: number }[]
  api_key?: string
}
export interface ModelProvider extends Omit<ModelProviderInput, 'api_key'> {
  id: string
  has_api_key: boolean
}

// Agents: operator agents such as Hermes, run by sandboxd as their own workloads.
export interface AgentCatalogEntry {
  id: string
  label: string
  description: string
  download: string
  memory: string
  telegram: boolean
  /** It leans on many tools at once: suggest the strongest model connected. */
  strong_model?: boolean
  ui_label?: string
  chat?: boolean
}
export interface AgentInstance {
  id: string
  package: string
  name: string
  connection_id: string
  model: string
  status: 'running' | 'starting' | 'stopped' | 'missing'
  telegram: boolean
  apps_today: number
  apps_per_day: number
  created_at: string
  /** The agent's own app (e.g. OpenClaw's Control panel), when it has one. */
  ui_label?: string
  /** sandboxd's chat can talk to it; otherwise it is used in its own app. */
  chat?: boolean
  /** Its own app is a full chat: open there first, sandboxd's chat second. */
  app_first?: boolean
}
// One conversation per agent, kept by the engine like a chat app: replies keep
// going when the window closes. Every agent's stream becomes the same shape.
export type AgentStep = { id: string; tool: string; label?: string; status: 'running' | 'done' | 'failed' }
export interface AgentMessageRow {
  id: string
  role: 'user' | 'assistant'
  content: string
  thinking?: string
  steps: AgentStep[]
  state: 'working' | 'done' | 'stopped' | 'error'
  error?: string
  channel: string
  created_at: string
  attachments?: AgentAttachment[]
}
/** A file the person attached in an agent's chat. */
export interface AgentAttachment {
  id: string
  name: string
  type: string
  size: number
}

export interface AgentInstanceInput {
  package: string
  // Shown in the sidebar; defaults to the agent's label.
  name?: string
  connection_id: string
  model?: string
  telegram_bot_token?: string
  telegram_allowed_users?: string
}

export const api = {
  listAgentCatalogEntrys: () =>
    req<{ packages: AgentCatalogEntry[] }>('GET', '/v1/agent-catalog').then((r) => r.packages || []),
  listAgentInstances: () => req<{ agents: AgentInstance[] }>('GET', '/v1/agent-instances').then((r) => r.agents || []),
  createAgentInstance: (input: AgentInstanceInput) =>
    req<{ agent: AgentInstance; warning?: string }>('POST', '/v1/agent-instances', input),
  startAgentInstance: (id: string) => req<AgentInstance>('POST', `/v1/agent-instances/${encodeURIComponent(id)}/start`),
  stopAgentInstance: (id: string) => req<AgentInstance>('POST', `/v1/agent-instances/${encodeURIComponent(id)}/stop`),
  deleteAgentInstance: (id: string) => req<void>('DELETE', `/v1/agent-instances/${encodeURIComponent(id)}`),
  renameAgent: (id: string, name: string) =>
    req<AgentInstance>('PATCH', `/v1/agent-instances/${encodeURIComponent(id)}`, { name }),
  setAgentModel: (id: string, connection_id: string, model?: string) =>
    req<AgentInstance>('PATCH', `/v1/agent-instances/${encodeURIComponent(id)}`, { connection_id, model }),
  listAgentMessages: (id: string) =>
    req<{ messages: AgentMessageRow[]; working: boolean }>('GET', `/v1/agent-instances/${encodeURIComponent(id)}/messages`),
  sendAgentMessage: (id: string, content: string, attachments: string[] = []) =>
    req<{ messages: AgentMessageRow[] }>('POST', `/v1/agent-instances/${encodeURIComponent(id)}/messages`, {
      content,
      attachments,
    }),
  uploadAgentFile: async (id: string, file: Blob, name: string) =>
    answer<AgentAttachment>(
      await fetch(`/v1/agent-instances/${encodeURIComponent(id)}/files?name=${encodeURIComponent(name)}`, {
        method: 'POST',
        headers: { 'content-type': 'application/octet-stream' },
        body: file,
      }),
    ),
  agentFileUrl: (id: string, fileId: string) =>
    `/v1/agent-instances/${encodeURIComponent(id)}/files/${encodeURIComponent(fileId)}`,
  stopAgentMessage: (id: string) => req<void>('POST', `/v1/agent-instances/${encodeURIComponent(id)}/messages/stop`),
  clearAgentMessages: (id: string) => req<void>('DELETE', `/v1/agent-instances/${encodeURIComponent(id)}/messages`),
  chatWithAgent: (id: string, messages: { role: 'user' | 'assistant'; content: string }[]) =>
    req<{ reply: string }>('POST', `/v1/agent-instances/${encodeURIComponent(id)}/chat`, { messages }),
  listModelProviders: () =>
    req<{ providers: ModelProvider[] }>('GET', '/v1/model-providers').then((r) => r.providers || []),
  saveModelProvider: (id: string | undefined, input: ModelProviderInput) =>
    req<ModelProvider>(
      id ? 'PUT' : 'POST',
      id ? `/v1/model-providers/${encodeURIComponent(id)}` : '/v1/model-providers',
      input,
    ),
  deleteModelProvider: (id: string) => req<void>('DELETE', `/v1/model-providers/${encodeURIComponent(id)}`),
  testModelProvider: (id: string, model: string) =>
    req<{ ok: boolean }>('POST', `/v1/model-providers/${encodeURIComponent(id)}/test`, { model }),
  getUpgrade: () => req<UpgradeState>('GET', '/v1/upgrade'),
  startUpgrade: (target: string) => req<UpgradeState>('POST', '/v1/upgrade', { target }),
  listApps: () => req<{ apps: App[] }>('GET', '/v1/apps').then((r) => r.apps || []),
  listPresets: () => req<{ presets: Preset[] }>('GET', '/v1/presets').then((r) => r.presets || []),
  getSettings: () => req<Settings>('GET', '/v1/settings'),
  // Dictation: speech to text on this computer (a one-time model download).
  getDictation: () => req<DictationStatus>('GET', '/v1/dictation'),
  prepareDictation: () => req<DictationStatus>('POST', '/v1/dictation/prepare'),
  transcribe: async (wav: Blob, language = ''): Promise<{ text: string; language: string }> =>
    answer(
      await fetch(`/v1/transcribe${language ? `?language=${encodeURIComponent(language)}` : ''}`, {
        method: 'POST',
        headers: { 'content-type': 'audio/wav' },
        body: wav,
      }),
    ),
  getAgentModels: (agent: string) =>
    req<{ models: { id: string; name: string; context_window?: number }[]; source: string }>(
      'GET',
      `/v1/agents/${encodeURIComponent(agent)}/models`,
    ),
  getAgents: () => req<{ providers: Agent[] }>('GET', '/v1/agents').then((r) => r.providers || []),

  // Connect an agent provider by subscription (paste the credential bundle the
  // owner's `<cli> login` produced) — stored opaquely, never parsed.
  importAgentCredential: (provider: string, credentials: string) =>
    req<{ provider: string; status: string; method: string }>('POST', `/v1/agents/${provider}/import`, {
      credentials,
    }),
  // Connect an agent provider by API key — stored opaquely; injected as the
  // provider's key env var at task time.
  setAgentApiKey: (provider: string, api_key: string) =>
    req<{ provider: string; status: string; method: string }>('POST', `/v1/agents/${provider}/api-key`, {
      api_key,
    }),
  disconnectAgent: (provider: string) => req<unknown>('POST', `/v1/agents/${provider}/disconnect`),
  // A Claude subscription signs in to Claude Code inside each project through
  // Anthropic's own page; the login stays in the project and never reaches the
  // control plane. Start returns the sign-in link; finish takes the shown code.
  claudeSignInStatus: (sandboxId: string) =>
    req<ClaudeSignIn>('GET', `/v1/sandboxes/${sandboxId}/claude-login`),
  startClaudeSignIn: (sandboxId: string) =>
    req<{ url: string }>('POST', `/v1/sandboxes/${sandboxId}/claude-login`),
  finishClaudeSignIn: (sandboxId: string, code: string) =>
    req<ClaudeSignIn>('POST', `/v1/sandboxes/${sandboxId}/claude-login/code`, { code }),
  signOutClaude: (sandboxId: string) =>
    req<ClaudeSignIn>('DELETE', `/v1/sandboxes/${sandboxId}/claude-login`),
  patchSettings: (body: SettingsPatch) => req<Settings>('PATCH', '/v1/settings', body),

  // Auth — session lifecycle. The session cookie is HttpOnly, so state is read
  // only via authStatus; the cookie rides same-origin /v1 calls automatically.
  authStatus: () =>
    req<{ enabled: boolean; authenticated: boolean; password_set: boolean }>('GET', '/v1/auth/status'),
  setupPassword: (password: string) => req<void>('POST', '/v1/auth/setup', { password }),
  login: (password: string) => req<void>('POST', '/v1/auth/login', { password }),
  logout: () => req<void>('POST', '/v1/auth/logout'),
  logoutEverywhere: () => req<void>('POST', '/v1/auth/logout?all=true'),
  changePassword: (b: { current_password: string; new_password: string }) =>
    req<void>('POST', '/v1/auth/password', b),

  // API keys — session-only. The plaintext key is shown once on create.
  listApiKeys: () => req<{ keys: ApiKey[] }>('GET', '/v1/api-keys').then((r) => r.keys || []),
  createApiKey: (name: string, scopes: string[] = []) =>
    req<ApiKey & { key: string }>('POST', '/v1/api-keys', { name, scopes }),
  revokeApiKey: (id: string) => req<void>('DELETE', `/v1/api-keys/${id}`),

  // Git credentials (for importing private repos in a later v0.4.x release).
  // The token is write-only: sent on create, never returned.
  listGitCredentials: () =>
    req<{ credentials: GitCredential[] }>('GET', '/v1/git-credentials').then((r) => r.credentials || []),
  createGitCredential: (b: { name: string; host?: string; username?: string; token: string }) =>
    req<GitCredential>('POST', '/v1/git-credentials', b),
  deleteGitCredential: (id: string) => req<unknown>('DELETE', `/v1/git-credentials/${id}`),
  runtimeInspect: (appId: string) => req<RuntimeInspect>('GET', `/v1/apps/${appId}/runtime-inspect`),
  appManifest: (appId: string) => req<AppManifest>('GET', `/v1/apps/${appId}/runtime/manifest`),
  validateManifest: (mfst: string) =>
    req<ManifestValidation>('POST', '/v1/runtime/manifest/validate', { manifest: mfst }),
  // Write one workspace file via the existing generic PUT endpoint (raw body).
  // Used by the explicit "Apply sandbox.yaml" CTA — console-only, no new endpoint.
  // Read a workspace file, APP-dir relative (e.g. "AGENTS.md"). Writes use the
  // same root (PUT /files resolves against the app dir), so read and write take
  // identical paths. Returns null on 404.
  // List workspace files. Pass recursive:true for the whole tree in one call.
  listFiles: (sandboxId: string, opts: { path?: string; recursive?: boolean } = {}) =>
    req<{ path: string; recursive: boolean; entries: FileEntry[] }>(
      'GET',
      `/v1/sandboxes/${sandboxId}/files?path=${encodeURIComponent(opts.path || '')}&recursive=${opts.recursive ? 'true' : 'false'}`,
    ),
  // Write a file by its APP-relative path (same root as the read above).
  writeAppFile: (sandboxId: string, appRelPath: string, content: string) =>
    api.putWorkspaceFile(sandboxId, appRelPath, content),
  // Download the whole workspace as a zip (href for an <a download>).
  exportUrl: (sandboxId: string) => `/v1/sandboxes/${sandboxId}/export`,
  getWorkspaceFile: async (sandboxId: string, appRelPath: string): Promise<string | null> => {
    const res = await fetch(`/v1/sandboxes/${sandboxId}/files/content?path=${encodeURIComponent(appRelPath)}`)
    if (res.status === 404) return null
    if (!res.ok) {
      if (res.status === 401 && onUnauthorized) onUnauthorized()
      throw new Error(`${res.status} ${res.statusText}`)
    }
    return res.text()
  },
  // Load an app's whole brain: the BRAIN.md hub plus any spoke notes under
  // brain/ (topics that outgrew the hub). Missing dir/file = empty brain.
  getAppBrain: async (sandboxId: string): Promise<{ hub: string | null; spokes: Record<string, string> }> => {
    const hub = await api.getWorkspaceFile(sandboxId, 'BRAIN.md').catch(() => null)
    const spokes: Record<string, string> = {}
    try {
      const l = await api.listFiles(sandboxId, { path: 'brain' })
      const mds = (l.entries || []).filter((e) => e.type === 'file' && e.path.endsWith('.md'))
      const contents = await Promise.all(
        mds.map((e) =>
          api
            .getWorkspaceFile(sandboxId, e.path.startsWith('brain/') ? e.path : `brain/${e.path}`)
            .catch(() => null),
        ),
      )
      mds.forEach((e, i) => {
        const c = contents[i]
        if (typeof c !== 'string') return
        const name = e.path.replace(/^brain\//, '').replace(/\.md$/, '')
        spokes[name] = c
      })
    } catch {
      /* no brain/ directory yet */
    }
    return { hub, spokes }
  },
  // A file the person attached in a project chat, written as-is (binary
  // safe, up to 25 MB) under the app folder.
  putWorkspaceBlob: async (sandboxId: string, path: string, file: Blob): Promise<void> => {
    const res = await fetch(`/v1/sandboxes/${sandboxId}/files?path=${encodeURIComponent(path)}`, {
      method: 'PUT',
      headers: { 'content-type': 'application/octet-stream' },
      body: file,
    })
    if (!res.ok) {
      if (res.status === 401 && onUnauthorized) onUnauthorized()
      let message = `${res.status} ${res.statusText}`
      try {
        const e = await res.json()
        if (e?.error?.message) message = e.error.message
      } catch {
        /* not JSON */
      }
      throw new Error(message)
    }
  },
  putWorkspaceFile: async (sandboxId: string, path: string, content: string): Promise<void> => {
    const res = await fetch(`/v1/sandboxes/${sandboxId}/files?path=${encodeURIComponent(path)}`, {
      method: 'PUT',
      headers: { 'content-type': 'text/plain' },
      body: content,
    })
    if (!res.ok) {
      if (res.status === 401 && onUnauthorized) onUnauthorized()
      let message = `${res.status} ${res.statusText}`
      try {
        const e = await res.json()
        if (e?.error?.message) message = e.error.message
      } catch {
        /* non-JSON */
      }
      throw new Error(message)
    }
  },
  gitStatus: (appId: string) => req<GitStatus>('GET', `/v1/apps/${appId}/git/status`),
  gitDiff: (appId: string, path?: string) =>
    req<GitDiff>('GET', `/v1/apps/${appId}/git/diff${path ? `?path=${encodeURIComponent(path)}` : ''}`),
  gitCommit: (
    appId: string,
    body: {
      message: string
      paths?: string[]
      runtime_paths?: string[]
      author_name?: string
      author_email?: string
    },
  ) => req<GitCommitResult>('POST', `/v1/apps/${appId}/git/commit`, body),
  gitPush: (appId: string, body: { branch?: string }) =>
    req<GitPushResult>('POST', `/v1/apps/${appId}/git/push`, body),
  createApp: (b: {
    name: string
    description?: string
    tags?: string[]
    runtime_preset?: string
    git?: { repo_url: string; branch?: string; credential_id?: string } // credential_id omitted → public tokenless clone
  }) => req<App>('POST', '/v1/apps', b),
  getApp: (id: string) => req<App>('GET', `/v1/apps/${id}`),
  // Partial update (rename / description / tags). Returns the updated app. The
  // server rejects an empty name.
  updateApp: (id: string, patch: { name?: string; description?: string; tags?: string[] }) =>
    req<App>('PATCH', `/v1/apps/${id}`, patch),
  // Full delete: the app AND everything it owns (sandbox container, workspace
  // image, snapshots, and all app rows). Irreversible.
  deleteApp: (id: string) => req<unknown>('DELETE', `/v1/apps/${id}`),
  // The person's sandboxd agent: made on first use; each call refreshes its tool settings.
  ensureAssistant: () => req<{ app_id: string }>('POST', '/v1/assistant'),
  createAppSandbox: (id: string, body: { template?: string; runtime_preset?: string } = {}) =>
    req<Sandbox>('POST', `/v1/apps/${id}/sandbox`, body),

  // App config & secrets. Sensitive values are write-only: the server
  // never returns them, so the UI shows metadata (value_set) only.
  listConfig: (appId: string) =>
    req<{ config: ConfigItem[] }>('GET', `/v1/apps/${appId}/config`).then((r) => r.config || []),
  createConfig: (
    appId: string,
    body: { key: string; value: string; sensitive: boolean; access_policy: AccessPolicy },
  ) => req<ConfigItem>('POST', `/v1/apps/${appId}/config`, body),
  patchConfig: (
    appId: string,
    key: string,
    body: { value?: string; sensitive?: boolean; access_policy?: AccessPolicy },
  ) => req<ConfigItem>('PATCH', `/v1/apps/${appId}/config/${encodeURIComponent(key)}`, body),
  deleteConfig: (appId: string, key: string) =>
    req<unknown>('DELETE', `/v1/apps/${appId}/config/${encodeURIComponent(key)}`),

  // Vault (Settings → Vault). Values are write-only.
  listVault: () => req<{ items: VaultItem[] }>('GET', '/v1/vault').then((r) => r.items || []),
  createVaultItem: (body: { name: string; value: string; description?: string; username?: string; url?: string }) =>
    req<VaultItem>('POST', '/v1/vault', body),
  patchVaultItem: (name: string, body: { value?: string; description?: string; username?: string; url?: string }) =>
    req<VaultItem>('PATCH', `/v1/vault/${encodeURIComponent(name)}`, body),
  deleteVaultItem: (name: string) => req<unknown>('DELETE', `/v1/vault/${encodeURIComponent(name)}`),
  setVaultAccess: (name: string, access: VaultAccess) =>
    req<VaultItem>('PUT', `/v1/vault/${encodeURIComponent(name)}/access`, access),

  getSandbox: (id: string) => req<Sandbox>('GET', `/v1/sandboxes/${id}`),
  getProcessLogs: (id: string, name: string, tail = 200) =>
    req<{ process: string; lines: string[] }>(
      'GET',
      `/v1/sandboxes/${id}/processes/${encodeURIComponent(name)}/logs?tail=${tail}`,
    ),
  startSandbox: (id: string) => req<Sandbox>('POST', `/v1/sandboxes/${id}/start`),
  stopSandbox: (id: string) => req<Sandbox>('POST', `/v1/sandboxes/${id}/stop`),
  deleteSandbox: (id: string) => req<unknown>('DELETE', `/v1/sandboxes/${id}`),

  submitTask: (
    id: string,
    prompt: string,
    agent: string = 'opencode',
    model?: string,
    cont?: boolean,
    provider?: string,
  ) =>
    req<{ id: string }>('POST', `/v1/sandboxes/${id}/tasks`, {
      prompt,
      agent,
      ...(provider ? { provider } : {}),
      ...(model && model.trim() ? { model: model.trim() } : {}),
      // Send the choice explicitly so unchecking forces a fresh session; omitting
      // it would let the server fall back to its continue-by-default behavior.
      ...(cont !== undefined ? { continue: cont } : {}),
    }),
  getTask: (id: string, taskId: string) => req<TaskResult>('GET', `/v1/sandboxes/${id}/tasks/${taskId}`),
  cancelTask: (id: string, taskId: string) =>
    req<{ status: string }>('POST', `/v1/sandboxes/${id}/tasks/${taskId}/cancel`),
  // Task history (newest first) + revert-to-checkpoint.
  listTasks: (id: string) =>
    req<{ tasks: TaskSummary[] }>('GET', `/v1/sandboxes/${id}/tasks`).then((r) => r.tasks || []),
  revertTask: (id: string, taskId: string) =>
    req<{ status: string }>('POST', `/v1/sandboxes/${id}/tasks/${taskId}/revert`),
  taskEventsURL: (id: string, taskId: string) => `/v1/sandboxes/${id}/tasks/${taskId}/events`,

  createSnapshot: (sandboxId: string, name: string) =>
    req<{ id: string }>('POST', '/v1/snapshots', { source_sandbox_id: sandboxId, name }),

  // Phase 4 — app-scoped snapshot history, restore, fork.
  listAppSnapshots: (appId: string) =>
    req<{ snapshots: Snapshot[] }>('GET', `/v1/apps/${appId}/snapshots`).then((r) => r.snapshots || []),
  restoreApp: (appId: string, snapshotId: string) =>
    req<Sandbox>('POST', `/v1/apps/${appId}/restore`, { snapshot_id: snapshotId }),
  forkApp: (appId: string, snapshotId: string, name: string) =>
    req<{ app: App }>('POST', `/v1/apps/${appId}/fork`, { snapshot_id: snapshotId, name }),

  // Phase 5 — durable activity timeline (newest-first).
  listAppEvents: (appId: string, limit = 50) =>
    req<{ events: AppEvent[]; next_before?: string }>('GET', `/v1/apps/${appId}/events?limit=${limit}`).then(
      (r) => r.events || [],
    ),
}
