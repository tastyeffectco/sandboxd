import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { VaultItem } from './api'

const api = vi.hoisted(() => ({
  listVault: vi.fn(),
  createVaultItem: vi.fn(),
  patchVaultItem: vi.fn(),
  deleteVaultItem: vi.fn(),
  setVaultAccess: vi.fn(),
  listApps: vi.fn(),
  listAgentInstances: vi.fn(),
}))
vi.mock('./api', () => ({ api }))

import { VaultPanel } from './VaultPanel'
import { tidyName } from './vault'

const apps = [
  { id: 'app-1', name: 'Recipe Box', description: '', tags: [], created_at: '', updated_at: '' },
  { id: 'app-2', name: 'Todo App', description: '', tags: [], created_at: '', updated_at: '' },
  { id: 'app-home', name: 'sandboxd', description: '', tags: ['sandboxd:assistant'], created_at: '', updated_at: '' },
]
const agents = [{ id: 'ag-hermes', package: 'hermes', name: 'Hermes', model: '', status: 'running', telegram: true }]

const shared: VaultItem = {
  name: 'OPENAI_API_KEY',
  description: 'For the chat app',
  username: '',
  url: '',
  value_set: true,
  access: { apps: ['app-1'], agents: ['ag-hermes', 'sandboxd-assistant'] },
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
}
const lonely: VaultItem = { ...shared, name: 'STRIPE_KEY', description: '', access: { apps: [], agents: [] } }

const open = () => render(<VaultPanel onError={() => {}} toast={() => {}} />)

describe('VaultPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
      this.open = true
    }
    HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
      this.open = false
    }
    api.listApps.mockResolvedValue(apps)
    api.listAgentInstances.mockResolvedValue(agents)
    api.createVaultItem.mockResolvedValue({})
    api.patchVaultItem.mockResolvedValue({})
    api.deleteVaultItem.mockResolvedValue({})
    api.setVaultAccess.mockResolvedValue({})
  })

  it('lists items with who uses them, by name', async () => {
    api.listVault.mockResolvedValue([shared, lonely])
    open()
    const row = within(await screen.findByTestId('vault-item-OPENAI_API_KEY'))
    expect(row.getByText('For the chat app')).toBeTruthy()
    expect(row.getByText('Recipe Box')).toBeTruthy()
    expect(row.getByText('Hermes')).toBeTruthy()
    expect(row.getByText('sandboxd agent')).toBeTruthy()
    expect(within(screen.getByTestId('vault-item-STRIPE_KEY')).getByText('Not shared yet')).toBeTruthy()
  })

  it('adds a key: the value goes to the server and is never shown', async () => {
    api.listVault.mockResolvedValue([])
    open()
    fireEvent.click(await screen.findByText('Add your first key'))
    fireEvent.change(screen.getByPlaceholderText('OPENAI_API_KEY'), { target: { value: 'openai api key' } })
    const value = screen.getByPlaceholderText('Paste it here') as HTMLInputElement
    expect(value.type).toBe('password')
    fireEvent.change(value, { target: { value: 'sk-1' } })
    fireEvent.change(screen.getByPlaceholderText('My OpenAI account, for the chat app'), {
      target: { value: 'For the chat app' },
    })
    fireEvent.click(screen.getByText('Save'))
    await waitFor(() =>
      expect(api.createVaultItem).toHaveBeenCalledWith({
        name: 'OPENAI_API_KEY',
        value: 'sk-1',
        description: 'For the chat app',
      }),
    )
    await waitFor(() => expect(screen.queryByDisplayValue('sk-1')).toBeNull())
  })

  it('explains a bad name in plain words and sends nothing', async () => {
    api.listVault.mockResolvedValue([])
    open()
    fireEvent.click(await screen.findByText('Add your first key'))
    fireEvent.change(screen.getByPlaceholderText('OPENAI_API_KEY'), { target: { value: 'my.key!' } })
    fireEvent.change(screen.getByPlaceholderText('Paste it here'), { target: { value: 'x' } })
    fireEvent.click(screen.getByText('Save'))
    expect((await screen.findByRole('alert')).textContent).toContain('capital letters, numbers and underscores')
    expect(api.createVaultItem).not.toHaveBeenCalled()
  })

  it('keeps the saved value when editing without typing a new one', async () => {
    api.listVault.mockResolvedValue([shared])
    open()
    await screen.findByText('OPENAI_API_KEY')
    fireEvent.click(screen.getByText('Edit'))
    expect((screen.getByPlaceholderText('OPENAI_API_KEY') as HTMLInputElement).disabled).toBe(true)
    fireEvent.change(screen.getByDisplayValue('For the chat app'), { target: { value: 'Chat and summaries' } })
    fireEvent.click(screen.getByText('Save'))
    await waitFor(() =>
      expect(api.patchVaultItem).toHaveBeenCalledWith('OPENAI_API_KEY', {
        description: 'Chat and summaries',
        username: '',
        url: '',
      }),
    )
  })

  it('saves who can use it with app and agent ids, without the Home project', async () => {
    api.listVault.mockResolvedValue([lonely])
    open()
    await screen.findByText('STRIPE_KEY')
    fireEvent.click(screen.getByText('Who can use it'))
    expect(screen.getByText('Apps get STRIPE_KEY as a setting.')).toBeTruthy()
    const appBox = within(screen.getByTestId('vault-access-apps'))
    expect(appBox.queryByLabelText('sandboxd')).toBeNull()
    fireEvent.click(appBox.getByLabelText('Todo App'))
    const agentBox = within(screen.getByTestId('vault-access-agents'))
    fireEvent.click(agentBox.getByLabelText('sandboxd agent (Home)'))
    fireEvent.click(agentBox.getByLabelText('Hermes'))
    fireEvent.click(screen.getByText('Save'))
    await waitFor(() =>
      expect(api.setVaultAccess).toHaveBeenCalledWith('STRIPE_KEY', {
        apps: ['app-2'],
        agents: ['sandboxd-assistant', 'ag-hermes'],
      }),
    )
  })

  it('removes only after confirming', async () => {
    api.listVault.mockResolvedValue([shared])
    open()
    await screen.findByText('OPENAI_API_KEY')
    fireEvent.click(screen.getByText('Remove'))
    expect(screen.getByText('Apps and agents that use it will lose it.')).toBeTruthy()
    expect(api.deleteVaultItem).not.toHaveBeenCalled()
    const buttons = screen.getAllByText('Remove')
    fireEvent.click(buttons[buttons.length - 1])
    await waitFor(() => expect(api.deleteVaultItem).toHaveBeenCalledWith('OPENAI_API_KEY'))
  })

  it('says so when the engine has no Vault yet', () => {
    render(<VaultPanel enabled={false} onError={() => {}} toast={() => {}} />)
    expect(screen.getByTestId('vault-unavailable')).toBeTruthy()
    expect(api.listVault).not.toHaveBeenCalled()
  })

  it('tidies typed names into the form apps expect', () => {
    expect(tidyName('openai api key')).toBe('OPENAI_API_KEY')
    expect(tidyName('stripe-secret')).toBe('STRIPE_SECRET')
  })
})
