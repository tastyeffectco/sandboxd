import type { Agent, ModelProvider } from './api'
import { connectionsFor, type AgentChoice } from './AgentPicker'

// One AI a person can pick, in their words: "Free AI", "DeepSeek V4 Pro ·
// OpenRouter", "ChatGPT (Codex)". Each maps to the engine's choice of coding
// agent, connection and model, which stays out of sight.
export type AIOption = {
  key: string
  label: string
  detail: string
  group: 'free' | 'connections' | 'subscriptions'
  choice: AgentChoice
}

export const FREE_AI: AgentChoice = { agent: 'opencode', provider: '', model: '' }

const connected = (agents: Agent[], id: string) => agents.find((a) => a.id === id && a.status === 'connected')

// "deepseek/deepseek-v4-pro" -> "DeepSeek V4 Pro"; "openrouter/free" -> "Free models".
export function modelName(id: string) {
  const last = id.split('/').pop() || id
  if (last === 'free') return 'Free models'
  return last
    .split(/[-_:]/)
    .filter(Boolean)
    .map((w) =>
      /^v?\d/.test(w)
        ? w.toUpperCase()
        : ({ deepseek: 'DeepSeek', gpt: 'GPT', glm: 'GLM', qwen: 'Qwen', llama: 'Llama' } as Record<string, string>)[
            w.toLowerCase()
          ] || w[0].toUpperCase() + w.slice(1),
    )
    .join(' ')
}

export function aiOptions(agents: Agent[], providers: ModelProvider[]): AIOption[] {
  const out: AIOption[] = []
  if (connected(agents, 'opencode'))
    out.push({
      key: 'opencode-account',
      label: 'OpenCode account',
      detail: 'Your OpenCode subscription',
      group: 'subscriptions',
      choice: FREE_AI,
    })
  else
    out.push({
      key: 'free',
      label: 'Free AI',
      detail: 'Built in. No account needed',
      group: 'free',
      choice: FREE_AI,
    })
  for (const p of providers)
    for (const m of p.models)
      out.push({
        key: `${p.id}:${m.id}`,
        label: modelName(m.id),
        detail: p.name,
        group: 'connections',
        choice: { agent: 'opencode', provider: p.id, model: m.id },
      })
  if (connected(agents, 'codex'))
    out.push({
      key: 'codex',
      label: 'ChatGPT (Codex)',
      detail: 'Your ChatGPT subscription',
      group: 'subscriptions',
      choice: { agent: 'codex', provider: '', model: '' },
    })
  const claude = connected(agents, 'claude-code')
  out.push({
    key: 'claude',
    label: 'Claude',
    detail: claude?.method === 'api_key' ? 'Your Claude API key' : 'Your Claude Pro or Max: sign in once in each project',
    group: 'subscriptions',
    choice: { agent: 'claude-code', provider: '', model: '' },
  })
  if (connected(agents, 'pi'))
    out.push({
      key: 'pi',
      label: 'Pi account',
      detail: 'Your Pi subscription',
      group: 'subscriptions',
      choice: { agent: 'pi', provider: '', model: '' },
    })
  return out
}

// The coding tools a person can build with. Each one is the tool's own
// official program (Claude Code, Codex...) running in the project; the model it
// uses is picked separately, from the tool's own account or a connection.
export type Tool = { id: string; label: string }
export const TOOL_NAMES: Record<string, string> = {
  opencode: 'OpenCode',
  'claude-code': 'Claude Code',
  codex: 'Codex',
  pi: 'Pi',
}

export function tools(agents: Agent[], providers: ModelProvider[]): Tool[] {
  const out: Tool[] = [{ id: 'opencode', label: 'OpenCode' }, { id: 'claude-code', label: 'Claude Code' }]
  if (connected(agents, 'codex') || connectionsFor('codex', providers).length) out.push({ id: 'codex', label: 'Codex' })
  if (connected(agents, 'pi')) out.push({ id: 'pi', label: 'Pi' })
  return out
}

// Every model one tool can run: its own account's models (catalog = what the
// account offers, loaded from the engine), then the connections it can use.
export function toolOptions(
  tool: string,
  agents: Agent[],
  providers: ModelProvider[],
  catalog: { id: string; name: string }[] = [],
): AIOption[] {
  if (tool === 'opencode') return aiOptions(agents, providers).filter((o) => o.choice.agent === 'opencode')
  const out: AIOption[] = []
  const account = connected(agents, tool)
  const accountDetail =
    tool === 'claude-code'
      ? account?.method === 'api_key'
        ? 'Your Claude API key'
        : 'Your Claude Pro or Max: sign in once in each project'
      : tool === 'codex'
        ? 'Your ChatGPT subscription'
        : 'Your Pi subscription'
  if (tool === 'claude-code' || account) {
    out.push({
      key: `${tool}:account`,
      label: tool === 'claude-code' ? 'Claude' : tool === 'codex' ? 'ChatGPT (Codex)' : 'Pi account',
      detail: `${accountDetail}. Its usual model`,
      group: 'subscriptions',
      choice: { agent: tool, provider: '', model: '' },
    })
    for (const m of catalog)
      out.push({
        key: `${tool}:account:${m.id}`,
        label: m.name && m.name !== m.id ? m.name : modelName(m.id),
        detail: accountDetail,
        group: 'subscriptions',
        choice: { agent: tool, provider: '', model: m.id },
      })
  }
  for (const p of connectionsFor(tool, providers))
    for (const m of p.models)
      out.push({
        key: `${tool}:${p.id}:${m.id}`,
        label: modelName(m.id),
        detail: p.name,
        group: 'connections',
        choice: { agent: tool, provider: p.id, model: m.id },
      })
  return out
}

// The option a choice stands for; anything else (picked in More options)
// gets a plain description built from its parts.
export function describeChoice(choice: AgentChoice, options: AIOption[]): { label: string; detail: string } {
  const match = options.find(
    (o) =>
      o.choice.agent === choice.agent &&
      (o.choice.provider || '') === (choice.provider || '') &&
      (o.choice.model || '') === (choice.model || ''),
  )
  if (match) return match
  const viaConnection = options.find((o) => o.choice.provider && o.choice.provider === choice.provider)
  const tool = TOOL_NAMES[choice.agent] || choice.agent
  const base = viaConnection?.detail || (choice.agent === 'claude-code' ? 'Claude' : choice.agent === 'codex' ? 'ChatGPT' : '')
  return {
    label: choice.model ? modelName(choice.model) : base || 'Custom',
    // Claude Code and Codex keep their name in sight: the model may come from
    // anywhere, the tool doing the work is still theirs.
    detail: choice.agent === 'claude-code' || choice.agent === 'codex' ? [base, tool].filter(Boolean).join(' · ') : base || tool,
  }
}
