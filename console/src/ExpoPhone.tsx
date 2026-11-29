import { useMemo } from 'react'
import { encode } from 'uqr'
import { Dialog } from './design/Dialog'
import { Btn } from './design/kit'
import { expoGoLink } from './expoGo'

// A QR code drawn as one SVG path (dark modules on a light card, in both themes,
// so every phone camera reads it).
export function QRCode({ value, size = 220 }: { value: string; size?: number }) {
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
      data-testid="expo-qr"
      role="img"
      aria-label="QR code to open the app in Expo Go"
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

export function OpenOnPhone({ previewURL, close }: { previewURL: string; close: () => void }) {
  const link = expoGoLink(previewURL)
  return (
    <Dialog title="Open on your phone" close={close}>
      {link?.reachable ? (
        <div className="expo-phone" data-testid="expo-phone">
          <QRCode value={link.url} />
          <p>
            Install Expo Go (free) from the App Store or Google Play, then scan this code with your phone's
            camera.
          </p>
        </div>
      ) : (
        <div className="expo-phone" data-testid="expo-unreachable">
          <p>
            Your phone can't reach this computer's preview yet. Use the preview here, or put sandboxd on a
            server to try it on your phone.
          </p>
        </div>
      )}
      <div className="dialog-actions">
        <Btn onClick={close}>Done</Btn>
      </div>
    </Dialog>
  )
}
