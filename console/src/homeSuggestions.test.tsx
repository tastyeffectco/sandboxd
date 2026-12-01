import { describe, expect, it } from 'vitest'
import { HOME_SUGGESTIONS } from './AgentChat'

describe('Home suggestions', () => {
  it('show every kind of thing sandboxd makes or runs', () => {
    const kinds = HOME_SUGGESTIONS.map((s) => s.kind)
    for (const k of ['Web app', 'Phone app', 'Computer app', 'Free app', 'Agent']) expect(kinds).toContain(k)
  })
})
