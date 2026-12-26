// Demo mode (VITE_DEMO=1): a fully static, read-only console backed by fixtures.
// Overrides global fetch so every /v1 call returns canned data — no backend, so
// it can't be abused and scales infinitely on static hosting (sandboxd.io/demo).
// Writes are blocked with a friendly "read-only demo" message.

export const IS_DEMO = import.meta.env.VITE_DEMO === '1'

const APP_ID = '01APPTODOAAAAAAAAAAAAAAAAA'
const SB_ID = '01SBTODOAAAAAAAAAAAAAAAAAA'
const TASK_ID = '01TASKAAAAAAAAAAAAAAAAAAAA'
// Static sample app served alongside the demo (see static/demo/sample-app.html).
const PREVIEW_URL = '/demo/sample-app'

const T0 = '2026-11-22T09:00:00Z'
const app = {
  id: APP_ID, name: 'Todo App', description: 'A demo app built by an agent', tags: ['demo', 'icon:#43aa8b'],
  runtime_preset: 'react-vite', current_sandbox_id: SB_ID,
  created_at: '2026-07-09T10:00:00Z', updated_at: '2026-07-09T10:12:00Z',
}
const RECIPE_ID = '01APPRECIPEAAAAAAAAAAAAAAA'
const RECIPE_SB = '01SBRECIPEAAAAAAAAAAAAAAAA'
const recipeApp = {
  id: RECIPE_ID, name: 'Recipe Box', description: 'Recipes, a shopping list and a weekly plan', tags: ['demo', 'icon:#c8553d'],
  runtime_preset: 'react-vite', current_sandbox_id: RECIPE_SB, created_at: T0, updated_at: T0,
}
// Home: the sandboxd agent's own hidden project.
const ASSISTANT_ID = '01APPASSISTANTAAAAAAAAAAAA'
const ASSISTANT_SB = '01SBASSISTANTAAAAAAAAAAAAA'
const assistantApp = {
  id: ASSISTANT_ID, name: 'sandboxd', description: '', tags: ['sandboxd:assistant'],
  current_sandbox_id: ASSISTANT_SB, created_at: T0, updated_at: T0,
}
const apps = [recipeApp, app]
const allApps = [...apps, assistantApp]

const web = [{ name: 'web', kind: 'web', running: true, pid: 42, restarts: 0 }]
const sandbox = {
  id: SB_ID, status: 'running',
  preview: { url: PREVIEW_URL, status: 'ready' },
  processes: web,
}
const sandboxes: Record<string, unknown> = {
  [SB_ID]: sandbox,
  [RECIPE_SB]: { id: RECIPE_SB, status: 'running', preview: { url: '/demo/recipe-box.html', status: 'ready' }, processes: web },
  [ASSISTANT_SB]: { id: ASSISTANT_SB, status: 'running', processes: [] },
}

const presets = [
  { id: 'react-vite', label: 'React / Vite', description: 'React + Vite SPA with hot reload', template: 'react-standard', capabilities: ['node', 'pnpm'] },
  { id: 'nextjs', label: 'Next.js', description: 'Next.js app (App Router)', template: 'nextjs-standard', capabilities: ['node', 'pnpm'] },
  { id: 'expo', label: 'Mobile app (Expo)', description: 'Android and iPhone app with Expo; try it on your phone with Expo Go', template: 'expo-standard', capabilities: ['node', 'pnpm'] },
  { id: 'node-express', label: 'Node / Express API', description: 'Express REST API', template: 'node-express-standard', capabilities: ['node'] },
  { id: 'fastapi', label: 'Python / FastAPI', description: 'FastAPI + uvicorn', template: 'fastapi-standard', capabilities: ['python3', 'python3-venv'] },
  { id: 'worker', label: 'Worker (no public endpoint)', description: 'Background worker', template: 'worker-standard', capabilities: [] },
]

const agents = [
  { id: 'opencode', label: 'OpenCode', installed_state: 'installed', status: 'connected', method: 'oauth', supports_oauth: true, supports_api_key: true, runnable: true },
  { id: 'pi', label: 'Pi', installed_state: 'installed', status: 'needs_login', method: '', supports_oauth: false, supports_api_key: false, runnable: true },
  { id: 'claude-code', label: 'Claude Code', installed_state: 'installed', status: 'connected', method: 'api_key', supports_oauth: true, supports_api_key: true, runnable: true },
]

