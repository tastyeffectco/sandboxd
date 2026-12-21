import { useCallback, useEffect, useState } from 'react'
import { api, VaultItem } from './api'
import { Btn, Input } from './design/kit'
import { Icon } from './design/Icon'
import { Dialog } from './design/Dialog'
import { NAME_HELP, NAME_RE, tidyName } from './vault'

// Who is asking: an app (gets the key as a setting) or an agent (may ask for it).
export type VaultPrincipal = { kind: 'app' | 'agent'; id: string; label: string }

// "Passwords & keys · N items" with a Manage button, shown where people are:
// the agent's room, Home, the app's Secrets tab. Manage ticks Vault items for
// this one app or agent and adds a new key that is allowed for it right away.
// Hidden when the engine has no Vault.
export function VaultAccess({
  principal,
  title = 'Passwords & keys',
  block = false,
  toast,
}: {
  principal: VaultPrincipal
  title?: string
  // A full-width row (app page) instead of a small pill (agent room header).
  block?: boolean
  toast?: (m: string) => void
}) {
  const [items, setItems] = useState<VaultItem[] | null>(null)
  const [unavailable, setUnavailable] = useState(false)
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState('')
  const [form, setForm] = useState({ name: '', value: '', description: '' })
  const [error, setError] = useState('')

  const listKey = principal.kind === 'app' ? 'apps' : 'agents'
  const allowed = (item: VaultItem) => (item.access?.[listKey] || []).includes(principal.id)
  const uses = principal.kind === 'app' ? 'gets it as a setting' : 'may use it'

  const load = useCallback(async () => {
    try {
      setItems(await api.listVault())
      setUnavailable(false)
    } catch {
      // No Vault on this engine (or it cannot be reached): say nothing here;
      // Settings → Vault explains.
      setUnavailable(true)
    }
  }, [])
  useEffect(() => {
    void load()
  }, [load])

  const grant = async (item: VaultItem, on: boolean) => {
    if (busy) return
    setBusy(item.name)
    setError('')
    try {
      const current = item.access?.[listKey] || []
      const next = on
        ? [...current.filter((x) => x !== principal.id), principal.id]
        : current.filter((x) => x !== principal.id)
      await api.setVaultAccess(item.name, {
        apps: item.access?.apps || [],
        agents: item.access?.agents || [],
        [listKey]: next,
      })
      await load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy('')
    }
  }

  const add = async () => {
    if (busy) return
    const name = form.name.trim()
    if (!NAME_RE.test(name)) {
      setError(NAME_HELP)
      return
    }
    if (!form.value) {
      setError('Enter the password or key to keep.')
      return
    }
    setBusy('new')
    setError('')
    try {
      const description = form.description.trim()
      await api.createVaultItem({ name, value: form.value, ...(description ? { description } : {}) })
      await api.setVaultAccess(name, {
        apps: principal.kind === 'app' ? [principal.id] : [],
        agents: principal.kind === 'agent' ? [principal.id] : [],
      })
      setForm({ name: '', value: '', description: '' })
      toast?.(`Saved. ${principal.label} ${uses}.`)
      await load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy('')
    }
  }

  if (unavailable || items === null) return null
  const count = items.filter(allowed).length
  return (
    <>
      <div className={block ? 'vault-uses block' : 'vault-uses'} data-testid="vault-access">
        <Icon name="lock" size={14} />
        <span>
          <strong>{title}</strong> · {count} {count === 1 ? 'item' : 'items'}
        </span>
        <Btn sm onClick={() => setOpen(true)}>
          Manage
        </Btn>
      </div>
      {open && (
        <Dialog title={`Passwords & keys for ${principal.label}`} close={() => !busy && setOpen(false)}>
          <p className="field-help">
            {principal.kind === 'app'
              ? `Tick a key and ${principal.label} gets it as a setting with the same name.`
              : `Tick a key and ${principal.label} may use it when it needs it.`}
          </p>
          {items.length ? (
            <div className="vault-access-list" data-testid="vault-access-list">
              {items.map((item) => (
                <label className="check-label" key={item.name}>
                  <input
                    type="checkbox"
                    checked={allowed(item)}
                    disabled={!!busy}
                    onChange={(e) => void grant(item, e.target.checked)}
                  />{' '}
                  <strong>{item.name}</strong>
                  {item.description && <small>{item.description}</small>}
                </label>
              ))}
            </div>
          ) : (
            <p className="field-help" data-testid="vault-access-empty">
              No passwords or keys yet. Add one and {principal.label}{' '}
              {principal.kind === 'app' ? 'gets it as a setting' : 'can use it'}.
            </p>
          )}
          <form
            className="settings-form"
            data-testid="vault-access-add"
            onSubmit={(e) => {
              e.preventDefault()
              void add()
            }}
          >
            <strong>Add a password or key</strong>
            <div className="form-grid">
              <label className="form-field">
                Name
                <Input
                  required
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: tidyName(e.target.value) })}
                  placeholder="OPENAI_API_KEY"
                />
              </label>
              <label className="form-field">
                Password or key
                <Input
                  required
                  type="password"
                  autoComplete="new-password"
                  value={form.value}
                  onChange={(e) => setForm({ ...form, value: e.target.value })}
                  placeholder="Paste it here"
                />
              </label>
            </div>
            <label className="form-field">
              What is it for? (optional)
              <Input
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
                placeholder="My OpenAI account"
              />
            </label>
            {error && (
              <p role="alert" className="inline-error">
                {error}
              </p>
            )}
            <div className="dialog-actions">
              <a className="text-button" href="#/settings/vault" style={{ marginRight: 'auto' }}>
                All passwords and keys
              </a>
              <Btn type="button" disabled={!!busy} onClick={() => setOpen(false)}>
                Done
              </Btn>
              <Btn type="submit" variant="primary" disabled={!!busy}>
                {busy === 'new' ? 'Saving…' : `Add and let ${principal.label} use it`}
              </Btn>
            </div>
          </form>
        </Dialog>
      )}
    </>
  )
}
