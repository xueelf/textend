package app

import (
	"errors"
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/atomicfile"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/settings"
	"github.com/xueelf/textend/internal/theme"
)

// loadSettings 在恢复会话和创建窗口前加载应用数据目录中的设置。
func (a *App) loadSettings(dataDir string) {
	a.settings.SetPath(filepath.Join(dataDir, "settings.json"))
	if err := a.settings.Load(); err != nil {
		log.Printf("textend: %v", err)
	}
}

// applyEditorSettings 同步编辑器选项并发布一次界面更新。
func (a *App) applyEditorSettings(config settings.EditorConfig, variant theme.Variant) {
	if a.theme.ID != variant.ID {
		a.theme = variant
		if a.window != nil {
			mygo.Theme.SetSource(variant.Appearance)
		}
	}
	for _, doc := range a.documents.Documents() {
		a.configureEditor(doc.Editor, config)
		doc.Editor.Refresh()
	}
	a.invalidateWindow()
}

// configureEditor 为新建和已打开的 editor.State 应用相同的运行设置。
func (a *App) configureEditor(state *editor.State, config settings.EditorConfig) {
	state.LineNumbers = lineNumbers(config.LineNumbers)
	state.NoScrollPastEnd = config.NoScrollPastEnd
	state.Theme = a.theme.Editor
}

// onSettingChanged 应用一次设置提交带来的界面变化。
func (a *App) onSettingChanged(previous, current settings.Config) {
	if previous.Editor != current.Editor || previous.Theme != current.Theme {
		a.applyEditorSettings(current.Editor, theme.ByID(current.Theme))
	} else if previous.Tabs != current.Tabs {
		a.invalidateWindow()
	}
}

// onDocumentSynced 在文档内容和磁盘确认同步后刷新应用使用的配置。
func (a *App) onDocumentSynced(doc *document.Document) {
	if doc == nil || doc.Path == "" {
		return
	}
	settingsPath, err := atomicfile.ResolveTarget(a.settings.FilePath())
	if err != nil {
		return
	}
	documentPath, err := atomicfile.ResolveTarget(doc.Path)
	if err != nil || !atomicfile.SameTarget(documentPath, settingsPath) {
		return
	}
	if err := a.settings.Load(); err != nil {
		log.Printf("textend: %v", err)
	}
}

// openSettings 作为普通标签页打开或聚焦 settings.json。
func (a *App) openSettings(win *mygo.Window) error {
	path := a.settings.FilePath()
	if path == "" {
		return a.showError(win, "Could not Open Settings", errors.New("settings: settings.json path is empty"))
	}
	if a.documents.ByPath(path) == nil {
		if err := a.settings.EnsureFile(); err != nil {
			return a.showError(win, "Could not Open Settings", err)
		}
	}
	return a.openDocument(win, path, "Could not Open Settings")
}

// tabSidebarConfig 返回已验证的侧栏宽度和位置。
func (a *App) tabSidebarConfig() (width float32, position string) {
	tabs := a.settings.Current().Tabs
	return float32(tabs.Width), tabs.Position
}

// lineNumbers 把设置值映射到 MyGo 的行号模式。
func lineNumbers(value string) editor.LineNumbers {
	switch value {
	case "relative":
		return editor.LineNumbersRelative
	case "off":
		return editor.LineNumbersOff
	default:
		return editor.LineNumbersOn
	}
}
