// Dictation: record from the microphone and turn it into a small WAV the
// engine writes down on this computer. 16 kHz mono 16-bit PCM keeps two
// minutes of speech under 4 MB.

export const DICTATION_RATE = 16000
export const MAX_DICTATION_MS = 2 * 60 * 1000
// Shorter than this is a click, not speech.
const MIN_SAMPLES = DICTATION_RATE / 4

// Resample to `toRate`: averages when going down (a simple low-pass), and
// interpolates in the rare case the microphone runs slower than 16 kHz.
export function downsample(samples: Float32Array, fromRate: number, toRate = DICTATION_RATE): Float32Array {
  if (!samples.length || fromRate <= 0 || toRate <= 0) return new Float32Array(0)
  if (fromRate === toRate) return samples.slice()
  const ratio = fromRate / toRate
  const length = Math.max(1, Math.round(samples.length / ratio))
  const out = new Float32Array(length)
  if (ratio > 1) {
    for (let i = 0; i < length; i++) {
      const start = Math.floor(i * ratio)
      const end = Math.min(samples.length, Math.max(start + 1, Math.floor((i + 1) * ratio)))
      let sum = 0
      for (let j = start; j < end; j++) sum += samples[j]
      out[i] = sum / (end - start)
    }
  } else {
    for (let i = 0; i < length; i++) {
      const pos = i * ratio
      const left = Math.floor(pos)
      const right = Math.min(samples.length - 1, left + 1)
      const t = pos - left
      out[i] = samples[left] * (1 - t) + samples[right] * t
    }
  }
  return out
}

// A RIFF/WAVE file: 44-byte header, then 16-bit little-endian mono PCM.
export function encodeWav(samples: Float32Array, sampleRate = DICTATION_RATE): ArrayBuffer {
  const dataSize = samples.length * 2
  const buffer = new ArrayBuffer(44 + dataSize)
  const view = new DataView(buffer)
  const ascii = (offset: number, text: string) => {
    for (let i = 0; i < text.length; i++) view.setUint8(offset + i, text.charCodeAt(i))
  }
  ascii(0, 'RIFF')
  view.setUint32(4, 36 + dataSize, true)
  ascii(8, 'WAVE')
  ascii(12, 'fmt ')
  view.setUint32(16, 16, true) // fmt chunk size
  view.setUint16(20, 1, true) // PCM
  view.setUint16(22, 1, true) // mono
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true) // byte rate
  view.setUint16(32, 2, true) // block align
  view.setUint16(34, 16, true) // bits per sample
  ascii(36, 'data')
  view.setUint32(40, dataSize, true)
  for (let i = 0; i < samples.length; i++) {
    const s = Math.max(-1, Math.min(1, samples[i]))
    view.setInt16(44 + i * 2, s < 0 ? s * 0x8000 : s * 0x7fff, true)
  }
  return buffer
}

// Loudness of one chunk, 0..1, for the live indicator.
export function rms(samples: Float32Array): number {
  if (!samples.length) return 0
  let sum = 0
  for (let i = 0; i < samples.length; i++) sum += samples[i] * samples[i]
  return Math.sqrt(sum / samples.length)
}

// Put dictated words where the cursor was: a space on each side when they
// would touch other words. Returns the new text and where the cursor goes.
export function insertAt(value: string, words: string, start = value.length, end = start) {
  const a = Math.max(0, Math.min(start, value.length))
  const b = Math.max(a, Math.min(end, value.length))
  const before = value.slice(0, a)
  const after = value.slice(b)
  const text = (before && !/\s$/.test(before) ? ' ' : '') + words.trim() + (after && !/^\s/.test(after) ? ' ' : '')
  return { value: before + text + after, caret: before.length + text.length }
}

export type MicProblem = 'blocked' | 'missing' | 'busy' | 'other'
export class MicError extends Error {
  constructor(
    public problem: MicProblem,
    message: string,
  ) {
    super(message)
  }
}

export function micError(e: unknown): MicError {
  if (e instanceof MicError) return e
  const name = (e as { name?: string })?.name || ''
  if (name === 'NotAllowedError' || name === 'SecurityError' || name === 'PermissionDeniedError')
    return new MicError('blocked', 'Allow the microphone for sandboxd in your system settings, then try again.')
  if (name === 'NotFoundError' || name === 'OverconstrainedError' || name === 'DevicesNotFoundError')
    return new MicError('missing', 'No microphone found. Plug one in or turn it on, then try again.')
  if (name === 'NotReadableError' || name === 'TrackStartError' || name === 'AbortError')
    return new MicError('busy', 'Another app is using the microphone. Close it, then try again.')
  return new MicError('other', 'The microphone could not start. Try again.')
}

