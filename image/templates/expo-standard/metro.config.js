// Keep Metro's cache with the app (node_modules/.cache, never committed), not
// in /tmp, which is emptied each time the sandbox sleeps. A woken app then
// serves its first bundle in ~4s instead of rebuilding for ~10s.
const path = require('path')
const { getDefaultConfig } = require('expo/metro-config')
const { FileStore } = require('metro-cache')

const config = getDefaultConfig(__dirname)
config.cacheStores = [new FileStore({ root: path.join(__dirname, 'node_modules', '.cache', 'metro') })]

module.exports = config
