# MIDE – Memory IDE

**A fast disk usage analyzer for Windows.** MIDE shows how much space your folders take and helps you
find the ones that eat your disk – with a sortable list, a treemap, a “find the culprit” mode and a list
of typical cleanup folders. Right-click any folder in Explorer → **Open in MIDE**.

[Polski README](README.pl.md)

![MIDE – main window, dark theme](docs/screenshots/main-dark.png)

## Features

- **Fast parallel scan** of a drive or folder (junctions and symlinks are not followed, so nothing is counted twice).
- **List + treemap** of the current folder, with share bars, sizes, file counts and last-modified dates.
- **Find the culprit** – drills down automatically, always into the subfolder that takes more than half of its parent.
- **Biggest folders** – where the data actually lives (skips “pass-through” folders), with an “untouched for” filter.
- **Biggest files**, **File types** (space per extension) and **Cleanup** (`node_modules`, caches, Temp, Windows Update downloads, Python environments…).
- **On disk / Size** switch – the same as “Size on disk” / “Size” in file Properties.
- Move to the Recycle Bin, open in Explorer, copy path, rescan a single folder – from the context menu or the keyboard.
- **Windows 11 context menu** entry “Open in MIDE” for folders and folder backgrounds (drives: under “Show more options”).
- **Light / dark / system theme.**
- **12 languages** – the Windows display language is used automatically, English if it isn't available; you can change it in ⚙ Settings.
- Single portable `MIDE.exe` (Go + WebView2, no runtime to install on Windows 11). Everything stays on your computer – no network access, no telemetry.

## Screenshots

| | |
|---|---|
| ![Main window – light theme](docs/screenshots/main-light.png) | ![Find the culprit](docs/screenshots/culprit.png) |
| **Light theme** – folder list and treemap | **Find the culprit** – the path to the folder that takes most of the space |
| ![Biggest folders](docs/screenshots/biggest-folders.png) | ![File types](docs/screenshots/file-types.png) |
| **Biggest folders** – with depth and “untouched for” filters | **File types** – space taken per extension |
| ![Cleanup](docs/screenshots/cleanup.png) | ![Settings](docs/screenshots/settings.png) |
| **Cleanup** – typical cache and temp folders | **Settings** – language, theme and system integration |

![Polish user interface](docs/screenshots/polish-ui.png)
<p align="center"><em>The interface follows the Windows display language (here: Polish).</em></p>

## Languages

English, Čeština, Deutsch, Español, Français, Italiano, Nederlands, Polski, Português (Brasil),
Українська, 日本語, 简体中文.

By default MIDE uses the first Windows display language it has a translation for and falls back to
English. The language can be changed in ⚙ **Settings → Language**; the “Open in MIDE” menu entry follows it.

