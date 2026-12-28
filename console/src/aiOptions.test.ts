import { describe, expect, it } from 'vitest'
import { aiOptions, describeChoice, FREE_AI, modelName, toolOptions, tools } from './aiOptions'
import type { Agent, ModelProvider } from './api'

const agent = (id: string, status: Agent['status'], method: Agent['method'] = 'oauth') =>
  ({ id, label: id, installed_state: 'installed', status, method, supports_oauth: true, supports_api_key: true, runnable: true }) as Agent
const openrouter = {
  id: 'c1',
  name: 'OpenRouter',
  protocol: 'openai-completions',
  base_url: 'https://openrouter.ai/api/v1',
  has_api_key: true,
  models: [
    { id: 'deepseek/deepseek-v4-pro', context_window: 1, max_tokens: 1 },
    { id: 'openrouter/free', context_window: 1, max_tokens: 1 },
  ],
} as ModelProvider

describe('AI choices in plain words', () => {
  it('names models the way people read them', () => {
    expect(modelName('deepseek/deepseek-v4-pro')).toBe('DeepSeek V4 Pro')
    expect(modelName('openrouter/free')).toBe('Free models')
    expect(modelName('anthropic/claude-sonnet-4.5')).toBe('Claude Sonnet 4.5')
  })

  it('offers the free AI, each connected model, and the subscriptions', () => {
    const list = aiOptions([agent('opencode', 'needs_login'), agent('codex', 'connected')], [openrouter])
    expect(list.map((o) => `${o.label} · ${o.detail}`)).toEqual([
      'Free AI · Built in. No account needed',
      'DeepSeek V4 Pro · OpenRouter',
      'Free models · OpenRouter',
      'ChatGPT (Codex) · Your ChatGPT subscription',
      'Claude · Your Claude Pro or Max: sign in once in each project',
    ])
    expect(list[1].choice).toEqual({ agent: 'opencode', provider: 'c1', model: 'deepseek/deepseek-v4-pro' })
  })

  it('says OpenCode account instead of Free AI once one is connected', () => {
    const list = aiOptions([agent('opencode', 'connected')], [])
    expect(list[0]).toMatchObject({ label: 'OpenCode account', choice: FREE_AI })
  })

  it('describes the current choice, even one made in More options', () => {
    const list = aiOptions([], [openrouter])
    expect(describeChoice({ agent: 'opencode', provider: 'c1', model: 'deepseek/deepseek-v4-pro' }, list).label).toBe(
      'DeepSeek V4 Pro',
    )
    expect(describeChoice({ agent: 'pi', provider: 'c1', model: 'x/glm-5' }, list)).toEqual({
      label: 'GLM 5',
      detail: 'OpenRouter',
    })
  })
})

describe('the coding tool and the models it can run', () => {
  const deepseek = {
    id: 'c2',
    name: 'DeepSeek',
    protocol: 'anthropic-messages',
    base_url: 'https://api.deepseek.com/anthropic/v1',
    has_api_key: true,
    models: [{ id: 'deepseek-v4-pro', context_window: 1, max_tokens: 1 }],
  } as ModelProvider
  const ollama = {
    id: 'c3',
    name: 'Ollama',
    protocol: 'openai-completions',
    base_url: 'http://ollama:11434/v1',
    has_api_key: false,
    models: [{ id: 'qwen3-coder', context_window: 1, max_tokens: 1 }],
  } as ModelProvider

  it('offers Claude Code always, Codex once it can run, Pi once connected', () => {
    expect(tools([], []).map((t) => t.id)).toEqual(['opencode', 'claude-code'])
    expect(tools([], [ollama]).map((t) => t.id)).toEqual(['opencode', 'claude-code', 'codex'])
    expect(tools([agent('codex', 'connected'), agent('pi', 'connected')], []).map((t) => t.id)).toEqual([
      'opencode',
      'claude-code',
      'codex',
      'pi',
    ])
  })

  it('Claude Code runs its own models and any connection that speaks Claude’s language', () => {
    const list = toolOptions('claude-code', [], [openrouter, deepseek, ollama], [
      { id: 'opus', name: 'Opus' },
      { id: 'sonnet', name: 'Sonnet' },
    ])
    expect(list.map((o) => `${o.label} · ${o.detail}`)).toEqual([
      'Claude · Your Claude Pro or Max: sign in once in each project. Its usual model',
      'Opus · Your Claude Pro or Max: sign in once in each project',
      'Sonnet · Your Claude Pro or Max: sign in once in each project',
      'DeepSeek V4 Pro · OpenRouter',
      'Free models · OpenRouter',
      'DeepSeek V4 Pro · DeepSeek',
    ])
    expect(list[1].choice).toEqual({ agent: 'claude-code', provider: '', model: 'opus' })
    expect(list[5].choice).toEqual({ agent: 'claude-code', provider: 'c2', model: 'deepseek-v4-pro' })
  })

  it('Codex runs its ChatGPT models and OpenAI-compatible connections, not Anthropic ones', () => {
    const list = toolOptions('codex', [agent('codex', 'connected')], [deepseek, ollama], [{ id: 'gpt-5.5', name: 'gpt-5.5' }])
    expect(list.map((o) => o.choice)).toEqual([
      { agent: 'codex', provider: '', model: '' },
      { agent: 'codex', provider: '', model: 'gpt-5.5' },
      { agent: 'codex', provider: 'c3', model: 'qwen3-coder' },
    ])
    expect(list[1].label).toBe('GPT 5.5')
    expect(toolOptions('codex', [], [deepseek])).toEqual([])
  })

  it('keeps the tool in sight when describing a Claude Code or Codex choice', () => {
    const list = aiOptions([], [openrouter])
    expect(describeChoice({ agent: 'claude-code', provider: 'c1', model: 'moonshotai/kimi-k3' }, list)).toEqual({
      label: 'Kimi K3',
      detail: 'OpenRouter · Claude Code',
    })
    expect(describeChoice({ agent: 'claude-code', provider: '', model: 'opus' }, list)).toEqual({
      label: 'Opus',
      detail: 'Claude · Claude Code',
    })
    expect(describeChoice({ agent: 'codex', provider: '', model: 'gpt-5.5' }, list)).toEqual({
      label: 'GPT 5.5',
      detail: 'ChatGPT · Codex',
    })
  })
})
