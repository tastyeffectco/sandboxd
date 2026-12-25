import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { AIPicker } from './AIPicker'
import { api } from './api'
import { FREE_AI } from './aiOptions'

afterEach(() => {
  delete window.sandboxdDesktop
})

function desktop(found: string[], imported = true) {
  const bridge = {
    agentLogin: vi.fn(async (id: string) => ({ available: found.includes(id) })),
    importAgentLogin: vi.fn(async () => ({ imported })),
  }
  window.sandboxdDesktop = bridge as unknown as typeof window.sandboxdDesktop
  return bridge
}

describe('AIPicker: sign-ins found on this computer', () => {
  it('offers to import a ChatGPT (Codex) login found on this computer, then uses it', async () => {
    const bridge = desktop(['codex'])
    const onChange = vi.fn()
    const onImported = vi.fn()
    render(<AIPicker value={FREE_AI} onChange={onChange} onImported={onImported} agents={[]} providers={[]} />)
    fireEvent.click(screen.getByTestId('ai-chip'))
    const option = await screen.findByTestId('ai-import-codex')
    expect(screen.getByText('Found on this computer')).toBeTruthy()
    expect(screen.queryByTestId('ai-import-pi')).toBeNull()
    fireEvent.click(option)
    await waitFor(() => expect(onChange).toHaveBeenCalledWith({ agent: 'codex', provider: '', model: '' }))
    expect(bridge.importAgentLogin).toHaveBeenCalledWith('codex')
    expect(onImported).toHaveBeenCalled()
  })

  it('does nothing when the person cancels the import', async () => {
    desktop(['codex'], false)
    const onChange = vi.fn()
    render(<AIPicker value={FREE_AI} onChange={onChange} agents={[]} providers={[]} />)
    fireEvent.click(screen.getByTestId('ai-chip'))
    fireEvent.click(await screen.findByTestId('ai-import-codex'))
    await new Promise((r) => setTimeout(r, 20))
    expect(onChange).not.toHaveBeenCalled()
  })

  it('does not offer an account that is already connected, or anything outside the desktop app', async () => {
    const bridge = desktop(['codex'])
    const agents = [{ id: 'codex', label: 'Codex', status: 'connected' }] as never
    render(<AIPicker value={FREE_AI} onChange={vi.fn()} agents={agents} providers={[]} />)
    fireEvent.click(screen.getByTestId('ai-chip'))
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByTestId('ai-found')).toBeNull()
    expect(bridge.agentLogin).not.toHaveBeenCalledWith('codex')
  })
})

describe('AIPicker: the coding tool and its models', () => {
  const deepseek = {
    id: 'c2',
    name: 'DeepSeek',
    protocol: 'anthropic-messages',
    base_url: 'https://api.deepseek.com/anthropic/v1',
    has_api_key: true,
    models: [{ id: 'deepseek-v4-pro', context_window: 1, max_tokens: 1 }],
  } as never

  it('keeps Claude Code and runs it on a connection model, or one of Claude’s own models', async () => {
    const models = vi.spyOn(api, 'getAgentModels').mockResolvedValue({
      models: [
        { id: 'opus', name: 'Opus' },
        { id: 'sonnet', name: 'Sonnet' },
      ],
    } as never)
    const onChange = vi.fn()
    render(
      <AIPicker
        value={{ agent: 'claude-code', provider: '', model: '' }}
        onChange={onChange}
        agents={[]}
        providers={[deepseek]}
      />,
    )
    fireEvent.click(screen.getByTestId('ai-chip'))
    expect(screen.getByTestId('ai-tool-claude-code').getAttribute('aria-checked')).toBe('true')
    fireEvent.click(await screen.findByTestId('ai-option-claude-code:account:opus'))
    expect(onChange).toHaveBeenLastCalledWith({ agent: 'claude-code', provider: '', model: 'opus' })
    expect(models).toHaveBeenCalledWith('claude-code')
    fireEvent.click(screen.getByTestId('ai-chip'))
    fireEvent.click(await screen.findByTestId('ai-option-claude-code:c2:deepseek-v4-pro'))
    expect(onChange).toHaveBeenLastCalledWith({ agent: 'claude-code', provider: 'c2', model: 'deepseek-v4-pro' })
    models.mockRestore()
  })

  it('switching the tool shows only what that tool can run', async () => {
    const models = vi.spyOn(api, 'getAgentModels').mockResolvedValue({ models: [] } as never)
    render(<AIPicker value={FREE_AI} onChange={vi.fn()} agents={[]} providers={[deepseek]} />)
    fireEvent.click(screen.getByTestId('ai-chip'))
    expect(screen.getByTestId('ai-option-free')).toBeTruthy()
    expect(screen.queryByTestId('ai-tool-codex')).toBeNull()
    fireEvent.click(screen.getByTestId('ai-tool-claude-code'))
    expect(screen.queryByTestId('ai-option-free')).toBeNull()
    expect(await screen.findByTestId('ai-option-claude-code:c2:deepseek-v4-pro')).toBeTruthy()
    models.mockRestore()
  })
})