const modelProviders = [
  { id: 'demo-openrouter', name: 'OpenRouter', protocol: 'openai-completions', base_url: 'https://openrouter.ai/api/v1', has_api_key: true,
    models: [{ id: 'deepseek/deepseek-v4-pro', name: 'DeepSeek V4 Pro', context_window: 128000, max_tokens: 8192 }] },
  { id: 'demo-local', name: 'Local model (demo)', protocol: 'openai-completions', base_url: 'http://ollama:11434/v1', has_api_key: false,
    models: [{ id: 'qwen2.5-coder:7b', context_window: 32768, max_tokens: 4096 }] },
  { id: 'demo-litellm', name: 'LiteLLM gateway (demo)', protocol: 'anthropic-messages', base_url: 'https://models.example.com/v1', has_api_key: true,
    models: [{ id: 'team/bedrock-coder', context_window: 128000, max_tokens: 4096 }] },
]

const settings = {
  version: 'v0.3.28', git_commit: 'demo', update_available: false,
  networking: { preview_domain: 'localhost', public_http_port: '80', preview_base: 'http://*.preview.localhost', preview_host_style: 'nested', preview_tls: false, preview_entrypoint: 'web' },
  auth: { enabled: false },
  runtime: { storage_mode: 'directory', base_image: 'sandboxd-base:0.3.0' },
  lifecycle: { idle_reap_enabled: true, idle_threshold_seconds: 2100, keepalive_max_seconds: 86400 },
  egress: { mode: 'disabled' },
  agents: { providers: ['opencode', 'pi', 'claude-code'], default_models: {}, default_ai: { agent: 'opencode', provider: 'demo-openrouter', model: 'deepseek/deepseek-v4-pro' } },
  presets,
  capabilities: { snapshots: true, config_secrets: true, templates: false, forward_auth: true, vault: true, dictation: true },
  editable: ['lifecycle.idle_reap_enabled', 'lifecycle.idle_threshold_seconds', 'lifecycle.keepalive_max_seconds'],
}

const tasks = [
  { id: TASK_ID, prompt: 'Build a todo list with add & remove', agent: 'opencode', status: 'succeeded',
    build_status: 'passed', preview_ok: true, app_healthy: true, can_revert: true,
    files_changed: ['src/App.tsx', 'src/todo.css', 'index.html'],
    created_at: '2026-07-09T10:10:00Z', finished_at: '2026-07-09T10:12:00Z' },
]

const recipeTasks = [
  { id: '01TASKRECIPE2AAAAAAAAAAAAA', prompt: 'Add a "Plan the week" tab and make the shopping list tick off items', agent: 'opencode', status: 'succeeded',
    can_revert: true, created_at: T0,
    agent_message: 'Added a **Plan the week** tab. Items on the shopping list now tick off with one tap and stay ticked when you come back.' },
  { id: '01TASKRECIPE1AAAAAAAAAAAAA', prompt: 'Build me a recipe app with a shopping list, warm colours', agent: 'opencode', status: 'succeeded',
    can_revert: true, created_at: T0,
    agent_message: 'Your Recipe Box is ready: recipe cards, a shopping list, and warm terracotta colours. Try adding a recipe.' },
]
const homeTasks = [
  { id: '01TASKHOME2AAAAAAAAAAAAAAA', prompt: 'Ask Hermes to plan my meals for next week from my recipes', agent: 'opencode', status: 'succeeded',
    can_revert: false, created_at: T0,
    agent_message: "Done. I asked **Hermes**, and it planned 7 dinners from your Recipe Box, using what's already on your shopping list first.\n\nIt will send you the plan on Telegram every Sunday at 6 pm. Want me to add the missing ingredients to your shopping list?" },
  { id: '01TASKHOME1AAAAAAAAAAAAAAA', prompt: 'Build me a recipe app with a shopping list', agent: 'opencode', status: 'succeeded',
    can_revert: false, created_at: T0,
    agent_message: 'Your **Recipe Box** is ready. It has:\n\n- recipe cards with photos and cooking times\n- a shopping list you can fill from any recipe\n- a simple plan for the week\n\nOpen it to try it, or tell me what to change.' },
]
const tasksBySandbox: Record<string, unknown[]> = { [SB_ID]: tasks, [RECIPE_SB]: recipeTasks, [ASSISTANT_SB]: homeTasks }

