package app

import (
	"slices"

	"github.com/egoist/mygo"
	"github.com/xueelf/textend/internal/document"
)

// resetCaretAndFocus 用当前选区重置光标闪烁，并把焦点交回活动编辑器。
func (a *App) resetCaretAndFocus() {
	if doc := a.documents.Active(); doc != nil {
		doc.Editor.SetSelections(doc.Editor.Selections()...)
	}
	a.requestEditorFocus()
}

// newFile 创建或复用空白标签，同时重置光标闪烁。
func (a *App) newFile(*mygo.Window) error {
	if _, err := a.documents.New(); err != nil {
		return err
	}
	a.resetCaretAndFocus()
	return nil
}

// closeActiveTab 关闭当前活动标签。
func (a *App) closeActiveTab(win *mygo.Window) error {
	return a.closeTab(win, a.documents.Active())
}

// closeTab 关闭指定标签。无法关闭最后一个空白 Untitled 时重置光标闪烁。
func (a *App) closeTab(win *mygo.Window, doc *document.Document) error {
	if doc == nil {
		return nil
	}
	if !a.canCloseTab(doc) {
		a.resetCaretAndFocus()
		return nil
	}
	return a.closeTabBatch(win, []*document.Document{doc})
}

// closeOtherTabs 关闭指定标签以外的所有标签，逐个确认未保存的修改。
func (a *App) closeOtherTabs(win *mygo.Window, target *document.Document) error {
	if target == nil {
		return nil
	}
	var toClose []*document.Document
	for _, doc := range a.documents.Documents() {
		if doc != target {
			toClose = append(toClose, doc)
		}
	}
	return a.closeTabBatch(win, toClose)
}

// closeTabsBelow 关闭指定标签下方的所有标签，逐个确认未保存的修改。
func (a *App) closeTabsBelow(win *mygo.Window, target *document.Document) error {
	documents := a.documents.Documents()
	index := slices.Index(documents, target)
	if index < 0 || index+1 >= len(documents) {
		return nil
	}
	return a.closeTabBatch(win, documents[index+1:])
}

// closeAllTabs 按顺序关闭所有标签，用户取消时立即停止。
func (a *App) closeAllTabs(win *mygo.Window) error {
	documents := a.documents.Documents()
	if len(documents) == 1 && documents[0].IsBlankUntitled() {
		a.resetCaretAndFocus()
		return nil
	}
	return a.closeTabBatch(win, documents)
}

// closeTabBatch 按顺序确认并关闭指定标签，用户取消时立即停止。
func (a *App) closeTabBatch(win *mygo.Window, targets []*document.Document) error {
	for _, doc := range targets {
		if doc == nil {
			continue
		}
		previousActive := a.documents.Active()
		if !a.confirmDirtyTab(win, doc) {
			a.requestEditorFocus()
			return nil
		}
		if err := a.documents.Close(doc, previousActive); err != nil {
			return a.showError(win, "Could not Close", err)
		}
		a.unwatchDocument(doc)
	}
	return a.afterTabsClosed()
}

// afterTabsClosed 保留至少一个标签，并把焦点交回活动编辑器。
func (a *App) afterTabsClosed() error {
	if a.documents.Count() == 0 {
		if _, err := a.documents.New(); err != nil {
			return err
		}
	}
	a.requestEditorFocus()
	return nil
}

// canCloseTab 仅阻止关闭最后一个空白的未命名标签。
func (a *App) canCloseTab(doc *document.Document) bool {
	return doc != nil && (a.documents.Count() != 1 || !doc.IsBlankUntitled())
}

// confirmDirtyTab 确认是否保存标签中的修改。用户取消或保存失败时中止关闭或退出。
func (a *App) confirmDirtyTab(win *mygo.Window, doc *document.Document) bool {
	if doc == nil || !doc.IsDirty() {
		return true
	}
	a.documents.Activate(doc)
	// 激活标签时可能已经同步了磁盘内容并清除了未保存标记。
	if !doc.IsDirty() {
		return true
	}
	choice, err := a.dialogs.ConfirmClose(a.parentWindow(win), doc.DisplayName)
	if err != nil {
		_ = a.showError(win, "Could not Close", err)
		return false
	}
	switch choice {
	case closeCancel:
		return false
	case closeSave:
		isSaved, err := a.saveDocument(win, doc, "")
		return err == nil && isSaved
	}
	return true
}
