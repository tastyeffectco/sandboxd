import { RefObject, useEffect, useRef, useState } from 'react'
import { api, DictationStatus } from './api'
import { Icon } from './design/Icon'
import { canDictate, createRecorder, insertAt, MicError, NothingHeard, Recorder } from './dictation'

// Whether this engine writes down speech: asked once per visit.
let available: Promise<boolean> | null = null
export function dictationAvailable(): Promise<boolean> {
  if (!canDictate()) return Promise.resolve(false)
  available ||= Promise.resolve()
    .then(() => api.getSettings())
    .then((s) => !!s?.capabilities?.dictation)
    .catch(() => {
      available = null
      return false
    })
  return available
}
// Tests start each case from a fresh visit.
export function resetDictation() {
  available = null
  ready = false
}
let ready = false

type Phase = 'idle' | 'checking' | 'setup' | 'downloading' | 'starting' | 'recording' | 'transcribing'

const NOTE_DOWNLOAD = (bytes: number) =>
  `Dictation needs a one-time ${bytes > 0 ? Math.round(bytes / 1e6) : 18} MB download. It stays on this computer.`
const progress = (s: DictationStatus | null) =>
  s?.downloaded_bytes && s.download_bytes
    ? `${Math.min(99, Math.floor((s.downloaded_bytes / s.download_bytes) * 100))}%`
    : ''
