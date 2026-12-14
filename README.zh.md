<div align="center">
  <img src="./resources/AppIcon.icon/Assets/Textend.png" width="96" height="96" alt="">
  <h1>Textend</h1>
  <p><a href="./README.md">English</a> | 中文</p>
  <p>
    Textend 是一款用 <a href="https://go.dev/">Go</a> 编写、基于
    <a href="https://github.com/egoist/mygo">MyGo</a> 构建的轻量级文本编辑器。
  </p>
</div>

## 介绍

> [!NOTE]
> 扩展系统正在开发中。

Textend 使用原生 UI，不依赖 WebView。核心专注于纯文本编辑，并支持通过插件扩展的形式自定义添加功能。

例如，编写代码时，可以安装扩展来启用语法高亮和代码补全。扩展所需的语言服务器和运行时由用户单独安装，编辑器本身不内置 Node.js 等 JavaScript 运行时。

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

Linux 版需要 GTK 4.14 或更高版本。安装脚本会自动识别处理器架构，并将 Textend 添加到当前用户的应用菜单和「打开方式」中。

```sh
curl -fsSL https://raw.githubusercontent.com/xueelf/textend/master/scripts/install.sh | sh
```

也可直接下载 [x64][linux-amd64] 或 [ARM64][linux-arm64] 压缩包，解压后运行 `./textend`。

### 默认打开方式

安装 Textend 不会更改默认编辑器。要临时用 Textend 打开文件，可将文件拖入窗口，或右键单击文件，选择「打开方式」→「Textend」。

| 系统           | 将 Textend 设为 `.txt` 文件的默认编辑器                                                             |
| -------------- | --------------------------------------------------------------------------------------------------- |
| Windows        | 在「设置」→「应用」→「默认应用」中搜索 `.txt`，选择 Textend。                                       |
| macOS          | 在访达中选中一个 `.txt` 文件，按 `Cmd+I` 显示简介。在「打开方式」中选择 Textend，点按「全部更改」。 |
| Linux（GNOME） | 右键单击一个 `.txt` 文件，选择「属性」→「打开方式」，选中 Textend 并设为默认应用。                  |

## 快速上手

`Mod` 在 macOS 上表示 `Cmd`，在 Windows 和 Linux 上表示 `Ctrl`。

- `Mod+O` 打开文件。
- `Mod+S` 保存文件。
- `Mod+,` 打开配置文件。
- `Mod+Shift+P` 打开命令面板。

## 开发与构建

- [Go](https://go.dev/) 1.27.4+
- [Bun](https://bun.com/) 1.4.4+（仅构建时需要）
- Xcode 26+（仅用于在 macOS 上编译 Icon Composer 图标）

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
  - [x] 应用图标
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
[linux-arm64]: https://github.com/xueelf/textend/releases/latest/download/textend-linux-arm64.tar.gz
