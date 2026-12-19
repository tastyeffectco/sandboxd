# Mobile apps (iPhone and Android)

sandboxd makes real phone apps, not only websites. Ask the sandboxd agent on
**Home**, for example *"Make me a notes app for my phone"*, and it creates a
**Mobile app** (you'll see that under its name in the sidebar).

Mobile apps are built with [Expo](https://expo.dev) and React Native: one app
for iPhone and Android.

## See it right away

The app opens in a **phone-shaped preview** next to its chat. Ask for changes
in plain words; the preview updates within a second or two.

## Try it on your own phone

1. Install the free **Expo Go** app:
   [App Store (iPhone)](https://apps.apple.com/app/expo-go/id982107779) ·
   [Google Play (Android)](https://play.google.com/store/apps/details?id=host.exp.exponent).
   No account needed.
2. In the app's preview, click **Open on your phone** and scan the code:
   - **iPhone:** open the Camera app, point it at the code, tap
     "Open in Expo Go".
   - **Android:** open Expo Go, tap "Scan QR code", point it at the code.

This works when sandboxd runs on a server your phone can reach. In the
**desktop app**, the preview lives on your computer only, so your phone can't
open it yet: use the phone-shaped preview for now. Opening it on an Android
phone over a USB cable is coming next.

## Coming next

- **Android over a USB cable** (desktop app): turn on USB debugging, plug in,
  and the app opens on your phone. Your phone's screen can show on your
  computer too ([scrcpy](https://github.com/Genymobile/scrcpy)).
- **Real apps that stay on your phone:** an Android app file (APK) you can
  install, and iPhone apps through Apple's TestFlight, built with your own
  free Expo account. iPhone apps need an Apple Developer account ($99 a year);
  that's Apple's rule.
- **Apps for your computer:** desktop apps use Electron by default (unless you
  ask for something else), with a real installer coming. Today you can already open any web
  app in Edge or Chrome and click **Install** in the address bar.

The sandboxd agent walks you through each step. Just ask, for example
*"How do I put my app on my phone?"*.

## Turning on USB debugging (Android)

Settings → **About phone** → tap **Build number** 7 times → go back to
Settings → **Developer options** → turn on **USB debugging**. When you plug in
the phone, accept **"Allow USB debugging?"**.

On iPhone (iOS 16 and later), test builds of your own app ask you to turn on
**Developer Mode**: Settings → Privacy & Security → Developer Mode.

## For the agent and developers

- Stack: the `expo` runtime preset (template `image/templates/expo-standard`,
  Expo SDK 58 with expo-router). The web preview and Expo Go's manifest are
  served on port 3000; see [sandbox manifest](sandbox-manifest.md).
- Coding agents add packages with `npx expo install <package>` and use only
  packages that run in Expo Go.
