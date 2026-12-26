import type React from 'react'
import { useEffect, useRef, useState } from 'react'
import { api, type Agent, type ModelProvider } from './api'
import type { AgentChoice } from './AgentPicker'
import { aiOptions, describeChoice, FREE_AI, toolOptions, tools, TOOL_NAMES, type AIOption } from './aiOptions'
import { Icon } from './design/Icon'

// Coding tools whose sign-in the desktop app can bring over from this
// computer (Claude can't be: Anthropic doesn't allow other apps to reuse a
// Claude login, so Claude Code signs in inside sandboxd instead).
export const IMPORTABLE: { id: string; label: string; choice: AgentChoice }[] = [
  { id: 'codex', label: 'ChatGPT (Codex)', choice: { agent: 'codex', provider: '', model: '' } },
  { id: 'opencode', label: 'OpenCode account', choice: FREE_AI },
  { id: 'pi', label: 'Pi account', choice: { agent: 'pi', provider: '', model: '' } },
]

const GROUPS: { id: AIOption['group']; title: string }[] = [
  { id: 'free', title: 'Free' },
  { id: 'connections', title: 'Your connections' },
  { id: 'subscriptions', title: 'Your subscriptions' },
]

// The AI a chat uses, in one button: "AI · Free AI ▾". Opening it shows the
// coding tool (OpenCode, Claude Code, Codex...) and every model that tool can
// run, in plain words: the tool's own account models and the person's
// connections. The engine's raw pickers stay under "More options".
export function AIPicker({
  value,
  onChange,
  agents,
  providers,
  disabled,
  onConnect,
  onImported,
  more,
}: {
  value: AgentChoice
  onChange: (choice: AgentChoice) => void
  agents: Agent[]
  providers: ModelProvider[]
  disabled?: boolean
  // Settings → AI, to connect OpenRouter, CometAPI or a subscription.
  onConnect?: () => void
  // A sign-in was imported from this computer: reload the list of AIs.
  onImported?: () => void
  // The detailed pickers, for people who want them.
  more?: React.ReactNode
}) {
  const [open, setOpen] = useState(false)
  const [showMore, setShowMore] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const options = aiOptions(agents, providers)
  const toolList = tools(agents, providers)
  const [tool, setTool] = useState(value.agent || 'opencode')
  useEffect(() => {
    if (open) setTool(value.agent || 'opencode')
  }, [open, value.agent])
  // The models the tool's own account offers (Claude's Sonnet/Fable/Opus/Haiku, the
  // ChatGPT models Codex can use...), loaded when the tool is shown.
  const [catalogs, setCatalogs] = useState<Record<string, { id: string; name: string }[]>>({})
  const accountReady = (id: string) =>
    id === 'claude-code' || agents.some((a) => a.id === id && a.status === 'connected')
  useEffect(() => {
    if (!open || tool === 'opencode' || catalogs[tool] || !accountReady(tool)) return
    let live = true
    Promise.resolve()
      .then(() => api.getAgentModels(tool))
      .then(
        (r) => live && setCatalogs((c) => ({ ...c, [tool]: r.models || [] })),
        () => live && setCatalogs((c) => ({ ...c, [tool]: [] })),
      )
    return () => {
      live = false
    }
  }, [open, tool, agents])
  const shown = toolOptions(tool, agents, providers, catalogs[tool] || [])
  // Desktop app: subscriptions already signed in on this computer, ready to import.
  const [found, setFound] = useState<typeof IMPORTABLE>([])
  const [importing, setImporting] = useState('')
  const [importError, setImportError] = useState('')
  useEffect(() => {
    const desktop = window.sandboxdDesktop
    if (!open || !desktop?.agentLogin || !desktop.importAgentLogin) return
    let live = true
    const missing = IMPORTABLE.filter((i) => !agents.some((a) => a.id === i.id && a.status === 'connected'))
    Promise.all(missing.map((i) => desktop.agentLogin!(i.id).then((r) => (r?.available ? i : null), () => null))).then(
      (list) => live && setFound(list.filter((i): i is (typeof IMPORTABLE)[number] => !!i)),
    )
    return () => {
      live = false
    }
  }, [open, agents])
  const importLogin = async (item: (typeof IMPORTABLE)[number]) => {
    setImporting(item.id)
    setImportError('')
    try {
      const result = await window.sandboxdDesktop?.importAgentLogin?.(item.id)
      if (result?.imported) {
        onChange(item.choice)
        onImported?.()
        setOpen(false)
      }
    } catch (e) {
      setImportError((e as Error).message || 'Could not import that sign-in.')
    } finally {
      setImporting('')
    }
  }
  const current = describeChoice(value, options)
  useEffect(() => {
    if (!open) return
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false)
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', esc)
    }
  }, [open])
  const same = (o: AIOption) =>
    o.choice.agent === value.agent &&
    (o.choice.provider || '') === (value.provider || '') &&
    (o.choice.model || '') === (value.model || '')
  return (
    <div className="ai-picker" ref={box}>
      <button
        type="button"
        className="ai-chip"
        aria-haspopup="listbox"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
        data-testid="ai-chip"
        title={current.detail}
      >
        <Icon name="spark" size={14} />
        <span className="ai-chip-label">
          <small>AI</small>
          <strong>{current.label}</strong>
        </span>
        <Icon name="chevron" size={12} />
      </button>
      {open && (
        <div className="ai-menu" role="listbox" aria-label="Choose the AI" data-testid="ai-menu">
          <div className="ai-tools" role="radiogroup" aria-label="Coding tool" data-testid="ai-tools">
            <p>Coding tool</p>
            <div>
              {toolList.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  role="radio"
                  aria-checked={tool === t.id}
                  className={tool === t.id ? 'ai-tool active' : 'ai-tool'}
                  onClick={() => setTool(t.id)}
                  data-testid={`ai-tool-${t.id}`}
                >
                  {t.label}
                </button>
              ))}
            </div>
          </div>
          {tool !== 'opencode' && !shown.length && (
            <p className="ai-tool-empty" data-testid="ai-tool-empty">
              {TOOL_NAMES[tool] || tool} needs its own sign-in or a connection that works with it. Connect one in
              Settings.
            </p>
          )}
          {(tool === 'opencode' ? GROUPS : [...GROUPS].reverse()).map((g) => {
            const list = shown.filter((o) => o.group === g.id)
            if (!list.length) return null
            return (
              <div className="ai-group" key={g.id}>
                <p>{g.title}</p>
                {list.map((o) => (
                  <button
                    key={o.key}
                    type="button"
                    role="option"
                    aria-selected={same(o)}
                    className={same(o) ? 'ai-option active' : 'ai-option'}
                    onClick={() => {
                      onChange(o.choice)
                      setOpen(false)
                    }}
                    data-testid={`ai-option-${o.key}`}
                  >
                    <span>
                      <strong>{o.label}</strong>
                      <small>{o.detail}</small>
                    </span>
                    {same(o) && <Icon name="check" size={14} />}
                  </button>
                ))}
              </div>
            )
          })}
          {found.length > 0 && (
            <div className="ai-group" data-testid="ai-found">
              <p>Found on this computer</p>
              {found.map((i) => (
                <button
                  key={i.id}
                  type="button"
                  className="ai-option ai-import"
                  disabled={!!importing}
                  onClick={() => void importLogin(i)}
                  data-testid={`ai-import-${i.id}`}
                >
                  <span>
                    <strong>{i.label}</strong>
                    <small>Already signed in on this computer. Use it here too</small>
                  </span>
                  <span className="ai-import-action">{importing === i.id ? 'Importing…' : 'Import'}</span>
                </button>
              ))}
              {importError && (
                <small role="alert" className="inline-error">
                  {importError}
                </small>
              )}
            </div>
          )}
          <div className="ai-menu-footer">
            {onConnect && (
              <button
                type="button"
                className="text-button"
                onClick={() => {
                  setOpen(false)
                  onConnect()
                }}
                data-testid="ai-connect"
              >
                <Icon name="plus" size={12} /> Connect another AI
              </button>
            )}
            {more && (
              <button type="button" className="text-button" onClick={() => setShowMore((m) => !m)}>
                {showMore ? 'Fewer options' : 'More options'}
              </button>
            )}
          </div>
          {showMore && more && <div className="ai-more">{more}</div>}
        </div>
      )}
    </div>
  )
}
