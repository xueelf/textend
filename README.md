<div align="center">
  <img src="./resources/AppIcon.icon/Assets/Textend.png" width="96" height="96" alt="">
  <h1>Textend</h1>
  <p>English | <a href="./README.zh.md">中文</a></p>
  <p>
    Textend is a lightweight text editor written in <a href="https://go.dev/">Go</a>
    and built with <a href="https://github.com/egoist/mygo">MyGo</a>.
  </p>
</div>

## Introduction

> [!NOTE]
> The extension system is under development.

Textend uses a native UI with no WebView dependency. The core editor focuses on plain text editing, and extensions let you add features as needed.

If you use Textend to write code, you can install extensions for syntax highlighting and code completion. Install any language servers or runtimes that your extensions require separately. Textend does not bundle a JavaScript runtime such as Node.js.

## Download and installation

Visit [GitHub Releases][releases] for release notes and downloads for each version. Use the links below to download the latest version for your platform and architecture.

### Windows

- [x64][windows-amd64]
- [ARM64][windows-arm64]

### macOS

- [Apple silicon][macos-arm64]
- [Intel][macos-amd64]

The macOS build uses an ad hoc signature and has not been notarized by Apple. If macOS blocks Textend on first launch, go to **System Settings → Privacy & Security**. Under **Security**, click **Open Anyway**, then click **Open** to confirm. [Apple’s instructions](https://support.apple.com/en-us/102445)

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

To run Textend without installing it, download the [x64][linux-amd64] or [ARM64][linux-arm64] archive, extract it, and run `./textend`.

### Default editor

Installing Textend leaves your default editor unchanged. To open a file once, drag it into the window or right-click it and choose **Open With → Textend**.

| System        | Set Textend as the default editor for `.txt` files                                                                                   |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Windows       | Open **Settings → Apps → Default apps**, search for `.txt`, and select Textend.                                                      |
| macOS         | Select a `.txt` file in Finder and press `Cmd+I` to open **Get Info**. Under **Open with**, choose Textend and click **Change All**. |
| Linux (GNOME) | Right-click a `.txt` file and choose **Properties → Open With**. Select Textend and click **Set as default**.                        |

## Getting started

`Mod` is `Cmd` on macOS and `Ctrl` on Windows and Linux.

- `Mod+O` opens a file.
- `Mod+S` saves the current file.
- `Mod+,` opens the settings file.
- `Mod+Shift+P` opens the command palette.

## Development and Build

- [Go](https://go.dev/) 1.27.4+
- [Bun](https://bun.com/) 1.4.4+ (only required for builds)
- Xcode 26+ (macOS only, for the Icon Composer app icon)

### Local development

```sh
go tool mygo dev
```

### Build

```sh
bun scripts/build.ts
```

By default, the script builds Textend for your platform and writes the output to `build/<os>-<arch>/`.

You can specify a target platform, such as Windows x64.

```sh
bun scripts/build.ts windows/amd64
```

Creating a `.dmg` requires macOS. Building a Windows installer on macOS or Linux requires [NSIS](https://nsis.sourceforge.io/).

## Roadmap

- [x] Tab bar
  - [x] Tab context menu
  - [x] Tab drag-and-drop reordering
  - [x] File status indicators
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
