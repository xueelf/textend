# Textend

使用其他语言阅读：[English](./README.md) | 中文

Textend 是一款用 [Go](https://go.dev/) 编写、基于 [MyGo](https://github.com/egoist/mygo) 构建的轻量级文本编辑器。

## 介绍

Textend 专注于纯文本编辑，使用原生界面，不依赖 WebView，也不内置 JavaScript 运行时。

扩展系统计划在后续版本推出。届时可通过扩展启用语法高亮、代码补全等功能。扩展所需的语言服务器和运行时需要单独安装。

## 下载与安装

在 [GitHub Releases][releases] 可以查看各版本的更新说明，并下载对应的安装包。下方按系统和处理器架构列出最新版的下载链接。

### Windows

- [x64 版][windows-amd64]
- [ARM64 版][windows-arm64]

### macOS

- [Apple 芯片版][macos-arm64]
- [Intel 芯片版][macos-amd64]

macOS 版使用 ad hoc 签名，未经 Apple 公证。首次打开时若被系统拦截，前往「系统设置」→「隐私与安全性」，在「安全性」一栏点按「仍要打开」，再点按「打开」确认。[Apple 操作说明](https://support.apple.com/zh-cn/102445)

Textend 位于 `/Applications` 时，也可在终端运行以下命令。

```sh
xattr -dr com.apple.quarantine /Applications/Textend.app
open /Applications/Textend.app
```

### Linux

- [x64 版][linux-amd64]

需要 GTK 4.14 或更高版本。解压 `.tar.gz` 后，在解压目录运行 `./textend`。

## 快速上手

`Mod` 在 macOS 上表示 `Cmd`，在 Windows 和 Linux 上表示 `Ctrl`。

- `Mod+O` 打开文件。
- `Mod+S` 保存文件。
- `Mod+,` 打开配置文件。
- `Mod+Shift+P` 打开命令面板。

## 开发与构建

- [Go](https://go.dev/) 1.27.4+
- [Bun](https://bun.com/) 1.4.4+（仅构建时需要）

### 本地开发

```sh
go tool mygo dev
```

### 构建

```sh
bun scripts/build.ts
```

默认构建当前平台的应用，产物位于 `build/<os>-<arch>/`。

指定目标平台（以 Windows x64 为例）

```sh
bun scripts/build.ts windows/amd64
```

生成 `.dmg` 需要 macOS。交叉构建 Windows 安装程序需要 [NSIS](https://nsis.sourceforge.io/)。

## 路线图

- [x] 标签栏
  - [x] 标签页右键菜单
  - [x] 标签页拖拽排序
  - [x] 文件状态标记
- [x] 编辑区
  - [x] 文件变更检测与重载
  - [ ] 文件对比
- [x] 菜单栏
  - [ ] 最近文件
  - [x] 检查更新
- [x] App
  - [x] 内置主题切换
  - [ ] 自定义主题
  - [x] Hot Exit 会话恢复
  - [ ] 同时运行多个应用实例
  - [x] 配置文件
  - [ ] 自定义快捷键
  - [ ] 应用图标
  - [ ] 多语言
- [x] 命令面板
  - [x] Tab 补全
- [x] 状态栏
  - [x] 光标行列显示
  - [x] 编码切换
  - [x] 换行符切换
  - [x] 混合换行符标识
  - [x] 缩进显示
  - [ ] 文本类型显示
- [ ] 扩展系统
  - [ ] 语法高亮
  - [ ] LSP
  - [ ] Helix 和 Vim 编辑模式
  - [ ] 小地图
  - [ ] 文件树

[releases]: https://github.com/xueelf/textend/releases
[windows-amd64]: https://github.com/xueelf/textend/releases/latest/download/textend-windows-amd64.exe
[windows-arm64]: https://github.com/xueelf/textend/releases/latest/download/textend-windows-arm64.exe
[macos-arm64]: https://github.com/xueelf/textend/releases/latest/download/textend-macos-arm64.dmg
[macos-amd64]: https://github.com/xueelf/textend/releases/latest/download/textend-macos-amd64.dmg
[linux-amd64]: https://github.com/xueelf/textend/releases/latest/download/textend-linux-amd64.tar.gz