Translations are plain JSON files in [`ui/i18n/`](ui/i18n) shared by the interface and the Go code.
To add a language, copy `en.json` to `<code>.json` (e.g. `sv.json`), translate the values and set
`"_name"` to the language's native name. Keys ending in `.one` / `.few` / `.many` / `.other` are plural
forms ([CLDR rules](https://www.unicode.org/cldr/charts/latest/supplemental/language_plural_rules.html));
`{placeholders}` must stay unchanged. Missing keys fall back to English.

## Download and install

1. Download `MIDE.exe` from the [Releases](../../releases) page (or build it – see below).
2. Run it. To add the context menu entry, click ⚙ → **Install and add to menu**
   (or run `MIDE.exe --install`). The program is copied to `%LOCALAPPDATA%\Programs\MIDE` – no administrator rights needed.
3. Uninstall from ⚙ → **Uninstall**, *Settings → Apps* in Windows, or `MIDE.exe --uninstall`.

Requirements: Windows 11 x64 (the [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)
is built in). Windows 10 with WebView2 installed should work too, but it isn't tested and has no new-style context menu.

> **About the new Windows 11 menu:** the modern context menu only accepts entries from a *signed* package.
> With a self-signed build, MIDE asks once (UAC prompt) to trust its certificate; with an unsigned build
> it needs Windows Developer Mode. Without either, the entry is still available under “Show more options”.
> Details: [SIGNING.md](SIGNING.md).
>
> Executables downloaded from the internet without a trusted signature trigger a SmartScreen warning
> (“Windows protected your PC” → *More info* → *Run anyway*).

## Usage

- Right-click a folder, the background of a folder, or a drive → **Open in MIDE**.
- `MIDE.exe [path]` – opens the window and starts scanning `path`.
- `MIDE.exe --install` / `--uninstall` – system integration (`--quiet` prints the result to the console instead of a dialog,
  `--no-trust` skips the certificate trust prompt).
- Keyboard: Enter – open · Backspace – up · Alt+← – back · Del – Recycle Bin · F5 – rescan ·
  Ctrl+F – filter · Ctrl+G – find the culprit · Ctrl+O – choose a folder.
- Settings, recent folders and the window layout are stored in `%LOCALAPPDATA%\MIDE\settings.json`.

## Building from source

Requirements:

- [Go](https://go.dev/dl/) 1.26 or newer
- Visual Studio 2022 (or Build Tools) with **Desktop development with C++** and a **Windows 10/11 SDK** –
  for the Windows 11 menu DLL, `signtool` and `makeappx`
- `go-winres` (installed automatically by the build script)

```powershell
.\build.ps1                       # build -> dist\MIDE.exe (unsigned)
.\build.ps1 -SelfSigned           # sign with a self-signed certificate (created on first use)
.\build.ps1 -Version 1.2.0        # program and package version
.\build.ps1 -SelfSigned -Install  # build and install on this computer
```

The build script compiles `shellext\MIDEShell.cpp`, prepares the menu package in `shellext\out`
(embedded into the exe), generates Windows resources and runs `go build`. A plain `go build` works only
after `build.ps1` has created `shellext\out` once.

UI development without rebuilding: `$env:MIDE_UI_DIR = "ui"; dist\MIDE.exe --serve C:\some\folder`
and open the printed address in a browser – HTML, CSS, JS and translation changes apply after a page reload.

## How the Windows 11 menu entry works

`shellext\MIDEShell.cpp` is an `IExplorerCommand` shell extension registered through a *sparse* MSIX
package (`shellext\AppxManifest.xml`) that points to the install folder. The installer tries, in order:

1. the signed `MIDE.msix` (`Add-AppxPackage -ExternalLocation`) – for a self-signed build it first adds
   `MIDE.cer` to *Trusted People* after the user's consent (UAC);
2. the unsigned manifest (`Add-AppxPackage -Register`) – only in Developer Mode;
3. a classic registry verb (visible under “Show more options”) as the last resort.

The menu text is read from `HKCU\Software\MIDE\MenuTitle`, so it follows the language chosen in MIDE.

## Project layout

| Path | Purpose |
|---|---|
| `main.go` | entry point, command line, WebView2 window |
| `scanner.go` | parallel scanner (`GetFileInformationByHandleEx`, no junction/symlink traversal) |
| `api.go` | local HTTP API for the UI (127.0.0.1, random port and token) |
| `i18n.go` | language detection and translations for Go-side texts |
| `prefs.go` | settings (`settings.json`), initial page render with theme and language |
| `install.go` | install/uninstall, registry, Windows 11 menu package, certificate trust |
| `winapi.go` | Recycle Bin, Explorer, drives, dark title bar |
| `ui/` | interface – HTML/CSS/JS and `i18n/*.json` (embedded into the exe) |
| `shellext/` | Windows 11 context menu extension (C++) and package manifest |
| `winres/` | icon and version info |
| `tools/genicon` | icon generator |
| `build.ps1` | build, signing and packaging script |

## License

[MIT](LICENSE)