// Agents on the crew (Hermes, OpenClaw, OpenMausBot) and the catalog to add more.
const agentInstances = [
  { id: 'demo-hermes', package: 'hermes', name: 'Hermes', connection_id: 'demo-openrouter', model: 'deepseek/deepseek-v4-pro', status: 'running', telegram: true, apps_today: 1, apps_per_day: 5, created_at: T0, chat: true },
  { id: 'demo-openclaw', package: 'openclaw', name: 'OpenClaw', connection_id: 'demo-openrouter', model: 'deepseek/deepseek-v4-pro', status: 'running', telegram: false, apps_today: 0, apps_per_day: 5, created_at: T0, chat: true },
  { id: 'demo-openmausbot', package: 'openmausbot', name: 'OpenMausBot', connection_id: 'demo-openrouter', model: 'deepseek/deepseek-v4-pro', status: 'stopped', telegram: false, apps_today: 0, apps_per_day: 5, created_at: T0, chat: true },
]
const agentCatalog = [
  { id: 'hermes', label: 'Hermes', description: 'A personal assistant that remembers you, runs scheduled jobs and reaches you on Telegram.', download: '1.2 GB', memory: '1 GB', telegram: true, chat: true },
  { id: 'openclaw', label: 'OpenClaw', description: 'An always-on agent with its own control panel, browsing and skills.', download: '900 MB', memory: '1 GB', telegram: true, chat: true, ui_label: 'Control panel' },
  { id: 'openmausbot', label: 'OpenMausBot', description: 'A small, fast helper for everyday tasks.', download: '400 MB', memory: '512 MB', telegram: true, chat: true },
]
const hermesMessages = [
  { id: 'hm1', role: 'user', content: 'Watch flight prices Paris → Marrakech for the last week of December. Tell me when it drops under €120.', steps: [], state: 'done', channel: 'web', created_at: T0 },
  { id: 'hm2', role: 'assistant', content: "On it. I'll check every morning at 8 and message you on Telegram the moment a return flight drops under **€120**.\n\nToday's cheapest is **€164** (Transavia, 23 → 30 Dec).",
    steps: [{ id: 's1', tool: 'browser', label: 'Searched 4 flight sites', status: 'done' }, { id: 's2', tool: 'cron', label: 'Scheduled a daily check at 8:00', status: 'done' }],
    state: 'done', channel: 'web', created_at: T0 },
  { id: 'hm3', role: 'assistant', content: '✈️ **Price drop!** Paris → Marrakech, 23 → 30 Dec is now **€114** on Transavia. I sent you the link on Telegram. Want me to keep watching for the return leg?',
    steps: [{ id: 's3', tool: 'browser', label: 'Morning check', status: 'done' }], state: 'done', channel: 'telegram', created_at: T0 },
  { id: 'hm4', role: 'user', content: 'Booked it! Now plan my dinners for next week from my Recipe Box, and put what I need on the shopping list.', steps: [], state: 'done', channel: 'web', created_at: T0 },
  { id: 'hm5', role: 'assistant', content: "Done: 7 dinners, starting with **Shakshuka** on Monday. I added 9 missing ingredients to the shopping list in your **Recipe Box** app, and I'll send next week's plan every Sunday at 6 pm.",
    steps: [{ id: 's4', tool: 'apps', label: 'Updated the shopping list', status: 'done' }, { id: 's5', tool: 'cron', label: 'Scheduled Sundays at 18:00', status: 'done' }],
    state: 'done', channel: 'web', created_at: T0 },
]

