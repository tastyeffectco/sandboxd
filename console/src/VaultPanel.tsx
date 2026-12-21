import { useCallback, useEffect, useState } from 'react'
import { api, App, AgentInstance, VaultItem } from './api'
import { Btn, Input, Pill } from './design/kit'
import { Icon } from './design/Icon'
import { Dialog } from './design/Dialog'
import { ASSISTANT_TAG, NAME_HELP, NAME_RE, SANDBOXD_AGENT_ID, SANDBOXD_AGENT_NAME, tidyName } from './vault'

type Form = { name: string; value: string; description: string; username: string; url: string }
const emptyForm: Form = { name: '', value: '', description: '', username: '', url: '' }

export function VaultPanel({
  enabled = true,
  onError,
  toast,
}: {
  enabled?: boolean
  onError: (m: string) => void
  toast: (m: string) => void
}) {
  const [items, setItems] = useState<VaultItem[]>([])
  const [apps, setApps] = useState<App[]>([])
  const [agents, setAgents] = useState<AgentInstance[]>([])
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState<VaultItem | 'new' | null>(null)
  const [sharing, setSharing] = useState<VaultItem | null>(null)
  const [removing, setRemoving] = useState<VaultItem | null>(null)
  const [form, setForm] = useState<Form>(emptyForm)
  const [picked, setPicked] = useState<{ apps: string[]; agents: string[] }>({ apps: [], agents: [] })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    if (!enabled) {
      setLoading(false)
      return
    }
    try {
      const [vault, appList, agentList] = await Promise.all([
        api.listVault(),
        api.listApps().catch(() => [] as App[]),
        api.listAgentInstances().catch(() => [] as AgentInstance[]),
      ])
      setItems(vault)
      setApps(appList.filter((a) => !(a.tags || []).includes(ASSISTANT_TAG)))
      setAgents(agentList)
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [enabled, onError])
  useEffect(() => {
    void load()
  }, [load])

  const appName = (id: string) => apps.find((a) => a.id === id)?.name || id
  const agentName = (id: string) =>
    id === SANDBOXD_AGENT_ID ? SANDBOXD_AGENT_NAME : agents.find((a) => a.id === id)?.name || id

  const edit = (item?: VaultItem) => {
    setEditing(item || 'new')
    setForm(
      item
        ? {
            name: item.name,
            value: '',
            description: item.description || '',
            username: item.username || '',
            url: item.url || '',
          }
        : emptyForm,
    )
    setError('')
  }
  const share = (item: VaultItem) => {
    setSharing(item)
    setPicked({ apps: [...(item.access?.apps || [])], agents: [...(item.access?.agents || [])] })
    setError('')
  }
  const closeDialogs = () => {
    if (busy) return
    setEditing(null)
    setSharing(null)
    setRemoving(null)
    setForm(emptyForm)
  }

  const save = async () => {
    if (busy) return
    const name = form.name.trim()
    if (!NAME_RE.test(name)) {
      setError(NAME_HELP)
      return
    }
    if (editing === 'new' && !form.value) {
      setError('Enter the password or key to keep.')
      return
    }
    setBusy(true)
    setError('')
    try {
      const extra = {
        description: form.description.trim(),
        username: form.username.trim(),
        url: form.url.trim(),
      }
      if (editing === 'new') {
        await api.createVaultItem({
          name,
          value: form.value,
          ...(extra.description ? { description: extra.description } : {}),
          ...(extra.username ? { username: extra.username } : {}),
          ...(extra.url ? { url: extra.url } : {}),
        })
      } else {
        await api.patchVaultItem(name, { ...extra, ...(form.value ? { value: form.value } : {}) })
      }
      setEditing(null)
      setForm(emptyForm)
      toast(editing === 'new' ? 'Saved in the Vault' : 'Changes saved')
      await load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const saveAccess = async () => {
    if (!sharing || busy) return
    setBusy(true)
    setError('')
    try {
      await api.setVaultAccess(sharing.name, { apps: picked.apps, agents: picked.agents })
      setSharing(null)
      toast('Saved who can use it')
      await load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!removing || busy) return
    setBusy(true)
    try {
      await api.deleteVaultItem(removing.name)
      setRemoving(null)
      toast('Removed from the Vault')
      await load()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const toggle = (kind: 'apps' | 'agents', id: string, on: boolean) =>
    setPicked((p) => ({
      ...p,
      [kind]: on ? [...p[kind].filter((x) => x !== id), id] : p[kind].filter((x) => x !== id),
    }))

  if (!enabled)
    return (
      <p className="field-help" data-testid="vault-unavailable">
        The Vault needs a newer sandboxd. Update sandboxd, then come back here.
      </p>
    )

  return (
    <section className="workspace-settings" data-testid="vault-panel">
      <div className="info-banner">
        <Icon name="lock" />
        <div>
          <strong>Keep passwords and API keys here once.</strong>
          <p>
            Then choose which apps and agents may use each one. Apps get it as a setting with the same name; agents can
            ask for it when they need it.
          </p>
        </div>
      </div>
      {loading ? (
        <p role="status">Loading the Vault…</p>
      ) : !items.length ? (
        <div className="empty-state">
          <Icon name="lock" size={30} />
          <h3>Nothing here yet.</h3>
          <p>Add your first key.</p>
          <Btn variant="primary" onClick={() => edit()}>
            Add your first key
          </Btn>
        </div>
      ) : (
        <>
          <div className="resource-list">
            {items.map((item) => {
              const users = [
                ...(item.access?.apps || []).map((id) => ({ id: `app:${id}`, label: appName(id) })),
                ...(item.access?.agents || []).map((id) => ({ id: `agent:${id}`, label: agentName(id) })),
              ]
              return (
                <div className="resource-row" key={item.name} data-testid={`vault-item-${item.name}`}>
                  <span className="resource-icon">
                    <Icon name="lock" size={19} />
                  </span>
                  <div className="resource-main">
                    <strong>{item.name}</strong>
                    {item.description && <span>{item.description}</span>}
                    <small style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      Used by:
                      {users.length ? (
                        users.map((u) => (
                          <Pill key={u.id} tone="good">
                            {u.label}
                          </Pill>
                        ))
                      ) : (
                        <span>Not shared yet</span>
                      )}
                    </small>
                  </div>
                  <Btn sm onClick={() => edit(item)}>
                    Edit
                  </Btn>
                  <Btn sm onClick={() => share(item)}>
                    Who can use it
                  </Btn>
                  <Btn sm onClick={() => setRemoving(item)}>
                    Remove
                  </Btn>
                </div>
              )
            })}
          </div>
          <div style={{ marginTop: 14 }}>
            <Btn variant="primary" onClick={() => edit()}>
              <Icon name="plus" size={14} /> Add a password or key
            </Btn>
          </div>
        </>
      )}

      {editing && (
        <Dialog title={editing === 'new' ? 'Add to the Vault' : `Edit ${form.name}`} close={closeDialogs}>
          <form
            className="settings-form"
            onSubmit={(e) => {
              e.preventDefault()
              void save()
            }}
          >
            <label className="form-field">
              Name
              <Input
                autoFocus={editing === 'new'}
                required
                value={form.name}
                disabled={editing !== 'new'}
                onChange={(e) => setForm({ ...form, name: tidyName(e.target.value) })}
                placeholder="OPENAI_API_KEY"
                aria-describedby="vault-name-help"
              />
            </label>
            {editing === 'new' && (
              <p className="field-help" id="vault-name-help">
                Apps see it under this name. {NAME_HELP}
              </p>
            )}
            <label className="form-field">
              {editing === 'new' ? 'Password or key' : 'New password or key'}
              <Input
                type="password"
                autoComplete="new-password"
                autoFocus={editing !== 'new'}
                value={form.value}
                onChange={(e) => setForm({ ...form, value: e.target.value })}
                placeholder={editing === 'new' ? 'Paste it here' : 'Leave empty to keep the current value'}
              />
            </label>
            <p className="field-help">Kept encrypted. Once saved, it is never shown again.</p>
            <label className="form-field">
              What is it for? (optional)
              <Input
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
                placeholder="My OpenAI account, for the chat app"
              />
            </label>
            <details open={!!(form.username || form.url)}>
              <summary className="field-help" style={{ cursor: 'pointer' }}>
                More (for logins)
              </summary>
              <div className="form-grid" style={{ marginTop: 8 }}>
                <label className="form-field">
                  Username
                  <Input
                    value={form.username}
                    onChange={(e) => setForm({ ...form, username: e.target.value })}
                    placeholder="me@example.com"
                    autoComplete="off"
                  />
                </label>
                <label className="form-field">
                  Website
                  <Input
                    value={form.url}
                    onChange={(e) => setForm({ ...form, url: e.target.value })}
                    placeholder="https://example.com"
                    autoComplete="off"
                  />
                </label>
              </div>
            </details>
            {error && (
              <p role="alert" className="inline-error">
                {error}
              </p>
            )}
            <div className="dialog-actions">
              <Btn type="button" disabled={busy} onClick={closeDialogs}>
                Cancel
              </Btn>
              <Btn type="submit" variant="primary" disabled={busy}>
                {busy ? 'Saving…' : 'Save'}
              </Btn>
            </div>
          </form>
        </Dialog>
      )}

      {sharing && (
        <Dialog title={`Who can use ${sharing.name}?`} close={closeDialogs}>
          <form
            className="settings-form"
            onSubmit={(e) => {
              e.preventDefault()
              void saveAccess()
            }}
          >
            <div data-testid="vault-access-apps">
              <strong>Apps</strong>
              <p className="field-help">Apps get {sharing.name} as a setting.</p>
              {apps.length ? (
                apps.map((a) => (
                  <label className="check-label" key={a.id}>
                    <input
                      type="checkbox"
                      checked={picked.apps.includes(a.id)}
                      onChange={(e) => toggle('apps', a.id, e.target.checked)}
                    />{' '}
                    {a.name}
                  </label>
                ))
              ) : (
                <p className="field-help">You have no apps yet.</p>
              )}
            </div>
            <div data-testid="vault-access-agents" style={{ marginTop: 12 }}>
              <strong>Agents</strong>
              <p className="field-help">Agents can ask for it when they need it.</p>
              <label className="check-label">
                <input
                  type="checkbox"
                  checked={picked.agents.includes(SANDBOXD_AGENT_ID)}
                  onChange={(e) => toggle('agents', SANDBOXD_AGENT_ID, e.target.checked)}
                />{' '}
                {SANDBOXD_AGENT_NAME} (Home)
              </label>
              {agents.map((a) => (
                <label className="check-label" key={a.id}>
                  <input
                    type="checkbox"
                    checked={picked.agents.includes(a.id)}
                    onChange={(e) => toggle('agents', a.id, e.target.checked)}
                  />{' '}
                  {a.name}
                </label>
              ))}
            </div>
            {error && (
              <p role="alert" className="inline-error">
                {error}
              </p>
            )}
            <div className="dialog-actions">
              <Btn type="button" disabled={busy} onClick={closeDialogs}>
                Cancel
              </Btn>
              <Btn type="submit" variant="primary" disabled={busy}>
                {busy ? 'Saving…' : 'Save'}
              </Btn>
            </div>
          </form>
        </Dialog>
      )}

      {removing && (
        <Dialog title={`Remove ${removing.name}?`} close={closeDialogs}>
          <p>Apps and agents that use it will lose it.</p>
          <div className="dialog-actions">
            <Btn disabled={busy} onClick={closeDialogs}>
              Cancel
            </Btn>
            <Btn variant="danger" disabled={busy} onClick={() => void remove()}>
              Remove
            </Btn>
          </div>
        </Dialog>
      )}
    </section>
  )
}
