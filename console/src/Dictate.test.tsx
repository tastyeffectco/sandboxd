import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useRef, useState } from 'react'
import { DictateButton, resetDictation } from './Dictate'
import { AgentChat } from './AgentChat'
import { AgentRoom } from './AgentRoom'
import { api, AgentInstance } from './api'

vi.mock('./api', () => ({
  api: {
    getSettings: vi.fn(),
    getDictation: vi.fn(),
    prepareDictation: vi.fn(),
    transcribe: vi.fn(),
    // What the chats load on their own.
    getAgents: vi.fn().mockResolvedValue([]),
    listModelProviders: vi.fn().mockResolvedValue([]),
    listTasks: vi.fn().mockResolvedValue([]),
    listApps: vi.fn().mockResolvedValue([]),
    listAgentMessages: vi.fn().mockResolvedValue({ messages: [], working: false }),
    taskEventsURL: () => '/events',
  },
}))

// A microphone and an audio graph that play one second of sound on demand.
const processors: { onaudioprocess: ((e: unknown) => void) | null }[] = []
const tracks: { stop: ReturnType<typeof vi.fn> }[] = []
class FakeAudioContext {
  sampleRate = 48000
  state = 'running'
  destination = {}
  createMediaStreamSource() {
    return { connect() {}, disconnect() {} }
  }
  createScriptProcessor() {
    const p = { onaudioprocess: null, connect() {}, disconnect() {} }
    processors.push(p)
    return p
  }
  resume() {
    return Promise.resolve()
  }
  close() {
    return Promise.resolve()
  }
}
const getUserMedia = vi.fn()
const speak = () =>
  act(() => {
    processors[processors.length - 1].onaudioprocess!({
      inputBuffer: { getChannelData: () => new Float32Array(48000).fill(0.2) },
    })
  })

beforeEach(() => {
  resetDictation()
  processors.length = 0
  tracks.length = 0
  vi.stubGlobal('AudioContext', FakeAudioContext)
  getUserMedia.mockReset().mockImplementation(async () => {
    const track = { stop: vi.fn() }
    tracks.push(track)
    return { getTracks: () => [track], getAudioTracks: () => [track] }
  })
  Object.defineProperty(navigator, 'mediaDevices', { value: { getUserMedia }, configurable: true })
  vi.mocked(api.getSettings).mockResolvedValue({ capabilities: { dictation: true } } as never)
  vi.mocked(api.getDictation).mockResolvedValue({ status: 'ready', languages: ['en'], download_bytes: 18_000_000 })
  vi.mocked(api.transcribe).mockReset().mockResolvedValue({ text: 'there', language: 'en' })
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'mediaDevices')
})

function Composer({ initial = '' }: { initial?: string }) {
  const [text, setText] = useState(initial)
  const box = useRef<HTMLTextAreaElement>(null)
  return (
    <form>
      <DictateButton textarea={box} value={text} onChange={setText} />
      <textarea ref={box} value={text} onChange={(e) => setText(e.target.value)} data-testid="box" />
    </form>
  )
}

