# Voice dictation

Talk instead of typing, in any chat. Press the microphone, say what you want,
and your words appear in the message box, ready to send.

While you talk, a bar with a moving sound wave covers the message box:

- **Stop talking for 2 seconds** and your words are written into the box.
- **■** writes them in right away, so you can read them before sending.
- **↑** writes them in and sends the message.
- **✕** (or Esc) throws the recording away.

If nothing was heard (a silent room, a muted microphone), you'll see
"I didn't catch anything" instead of made-up words.

- **It runs on your own machine.** Your voice and the text are turned into
  each other right here. Nothing is sent anywhere, nothing is stored, and
  nothing is written to any log.
- **A one-time 18 MB download.** The first time you use it, sandboxd fetches
  the speech model (about 18 MB). After that it works without the internet.
- **7 languages:** English, German, French, Spanish, Italian, Dutch and
  Polish. The language is detected on its own.
- **Fast and light:** a few seconds at most for a short message (under a
  second on recent machines), about 40 MB of memory, no graphics card needed.

If the download doesn't finish (no internet, for example), you'll see
"Dictation needs a one-time 18 MB download and it didn't finish: check the
internet connection and try again." Try again once you're back online.

Dictation is built on [Cactus](https://github.com/cactus-compute/cactus)
(Apache-2.0) and its Whistle speech-to-text model, by Cactus Compute.

## How it works

The engine keeps two files in `<data dir>/dictation/` (by default
`/var/lib/sandboxd/dictation/`): the Cactus runner for this processor and the
Whistle model. They come from pinned URLs and are checked against a pinned
size and SHA-256 before they're kept; a file that doesn't match is thrown away.
Only one download runs at a time, and it carries on if the page that started
it is closed. Versions are pinned in one table in
[`control-plane/internal/dictation/dictation.go`](../control-plane/internal/dictation/dictation.go);
after a version bump the next use fetches the new files and removes the old.

Each recording is written to a private temp file (`dictation/clips/`, owner
only), transcribed by the runner (at most 60 seconds, two at a time), and
deleted. The runner gets half the logical CPUs, between 1 and 4: using every
hyper-threaded CPU made it several times slower on laptops. Recordings longer than 30 seconds are handled in windows.

Available on Linux amd64 and arm64 (which includes Docker Desktop and WSL on
Windows and Macs). `GET /v1/settings` reports `capabilities.dictation`.

## API

All three need the same authentication as the rest of `/v1`.
Full shapes are in [`openapi.yaml`](openapi.yaml).

### `GET /v1/dictation`

```json
{
  "status": "not_downloaded",
  "languages": ["en", "de", "fr", "es", "it", "nl", "pl"],
  "download_bytes": 18567087,
  "downloaded_bytes": 0
}
```

`status` is `not_downloaded`, `downloading`, `ready` or `failed`. While
downloading, `downloaded_bytes` shows progress. When `failed`, `error` holds a
plain message for the person.

### `POST /v1/dictation/prepare`

Starts the download in the background and returns `202` with the same status.
Safe to call any time (does nothing when ready or already running). A client
can call it when the microphone button is first shown, so the first recording
doesn't wait.

### `POST /v1/transcribe?language=xx`

The body is the recording as a WAV file (`Content-Type: audio/wav`; 8/16/24/32-bit
PCM or float, any channels and sample rate; at most 25 MB). `language` is
optional (`en`, `de`, `fr`, `es`, `it`, `nl`, `pl`; `en-US` style is fine);
anything else means "detect it".

```json
{ "text": "Make the header blue.", "language": "en" }
```

If the files aren't there yet, they are downloaded first (the first call can
take a few seconds). Errors use the usual `/v1` error shape with a message
that can be shown as is:

| Code | When |
| --- | --- |
| 400 | The body isn't a WAV file. |
| 409 `dictation_not_ready` | The one-time download didn't finish. |
| 413 | The recording is over 25 MB. |
| 500 `transcription_failed` | The recording couldn't be turned into text. |
| 501 `unsupported` | Not available on this platform. |

Each successful call adds a `dictation.transcribe` audit row with the byte
count only, never the audio or the text.
