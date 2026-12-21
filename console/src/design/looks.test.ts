import { describe, expect, it } from 'vitest'
import { APP_COLORS, defaultColor, iconChoice, withIcon } from './ProjectIcon'
import { BOTS, agentHue, lookFor, moodFor } from './Bot'
import { logoFor } from './Avatar'

describe('project icons', () => {
  it('reads the choice saved in the tags', () => {
    expect(iconChoice(['icon:bot'])).toEqual({ kind: 'bot' })
    expect(iconChoice(['created-by:me', 'icon:#3ee6a8'])).toEqual({ kind: 'color', color: '#3ee6a8' })
    expect(iconChoice(['icon:not-a-colour'])).toEqual({ kind: 'color', color: '' })
    expect(iconChoice(undefined)).toEqual({ kind: 'color', color: '' })
  })

  it('shows a free app’s own logo when nothing was picked', () => {
    const known = 'bentopdf' // console/src/logos/bentopdf.svg
    expect(logoFor(known)).toBeTruthy()
    expect(iconChoice([], known)).toEqual({ kind: 'logo' })
    expect(iconChoice([], 'no-such-logo')).toEqual({ kind: 'color', color: '' })
    // A saved pick beats the logo.
    expect(iconChoice(['icon:bot'], known)).toEqual({ kind: 'bot' })
  })

  it('saves one icon tag and keeps the other tags', () => {
    const tags = ['created-by:me', 'icon:#ff7a59']
    expect(withIcon(tags, { kind: 'bot' })).toEqual(['created-by:me', 'icon:bot'])
    expect(withIcon(tags, { kind: 'color', color: '#5cc8ff' })).toEqual(['created-by:me', 'icon:#5cc8ff'])
    // The default (no colour, or the logo) needs no tag.
    expect(withIcon(tags, { kind: 'color', color: '' })).toEqual(['created-by:me'])
    expect(withIcon(tags, { kind: 'logo' })).toEqual(['created-by:me'])
    for (const choice of [{ kind: 'bot' } as const, { kind: 'color', color: '#a8f07a' } as const])
      expect(iconChoice(withIcon(tags, choice))).toEqual(choice)
  })

  it('gives every name a stable colour from the palette', () => {
    expect(defaultColor('Recipe Box')).toBe(defaultColor('recipe box'))
    expect(APP_COLORS).toContain(defaultColor('Habit Tracker'))
  })
})

describe('bots', () => {
  it('uses each agent’s own colours, and a stable made-up look for anything else', () => {
    expect(lookFor('Hermes')).toBe(BOTS.hermes)
    expect(lookFor('My Notes')).toEqual(lookFor('my notes'))
    expect(lookFor('My Notes').hi).toMatch(/^hsl\(/)
  })

  it('shows what an agent is doing', () => {
    expect(moodFor('running')).toBe('idle')
    expect(moodFor('running', true)).toBe('working')
    expect(moodFor('starting')).toBe('thinking')
    expect(moodFor('failed')).toBe('error')
    expect(moodFor('stopped')).toBe('sleeping')
    expect(moodFor(undefined)).toBe('sleeping')
  })

  it('turns the colour wheel for a second agent of the same kind', () => {
    const agents = [
      { id: 'b', package: 'hermes' },
      { id: 'a', package: 'hermes' },
      { id: 'c', package: 'openclaw' },
    ]
    expect(agentHue(agents, agents[1])).toBe(0) // first by id keeps its colours
    expect(agentHue(agents, agents[0])).toBe(67)
    expect(agentHue(agents, agents[2])).toBe(0) // the only OpenClaw
  })
})