describe('dictation button', () => {
  it('writes the words where the cursor was and sends nothing', async () => {
    render(<Composer initial="Hello world" />)
    const box = screen.getByTestId('box') as HTMLTextAreaElement
    box.focus()
    box.setSelectionRange(5, 5)
    box.blur() // clicking the mic takes the focus
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    expect(getUserMedia).toHaveBeenCalledWith(expect.objectContaining({ video: false }))
    expect(screen.getAllByTitle('Stop and write it in the box').length).toBe(2) // the mic button and the bar's stop
    speak()
    fireEvent.click(screen.getByTestId('dictate'))
    await waitFor(() => expect(box.value).toBe('Hello there world'))
    const wav = vi.mocked(api.transcribe).mock.calls[0][0]
    expect(wav.type).toBe('audio/wav')
    expect(wav.size).toBe(44 + 16000 * 2)
    expect(tracks[0].stop).toHaveBeenCalled() // the microphone is released
    await waitFor(() => expect(document.activeElement).toBe(box))
    expect(box.selectionStart).toBe(11)
  })

  it('sends at once with the arrow in the voice bar', async () => {
    const submit = vi.fn((e: Event) => e.preventDefault())
    render(<Composer />)
    document.querySelector('form')!.addEventListener('submit', submit)
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    speak()
    fireEvent.click(screen.getByTestId('dictate-send'))
    await waitFor(() => expect((screen.getByTestId('box') as HTMLTextAreaElement).value).toBe('there'))
    await waitFor(() => expect(submit).toHaveBeenCalled())
  })

  it('finishes with the stop button in the voice bar', async () => {
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    speak()
    fireEvent.click(screen.getByTestId('dictate-done'))
    await waitFor(() => expect((screen.getByTestId('box') as HTMLTextAreaElement).value).toBe('there'))
  })

  it('writes the words by itself after two seconds of quiet following speech', async () => {
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    const quiet = () =>
      act(() => {
        processors[processors.length - 1].onaudioprocess!({
          inputBuffer: { getChannelData: () => new Float32Array(48000) },
        })
      })
    quiet() // quiet before speaking never finishes
    quiet()
    quiet()
    expect(api.transcribe).not.toHaveBeenCalled()
    speak()
    quiet()
    expect(api.transcribe).not.toHaveBeenCalled()
    quiet()
    await waitFor(() => expect((screen.getByTestId('box') as HTMLTextAreaElement).value).toBe('there'))
    expect(api.transcribe).toHaveBeenCalledTimes(1)
  })

  it('cancels with Esc', async () => {
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    // The Esc listener is attached by an effect right after the bar shows;
    // on a slow machine the first key press can come before it.
    await waitFor(() => {
      fireEvent.keyDown(window, { key: 'Escape' })
      expect(screen.queryByTestId('dictate-recording')).toBeNull()
    })
    expect(api.transcribe).not.toHaveBeenCalled()
    expect(tracks[0].stop).toHaveBeenCalled()
  })

  it('offers the one-time download first, then listens', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(api.getDictation)
      .mockResolvedValueOnce({ status: 'not_downloaded', languages: [], download_bytes: 18_000_000 })
      .mockResolvedValueOnce({ status: 'downloading', languages: [], download_bytes: 18_000_000 })
      .mockResolvedValue({ status: 'ready', languages: ['en'], download_bytes: 18_000_000 })
    vi.mocked(api.prepareDictation).mockResolvedValue({
      status: 'downloading',
      languages: [],
      download_bytes: 18_000_000,
    })
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    expect((await screen.findByTestId('dictate-setup')).textContent).toContain(
      'Dictation needs a one-time 18 MB download. It stays on this computer.',
    )
    expect(getUserMedia).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('dictate-download'))
    await waitFor(() => expect(api.prepareDictation).toHaveBeenCalled())
    expect(screen.getByTestId('dictate-download').textContent).toBe('Downloading…')
    await act(() => vi.advanceTimersByTimeAsync(3200))
    await screen.findByTestId('dictate-recording')
    expect(screen.queryByTestId('dictate-setup')).toBeNull()
  })

  it('says how to allow a blocked microphone', async () => {
    getUserMedia.mockRejectedValue(Object.assign(new Error('denied'), { name: 'NotAllowedError' }))
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    expect((await screen.findByTestId('dictate-message')).textContent).toBe(
      'Allow the microphone for sandboxd in your system settings, then try again.',
    )
  })

  it('says when no microphone is plugged in', async () => {
    getUserMedia.mockRejectedValue(Object.assign(new Error('none'), { name: 'NotFoundError' }))
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    expect((await screen.findByTestId('dictate-message')).textContent).toMatch(/No microphone found/)
  })

  it('says when it heard nothing, and keeps the text as it was', async () => {
    vi.mocked(api.transcribe).mockResolvedValue({ text: '  ', language: 'en' })
    render(<Composer initial="Keep me" />)
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    speak()
    fireEvent.click(screen.getByTestId('dictate'))
    expect((await screen.findByTestId('dictate-message')).textContent).toBe(
      "I didn't catch anything. Try again a bit closer to the microphone.",
    )
    expect((screen.getByTestId('box') as HTMLTextAreaElement).value).toBe('Keep me')
  })

  it("shows the engine's own message when writing it down fails", async () => {
    vi.mocked(api.transcribe).mockRejectedValue(new Error('This recording is too long.'))
    render(<Composer />)
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    speak()
    fireEvent.click(screen.getByTestId('dictate'))
    expect((await screen.findByTestId('dictate-message')).textContent).toBe('This recording is too long.')
  })

  it('is hidden when the engine has no dictation', async () => {
    vi.mocked(api.getSettings).mockResolvedValue({ capabilities: {} } as never)
    render(<Composer />)
    await waitFor(() => expect(api.getSettings).toHaveBeenCalled())
    await act(() => Promise.resolve())
    expect(screen.queryByTestId('dictate')).toBeNull()
  })

  it('is hidden without microphone support', async () => {
    Reflect.deleteProperty(navigator, 'mediaDevices')
    vi.mocked(api.getSettings).mockClear()
    render(<Composer />)
    await act(() => Promise.resolve())
    expect(screen.queryByTestId('dictate')).toBeNull()
    expect(api.getSettings).not.toHaveBeenCalled()
  })
})

describe('dictation in every chat', () => {
  it('is in Home and app chats, next to attach', async () => {
    globalThis.EventSource = class {
      addEventListener() {}
      close() {}
      onerror = null
    } as unknown as typeof EventSource
    const noop = () => {}
    render(
      <AgentChat
        assistant
        sb={{ id: 'sb', status: 'running' }}
        onError={noop}
        toast={noop}
        refresh={noop}
        goSettings={noop}
      />,
    )
    fireEvent.change(screen.getByTestId('task-prompt'), { target: { value: 'Build me a site' } })
    fireEvent.click(await screen.findByTestId('dictate'))
    await screen.findByTestId('dictate-recording')
    speak()
    vi.mocked(api.transcribe).mockResolvedValue({ text: 'with a contact form', language: 'en' })
    fireEvent.click(screen.getByTestId('dictate'))
    await waitFor(() =>
      expect((screen.getByTestId('task-prompt') as HTMLTextAreaElement).value).toBe(
        'Build me a site with a contact form',
      ),
    )
  })

  it("is in an agent's room", async () => {
    const agent = {
      id: 'h1',
      package: 'hermes',
      name: 'Hermes',
      connection_id: 'c1',
      model: 'm',
      status: 'running',
      telegram: false,
      apps_today: 0,
      apps_per_day: 10,
      created_at: '',
    } as AgentInstance
    render(
      <AgentRoom agent={agent} onChanged={() => {}} onRemoved={() => {}} onError={() => {}} reloadApps={() => {}} />,
    )
    expect(await screen.findByTestId('dictate')).toBeTruthy()
  })
})
