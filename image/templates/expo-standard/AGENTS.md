# Mobile app (Expo)

An Android and iPhone app built with Expo (React Native) and Expo Router.
People preview it in the browser and open it on their phone with the free
Expo Go app, so it must keep working in both.

## Rules

- **Expo Go-compatible packages only.** Add packages with
  `npx expo install <pkg>` (it picks the version that matches this Expo SDK),
  never `pnpm add` / `npm install <pkg>`. Do not add libraries with their own
  native code that Expo Go does not include, and do not create `ios/` or
  `android/` folders: there is no Xcode or Android SDK here.
- **Keep the dev server on port 3000.** It is started for you
  (`expo start --web --port 3000`) and serves both the web preview and the
  phone app. Do not start another server or change the port.
- **Check the web preview** after a change: it must load without errors.
  Code that only works on a phone needs a web fallback
  (`Platform.OS === 'web'`) so the preview keeps working.
- Expo changes between SDK versions: read the `expo` version in
  `package.json` and use the matching docs at
  `https://docs.expo.dev/versions/v<major>.0.0/` rather than memory.

## Layout

- `src/app/` — screens. Every file is a route (Expo Router); `_layout.tsx`
  sets up navigation. Keep components and helpers outside `src/app/`.
- `app.json` — app name, icon and other Expo settings.
- `.npmrc` sets `node-linker=hoisted`: Metro needs a flat `node_modules`.
- `metro.config.js` keeps Metro's cache in `node_modules/.cache/metro` so the app wakes fast. Keep it when you change the Metro config.
  Keep it.

## Checks

- Type check: `pnpm exec tsc --noEmit`
- Web build check: `pnpm exec expo export --platform web --output-dir /tmp/expo-check`
