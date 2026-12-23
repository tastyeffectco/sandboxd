import { describe, expect, it } from 'vitest'
import { downsample, encodeWav, hasVoice, insertAt, micError, rms, silenceDetector } from './dictation'

const ascii = (view: DataView, offset: number, length: number) =>
  String.fromCharCode(...Array.from({ length }, (_, i) => view.getUint8(offset + i)))

describe('downsample', () => {
  it('turns one second at 48 kHz into one second at 16 kHz', () => {
    const out = downsample(new Float32Array(48000).fill(0.25), 48000, 16000)
    expect(out.length).toBe(16000)
    expect(out.every((v) => Math.abs(v - 0.25) < 1e-6)).toBe(true)
  })

  it('averages each group of samples', () => {
    expect(Array.from(downsample(new Float32Array([0, 0.3, 0.6, 0.9, 0.3, 0.3]), 48000, 16000))).toEqual([
      expect.closeTo(0.3, 6),
      expect.closeTo(0.5, 6),
    ])
  })

  it('handles 44.1 kHz microphones', () => {
    expect(downsample(new Float32Array(44100), 44100, 16000).length).toBe(16000)
  })

  it('keeps 16 kHz as it is and interpolates slower microphones', () => {
    const same = new Float32Array([0.1, 0.2])
    expect(Array.from(downsample(same, 16000, 16000))).toEqual(Array.from(same))
    expect(downsample(new Float32Array(8000), 8000, 16000).length).toBe(16000)
    expect(downsample(new Float32Array(0), 48000, 16000).length).toBe(0)
  })
})

describe('encodeWav', () => {
  it('writes a 16 kHz mono 16-bit PCM WAV', () => {
    const samples = new Float32Array([0, 1, -1, 0.5, 2])
    const view = new DataView(encodeWav(samples, 16000))
    expect(view.byteLength).toBe(44 + samples.length * 2)
    expect(ascii(view, 0, 4)).toBe('RIFF')
    expect(view.getUint32(4, true)).toBe(36 + samples.length * 2)
    expect(ascii(view, 8, 4)).toBe('WAVE')
    expect(ascii(view, 12, 4)).toBe('fmt ')
    expect(view.getUint32(16, true)).toBe(16)
    expect(view.getUint16(20, true)).toBe(1) // PCM
    expect(view.getUint16(22, true)).toBe(1) // mono
    expect(view.getUint32(24, true)).toBe(16000)
    expect(view.getUint32(28, true)).toBe(32000)
    expect(view.getUint16(32, true)).toBe(2)
    expect(view.getUint16(34, true)).toBe(16)
    expect(ascii(view, 36, 4)).toBe('data')
    expect(view.getUint32(40, true)).toBe(samples.length * 2)
    expect([0, 1, 2, 3, 4].map((i) => view.getInt16(44 + i * 2, true))).toEqual([0, 32767, -32768, 16383, 32767])
  })
})

describe('rms', () => {
  it('measures loudness', () => {
    expect(rms(new Float32Array(0))).toBe(0)
    expect(rms(new Float32Array([0.5, -0.5]))).toBeCloseTo(0.5)
  })
})

describe('insertAt', () => {
  it('puts words at the cursor with spaces where they would touch', () => {
    expect(insertAt('Hello world', 'there', 5)).toEqual({ value: 'Hello there world', caret: 11 })
    expect(insertAt('Helloworld', 'there', 5)).toEqual({ value: 'Hello there world', caret: 12 })
    expect(insertAt('', '  make it blue ')).toEqual({ value: 'make it blue', caret: 12 })
    expect(insertAt('Build an app', 'with a login')).toEqual({ value: 'Build an app with a login', caret: 25 })
    expect(insertAt('Make it red now', 'blue', 8, 11)).toEqual({ value: 'Make it blue now', caret: 12 })
  })
})

describe('micError', () => {
  it('says what to do in plain words', () => {
    expect(micError({ name: 'NotAllowedError' }).message).toBe(
      'Allow the microphone for sandboxd in your system settings, then try again.',
    )
    expect(micError({ name: 'NotFoundError' }).problem).toBe('missing')
    expect(micError({ name: 'NotReadableError' }).problem).toBe('busy')
  })
})

describe('hasVoice', () => {
  const tone = (seconds: number, amplitude: number) => {
    const out = new Float32Array(Math.round(16000 * seconds))
    for (let i = 0; i < out.length; i++) out[i] = amplitude * Math.sin((2 * Math.PI * 220 * i) / 16000)
    return out
  }
  it('ignores silence and room noise, so nothing is invented from them', () => {
    expect(hasVoice(new Float32Array(16000 * 3))).toBe(false)
    const noise = new Float32Array(16000 * 3).map(() => (Math.random() - 0.5) * 0.01)
    expect(hasVoice(noise)).toBe(false)
  })
  it('hears a voice-level sound that lasts a quarter of a second or more', () => {
    expect(hasVoice(tone(0.5, 0.1))).toBe(true)
    expect(hasVoice(tone(0.1, 0.1))).toBe(false)
  })
})

describe('silenceDetector', () => {
  const chunk = (amp: number) => new Float32Array(1600).fill(amp) // 100 ms at 16 kHz
  it('finishes only after speech followed by two seconds of quiet', () => {
    const done = silenceDetector(16000)
    for (let i = 0; i < 30; i++) expect(done(chunk(0))).toBe(false) // never spoke
    for (let i = 0; i < 5; i++) expect(done(chunk(0.2))).toBe(false)
    for (let i = 0; i < 19; i++) expect(done(chunk(0))).toBe(false)
    expect(done(chunk(0))).toBe(true)
  })
  it('a short pause in the middle of a sentence does not finish', () => {
    const done = silenceDetector(16000)
    for (let i = 0; i < 5; i++) done(chunk(0.2))
    for (let i = 0; i < 10; i++) expect(done(chunk(0))).toBe(false)
    done(chunk(0.2))
    for (let i = 0; i < 19; i++) expect(done(chunk(0))).toBe(false)
  })
})
