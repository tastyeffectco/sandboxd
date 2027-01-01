import { useCallback, useEffect, useState } from 'react'
import { api, ModelProvider, ModelProviderInput } from './api'
import { Btn, Card, H, Input, Pill, c, mono } from './design/kit'
import { ConnectOpenRouter, canConnectOpenRouter, openRouterConnection } from './ConnectOpenRouter'

const emptyModel = () => ({ id: '', context_window: 32768, max_tokens: 4096 })
const emptyInput = (): ModelProviderInput => ({
  name: '', protocol: 'openai-completions', base_url: '', models: [emptyModel()],
})
const presets = [
  { ...openRouterConnection('', true), keyUrl: 'https://openrouter.ai/keys' },
  {
    name: 'Xindu',
    base_url: 'https://xindu.xyz/v1',
    keyUrl: 'https://xindu.xyz',
    models: ['gpt-6.3-astra', 'claude-opus-5-6', 'gemini-4-argon'].map((id) => ({ ...emptyModel(), id })),
  },
]
const fieldStyle = { display: 'grid', gap: 5, fontSize: 12.5, color: c.muted } as const
const selectStyle = { minWidth: 0, maxWidth: '100%', padding: '8px 10px', borderRadius: 7, border: `1px solid ${c.border2}`, background: c.bg, color: c.fg }

