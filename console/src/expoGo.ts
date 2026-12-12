// Expo Go link for a mobile (Expo) app's preview. The phone opens the same
// preview address, with Expo's own scheme: exps:// over https, exp:// over http.

export const EXPO_PRESET = 'expo'

export type ExpoGoLink = { reachable: true; url: string } | { reachable: false }

// A phone can't reach a preview served by this computer only (the desktop app).
export function isLocalOnlyHost(hostname: string): boolean {
  const h = hostname.toLowerCase().replace(/^\[|\]$/g, '').replace(/\.$/, '')
  return (
    h === 'localhost' ||
    h.endsWith('.localhost') ||
    h === '::1' ||
    h === '0.0.0.0' ||
    /^127\.\d+\.\d+\.\d+$/.test(h)
  )
}

export function expoGoLink(previewURL: string, base = globalThis.location?.href): ExpoGoLink | null {
  let u: URL
  try {
    u = new URL(previewURL, base)
  } catch {
    return null
  }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') return null
  if (isLocalOnlyHost(u.hostname)) return { reachable: false }
  if (u.protocol === 'http:') return { reachable: true, url: `exp://${u.host}` }
  const path = u.pathname === '/' ? '' : u.pathname
  return { reachable: true, url: `exps://${u.host}${path}` }
}
