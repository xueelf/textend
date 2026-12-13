# Textend

Textend is a lightweight text editor written in [Go](https://go.dev/) and built with [MyGo](https://github.com/egoist/mygo).

Read this in other languages: English | [中文](./README.zh.md)

## Introduction

Textend is a native plain text editor. It uses no WebView and bundles no JavaScript runtime.

Extension support is planned for a future release. Features such as syntax highlighting and code completion will be available through extensions. You’ll need to install any language servers or runtimes they require separately.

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

- [x64][linux-amd64]

Linux requires GTK 4.14 or later. Extract the `.tar.gz` archive and run `./textend` from the extracted directory.

## Development and packaging

With Go 1.27.4 or later, run the following command from the repository root to start the app in development mode.

```sh
go tool mygo dev
```

Run `bun scripts/build.ts` to build a package for your current platform. Packages are written to `build/<os>-<arch>/`.

## Roadmap

- [x] Tab bar
  - [x] Tab context menu
  - [x] Tab drag-and-drop reordering
  - [x] File status indicators
- [x] Editor
  - [x] External file change detection and reload
  - [ ] File comparison
- [x] Menu bar
  - [ ] Recent files
  - [ ] Update checks
- [x] App
  - [x] Built-in theme switching
  - [ ] Custom themes
  - [x] Hot Exit session restore
  - [ ] Multiple app instances
  - [x] Configuration file
  - [ ] Custom keyboard shortcuts
  - [ ] App icon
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