export function canDictate() {
  return (
    typeof navigator !== 'undefined' &&
    !!navigator.mediaDevices?.getUserMedia &&
    typeof (globalThis as { AudioContext?: unknown }).AudioContext === 'function'
  )
}

// Whether a recording holds something louder than room noise: at least a
// quarter of a second of 30 ms frames above a speaking level. Speech models
// invent words from near-silence ("Gracias, señora presidenta." from an
// empty room on a real laptop), so quiet recordings are never sent.
export const VOICE_LEVEL = 0.02
export function hasVoice(samples: Float32Array, rate = DICTATION_RATE): boolean {
  const frame = Math.max(1, Math.round(rate * 0.03))
  const needed = Math.ceil(0.25 / 0.03)
  let loud = 0
  for (let i = 0; i + frame <= samples.length; i += frame) {
    if (rms(samples.subarray(i, i + frame)) >= VOICE_LEVEL && ++loud >= needed) return true
  }
  return false
}

// Watches the microphone chunks and says when someone has spoken and then
// been quiet for `silenceMs`: that is when a dictation finishes by itself.
export const SILENCE_MS = 2000
export function silenceDetector(rate: number, silenceMs = SILENCE_MS) {
  let spokenMs = 0
  let quietMs = 0
  return (chunk: Float32Array): boolean => {
    const ms = (chunk.length / rate) * 1000
    if (rms(chunk) >= VOICE_LEVEL) {
      spokenMs += ms
      quietMs = 0
      return false
    }
    quietMs += ms
    return spokenMs >= 250 && quietMs >= silenceMs
  }
}

export class NothingHeard extends Error {
  constructor() {
    super("I didn't catch anything. Try again a bit closer to the microphone.")
  }
}

export interface Recorder {
  start(): Promise<void>
  // The recording as a 16 kHz WAV. Throws NothingHeard when it was too short.
  stop(): Promise<Blob>
  cancel(): void
  level(): number
  elapsed(): number
}

// One recording. Uses a ScriptProcessor: an AudioWorklet module would need a
// script URL the desktop app's content policy does not allow.
export function createRecorder({
  maxMs = MAX_DICTATION_MS,
  onLimit,
  silenceMs = SILENCE_MS,
  onSilence,
}: { maxMs?: number; onLimit?: () => void; silenceMs?: number; onSilence?: () => void } = {}) {
  let stream: MediaStream | null = null
  let context: AudioContext | null = null
  let source: MediaStreamAudioSourceNode | null = null
  let processor: ScriptProcessorNode | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  let chunks: Float32Array[] = []
  let rate = 48000
  let current = 0
  let started = 0
  let stopped = false

  const release = () => {
    clearTimeout(timer)
    if (processor) processor.onaudioprocess = null
    try {
      source?.disconnect()
      processor?.disconnect()
    } catch {
      /* already disconnected */
    }
    stream?.getTracks().forEach((t) => t.stop())
    void context?.close().catch(() => {})
    stream = null
    context = null
    source = null
    processor = null
    current = 0
  }

  const recorder: Recorder = {
    async start() {
      try {
        stream = await navigator.mediaDevices.getUserMedia({
          audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
          video: false,
        })
      } catch (e) {
        throw micError(e)
      }
      if (stopped) return release()
      if (!stream.getAudioTracks().length) {
        release()
        throw micError({ name: 'NotFoundError' })
      }
      context = new AudioContext()
      rate = context.sampleRate
      source = context.createMediaStreamSource(stream)
      processor = context.createScriptProcessor(4096, 1, 1)
      const quietAfterSpeech = silenceDetector(rate, silenceMs)
      let saidDone = false
      processor.onaudioprocess = (e) => {
        const chunk = new Float32Array(e.inputBuffer.getChannelData(0))
        chunks.push(chunk)
        current = rms(chunk)
        if (!saidDone && onSilence && quietAfterSpeech(chunk)) {
          saidDone = true
          onSilence()
        }
      }
      source.connect(processor)
      processor.connect(context.destination)
      if (context.state === 'suspended') await context.resume().catch(() => {})
      started = Date.now()
      timer = setTimeout(() => onLimit?.(), maxMs)
    },
    async stop() {
      stopped = true
      const recorded = chunks
      const from = rate
      release()
      chunks = []
      let total = 0
      for (const c of recorded) total += c.length
      const all = new Float32Array(total)
      let offset = 0
      for (const c of recorded) {
        all.set(c, offset)
        offset += c.length
      }
      const samples = downsample(all, from, DICTATION_RATE)
      if (samples.length < MIN_SAMPLES || !hasVoice(samples)) throw new NothingHeard()
      return new Blob([encodeWav(samples, DICTATION_RATE)], { type: 'audio/wav' })
    },
    cancel() {
      stopped = true
      chunks = []
      release()
    },
    level: () => current,
    elapsed: () => (started ? Date.now() - started : 0),
  }
  return recorder
}
