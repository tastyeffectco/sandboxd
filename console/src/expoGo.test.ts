import { describe, expect, it } from 'vitest'
import { expoGoLink, isLocalOnlyHost } from './expoGo'

describe('expoGoLink', () => {
  it('uses exps:// with the path for an https preview', () => {
    expect(expoGoLink('https://my-app.preview.example.com/')).toEqual({
      reachable: true,
      url: 'exps://my-app.preview.example.com',
    })
    expect(expoGoLink('https://example.com/p/abc')).toEqual({ reachable: true, url: 'exps://example.com/p/abc' })
  })

  it('uses exp://host for an http preview, keeping the port', () => {
    expect(expoGoLink('http://192.168.1.20:8080/x')).toEqual({ reachable: true, url: 'exp://192.168.1.20:8080' })
  })

  it('says a phone cannot reach a preview on this computer only', () => {
    for (const u of [
      'http://localhost:3000',
      'http://app.preview.localhost',
      'https://app.preview.localhost/',
      'http://127.0.0.1:8080',
      'http://[::1]:3000',
    ]) {
      expect(expoGoLink(u), u).toEqual({ reachable: false })
    }
  })

  it('resolves a relative preview against the page and ignores bad input', () => {
    expect(expoGoLink('/demo/app.html', 'https://sandboxd.example.com/apps')).toEqual({
      reachable: true,
      url: 'exps://sandboxd.example.com/demo/app.html',
    })
    expect(expoGoLink('not a url', 'about:blank')).toBeNull()
    expect(expoGoLink('ftp://example.com')).toBeNull()
  })

  it('knows local-only hosts', () => {
    expect(isLocalOnlyHost('LOCALHOST')).toBe(true)
    expect(isLocalOnlyHost('localhost.')).toBe(true)
    expect(isLocalOnlyHost('mylocalhost.com')).toBe(false)
    expect(isLocalOnlyHost('10.0.0.5')).toBe(false)
  })
})
