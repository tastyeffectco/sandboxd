import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, fireEvent, screen, waitFor } from '@testing-library/react'
import type { VaultItem } from './api'

const api = vi.hoisted(() => ({
  listVault: vi.fn(),
  createVaultItem: vi.fn(),
  setVaultAccess: vi.fn(),
}))
vi.mock('./api', () => ({ api }))

import { VaultAccess } from './VaultAccess'

const item = (name: string, access: VaultItem['access'], description = ''): VaultItem => ({
  name,
  description,
  username: '',
  url: '',
  value_set: true,
  access,
  created_at: '',
  updated_at: '',
})
const hermes = { kind: 'agent' as const, id: 'ag-hermes', label: 'Hermes' }
const recipes = { kind: 'app' as const, id: 'app-1', label: 'Recipe Box' }

describe('VaultAccess', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
      this.open = true
    }
    HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
      this.open = false
    }
    api.createVaultItem.mockResolvedValue({})
    api.setVaultAccess.mockResolvedValue({})
  })

  it('counts only the items this agent may use', async () => {
    api.listVault.mockResolvedValue([
      item('OPENAI_API_KEY', { apps: [], agents: ['ag-hermes'] }),
      item('STRIPE_KEY', { apps: ['app-1'], agents: [] }),
    ])
    render(<VaultAccess principal={hermes} />)
    expect((await screen.findByTestId('vault-access')).textContent).toContain('Passwords & keys · 1 item')
  })

  it('ticking a key lets the agent use it and keeps everyone else', async () => {
    api.listVault.mockResolvedValue([item('STRIPE_KEY', { apps: ['app-1'], agents: ['ag-other'] }, 'Payments')])
    render(<VaultAccess principal={hermes} />)
    fireEvent.click(await screen.findByText('Manage'))
    expect(screen.getByText('Tick a key and Hermes may use it when it needs it.')).toBeTruthy()
    const box = screen.getByLabelText(/STRIPE_KEY/) as HTMLInputElement
    expect(box.checked).toBe(false)
    api.listVault.mockResolvedValue([item('STRIPE_KEY', { apps: ['app-1'], agents: ['ag-other', 'ag-hermes'] })])
    fireEvent.click(box)
    await waitFor(() =>
      expect(api.setVaultAccess).toHaveBeenCalledWith('STRIPE_KEY', {
        apps: ['app-1'],
        agents: ['ag-other', 'ag-hermes'],
      }),
    )
    await waitFor(() => expect(screen.getByTestId('vault-access').textContent).toContain('1 item'))
  })

  it('unticking removes only this app', async () => {
    api.listVault.mockResolvedValue([item('STRIPE_KEY', { apps: ['app-1', 'app-2'], agents: ['ag-hermes'] })])
    render(<VaultAccess principal={recipes} title="From your Vault" block />)
    expect((await screen.findByTestId('vault-access')).textContent).toContain('From your Vault · 1 item')
    fireEvent.click(screen.getByText('Manage'))
    expect(screen.getByText('Tick a key and Recipe Box gets it as a setting with the same name.')).toBeTruthy()
    fireEvent.click(screen.getByLabelText(/STRIPE_KEY/))
    await waitFor(() =>
      expect(api.setVaultAccess).toHaveBeenCalledWith('STRIPE_KEY', { apps: ['app-2'], agents: ['ag-hermes'] }),
    )
  })

  it('adds a key and lets this app use it in one go', async () => {
    api.listVault.mockResolvedValue([])
    render(<VaultAccess principal={recipes} />)
    fireEvent.click(await screen.findByText('Manage'))
    expect(screen.getByTestId('vault-access-empty').textContent).toBe(
      'No passwords or keys yet. Add one and Recipe Box gets it as a setting.',
    )
    fireEvent.change(screen.getByPlaceholderText('OPENAI_API_KEY'), { target: { value: 'openai api key' } })
    fireEvent.change(screen.getByPlaceholderText('Paste it here'), { target: { value: 'sk-1' } })
    api.listVault.mockResolvedValue([item('OPENAI_API_KEY', { apps: ['app-1'], agents: [] })])
    fireEvent.click(screen.getByText('Add and let Recipe Box use it'))
    await waitFor(() => expect(api.createVaultItem).toHaveBeenCalledWith({ name: 'OPENAI_API_KEY', value: 'sk-1' }))
    await waitFor(() =>
      expect(api.setVaultAccess).toHaveBeenCalledWith('OPENAI_API_KEY', { apps: ['app-1'], agents: [] }),
    )
    await waitFor(() => expect(screen.getByTestId('vault-access').textContent).toContain('1 item'))
    expect((screen.getByPlaceholderText('Paste it here') as HTMLInputElement).value).toBe('')
  })

  it('refuses a bad name before sending anything', async () => {
    api.listVault.mockResolvedValue([])
    render(<VaultAccess principal={hermes} />)
    fireEvent.click(await screen.findByText('Manage'))
    fireEvent.change(screen.getByPlaceholderText('OPENAI_API_KEY'), { target: { value: 'bad.name' } })
    fireEvent.change(screen.getByPlaceholderText('Paste it here'), { target: { value: 'x' } })
    fireEvent.click(screen.getByText('Add and let Hermes use it'))
    expect((await screen.findByRole('alert')).textContent).toContain('capital letters')
    expect(api.createVaultItem).not.toHaveBeenCalled()
  })

  it('stays out of the way when the engine has no Vault', async () => {
    api.listVault.mockRejectedValue(new Error('404 Not Found'))
    const { container } = render(<VaultAccess principal={hermes} />)
    await waitFor(() => expect(api.listVault).toHaveBeenCalled())
    expect(container.textContent).toBe('')
  })
})
