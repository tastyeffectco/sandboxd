import type { IconName } from './design/Icon'

// What kind of thing an app is, in plain words, for the sidebar and lists.
export type AppKind = { id: 'mobile' | 'desktop' | 'web' | 'background'; label: string; icon: IconName }

export function appKind(app: { runtime_preset?: string; tags?: string[] }): AppKind {
  if (app.tags?.includes('kind:desktop')) return { id: 'desktop', label: 'Computer app', icon: 'laptop' }
  if (app.runtime_preset === 'expo') return { id: 'mobile', label: 'Mobile app', icon: 'phone' }
  if (app.runtime_preset === 'worker') return { id: 'background', label: 'Background job', icon: 'refresh' }
  return { id: 'web', label: 'Web app', icon: 'monitor' }
}