const elapsedText = (ms: number) => {
  const s = Math.floor(ms / 1000)
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

// The microphone next to a chat's attach button: speak, and the words land in
// the message box where the cursor was. Nothing is sent on its own.
export function DictateButton({
  textarea,
  value,
  onChange,
  disabled,
  size = 16,
  testId = 'dictate',
}: {
  textarea: RefObject<HTMLTextAreaElement | null>
  value: string
  onChange: (value: string) => void
  disabled?: boolean
  size?: number
  testId?: string
}) {
  const [shown, setShown] = useState(false)
  const [phase, setPhase] = useState<Phase>('idle')
  const [note, setNote] = useState('')
  const [problem, setProblem] = useState('')
  const [status, setStatus] = useState<DictationStatus | null>(null)
  const [elapsed, setElapsed] = useState(0)
  const [level, setLevel] = useState(0)
  const recorder = useRef<Recorder | null>(null)
  const alive = useRef(true)
  const latest = useRef(value)
  latest.current = value
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange
  // Where the cursor was when the box lost focus to the mic button.
  const selection = useRef<{ start: number; end: number; value: string } | null>(null)

  useEffect(() => {
    alive.current = true
    void dictationAvailable().then((ok) => alive.current && setShown(ok))
    return () => {
      alive.current = false
      recorder.current?.cancel()
      recorder.current = null
    }
  }, [])

  useEffect(() => {
    const ta = textarea.current
    if (!ta) return
    const remember = () => {
      selection.current = { start: ta.selectionStart, end: ta.selectionEnd, value: ta.value }
    }
    ta.addEventListener('blur', remember)
    return () => ta.removeEventListener('blur', remember)
  }, [textarea, shown])

  // While recording: the clock, the level, and Esc to cancel.
  useEffect(() => {
    if (phase !== 'recording') return
    const tick = setInterval(() => {
      setElapsed(recorder.current?.elapsed() || 0)
      setLevel(recorder.current?.level() || 0)
    }, 150)
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      cancel()
    }
    window.addEventListener('keydown', key)
    return () => {
      clearInterval(tick)
      window.removeEventListener('keydown', key)
    }
  }, [phase])

  const fail = (message: string) => {
    if (!alive.current) return
    setProblem(message)
    setPhase('idle')
  }

  const cancel = () => {
    recorder.current?.cancel()
    recorder.current = null
    setPhase('idle')
    setNote('')
    textarea.current?.focus()
  }

  const insert = (words: string) => {
    const ta = textarea.current
    const now = latest.current
    let start = now.length
    let end = now.length
    if (ta && document.activeElement === ta) {
      start = ta.selectionStart
      end = ta.selectionEnd
    } else if (selection.current && selection.current.value === now) {
      start = selection.current.start
      end = selection.current.end
    }
    const next = insertAt(now, words, start, end)
    onChangeRef.current(next.value)
    setTimeout(() => {
      if (!ta) return
      ta.focus()
      ta.setSelectionRange(next.caret, next.caret)
    }, 0)
  }

  const record = async () => {
    setProblem('')
    setNote('')
    setPhase('starting')
    const r = createRecorder({
      onLimit: () => {
        if (recorder.current !== r) return
        setNote('Stopped at 2 minutes, the longest one dictation can be.')
        void finish()
      },
      onSilence: () => {
        if (recorder.current === r) void finish()
      },
    })
    recorder.current = r
    try {
      await r.start()
    } catch (e) {
      recorder.current = null
      return fail(e instanceof MicError ? e.message : 'The microphone could not start. Try again.')
    }
    if (!alive.current || recorder.current !== r) return r.cancel()
    setElapsed(0)
    setLevel(0)
    setPhase('recording')
  }

  const finish = async () => {
    const r = recorder.current
    if (!r) return
    recorder.current = null
    setPhase('transcribing')
    try {
      const wav = await r.stop()
      const { text } = await api.transcribe(wav)
      if (!alive.current) return
      if (!text?.trim()) throw new NothingHeard()
      setPhase('idle')
      insert(text)
    } catch (e) {
      // The speech model went missing since: offer the download again.
      if ((e as { status?: number }).status === 409 && alive.current) {
        ready = false
        setProblem('')
        setPhase('setup')
        return
      }
      fail((e as Error).message || 'Dictation did not work this time. Try again.')
    }
  }

  // Wait for the one-time download, then start listening.
  const waitReady = async () => {
    setPhase('downloading')
    for (;;) {
      await new Promise((r) => setTimeout(r, 1500))
      if (!alive.current) return
      let s: DictationStatus
      try {
        s = await api.getDictation()
      } catch (e) {
        return fail((e as Error).message)
      }
      setStatus(s)
      if (s.status === 'ready') {
        ready = true
        return record()
      }
      if (s.status === 'failed') {
        setPhase('setup')
        setProblem(s.error || 'The download did not finish. Check the internet connection, then try again.')
        return
      }
    }
  }

  const download = async () => {
    setProblem('')
    setPhase('downloading')
    try {
      const s = await api.prepareDictation()
      setStatus(s)
      if (s?.status === 'ready') {
        ready = true
        return record()
      }
    } catch (e) {
      setPhase('setup')
      setProblem((e as Error).message)
      return
    }
    await waitReady()
  }

  const click = async () => {
    if (phase === 'recording') return void finish()
    if (phase === 'setup') {
      setPhase('idle')
      setProblem('')
      return
    }
    if (phase !== 'idle') return
    setProblem('')
    setNote('')
    if (ready) return record()
    setPhase('checking')
    let s: DictationStatus
    try {
      s = await api.getDictation()
    } catch (e) {
      return fail((e as Error).message)
    }
    if (!alive.current) return
    setStatus(s)
    if (s.status === 'ready') {
      ready = true
      return record()
    }
    if (s.status === 'downloading') return waitReady()
    setPhase('setup')
    if (s.status === 'failed') setProblem(s.error || 'The last download did not finish. Try again.')
  }

  if (!shown) return null
  const recording = phase === 'recording'
  const busy = ['checking', 'downloading', 'starting', 'transcribing'].includes(phase)
  const title = recording ? 'Done, write it down' : phase === 'transcribing' ? 'Writing it down…' : 'Dictate'
  return (
    <span className="dictate">
      <button
        type="button"
        className={`composer-attach dictate-button${recording ? ' recording' : ''}`}
        disabled={(disabled && !recording) || busy}
        onClick={() => void click()}
        aria-label={title}
        title={title}
        aria-pressed={recording}
        data-testid={testId}
      >
        <Icon name={recording ? 'check' : 'mic'} size={size} />
      </button>
      {recording && (
        <span className="dictate-pill" role="status" data-testid="dictate-recording">
          <span className="dictate-dot" aria-hidden="true" />
          <span>Listening {elapsedText(elapsed)}</span>
          <span className="dictate-level" aria-hidden="true">
            <span style={{ transform: `scaleX(${Math.min(1, level * 4)})` }} />
          </span>
          <small>Pause to finish · Esc to cancel</small>
          <button
            type="button"
            className="dictate-done"
            onClick={() => void finish()}
            title="Done, write it down"
            data-testid="dictate-done"
          >
            <Icon name="check" size={14} /> Done
          </button>
        </span>
      )}
      {phase === 'transcribing' && (
        <span className="dictate-pill" role="status" data-testid="dictate-transcribing">
          Writing it down…
        </span>
      )}
      {(phase === 'setup' || phase === 'downloading') && (
        <span className="dictate-note" role="dialog" aria-label="Dictation setup" data-testid="dictate-setup">
          <span>{NOTE_DOWNLOAD(status?.download_bytes || 0)}</span>
          {problem && <span className="dictate-problem">{problem}</span>}
          <span className="dictate-actions">
            <button type="button" className="text-button" onClick={() => cancel()} disabled={phase === 'downloading'}>
              Not now
            </button>
            <button
              type="button"
              className="dictate-download"
              onClick={() => void download()}
              disabled={phase === 'downloading'}
              data-testid="dictate-download"
            >
              {phase === 'downloading' ? `Downloading… ${progress(status)}`.trim() : 'Download'}
            </button>
          </span>
        </span>
      )}
      {phase === 'idle' && (problem || note) && (
        <span className="dictate-note" role="alert" data-testid="dictate-message">
          <span className={problem ? 'dictate-problem' : undefined}>{problem || note}</span>
          <button
            type="button"
            className="dictate-close"
            aria-label="Close"
            onClick={() => {
              setProblem('')
              setNote('')
            }}
          >
            <Icon name="close" size={12} />
          </button>
        </span>
      )}
    </span>
  )
}
