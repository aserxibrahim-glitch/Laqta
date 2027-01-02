# Laqta (لقطة)

Lightweight instant replay and screen recorder for Windows 10 and 11, with a clip library organized by game. The interface is in Arabic and English.

[اقرأها بالعربي](README.md)

**[Download the latest release](../../releases/latest)**

<img src="docs/img/panel-en.webp" width="300" alt="Side panel">

<img src="docs/img/clip-en.webp" width="640" alt="Clip page and trimming">

## Features

- Instant replay from 5 seconds to 20 minutes, plus normal recording, with shortcuts you choose.
- Add as many replay shortcuts as you like, each with its own length. A replay can keep going after you press, start at your last bookmark, or go straight to the clipboard.
- Captures at 30 fps when no game is open to stay light, and returns to your frame rate when one starts.
- Every game gets its own folder, and so does the desktop.
- Instant lossless trimming, and compression to 10, 25 or 50 MB.
- A side panel that opens over the game and never appears in the clip.
- A storage limit for clips, with a warning when 10% is left, before old clips are removed.
- Separate recording levels for the game, Discord and your mic. Mute the mic instantly with `Alt+F11` without interrupting the recording.
- Auto clips for kill streaks and deaths in League of Legends and Counter-Strike 2, and for deaths in Path of Exile.
- Filter the library by game, date, length and type.
- Supports NVIDIA, Intel and AMD. (Tested on Intel and NVIDIA only.)

## Getting started

1. Download `Laqta.exe` from the [releases page](../../releases/latest) and open it. The app is not code-signed, so Windows may show a warning the first time.
2. First run only: press **Download and start** to fetch the FFmpeg video engine (about 110 MB).
3. Hiding the panel or closing the window keeps the app running in the background. Find it near the clock in the taskbar.

The language follows Windows on first run. Change it at the top of Settings.

## Shortcuts

| Shortcut | Action |
| --- | --- |
| `Alt+F8` | Save the last moments |
| `Alt+F7` | Start and stop recording |
| `Alt+F6` | Privacy pause |
| `Alt+F5` | Bookmark the moment |
| `Alt+X` | Side panel |
| `Alt+F11` | Mute or unmute the mic |

All of them can be changed in Settings.

## Where files are kept

- Clips: `Videos\Laqta\<game name>\`, and `Videos\Laqta\Desktop\` for the desktop.
- Settings, temporary files and the log (`laqta.log`): `%LOCALAPPDATA%\Laqta`.

## Building

Install Go 1.27 or newer and run `build\build.bat`. There are no external dependencies.

## Portable version

Download `Laqta-Portable.exe` and put it in its own folder. Settings, FFmpeg and clips are stored next to it (`LaqtaData` and `Clips`).
