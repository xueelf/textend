package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/atomicfile"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/settings"
	"github.com/xueelf/textend/internal/theme"
)

// restoreStartupSettings 只有用户选择恢复且写入成功时才允许继续启动。
func (a *App) restoreStartupSettings(loadErr error) bool {
	log.Printf("textend: %v", loadErr)
	isRestoreSelected, err := a.dialogs.ShowSettingsError("Could Not Load Settings", loadErr, a.settings.CanRestoreDefaults())
	if err != nil {
		log.Printf("textend: show settings error: %v", err)
		return false
	}
	if !isRestoreSelected {
		return false
	}
	if err := a.settings.RestoreDefaults(); err != nil {
		log.Printf("textend: %v", err)
		_, _ = a.dialogs.ShowSettingsError("Could Not Restore Default Settings", err, false)
		return false
	}
	return true
}

// committedThemeID 返回设置中的主题 ID，命令面板的实时预览不改变它。
func (a *App) committedThemeID() string {
	return a.settings.Current().Theme
}

// applyThemeVariant 在窗口和已打开的编辑器中应用或预览指定主题。
func (a *App) applyThemeVariant(id string) {
	next := theme.ByID(id)
	if a.theme.ID != next.ID {
		a.applyEditorSettings(a.settings.Current().Editor, next)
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

// setTheme 在打开的设置标签中先编辑正文，再按普通文件规则保存。
func (a *App) setTheme(win *mygo.Window, id string) error {
	doc := a.documents.ByPath(a.settings.FilePath())
	if doc == nil {
		if err := a.settings.SetTheme(id); err != nil {
			return a.showError(win, "Could not Change Theme", err)
		}
		return nil
	}
	if doc.Editor.ReadOnly {
		return a.showError(win, "Could not Change Theme", fmt.Errorf("settings: update %q: %w", doc.Path, os.ErrPermission))
	}
	wasDirty := doc.IsDirty()
	buffer := doc.Editor.Buffer
	text := document.BufferText(buffer)
	edit, err := a.settings.ThemeEdit(text, id)
	if err != nil {
		return a.showError(win, "Could not Change Theme", err)
	}
	if edit.Changes(text) {
		applySettingsEdit(buffer, text, edit)
		a.invalidateWindow()
	}
	if wasDirty {
		a.settings.ApplyTheme(id)
		return nil
	}
	_, err = a.saveDocument(win, doc, "")
	return err
}

// applySettingsEdit 将 JSON 的磁盘字节范围转换为缓冲区中以 LF 计的偏移。
func applySettingsEdit(buffer *editor.Buffer, text string, edit settings.TextEdit) {
	start := edit.Start - strings.Count(text[:edit.Start], "\r\n")
	end := edit.End - strings.Count(text[:edit.End], "\r\n")
	buffer.Edit(editor.Edit{Start: start, End: end, Text: edit.Text})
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
