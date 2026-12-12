import { describe, expect, it } from 'vitest'
import { appKind } from './appKind'

describe('appKind', () => {
  it('names each kind of app in plain words', () => {
    expect(appKind({ runtime_preset: 'expo' }).label).toBe('Mobile app')
    expect(appKind({ runtime_preset: 'react-vite' }).label).toBe('Web app')
    expect(appKind({ runtime_preset: 'nextjs' }).label).toBe('Web app')
    expect(appKind({}).label).toBe('Web app')
    expect(appKind({ runtime_preset: 'worker' }).label).toBe('Background job')
    expect(appKind({ runtime_preset: 'react-vite', tags: ['kind:desktop'] }).label).toBe('Computer app')
  })
})
