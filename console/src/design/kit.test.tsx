import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { Btn, StatusPill, alpha, c, navItem, statusTone, tab } from './kit'

describe('kit', () => {
  it('tints a colour with color-mix', () => {
    expect(alpha(c.good, 8)).toBe('color-mix(in srgb, var(--good) 8%, transparent)')
  })

  it('colours a status the way people read it', () => {
    expect(statusTone('running')).toBe('good')
    expect(statusTone('error')).toBe('bad')
    expect(statusTone('creating')).toBe('warn')
    expect(statusTone('starting')).toBe('warn')
    expect(statusTone('stopped')).toBe('neutral')
    expect(statusTone(undefined)).toBe('neutral')
  })

  it('says "no sandbox" when there is no status', () => {
    render(<StatusPill />)
    expect(screen.getByText('no sandbox')).toBeTruthy()
  })

  it('marks the active tab and nav item', () => {
    expect(tab(true).color).toBe(c.fg)
    expect(tab(false).borderBottom).toContain('transparent')
    expect(navItem(true).background).toBe(c.panel2)
    expect(navItem(false).background).toBe('transparent')
  })

  it('a button is type="button" by default and does nothing while disabled', () => {
    const onClick = vi.fn()
    render(
      <Btn onClick={onClick} disabled>
        Save
      </Btn>,
    )
    const button = screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement
    expect(button.type).toBe('button')
    fireEvent.click(button)
    expect(onClick).not.toHaveBeenCalled()
  })
})
