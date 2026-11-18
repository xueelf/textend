package app

import (
	"github.com/egoist/mygo"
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
