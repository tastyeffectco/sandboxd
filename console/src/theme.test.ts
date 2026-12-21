import { afterEach, describe, expect, it, vi } from 'vitest'
import { installTheme, onThemeChange, resolvedTheme, setThemePref, themePref, toggleTheme } from './theme'

const mq = (dark: boolean) =>
  vi.fn().mockReturnValue({ matches: dark, addEventListener: vi.fn() }) as unknown as typeof matchMedia

afterEach(() => {
  localStorage.clear()
  delete document.documentElement.dataset.theme
})

describe('appearance', () => {
  it('starts light even when the computer is dark, until the person chooses', () => {
    globalThis.matchMedia = mq(true)
    expect(themePref()).toBe('light')
    installTheme()
    expect(document.documentElement.dataset.theme).toBe('light')
  })

  it('follows the computer when asked to', () => {
    setThemePref('system')
    globalThis.matchMedia = mq(true)
    expect(resolvedTheme()).toBe('dark')
    globalThis.matchMedia = mq(false)
    expect(resolvedTheme()).toBe('light')
  })

  it('flips light and dark in one click and tells listeners', () => {
    globalThis.matchMedia = mq(false)
    setThemePref('light')
    let calls = 0
    const off = onThemeChange(() => calls++)
    toggleTheme()
    expect(themePref()).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    toggleTheme()
    expect(document.documentElement.dataset.theme).toBe('light')
    off()
    toggleTheme()
    expect(calls).toBe(2)
  })

  it('remembers Light or Dark and applies it at once', () => {
    globalThis.matchMedia = mq(true)
    setThemePref('light')
    expect(themePref()).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    setThemePref('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('tells the desktop app, so its title bar matches', () => {
    globalThis.matchMedia = mq(false)
    const setTheme = vi.fn().mockResolvedValue(undefined)
    ;(window as unknown as { sandboxdDesktop: unknown }).sandboxdDesktop = { setTheme }
    setThemePref('light')
    expect(setTheme).toHaveBeenCalledWith('light')
    delete (window as unknown as { sandboxdDesktop?: unknown }).sandboxdDesktop
  })
})
