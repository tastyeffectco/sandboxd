import { describe, expect, it } from 'vitest'
import { CATALOG, TRENDING, catalogIdOf, catalogManifest, catalogTag, installPrompt, starCount } from './catalog'

describe('free apps catalog', () => {
  it('has one entry per id, each with a start command and an install time', () => {
    const ids = CATALOG.map((a) => a.id)
    expect(new Set(ids).size).toBe(ids.length)
    for (const app of CATALOG) {
      expect(app.start.trim(), app.id).not.toBe('')
      expect(app.minutes, app.id).toBeGreaterThan(0)
    }
  })

  it('tags a project with the app it was installed from', () => {
    expect(catalogIdOf(['created-by:me', catalogTag('excalidraw')])).toBe('excalidraw')
    expect(catalogIdOf(['created-by:me'])).toBeUndefined()
    expect(catalogIdOf(undefined)).toBeUndefined()
  })

  it('reads star counts like the cards show them', () => {
    expect(starCount('113k')).toBe(113000)
    expect(starCount('1.5K')).toBe(1500)
    expect(starCount('950')).toBe(950)
  })

  it('lists trending apps most-starred first', () => {
    expect(TRENDING.every((a) => a.trending)).toBe(true)
    for (let i = 1; i < TRENDING.length; i++)
      expect(starCount(TRENDING[i - 1].stars)).toBeGreaterThanOrEqual(starCount(TRENDING[i].stars))
  })

  it('writes sandbox.yaml: port 3000, health "/" by default, a build step only when the app has one', () => {
    const base = { ...CATALOG[0], start: 'npm start', health: undefined, build: undefined }
    expect(catalogManifest(base)).toBe(
      'version: 1\nweb:\n  command: "npm start"\n  port: 3000\n  health_path: "/"\n',
    )
    const built = catalogManifest({ ...base, health: '/ok', build: 'npm run build' })
    expect(built).toContain('health_path: "/ok"')
    expect(built).toContain('build:\n  command: "npm run build"\n  timeout_seconds: 600\n')
  })

  it('asks the coding agent only to write sandbox.yaml, and ends with the first-run tip', () => {
    const app = { ...CATALOG[0], firstRun: 'Open it and draw.' }
    const prompt = installPrompt(app)
    expect(prompt).toContain(catalogManifest(app))
    expect(prompt).toContain('change nothing else')
    expect(prompt).toContain(`about ${app.minutes} min`)
    expect(prompt.endsWith('that ends with: "Open it and draw.".')).toBe(true)
    expect(installPrompt({ ...app, firstRun: undefined }).endsWith('Reply with one plain sentence.')).toBe(true)
  })
})
