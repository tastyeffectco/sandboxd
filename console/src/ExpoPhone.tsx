import { useMemo, useState } from 'react'
import { encode } from 'uqr'
import { Dialog } from './design/Dialog'
import { Btn } from './design/kit'
import { expoGoLink } from './expoGo'

// Where to get Expo Go, the free app that runs a mobile app while it's being made.
export const EXPO_GO_STORES = [
  { id: 'ios', phone: 'iPhone', store: 'App Store', url: 'https://apps.apple.com/app/expo-go/id982107779' },
  {
    id: 'android',
    phone: 'Android',
    store: 'Google Play',
    url: 'https://play.google.com/store/apps/details?id=host.exp.exponent',
  },
] as const

// A QR code drawn as one SVG path (dark modules on a light card, in both themes,
// so every phone camera reads it).
export function QRCode({
  value,
  size = 220,
  label = 'QR code to open the app in Expo Go',
  testId = 'expo-qr',
}: {
  value: string
  size?: number
  label?: string
  testId?: string
}) {
  const { d, n } = useMemo(() => {
    const qr = encode(value, { ecc: 'M', border: 2 })
    let path = ''
    qr.data.forEach((row, y) =>
      row.forEach((on, x) => {
        if (on) path += `M${x} ${y}h1v1h-1z`
      }),
    )
    return { d: path, n: qr.size }
  }, [value])
  return (
    <svg
      className="expo-qr"
      data-testid={testId}
      role="img"
      aria-label={label}
      width={size}
      height={size}
      viewBox={`0 0 ${n} ${n}`}
      shapeRendering="crispEdges"
    >
      <rect width={n} height={n} fill="#fff" />
      <path d={d} fill="#000" />
    </svg>
  )
}

function PhoneLogo({ id }: { id: 'ios' | 'android' }) {
  return id === 'ios' ? (
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
      <path
        fill="currentColor"
        d="M16.4 12.6c0-2.4 2-3.6 2.1-3.7-1.1-1.7-2.9-1.9-3.5-1.9-1.5-.2-2.9.9-3.7.9-.8 0-1.9-.9-3.2-.8-1.6 0-3.2 1-4 2.4-1.7 3-.4 7.4 1.2 9.8.8 1.2 1.800 2.5 3 2.4 1.2 0 1.7-.8 3.1-.8 1.5 0 1.9.8 3.2.8 1.3 0 2.2-1.2 3-2.4.9-1.4 1.3-2.7 1.3-2.8 0 0-2.5-1-2.5-3.9zM14 5.5c.7-.8 1.1-1.9 1-3-1 0-2.1.7-2.8 1.5-.6.7-1.2 1.8-1 2.9 1.1.1 2.1-.6 2.8-1.4z"
      />
    </svg>
  ) : (
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
      <path
        fill="currentColor"
        d="M17.6 9.5 19.3 6.6a.4.4 0 0 0-.7-.4l-1.7 3a10.6 10.6 0 0 0-9.8 0l-1.7-3a.4.4 0 1 0-.7.4l1.7 2.9A9.9 9.9 0 0 0 1.5 17h21a9.9 9.9 0 0 0-4.900-7.5zM7 14.3a1 1 0 1 1 0-2 1 1 0 0 1 0 2zm10 0a1 1 0 1 1 0-2 1 1 0 0 1 0 2z"
      />
    </svg>
  )
}

// "Try it on your phone": two plain steps, iPhone and Android side by side.
export function OpenOnPhone({ previewURL, close }: { previewURL: string; close: () => void }) {
  const link = expoGoLink(previewURL)
  const [copied, setCopied] = useState(false)
  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      /* the link stays visible to type by hand */
    }
  }
  return (
    <Dialog title="Try it on your phone" close={close}>
      <div className="expo-guide" data-testid="expo-phone">
        <p className="expo-lead">
          Works on <b>iPhone</b> and <b>Android</b>. Free, no account needed.
        </p>

        <section className="expo-step">
          <span className="expo-num">1</span>
          <div className="expo-step-body">
            <h3>Get the free Expo Go app</h3>
            <p>Point your phone's camera at the code for your phone, or search “Expo Go” in its app store.</p>
            <div className="expo-stores">
              {EXPO_GO_STORES.map((s) => (
                <a key={s.id} className="expo-store" href={s.url} target="_blank" rel="noreferrer">
                  <QRCode
                    value={s.url}
                    size={112}
                    label={`QR code for Expo Go on ${s.store}`}
                    testId={`expo-store-${s.id}`}
                  />
                  <span className="expo-store-name">
                    <PhoneLogo id={s.id} />
                    {s.phone}
                  </span>
                  <small>{s.store}</small>
                </a>
              ))}
            </div>
          </div>
        </section>

        <section className="expo-step">
          <span className="expo-num">2</span>
          <div className="expo-step-body">
            <h3>Open your app</h3>
            {link?.reachable ? (
              <>
                <div className="expo-open">
                  <QRCode value={link.url} size={168} />
                  <ul>
                    <li>
                      <b>iPhone:</b> open the Camera app, point it at this code, then tap “Open in Expo Go”.
                    </li>
                    <li>
                      <b>Android:</b> open Expo Go, tap “Scan QR code”, then point it at this code.
                    </li>
                  </ul>
                </div>
                <p className="expo-manual">
                  Can't scan? In Expo Go, tap “Enter URL manually” and paste <code>{link.url}</code>{' '}
                  <button type="button" className="expo-copy" onClick={() => copy(link.url)}>
                    {copied ? 'Copied' : 'Copy'}
                  </button>
                </p>
              </>
            ) : (
              <p data-testid="expo-unreachable">
                Your phone can't reach this computer's preview yet. Use the preview here for now, or put
                sandboxd on a server to try it on your phone.
              </p>
            )}
          </div>
        </section>
      </div>
      <div className="dialog-actions">
        <Btn onClick={close}>Done</Btn>
      </div>
    </Dialog>
  )
}
