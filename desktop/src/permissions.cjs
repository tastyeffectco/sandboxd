// What web pages in the desktop window may use. Everything is denied except
// the microphone for dictation, and only for sandboxd's own page (never an
// agent's app, a preview or anything else in a frame).

const originOf = (value) => {
  try {
    return new URL(value).origin
  } catch {
    return ''
  }
}

function createPermissionHandlers({ appOrigin, isAppWindow, askMicrophone = async () => true }) {
  const ownPage = (webContents, url, isMainFrame) => {
    const origin = appOrigin()
    return (
      !!origin &&
      isMainFrame !== false &&
      isAppWindow(webContents) &&
      originOf(url) === origin &&
      originOf(webContents?.getURL?.() || '') === origin
    )
  }
  return {
    // A page asks to use something (getUserMedia asks for 'media').
    request(webContents, permission, callback, details = {}) {
      const types = Array.isArray(details.mediaTypes) ? details.mediaTypes : []
      const audioOnly = types.length > 0 && types.every((t) => t === 'audio')
      if (permission !== 'media' || !audioOnly || !ownPage(webContents, details.requestingUrl, details.isMainFrame))
        return callback(false)
      Promise.resolve()
        .then(askMicrophone)
        .then(
          (ok) => callback(ok === true),
          () => callback(false),
        )
    },
    // A page checks whether it already may (device lists, permission queries).
    check(webContents, permission, requestingOrigin, details = {}) {
      if (permission !== 'media' || details.mediaType !== 'audio') return false
      if (details.requestingUrl && originOf(details.requestingUrl) !== appOrigin()) return false
      return ownPage(webContents, requestingOrigin, details.isMainFrame)
    },
  }
}

// macOS asks the person once, with the reason from Info.plist. Elsewhere the
// system's own privacy switches apply.
function macMicrophone(systemPreferences, platform = process.platform) {
  return async () => {
    if (platform !== 'darwin') return true
    const status = systemPreferences.getMediaAccessStatus('microphone')
    if (status === 'granted') return true
    if (status !== 'not-determined') return false
    return systemPreferences.askForMediaAccess('microphone')
  }
}

module.exports = { createPermissionHandlers, macMicrophone }
