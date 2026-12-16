import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { api } from './api'
import { ConnectOpenRouter, OPENROUTER_MODELS, canConnectOpenRouter, openRouterConnection } from './ConnectOpenRouter'

afterEach(() => {
  delete window.sandboxdDesktop
  vi.restoreAllMocks()
})

describe('openRouterConnection', () => {
  it('puts the free model first for a new account with no credit', () => {
    const c = openRouterConnection('sk-or-1', true)
    expect(c.models.map((m) => m.id)).toEqual([OPENROUTER_MODELS.free.id, OPENROUTER_MODELS.strong.id])
    expect(c).toMatchObject({
      name: 'OpenRouter',
      protocol: 'openai-completions',
      base_url: 'https://openrouter.ai/api/v1',
      api_key: 'sk-or-1',
    })
  })

  it('puts the strong model first for an account with credit', () => {
    expect(openRouterConnection('k', false).models[0].id).toBe(OPENROUTER_MODELS.strong.id)
  })
})

describe('ConnectOpenRouter', () => {
  it('is only offered in the desktop app', () => {
    expect(canConnectOpenRouter()).toBe(false)
    window.sandboxdDesktop = { openRouterSignIn: vi.fn() } as unknown as typeof window.sandboxdDesktop
    expect(canConnectOpenRouter()).toBe(true)
  })

  it('signs in, saves the connection and reports it', async () => {
    window.sandboxdDesktop = {
      openRouterSignIn: vi.fn(async () => ({ key: 'sk-or-2', free: true })),
    } as unknown as typeof window.sandboxdDesktop
    const saved = { id: 'p1', name: 'OpenRouter' }
    const save = vi.spyOn(api, 'saveModelProvider').mockResolvedValue(saved as never)
    const onConnected = vi.fn()
    render(<ConnectOpenRouter onConnected={onConnected} onError={vi.fn()} />)
    fireEvent.click(screen.getByTestId('connect-openrouter'))
    await waitFor(() => expect(onConnected).toHaveBeenCalledWith(saved, true))
    expect(save).toHaveBeenCalledWith(undefined, openRouterConnection('sk-or-2', true))
  })

  it('shows the sign-in error in plain words, without Electron’s prefix', async () => {
    window.sandboxdDesktop = {
      openRouterSignIn: vi.fn(async () => {
        throw new Error("Error invoking remote method 'desktop:openrouter-sign-in': Error: Sign-in was cancelled.")
      }),
    } as unknown as typeof window.sandboxdDesktop
    const onError = vi.fn()
    render(<ConnectOpenRouter onConnected={vi.fn()} onError={onError} />)
    fireEvent.click(screen.getByTestId('connect-openrouter'))
    await waitFor(() => expect(onError).toHaveBeenCalledWith('Sign-in was cancelled.'))
    expect((screen.getByTestId('connect-openrouter') as HTMLButtonElement).disabled).toBe(false)
  })
})
