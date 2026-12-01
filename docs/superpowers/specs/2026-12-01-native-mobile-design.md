# Real phone apps: try on your phone, install on your computer, ship native (design draft)

Status: draft for the maintainer's approval. Date: 2026-12-01. Builds on the
Expo stack (#196, #228).

## Intent

People should know, and feel, that sandboxd makes **real mobile apps**, not
only websites. Three moments matter:

1. **"Show it on my phone, now."** Plug in an Android phone, or scan a code,
   and the app runs on the phone in seconds, with a mirror of the phone on the
   computer screen.
2. **"Put this app on my computer."** One click installs a web app as a
   computer app (a PWA: its own window, icon and Start menu entry).
3. **"I want the real thing in my pocket."** A native Android app (APK) for
   your own phone, and an iPhone app through Apple's normal route, with the
   sandboxd agent walking you through every step.

The sandboxd agent is the guide for all of it: it knows the steps (turn on USB
debugging, developer mode, accounts) and explains them in plain words, one at a
time.

## What is actually possible (be honest in the product)

| | Android | iPhone |
|---|---|---|
| Try it now, no build | Expo Go, by QR code (server) or **USB cable** (desktop, below) | Expo Go, by QR code (needs the preview reachable from the phone: server, or same Wi-Fi, below) |
| See the phone on the computer | **scrcpy** (open source, Apache-2.0) mirrors and controls it over USB | No open equivalent from Windows. On a Mac, QuickTime shows a plugged-in iPhone's screen. |
| Install a real app on your phone | **APK**: built in the cloud with the person's free Expo account (EAS Build), or later locally; installed in one click over USB with `adb install` | Needs an **Apple Developer account ($99/year)**. Built in the cloud (EAS Build; no Mac needed), installed through **TestFlight** or as an ad-hoc build on registered devices. iOS 16+ asks to turn on **Developer Mode** for ad-hoc builds. |
| Store release | Google Play (one-time $25 account) | App Store (same developer account) |

Not possible, and we say so plainly: installing an iPhone app from Windows over
a cable without Apple's account, or mirroring an iPhone on Windows with open
tools.

## Design

### 1. Android over USB, in the desktop app (the biggest win)

Today the desktop app can't put an app on a phone: the preview lives on
`localhost`. A USB cable fixes that for Android.

- In "Try it on your phone", add **"Use a USB cable (Android)"**:
  1. "Turn on USB debugging": the steps in plain words with pictures
     (Settings → About phone → tap *Build number* 7 times → Developer options
     → USB debugging), and "Ask the sandboxd agent to help" opens Home with
     the question.
  2. One click **"Set up Android tools"**: the desktop app downloads Google's
     platform-tools (`adb`, from Google's URL, after showing their terms) and
     scrcpy (from its GitHub release, pinned and checksum-verified) into its
     own app data. Nothing goes on the PATH and nothing extra appears in the
     Start menu.
  3. Plug in, accept "Allow USB debugging?" on the phone: the dialog shows the
     phone by name.
  4. **"Open on my phone"**: the desktop app forwards a local port to the
     app's preview (`adb reverse`), and opens the app in Expo Go on the phone
     (`adb shell am start -a android.intent.action.VIEW -d exp://127.0.0.1:<port>`).
     If Expo Go is missing, it offers Google Play on the phone, or installs it
     from Expo's APK with `adb install` after a yes.
  5. **"Show my phone here"** starts scrcpy: a window with the phone's screen,
     controllable with the mouse. Good for demos and for people whose phone is
     across the room.
- **Engine side** (core, small): on an engine whose previews are local only,
  don't set `EXPO_PACKAGER_PROXY_URL`. Expo then builds its manifest from the
  address the phone used (`127.0.0.1:<port>`), which `adb reverse` makes
  reachable. The desktop gateway gets a "phone port" per app that forwards to
  the app's preview host.

### 2. iPhone and Android on the same Wi-Fi (desktop)

An option "Let phones on my Wi-Fi open my apps" (off by default, because it
opens a port on the network): the desktop app listens on the computer's LAN
address for phone previews only, and Windows asks once for firewall access.
The QR code then works for both kinds of phone. Same privacy rules as
sandboxd's public previews.

### 3. Install a web app on this computer (PWA)

- The sandboxd agent and the web templates add a web app manifest and icon, so
  every new web app can be installed.
- In the app's preview, **"Install on this computer"** opens the app in the
  computer's browser (Edge or Chrome; previews on `*.localhost` count as
  secure, so installing is allowed) with one sentence: "Click *Install* in the
  address bar." Later, if Electron gains it, install directly.
- Expo apps get it too: their web version is a PWA.

### 3b. Desktop apps: Electron by default (maintainer's call, 2026-12-01)

For "an app for my computer", the default technology is **Electron**, unless
the person asks for something else (Tauri, a PWA, ...). Same model as Expo
for phones:

- A **Desktop app (Electron)** stack: an Electron + Vite + React template.
  While it's being made, the renderer runs as a web preview on port 3000 in a
  desktop-window frame (Electron itself needs a screen, which a sandbox
  doesn't have); the main process stays small and is checked by a build step.
- **"Build the installer"**: `electron-builder` in the sandbox makes the
  Windows build (portable .exe / zip; an NSIS installer needs Wine, so it
  comes later or through a cloud build), and Linux AppImage. Mac .dmg needs a
  Mac (cloud build later). The desktop app downloads the result and offers
  **"Install on this computer"**.
- Until then (phase 1, shipped in #228): the sandboxd agent builds desktop
  requests as web apps written to be wrapped in Electron later, and explains
  the browser's Install button.
- Sidebar label: **Desktop app**.

### 4. Native builds (APK / iPhone)

- **"Build the Android app (APK)"** and **"Build the iPhone app"** in the app's
  menu, through the sandboxd agent:
  - The person connects their own **Expo account** once (free; Settings →
    Connections, like the AI connections). No credential enters a sandbox: the
    agent proxy adds the Expo token, like it does for AI keys.
  - The agent runs `eas build` (cloud build, about 10 to 20 minutes), reports
    progress, and returns: for Android, the APK, with **"Install on my phone"**
    over USB (`adb install`) or a QR code to download it; for iPhone, the
    TestFlight link, after walking the person through the Apple Developer
    account and the questions EAS asks (Apple sign-in, team, devices).
- Later (own approval): local Android builds in an optional "Android build"
  image downloaded on demand (Android SDK + JDK, a few GB), never in the base
  image.

### 5. The sandboxd agent as the guide

Its guide gets a "Phones" section: what each path needs, the exact steps for
USB debugging and Developer Mode, the honest limits for iPhone on Windows,
and when to suggest which path ("for a quick look, Expo Go; to keep it on your
phone, an APK; for an iPhone app to share, TestFlight"). New tools it can call
on the desktop: `phone_status` (tools installed, phone plugged in, Expo Go
present), `open_on_phone`, `mirror_phone`, and later `build_mobile_app`.

### 6. People need to know

- Home suggestions: "Make an app for my phone", "Put this app on my computer".
- README and a **Mobile apps** guide (docs/mobile-apps.md): what works today,
  step by step, Android and iPhone, with screenshots.
- The Expo starter's first screen says "Try me on your phone: Open on your
  phone, above the preview."

## Plan (phases, each its own PR)

1. **Now:** the Mobile apps guide, README, Home suggestion, and the agent's
   phone know-how (text only, honest about what's coming).
2. **Android over USB** (desktop + small engine change): spike first with a
   real phone (Expo Go over `adb reverse`, scrcpy window), then build it.
3. **PWA install** for web apps, then the **Desktop app (Electron)** stack
   and its installer build.
4. **Same Wi-Fi** option.
5. **Cloud builds** with the person's Expo account: APK first, then iPhone
   via TestFlight.

## Calls I made (change any)

- Android over USB before Wi-Fi: it works with no network or firewall
  changes and gives the mirror (scrcpy).
- Tools downloaded on demand, not bundled: keeps the installer small, and
  `adb` comes from Google under Google's terms.
- Cloud builds through the person's own Expo account (free tier) rather than
  shipping the Android SDK: no gigabytes per install, and the only way to make
  iPhone apps without a Mac.
- No paid service of ours in the path.

## Risks

- **A real phone is needed to verify** phases 2 to 5. Phase 2 starts with a
  spike on the maintainer's Android phone.
- `adb` driver issues on some Windows PCs (most phones work with the built-in
  driver; some need the maker's USB driver). The guide covers this.
- Apple's rules change; the iPhone path follows Expo's EAS docs, linked rather
  than copied.
- Expo Go only runs packages it ships; native modules need a development
  build (EAS), which the native-build phase covers.
