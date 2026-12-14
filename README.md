<div align="center">
  <img src="./resources/AppIcon.icon/Assets/Textend.png" width="96" height="96" alt="">
  <h1>Textend</h1>
  <p>English | <a href="./README.zh.md">中文</a></p>
  <p>A lightweight cross-platform text editor.</p>
</div>

## Introduction

> [!NOTE]
> The extension system is under development.

Textend focuses on plain text editing, uses a native UI, and runs without a WebView or a scripting runtime.

You can customize the editor with extensions, for example by enabling syntax highlighting for code, previewing Markdown documents, spell-checking text, or using the Language Server Protocol (LSP) for code completion and go-to-definition support.

Neither the editor nor the extension system is tied to a specific runtime, so you can choose and install your own language servers and the runtimes they need.

## Download and installation

Visit [GitHub Releases][releases] for release notes and downloads for each version. Use the links below to download the latest version for your platform and architecture.

### Windows

- [x64][windows-amd64]
- [ARM64][windows-arm64]

### macOS

- [Apple silicon][macos-arm64]
- [Intel][macos-amd64]

The macOS build is signed ad hoc, without Apple notarization. If macOS blocks Textend on first launch, go to **System Settings → Privacy & Security**. Under **Security**, click **Open Anyway**, then click **Open** to confirm. [Apple’s instructions](https://support.apple.com/en-us/102445)

If Textend is in `/Applications`, you can also run these commands in Terminal.

```sh
xattr -dr com.apple.quarantine /Applications/Textend.app
open /Applications/Textend.app
```

### Linux

Textend requires GTK 4.14 or later on Linux. The installer detects your processor architecture and adds Textend to the applications menu and **Open With** for the current user.

```sh
curl -fsSL https://raw.githubusercontent.com/xueelf/textend/master/scripts/install.sh | sh
```

To run the app without installing it, download the [x64][linux-amd64] or [ARM64][linux-arm64] archive. After extracting it, run `./textend`.

### Default editor

Installation leaves your default editor unchanged. To open a file once, drag it into the window or choose **Open With → Textend** from the context menu.

| System        | Set Textend as the default editor for `.txt` files                                                                                    |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Windows       | Open **Settings → Apps → Default apps**, search for `.txt`, and select Textend.                                                       |
| macOS         | In Finder, select a `.txt` file and press `Cmd+I` to open **Get Info**. Under **Open with**, choose Textend and click **Change All**. |
| Linux (GNOME) | Right-click a `.txt` file and choose **Properties → Open With**. Select Textend and click **Set as default**.                         |

## Getting started

On macOS, `Mod` means `Cmd`. On Windows and Linux, `Mod` means `Ctrl`.

- `Mod+O` opens a file.
- `Mod+S` saves the current file.
- `Mod+,` opens the settings file.
- `Mod+Shift+P` opens the command palette.

## Development and build

- [Go](https://go.dev/) 1.27.4+
- [Bun](https://bun.com/) 1.4.4+ (only required for builds)
- Xcode 26+ (only for compiling the Icon Composer app icon on macOS)

### Local development

```sh
go tool mygo dev
```

### Build

```sh
bun scripts/build.ts
```

By default, the script builds the app for your platform and writes the output to `build/<os>-<arch>/`.

Build for a specific platform (Windows x64 in this example)

```sh
bun scripts/build.ts windows/amd64
```

Creating a `.dmg` requires macOS. Building a Windows installer on macOS or Linux requires [NSIS](https://nsis.sourceforge.io/).

## Roadmap

- [x] Tab bar
  - [x] Tab context menu
  - [x] Tab drag-and-drop reordering
  - [x] File status indicators
  - [x] Tab switching from the macOS Dock
- [x] Editor
  - [x] External file change detection and reload
  - [ ] File comparison
- [x] Menu bar
  - [x] Recent files
  - [x] Update checks
- [x] App
  - [x] Built-in theme switching
  - [ ] Custom themes
  - [x] Hot Exit session restore
  - [ ] Multiple app instances
  - [x] Configuration file
  - [ ] Custom keyboard shortcuts
  - [x] App icon
  - [ ] Localization
- [x] Command palette
  - [x] Tab completion
- [x] Status bar
  - [x] Cursor line and column
  - [x] Encoding switching
  - [x] Line ending conversion
  - [x] Mixed line ending indicator
  - [x] Indentation display
  - [ ] Language indicator
- [ ] Extension system
  - [ ] Syntax highlighting
  - [ ] LSP
  - [ ] Helix and Vim editing modes
  - [ ] Minimap
  - [ ] File tree

[releases]: https://github.com/xueelf/textend/releases
[windows-amd64]: https://github.com/xueelf/textend/releases/latest/download/textend-windows-amd64.exe
[windows-arm64]: https://github.com/xueelf/textend/releases/latest/download/textend-windows-arm64.exe
[macos-arm64]: https://github.com/xueelf/textend/releases/latest/download/textend-macos-arm64.dmg
[macos-amd64]: https://github.com/xueelf/textend/releases/latest/download/textend-macos-amd64.dmg
[linux-amd64]: https://github.com/xueelf/textend/releases/latest/download/textend-linux-amd64.tar.gz
[linux-arm64]: https://github.com/xueelf/textend/releases/latest/download/textend-linux-arm64.tar.gz