export function ModelProviders({ onError, toast }: { onError: (message: string) => void; toast: (message: string) => void }) {
  const [providers, setProviders] = useState<ModelProvider[]>([])
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState<string | null>(null)
  const [form, setForm] = useState<ModelProviderInput>(emptyInput)
  const [key, setKey] = useState('')
  const [clearKey, setClearKey] = useState(false)
  const [busy, setBusy] = useState('')
  const [confirmDelete, setConfirmDelete] = useState('')
  const [checks, setChecks] = useState<Record<string, { model: string; message?: string }>>({})

  const load = useCallback(async () => {
    try { setProviders(await api.listModelProviders()) }
    catch (e) { onError((e as Error).message) }
    finally { setLoading(false) }
  }, [onError])
  useEffect(() => { void load() }, [load])

  const edit = (p?: ModelProvider) => {
    setEditing(p?.id || '')
    setForm(p ? { name: p.name, protocol: p.protocol, base_url: p.base_url, models: p.models.map((m) => ({ ...m })) } : emptyInput())
    setKey(''); setClearKey(false)
  }
  const preset = form.protocol === 'openai-completions'
    ? presets.find((p) => p.base_url === form.base_url.trim().replace(/\/+$/, ''))
    : undefined
  const startFrom = (name: string) => {
    const chosen = presets.find((p) => p.name === name)
    const next = emptyInput()
    if (chosen) {
      next.name = chosen.name
      next.base_url = chosen.base_url
      next.models = chosen.models
    }
    setForm(next)
    setKey('')
  }
  const needsKey = editing === '' && !!preset
  const save = async () => {
    setBusy('save')
    try {
      const input = { ...form, ...(key ? { api_key: key } : clearKey ? { api_key: '' } : {}) }
      const saved = await api.saveModelProvider(editing || undefined, input)
      setChecks((current) => {
        const next = { ...current }
        delete next[saved.id]
        return next
      })
      setEditing(null); setKey(''); setClearKey(false)
      await load(); toast('Model connection saved')
    } catch (e) { onError((e as Error).message) }
    finally { setBusy('') }
  }
  const remove = async (id: string) => {
    setBusy(id)
    try {
      await api.deleteModelProvider(id); setConfirmDelete('')
      await load(); toast('Model connection removed')
    } catch (e) { onError((e as Error).message) }
    finally { setBusy('') }
  }
  const test = async (p: ModelProvider) => {
    const model = checks[p.id]?.model ?? p.models[0].id
    const report = (message: string) => setChecks((r) => ({ ...r, [p.id]: { model, message } }))
    setBusy(p.id)
    report('Sending a small test request…')
    try {
      await api.testModelProvider(p.id, model)
      report('Model responded successfully.')
    } catch (e) { report((e as Error).message) }
    finally { setBusy('') }
  }
  const updateModel = (index: number, patch: Partial<ModelProviderInput['models'][number]>) =>
    setForm((f) => ({ ...f, models: f.models.map((m, i) => i === index ? { ...m, ...patch } : m) }))

  return <Card style={{ padding: 16, marginBottom: 12 }} data-testid="settings-model-providers">
    <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
      <H>Model connections</H>
      {editing === null && <Btn sm style={{ marginLeft: 'auto' }} onClick={() => edit()}>Add connection</Btn>}
    </div>
    <p style={{ color: c.muted, fontSize: 12.5, lineHeight: 1.6 }}>
      The AI models your agents, <b>OpenCode</b> and <b>Pi</b> think with. Connect an OpenAI-compatible
      or Anthropic-compatible API, including Ollama, LM Studio, vLLM and LiteLLM gateways.
      API keys stay encrypted in sandboxd.
    </p>
    {canConnectOpenRouter() && editing === null && !providers.some((p) => p.base_url.startsWith('https://openrouter.ai/')) &&
      <div style={{ display: 'flex', gap: 12, alignItems: 'center', flexWrap: 'wrap', padding: 14, marginBottom: 12, background: c.panel2, borderRadius: 8 }}>
        <span style={{ flex: '1 1 260px', fontSize: 12.5 }}>
          <b>Easiest:</b> sign in to OpenRouter (free account) and every model there is ready to use, no key to copy.
        </span>
        <ConnectOpenRouter onError={onError} onConnected={(_, free) => {
          void load()
          toast(free ? 'OpenRouter connected with its free models' : 'OpenRouter connected')
        }} />
      </div>}
    {loading && <p role="status">Loading connections…</p>}
    {!loading && providers.length === 0 && editing === null &&
      <div style={{ padding: 16, background: c.panel2, borderRadius: 8, color: c.muted, fontSize: 12.5 }}>
        Add your first connection, then choose it in an app’s Agent panel.
      </div>}
    {providers.map((p) => <div key={p.id} style={{ borderTop: `1px solid ${c.border}`, padding: '14px 0' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        <b style={{ fontSize: 13 }}>{p.name}</b>
        <Pill tone="neutral">{p.protocol === 'openai-completions' ? 'OpenAI-compatible' : 'Anthropic-compatible'}</Pill>
        <span style={{ color: c.muted2, fontSize: 11.5 }}>{p.has_api_key ? 'API key saved' : 'No API key'}</span>
        <Btn sm variant="ghost" style={{ marginLeft: 'auto' }} disabled={!!busy} onClick={() => edit(p)}>Edit</Btn>
        <Btn sm variant="ghost" disabled={!!busy} onClick={() => setConfirmDelete(p.id)}>Remove</Btn>
      </div>
      <div style={{ ...mono, color: c.muted, fontSize: 11.5, margin: '7px 0', overflowWrap: 'anywhere' }}>{p.base_url}</div>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
        <select aria-label={`Test model for ${p.name}`} style={{ ...selectStyle, maxWidth: '100%' }}
          value={checks[p.id]?.model ?? p.models[0].id} disabled={busy === p.id}
          onChange={(e) => {
            const model = e.target.value
            setChecks((r) => ({ ...r, [p.id]: { model } }))
          }}>
          {p.models.map((m) => <option key={m.id} value={m.id}>{m.id}</option>)}
        </select>
        <Btn sm variant="ghost" disabled={!!busy} onClick={() => void test(p)}>Test model</Btn>
        <span style={{ color: c.muted2, fontSize: 11 }}>Sends a small request; provider charges may apply.</span>
      </div>
      {checks[p.id]?.message && <div role="status" style={{ marginTop: 8, fontSize: 12 }}>{checks[p.id]?.message}</div>}
      {confirmDelete === p.id && <div role="alert" style={{ padding: 10, marginTop: 8, background: c.panel2, borderRadius: 6, fontSize: 12 }}>
        Remove this connection? Active tasks using it will lose access.
        <div style={{ display: 'flex', gap: 8, marginTop: 8 }}>
          <Btn sm disabled={!!busy} onClick={() => void remove(p.id)}>Remove connection</Btn>
          <Btn sm variant="ghost" onClick={() => setConfirmDelete('')}>Cancel</Btn>
        </div>
      </div>}
    </div>)}
    {editing !== null && <form onSubmit={(e) => { e.preventDefault(); void save() }}
      style={{ display: 'grid', gap: 14, marginTop: 16, paddingTop: 14, borderTop: `1px solid ${c.border}` }}>
      <H size={13}>{editing ? 'Edit connection' : 'New connection'}</H>
      {editing === '' && <div style={fieldStyle}>
        <label htmlFor="connection-preset">Connection preset</label>
        <select id="connection-preset" style={selectStyle} value={preset?.name ?? ''}
          onChange={(e) => startFrom(e.target.value)}>
          <option value="">Custom connection</option>
          {presets.map((p) => <option key={p.name}>{p.name}</option>)}
        </select>
        <span style={{ fontSize: 11.5 }}>Switching presets resets the form and clears the key.</span>
      </div>}
      <label style={fieldStyle}>Connection name
        <Input required maxLength={100} value={form.name} placeholder="Local Ollama or team LiteLLM"
          onChange={(e) => setForm({ ...form, name: e.target.value })} />
      </label>
      <label style={fieldStyle}>API format
        <select style={selectStyle} value={form.protocol}
          onChange={(e) => setForm({ ...form, protocol: e.target.value as ModelProviderInput['protocol'] })}>
          <option value="openai-completions">OpenAI-compatible · Chat Completions</option>
          <option value="anthropic-messages">Anthropic-compatible · Messages</option>
        </select>
      </label>
      <label style={fieldStyle}>API base URL
        <Input required type="url" value={form.base_url} placeholder="http://ollama:11434/v1"
          onChange={(e) => {
            if (preset) setKey('')
            setForm({ ...form, base_url: e.target.value })
          }} />
        <span style={{ fontSize: 11.5 }}>Include the API prefix, usually /v1. Your sandboxd engine must be able to reach this address.
          For a model on your host, use a host address reachable from its container.</span>
      </label>
      <div style={fieldStyle}>
        <div style={{ display: 'flex', alignItems: 'baseline', flexWrap: 'wrap', gap: 8 }}>
          <label htmlFor="connection-key">API key{!preset && <span style={{ fontSize: 11.5 }}> (optional for local servers)</span>}</label>
          {preset && <a href={preset.keyUrl} target="_blank" rel="noreferrer"
            style={{ color: c.link, marginLeft: 'auto', paddingBlock: 6, marginBlock: -6, fontSize: 12 }}>Get API key ↗</a>}
        </div>
        <Input id="connection-key" type="password" autoComplete="new-password" value={key} required={needsKey}
          placeholder={editing ? 'Leave blank to keep the saved key' : needsKey ? 'Paste your API key' : 'Paste an API key, if required'}
          onChange={(e) => { setKey(e.target.value); setClearKey(false) }} />
      </div>
      {editing && <label style={{ fontSize: 12, color: c.muted }}>
        <input type="checkbox" checked={clearKey} onChange={(e) => { setClearKey(e.target.checked); setKey('') }} /> Remove the saved API key
      </label>}
      <div style={{ display: 'grid', gap: 10 }}>
        <H size={13}>Models</H>
        <div style={{ fontSize: 11.5, color: c.muted }}>Use the server’s exact model ID or gateway alias. The first model is the connection default.</div>
        {form.models.map((m, i) => <div key={i} style={{ padding: 12, background: c.panel2, borderRadius: 8 }}>
          <label style={fieldStyle}>Model ID {i + 1}
            <Input required maxLength={200} value={m.id} placeholder="qwen2.5-coder:7b or team/model-alias"
              onChange={(e) => updateModel(i, { id: e.target.value })} />
          </label>
          <details style={{ marginTop: 8, fontSize: 12, color: c.muted }}>
            <summary style={{ cursor: 'pointer' }}>Token limits · {m.context_window.toLocaleString()} context / {m.max_tokens.toLocaleString()} output</summary>
            <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', marginTop: 10 }}>
              <label style={fieldStyle}>Context window
                <Input type="number" required min={512} max={10000000} value={m.context_window}
                  onChange={(e) => updateModel(i, { context_window: Number(e.target.value) })} style={{ width: 140 }} />
              </label>
              <label style={fieldStyle}>Maximum output
                <Input type="number" required min={1} max={m.context_window - 1} value={m.max_tokens}
                  onChange={(e) => updateModel(i, { max_tokens: Number(e.target.value) })} style={{ width: 140 }} />
              </label>
            </div>
          </details>
          {form.models.length > 1 && <Btn sm type="button" variant="ghost" style={{ marginTop: 8 }}
            onClick={() => setForm({ ...form, models: form.models.filter((_, n) => n !== i) })}>Remove model</Btn>}
        </div>)}
        <Btn sm type="button" variant="ghost" disabled={form.models.length >= 100}
          onClick={() => setForm({ ...form, models: [...form.models, emptyModel()] })}>Add model</Btn>
      </div>
      {editing && <div style={{ color: c.muted, fontSize: 11.5 }}>Saving changes revokes existing task access. Start a new task to use the updated connection.</div>}
      <div style={{ display: 'flex', gap: 8 }}>
        <Btn type="submit" disabled={!!busy || (needsKey && !key.trim())}>{busy === 'save' ? 'Saving…' : 'Save connection'}</Btn>
        <Btn type="button" variant="ghost" disabled={!!busy} onClick={() => { setEditing(null); setKey('') }}>Cancel</Btn>
      </div>
    </form>}
  </Card>
}
