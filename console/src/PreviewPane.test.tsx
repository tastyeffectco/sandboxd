import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { PreviewPane } from './AppView'
import { webSandboxFixture } from './test/fixtures'
import type { Sandbox } from './api'

afterEach(cleanup)

// jsdom has no <dialog> modal API.
HTMLDialogElement.prototype.showModal ||= function (this: HTMLDialogElement) {
  this.setAttribute('open', '')
}
HTMLDialogElement.prototype.close ||= function (this: HTMLDialogElement) {
  this.removeAttribute('open')
}

const hosted: Sandbox = {
  ...webSandboxFixture,
  preview: { url: 'https://my-app.preview.example.com/', status: 'ready' },
}

describe('PreviewPane', () => {
  it('loads the preview again when an agent task ends', () => {
    globalThis.fetch = vi.fn(() => new Promise<Response>(() => {})) as unknown as typeof fetch
    const { rerender } = render(<PreviewPane sb={webSandboxFixture} reloadKey={0} />)
    const before = screen.getByTestId('preview')
    rerender(<PreviewPane sb={webSandboxFixture} reloadKey={0} />)
    expect(screen.getByTestId('preview')).toBe(before)
    rerender(<PreviewPane sb={webSandboxFixture} reloadKey={1} />)
    expect(screen.getByTestId('preview')).not.toBe(before)
  })

  it('a web app has no phone frame or phone button', () => {
    globalThis.fetch = vi.fn(() => new Promise<Response>(() => {})) as unknown as typeof fetch
    const { container } = render(<PreviewPane sb={hosted} preset="react-vite" />)
    expect(container.querySelector('.preview-mobile')).toBeNull()
    expect(screen.queryByTestId('open-on-phone')).toBeNull()
  })

  it('a mobile (Expo) app shows a phone frame and a QR code for Expo Go', async () => {
    globalThis.fetch = vi.fn(() => new Promise<Response>(() => {})) as unknown as typeof fetch
    const { container } = render(<PreviewPane sb={hosted} preset="expo" />)
    expect(container.querySelector('.preview-canvas.preview-mobile.preview-expo')).not.toBeNull()
    fireEvent.click(screen.getByTestId('open-on-phone'))
    expect(await screen.findByTestId('expo-qr')).toBeTruthy()
    // Step 1: get Expo Go, iPhone and Android side by side, each with its store's code.
    expect(screen.getByText('Get the free Expo Go app')).toBeTruthy()
    expect(screen.getByTestId('expo-store-ios')).toBeTruthy()
    expect(screen.getByTestId('expo-store-android')).toBeTruthy()
    expect(screen.getByText('App Store').closest('a')?.getAttribute('href')).toContain('apps.apple.com')
    expect(screen.getByText('Google Play').closest('a')?.getAttribute('href')).toContain('host.exp.exponent')
    // Step 2: how to open it, on each kind of phone.
    expect(screen.getByText(/open the Camera app/)).toBeTruthy()
    expect(screen.getByText(/tap “Scan QR code”/)).toBeTruthy()
  })

  it('on this computer only, says the phone cannot reach it and shows no QR code', async () => {
    globalThis.fetch = vi.fn(() => new Promise<Response>(() => {})) as unknown as typeof fetch
    render(<PreviewPane sb={webSandboxFixture} preset="expo" />)
    fireEvent.click(screen.getByTestId('open-on-phone'))
    expect(await screen.findByTestId('expo-unreachable')).toBeTruthy()
    expect(screen.getByText(/Your phone can't reach this computer's preview yet/)).toBeTruthy()
    expect(screen.queryByTestId('expo-qr')).toBeNull()
    // Getting Expo Go still works from here.
    expect(screen.getByTestId('expo-store-ios')).toBeTruthy()
    expect(screen.getByTestId('expo-store-android')).toBeTruthy()
  })
})