const files = {
  path: '', recursive: false, entries: [
    { name: 'src', path: 'src', type: 'dir', dir: true },
    { name: 'index.html', path: 'index.html', type: 'file', dir: false, size: 412 },
    { name: 'package.json', path: 'package.json', type: 'file', dir: false, size: 336 },
    { name: 'sandbox.yaml', path: 'sandbox.yaml', type: 'file', dir: false, size: 128 },
  ],
}
const fileContents: Record<string, string> = {
  'BRAIN.md': `# Brain — Todo App\n\n## What this is\nPersonal todo list, single user, deployed as a sandboxd preview.\n\n## Current state\nAdd/remove works. Next: persistence — items reset on reload.\n\n## Stack & key choices\n- React + Vite, no backend — localStorage is enough for v1. (2026-07-09)\n- Reuses the shared [[Auth Brick]] pattern; images go through [[Image Resizer]].\n\n## Decisions\nFull log with reasoning: [[decisions]]\n\n## Gotchas & environment facts\n- Vite dev server must bind **0.0.0.0** or the preview 404s — see [[err-vite-host-binding]].\n  Verify: \`grep -n "host" sandbox.yaml\`\n\n## Dead ends\n- Tried IndexedDB wrapper (idb) — overkill for a flat list, localStorage wins.\n`,
  'brain/decisions.md': `# decisions\n\n- D2 (2026-07-12): Ship without a service worker — offline mode can wait for real demand.\n- D1 (2026-07-09): No user accounts — single-user tool, auth is pure overhead.\n  Related: the shared [[Auth Brick]] exists if this ever changes.\n`,
  'src/App.tsx': `import { useState } from 'react'\n\nexport default function App() {\n  const [items, setItems] = useState<string[]>(['Try sandboxd'])\n  const [text, setText] = useState('')\n  return (\n    <main>\n      <h1>Todo</h1>\n      <input value={text} onChange={e => setText(e.target.value)} />\n      <button onClick={() => { setItems([...items, text]); setText('') }}>Add</button>\n      <ul>{items.map((t, i) => <li key={i} onClick={() => setItems(items.filter((_, j) => j !== i))}>{t}</li>)}</ul>\n    </main>\n  )\n}\n`,
  'sandbox.yaml': `version: 1\nweb:\n  command: "[ -x node_modules/.bin/vite ] || pnpm install; pnpm exec vite --host 0.0.0.0 --port 3000"\n  port: 3000\n  health_path: "/"\n`,
  'package.json': `{\n  "name": "todo-app",\n  "private": true,\n  "scripts": { "dev": "vite", "build": "vite build" }\n}\n`,
}

const gitStatus = { available: true, branch: 'main', head_sha: 'a1b2c3d', clean: false, user_clean: false, ahead: 0, behind: 0,
  files: [{ path: 'src/App.tsx', status: 'modified', staged: false }, { path: 'src/todo.css', status: 'untracked', staged: false }],
  runtime_files: [{ path: 'sandbox.yaml', status: 'modified', staged: false }] }
const gitDiff = { available: true, truncated: false,
  diff: 'diff --git a/src/App.tsx b/src/App.tsx\n@@\n+const [items, setItems] = useState<string[]>([])\n+<button onClick={add}>Add</button>\n' }
const config = [
  { key: 'PUBLIC_TITLE', sensitive: false, value_set: true, value: 'My Todos', access_policy: 'runtime_access', created_at: '2026-07-09T10:00:00Z', updated_at: '2026-07-09T10:00:00Z' },
  { key: 'API_KEY', sensitive: true, value_set: true, access_policy: 'agent_access', created_at: '2026-07-09T10:00:00Z', updated_at: '2026-07-09T10:00:00Z' },
]
// The Vault (Settings → Vault): keys kept once, shared with chosen apps and agents.
const vaultItems = [
  { name: 'OPENAI_API_KEY', description: 'My OpenAI account, for the chat features', username: '', url: '',
    value_set: true, access: { apps: [RECIPE_ID], agents: ['demo-hermes', 'sandboxd-assistant'] }, created_at: T0, updated_at: T0 },
  { name: 'TELEGRAM_BOT_TOKEN', description: 'The Telegram bot Hermes talks through', username: '', url: 'https://t.me/BotFather',
    value_set: true, access: { apps: [], agents: ['demo-hermes'] }, created_at: T0, updated_at: T0 },
]
const events = [
  { id: 'e3', type: 'task.succeeded', severity: 'info', message: 'Task finished: Build a todo list', created_at: '2026-07-09T10:12:00Z' },
  { id: 'e2', type: 'sandbox.ready', severity: 'info', message: 'Preview ready', created_at: '2026-07-09T10:01:00Z' },
  { id: 'e1', type: 'app.created', severity: 'info', message: 'App created: Todo App', created_at: '2026-07-09T10:00:00Z' },
]
const manifest = {
  present: true, source: 'sandbox.yaml',
  manifest: fileContents['sandbox.yaml'],
  validation: { valid: true, errors: [], warnings: [], effective: { web: { command: 'pnpm exec vite --host 0.0.0.0 --port 3000', port: 3000, health_path: '/' }, workers: [] } },
  effective: { web: { command: 'pnpm exec vite --host 0.0.0.0 --port 3000', port: 3000, health_path: '/' }, workers: [] },
}

