const { test } = require('node:test')
const assert = require('node:assert/strict')
const { createPermissionHandlers, macMicrophone } = require('../src/permissions.cjs')

const APP = 'http://127.0.0.1:41234'
const contents = (url) => ({ getURL: () => url })
const appWindow = contents(`${APP}/`)

function handlers(ask = async () => true) {
  return createPermissionHandlers({
    appOrigin: () => APP,
    isAppWindow: (c) => c === appWindow,
    askMicrophone: ask,
  })
}
const decide = (h, webContents, permission, details) =>
  new Promise((resolve) => h.request(webContents, permission, resolve, details))

test('the app page may use the microphone for dictation', async () => {
  const h = handlers()
  assert.equal(
    await decide(h, appWindow, 'media', { mediaTypes: ['audio'], requestingUrl: `${APP}/`, isMainFrame: true }),
    true,
  )
  assert.equal(
    h.check(appWindow, 'media', APP, { mediaType: 'audio', requestingUrl: `${APP}/`, isMainFrame: true }),
    true,
  )
})

test('the camera, and camera with microphone, stay denied', async () => {
  const h = handlers()
  for (const mediaTypes of [['video'], ['audio', 'video'], [], undefined])
    assert.equal(
      await decide(h, appWindow, 'media', { mediaTypes, requestingUrl: `${APP}/`, isMainFrame: true }),
      false,
    )
  assert.equal(h.check(appWindow, 'media', APP, { mediaType: 'video', requestingUrl: `${APP}/` }), false)
  assert.equal(h.check(appWindow, 'media', APP, { mediaType: 'unknown', requestingUrl: `${APP}/` }), false)
})

test("agents' apps, previews and other sites may not use the microphone", async () => {
  const h = handlers()
  const others = [
    'http://ui-abc123.localhost:41234/',
    'http://myapp.preview.localhost/',
    'http://127.0.0.1:9999/',
    'https://evil.example/',
  ]
  for (const url of others) {
    assert.equal(
      await decide(h, appWindow, 'media', { mediaTypes: ['audio'], requestingUrl: url, isMainFrame: false }),
      false,
    )
    assert.equal(
      await decide(h, appWindow, 'media', { mediaTypes: ['audio'], requestingUrl: url, isMainFrame: true }),
      false,
    )
    assert.equal(h.check(appWindow, 'media', new URL(url).origin, { mediaType: 'audio', requestingUrl: url }), false)
  }
  // A frame on the app's own origin is still not the app page.
  assert.equal(
    await decide(h, appWindow, 'media', { mediaTypes: ['audio'], requestingUrl: `${APP}/`, isMainFrame: false }),
    false,
  )
  // Another window, even showing the same origin.
  const other = contents(`${APP}/`)
  assert.equal(
    await decide(h, other, 'media', { mediaTypes: ['audio'], requestingUrl: `${APP}/`, isMainFrame: true }),
    false,
  )
  assert.equal(h.check(null, 'media', APP, { mediaType: 'audio', requestingUrl: `${APP}/` }), false)
})

test('every other permission stays denied', async () => {
  const h = handlers()
  for (const permission of ['geolocation', 'notifications', 'clipboard-read', 'midi', 'pointerLock', 'openExternal'])
    assert.equal(
      await decide(h, appWindow, permission, { mediaTypes: ['audio'], requestingUrl: `${APP}/`, isMainFrame: true }),
      false,
    )
  for (const permission of ['geolocation', 'notifications', 'clipboard-read'])
    assert.equal(h.check(appWindow, permission, APP, { mediaType: 'audio', requestingUrl: `${APP}/` }), false)
})

test('the system says no: the app page is denied too', async () => {
  const details = { mediaTypes: ['audio'], requestingUrl: `${APP}/`, isMainFrame: true }
  assert.equal(
    await decide(
      handlers(async () => false),
      appWindow,
      'media',
      details,
    ),
    false,
  )
  assert.equal(
    await decide(
      handlers(async () => Promise.reject(new Error('x'))),
      appWindow,
      'media',
      details,
    ),
    false,
  )
})

test('macOS asks once, then remembers the answer', async () => {
  const asked = []
  const prefs = (status) => ({
    getMediaAccessStatus: () => status,
    askForMediaAccess: async (kind) => {
      asked.push(kind)
      return true
    },
  })
  assert.equal(await macMicrophone(prefs('granted'), 'darwin')(), true)
  assert.equal(await macMicrophone(prefs('denied'), 'darwin')(), false)
  assert.equal(await macMicrophone(prefs('restricted'), 'darwin')(), false)
  assert.deepEqual(asked, [])
  assert.equal(await macMicrophone(prefs('not-determined'), 'darwin')(), true)
  assert.deepEqual(asked, ['microphone'])
  assert.equal(await macMicrophone(prefs('denied'), 'win32')(), true)
})
