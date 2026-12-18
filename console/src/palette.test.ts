// @ts-expect-error the console has no Node types; Vitest runs this file in Node.
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { c } from './design/kit'

// Inline styles use the palette in design/kit.tsx; a token theme.css never
// defines would quietly render as no colour at all.
// (The path is a test parameter, as in css.test.ts: Vite rewrites a literal
// new URL('./x.css', import.meta.url) into an asset URL.)
describe('palette', () => {
  it.each(['./design/theme.css'])('every colour is a token %s defines', (path) => {
    const theme: string = readFileSync(new URL(path, import.meta.url), 'utf8')
    expect(theme.length).toBeGreaterThan(100)
    for (const [name, value] of Object.entries(c)) {
      const token = /^var\((--[\w-]+)\)$/.exec(value)?.[1]
      expect(token, `c.${name}`).toBeTruthy()
      expect(theme, `c.${name} uses ${token}, which theme.css never defines`).toContain(`${token}:`)
    }
  })
})
