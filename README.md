# File Watch

**See which program on your Windows PC reads, changes or deletes which file, and get warned when something looks suspicious.**

[Deutsche Anleitung](LIESMICH.md) · [Build from source](#build-from-source) · [Privacy](#privacy) · Sister apps: [Net Watch](https://github.com/MirkoHuth/Net-Watch), [Process Watch](https://github.com/MirkoHuth/Process-Watch), [LAN Watch](https://github.com/MirkoHuth/LAN-Watch), [Defender Watch](https://github.com/MirkoHuth/Defender-Watch)

![Live view: programs on the left, the folders they use on the right](docs/screenshots/live.png)

*All screenshots show the built-in demo mode with made-up data.*

## Features

- **Live view:** which program is using which folders right now, for reading and writing
- **Activity:** every file with program, kind of access and amount. One click shows all programs that used it and which one is locking it
- **Alerts with explanations:** what happened, what it may mean and which action fits
- **Pause:** freeze a suspicious program with one click
- **Rules as sentences:** "Alert me when any program changes files in Documents"
- **Folder protection:** switch Windows Defender's Controlled folder access on and off
- **Folder map and history:** where the most data moves, by hour or day, with CSV export
- **One file:** a single EXE, no installation, light and dark theme

## Screenshots

| Activity | Programs |
|---|---|
| ![Files grouped by program](docs/screenshots/files.png) | ![Programs with signature and data use](docs/screenshots/apps.png) |
| **Folder map** | **Protection** |
| ![Folders sized by data use](docs/screenshots/map.png) | ![Rule written as a sentence](docs/screenshots/protect.png) |
| **Alerts** | **History** |
| ![Alerts with explanation and actions](docs/screenshots/alerts.png) | ![Data use over time](docs/screenshots/usage.png) |

<details>
<summary>Dark theme</summary>

![Live view in the dark theme](docs/screenshots/live-dark.png)

</details>

## Getting started

You need 64-bit Windows 10 or 11 with the Microsoft Edge WebView2 runtime, which Windows 11 already includes.

1. Get `FileWatch.exe` from the [Releases page](https://github.com/MirkoHuth/File-Watch/releases), or [build it yourself](#build-from-source).
2. Start it and confirm the administrator prompt. Without these rights Windows reports no file access, and the app stays empty.

The EXE is not signed, so Windows SmartScreen may warn on first start.

To look around without touching your PC, start the demo:

```
FileWatch.exe --demo
```

Closing the window keeps File Watch running in the notification area. To quit, right-click its icon.

## What it warns about

- Other programs reading saved passwords, cookies, SSH keys or wallets
- Patterns typical of ransomware
- Personal files changed, deleted or read in large numbers
- New autostart entries and scheduled tasks
- Changes to the hosts file
- Programs disguised as documents or as system processes
- Invalid signatures, and unknown programs running from temporary folders
- Direct access to drives, and unusually heavy writing

File Watch spends its first 30 minutes learning which programs are normal on your PC.

## Limits

- File Watch is **not a virus scanner**.
- **Rules act after the first access, not before it,** and only while File Watch is running. Blocking a program from files completely would need a kernel driver, which File Watch does without.
- Folder protection stops unknown programs from changing files, not from reading them. It needs Windows Defender as the active antivirus.
- Some programs map files into memory. You then see "read" without an amount, and writes made this way can be missing.
- Files that were open before File Watch started get their name after a few seconds, some not at all.
- Under very heavy load Windows can drop events. File Watch tells you when that happens.

## Good to know

- A paused program **stays paused when File Watch is closed**, until you resume or end it. Windows' own programs cannot be paused.
- Folder protection is a Windows setting. It stays as you last set it, even after you remove File Watch.

## Privacy

File Watch sends nothing over the network. Everything it records stays in `%LOCALAPPDATA%\FileWatch`.

The file log holds file names, never contents: all access to personal files, and only changes elsewhere. It is kept for 7 days. To turn it off, open Settings and switch off "Keep a file log".

## Build from source

You need [Go](https://go.dev/dl/) 1.26 or later. No C compiler is required, and all libraries are included.

```
cd quellcode
build.bat
```

This runs the tests and writes `FileWatch.exe` to the main folder.

On Linux or macOS, `go run .` in `quellcode` serves the interface with demo data at `http://127.0.0.1:8078`.

| Path | Contents |
|---|---|
| `quellcode/ui/` | Interface (HTML, CSS, JavaScript) |
| `quellcode/trace.go` | File events |
| `quellcode/engine.go` | Core |
| `quellcode/detect.go` | Detection and alerts |
| `quellcode/rules.go` | Rules |
| `quellcode/journal.go` | File log |
| `quellcode/win_*.go` | Windows integration |
| `quellcode/third_party/` | Included libraries |

Code comments are in German.

## License

[MIT](LICENSE). The libraries in `quellcode/third_party/` keep their own licenses: go-webview2 (MIT), go-ole (MIT), go-winloader (ISC), golang.org/x/sys (BSD) and the Microsoft WebView2 loader (BSD style).