export const DEMO_DICTATION = 'Add a dark mode switch to the top right corner.'

const READ_ONLY = { error: { message: 'This is a read-only demo — install sandboxd to run it for real:  curl -fsSL https://raw.githubusercontent.com/tastyeffectco/sandboxd/main/install.sh | bash' } }

function match(p: string, re: RegExp) { return re.test(p) }

// Returns { status, body } | { status, text } for a given request.
function route(method: string, url: string): { status: number; body?: unknown; text?: string } {
  const u = url.split('?')[0]
  const q = url.includes('?') ? url.slice(url.indexOf('?') + 1) : ''
  const isWrite = method !== 'GET' && method !== 'HEAD'

  // File content (raw text).
  if (match(u, /\/v1\/sandboxes\/[^/]+\/files\/content$/)) {
    const rel = decodeURIComponent((q.match(/path=([^&]*)/)?.[1] || '')).replace(/^workspace\/app\//, '')
    const c = fileContents[rel]
    return c !== undefined ? { status: 200, text: c } : { status: 404, body: { error: { message: 'not found' } } }
  }
  // Opening Home asks the engine for the sandboxd agent's project; that is the
  // one write the demo answers, with the sample project.
  if (method === 'POST' && match(u, /\/v1\/assistant$/)) return { status: 200, body: { app_id: ASSISTANT_ID } }
  // Dictation: the demo writes down a canned sentence so the mic can be tried.
  if (method === 'POST' && match(u, /\/v1\/transcribe$/))
    return { status: 200, body: { text: DEMO_DICTATION, language: 'en' } }
  if (isWrite) return { status: 403, body: READ_ONLY }
  if (match(u, /\/v1\/dictation$/))
    return { status: 200, body: { status: 'ready', languages: ['en', 'de', 'fr', 'es', 'it', 'nl', 'pl'], download_bytes: 18000000 } }

  // Auth is disabled in the demo, but report authenticated so the gate passes.
  if (match(u, /\/v1\/auth\/status$/)) return { status: 200, body: { enabled: false, authenticated: true, password_set: true } }
  if (match(u, /\/v1\/apps$/)) return { status: 200, body: { apps } }
  if (match(u, /\/v1\/agent-instances\/demo-hermes\/messages$/)) return { status: 200, body: { messages: hermesMessages, working: false } }
  if (match(u, /\/v1\/agent-instances\/[^/]+\/messages$/)) return { status: 200, body: { messages: [], working: false } }
  if (match(u, /\/v1\/agent-instances\/[^/]+$/)) {
    const a = agentInstances.find((i) => u.endsWith('/' + i.id))
    return a ? { status: 200, body: a } : { status: 404, body: { error: { message: 'not found' } } }
  }
  if (match(u, /\/v1\/agent-instances$/)) return { status: 200, body: { agents: agentInstances } }
  if (match(u, /\/v1\/agent-catalog$/)) return { status: 200, body: { packages: agentCatalog } }
  if (match(u, /\/v1\/presets$/)) return { status: 200, body: { presets } }
  if (match(u, /\/v1\/settings$/)) return { status: 200, body: settings }
  if (match(u, /\/v1\/vault$/)) return { status: 200, body: { items: vaultItems } }
  if (match(u, /\/v1\/agents\/claude-code\/models$/))
    return { status: 200, body: { models: [{ id: 'sonnet', name: 'Sonnet (newest)' }, { id: 'fable', name: 'Fable (newest)' }, { id: 'opus', name: 'Opus (newest)' }, { id: 'haiku', name: 'Haiku (newest)' }], source: 'demo' } }
  if (match(u, /\/v1\/agents\/[^/]+\/models$/)) return { status: 502, body: { error: { code: 'demo', message: 'Account model discovery is unavailable in this read-only demo.' } } }
  if (match(u, /\/v1\/agents$/)) return { status: 200, body: { providers: agents } }
  if (match(u, /\/v1\/model-providers$/)) return { status: 200, body: { providers: modelProviders } }
  if (match(u, /\/v1\/git-credentials$/)) return { status: 200, body: { credentials: [{ id: 'gc1', name: 'github', host: 'github.com', username: 'x-access-token', token_set: true, created_at: '2026-07-09T10:00:00Z' }] } }
  if (match(u, /\/v1\/apps\/[^/]+\/runtime\/manifest$/)) return { status: 200, body: manifest }
  if (match(u, /\/v1\/apps\/[^/]+\/runtime-inspect$/)) return { status: 200, body: { existing_manifest: { present: true }, suggestions: [], default_suggestion: 'react-vite', alternatives: [] } }
  if (match(u, /\/v1\/apps\/[^/]+\/git\/status$/)) return { status: 200, body: gitStatus }
  if (match(u, /\/v1\/apps\/[^/]+\/git\/diff$/)) return { status: 200, body: gitDiff }
  if (match(u, /\/v1\/apps\/[^/]+\/config$/)) return { status: 200, body: { config } }
  if (match(u, /\/v1\/apps\/[^/]+\/events$/)) return { status: 200, body: { events } }
  if (match(u, /\/v1\/apps\/[^/]+\/snapshots$/)) return { status: 200, body: { snapshots: [{ id: 'snap1', name: 'before-deploy', created_at: '2026-07-09T10:05:00Z' }] } }
  if (match(u, /\/v1\/sandboxes\/[^/]+\/tasks\/[^/]+$/)) {
    const id = u.split('/').pop()
    const t = Object.values(tasksBySandbox).flat().find((x) => (x as { id: string }).id === id)
    return { status: 200, body: t || tasks[0] }
  }
  if (match(u, /\/v1\/sandboxes\/[^/]+\/tasks$/)) return { status: 200, body: { tasks: tasksBySandbox[u.split('/')[3]] || [] } }
  if (match(u, /\/v1\/sandboxes\/[^/]+\/files$/)) {
    const p = decodeURIComponent((q.match(/path=([^&]*)/)?.[1] || ''))
    if (p === 'brain') return { status: 200, body: { path: 'brain', recursive: false, entries: [
      { name: 'decisions.md', path: 'brain/decisions.md', type: 'file', dir: false, size: 380 },
    ] } }
    return { status: 200, body: files }
  }
  if (match(u, /\/v1\/sandboxes\/[^/]+\/processes\/[^/]+\/logs$/)) return { status: 200, body: { process: 'web', lines: ['VITE ready in 312 ms', '➜  Local:   http://localhost:3000/'] } }
  if (match(u, /\/v1\/sandboxes\/[^/]+$/)) return { status: 200, body: sandboxes[u.split('/')[3]] || sandbox }
  if (match(u, /\/v1\/apps\/[^/]+$/)) return { status: 200, body: allApps.find((a) => a.id === u.split('/')[3]) || app }
  return { status: 200, body: {} }
}

function fakeResponse(r: { status: number; body?: unknown; text?: string }): Response {
  const text = r.text !== undefined ? r.text : JSON.stringify(r.body ?? {})
  return {
    ok: r.status >= 200 && r.status < 300,
    status: r.status,
    statusText: r.status === 200 ? 'OK' : 'Error',
    headers: { get: (k: string) => (k.toLowerCase() === 'content-type' ? (r.text !== undefined ? 'text/plain' : 'application/json') : null) },
    json: async () => (r.body ?? {}),
    text: async () => text,
  } as unknown as Response
}

export function installDemo() {
  const realFetch = globalThis.fetch
  globalThis.fetch = (async (input: unknown, init?: { method?: string }) => {
    const url = typeof input === 'string' ? input : String((input as { url?: string })?.url || '')
    if (!url.startsWith('/v1/')) return realFetch(input as RequestInfo, init as RequestInit)
    const method = (init?.method || 'GET').toUpperCase()
    return fakeResponse(route(method, url))
  }) as typeof fetch
}
