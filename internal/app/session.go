package app

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/atomicfile"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/session"
)

// hotExit 返回当前的 files.hotExit 值。
func (a *App) hotExit() string {
	return a.settings.Current().Files.HotExit
}

// canHotExitOnWindowClose 报告红叉能否保存和保留当前会话。
func (a *App) canHotExitOnWindowClose() bool {
	return a.sessionStore != nil && a.hotExit() == "onExitAndWindowClose"
}

// saveSession 写入标签索引，并流式保存草稿以及文件缺失或权限受限时的可用正文。
func (a *App) saveSession() error {
	if a.sessionStore == nil {
		return nil
	}
	documents := a.documents.Documents()
	if len(documents) == 0 {
		return a.sessionStore.Clear()
	}
	active := a.documents.Active()
	state := session.State{Tabs: make([]session.Tab, 0, len(documents))}
	for index, doc := range documents {
		savedTab := session.Tab{
			TabID:    doc.TabID,
			Path:     doc.Path,
			Dirty:    doc.IsDirty(),
			Encoding: doc.Encoding,
			BOM:      doc.BOM,
			Stamp:    doc.Stamp,
		}
		isUnavailable := doc.Missing || doc.Editor.ReadOnly
		if savedTab.Dirty || doc.Path == "" || (isUnavailable && doc.HasFileContents()) {
			buffer := doc.Editor.Buffer
			savedTab.WriteDraft = func(w io.Writer) error {
				_, err := buffer.WriteTo(w)
				return err
			}
		}
		selections := doc.Editor.Selections()
		savedTab.Selections = make([]session.Selection, len(selections))
		for i, selection := range selections {
			savedTab.Selections[i] = session.Selection{Anchor: selection.Anchor, Head: selection.Head}
		}
		savedTab.ScrollX = doc.Editor.ScrollX()
		savedTab.ScrollY = doc.Editor.ScrollY()
		if doc == active {
			state.Active = index
		}
		state.Tabs = append(state.Tabs, savedTab)
	}
	return a.sessionStore.Save(state)
}

// restoreSession 读取会话索引与独立草稿文件并恢复所有标签，同时核对关闭期间的外部磁盘修改。
func (a *App) restoreSession() (isRestored bool, err error) {
	if a.sessionStore == nil {
		return false, nil
	}
	// 恢复失败后停用本次运行的会话存储，退出及关窗时保留原索引和草稿。
	defer func() {
		if err != nil {
			a.sessionStore = nil
		}
	}()
	if a.hotExit() == "off" {
		return false, a.sessionStore.Clear()
	}
	state, err := a.sessionStore.Load()
	if err != nil {
		return false, err
	}
	if state == nil || len(state.Tabs) == 0 {
		return false, nil
	}

	// 确认每个标签的 ID 唯一且草稿可读后，再替换当前标签。
	seenTabIDs := make(map[string]bool, len(state.Tabs))
	drafts := make([]string, len(state.Tabs))
	for index, tab := range state.Tabs {
		if tab.TabID == "" {
			return false, fmt.Errorf("session: missing ID for tab %d", index+1)
		}
		if seenTabIDs[tab.TabID] {
			return false, fmt.Errorf("session: duplicate tab ID %q", tab.TabID)
		}
		seenTabIDs[tab.TabID] = true
		if encoding, ok := document.FindEncoding(tab.Encoding); !ok || encoding.ID != tab.Encoding || encoding.BOM {
			return false, fmt.Errorf("session: invalid encoding %q for tab %d", tab.Encoding, index+1)
		}
		text, err := a.sessionStore.ReadDraft(tab.DraftID)
		if err != nil {
			return false, err
		}
		drafts[index] = text
	}

	a.resetDocuments()
	for index, tab := range state.Tabs {
		restored, err := a.prepareRestoreState(tab, drafts[index])
		if err != nil {
			return false, err
		}
		doc, err := a.documents.Restore(restored)
		if err != nil {
			return false, err
		}
		if doc.Missing && tab.DraftID == "" {
			doc.HasPendingFileReadWarning = true
		}
		applyRestoredState(doc, tab)
		a.watchDocument(doc)
	}
	documents := a.documents.Documents()
	if len(documents) == 0 {
		return false, nil
	}
	if state.Active >= 0 && state.Active < len(documents) {
		a.documents.Activate(documents[state.Active])
	} else {
		a.documents.Activate(documents[len(documents)-1])
	}
	return true, nil
}

// prepareRestoreState 核对草稿和磁盘内容。冲突时保留旧基线，等标签激活后再确认。
// 文件缺失或权限不足时保留标签和草稿，其他读取错误中止会话恢复。
func (a *App) prepareRestoreState(savedTab session.Tab, draftText string) (document.RestoreState, error) {
	restored := document.RestoreState{
		TabID:    savedTab.TabID,
		Path:     savedTab.Path,
		Text:     draftText,
		Encoding: savedTab.Encoding,
		BOM:      savedTab.BOM,
		Dirty:    savedTab.Dirty,
		Stamp:    savedTab.Stamp,
	}
	if savedTab.Path == "" {
		return restored, nil
	}

	var version diskVersion
	info, err := statDiskFile(savedTab.Path)
	if err == nil {
		// 外部写入可能保留大小和修改时间，恢复草稿时也要核对磁盘正文。
		restored.AccessLocked = errors.Is(atomicfile.CheckAccess(savedTab.Path), os.ErrPermission)
		version, err = a.readDiskVersionWithInfo(savedTab.Path, savedTab.Encoding, info)
	}
	if err != nil {
		restored.Missing = isDiskFileMissing(err)
		restored.AccessLocked = errors.Is(err, os.ErrPermission)
		if !restored.Missing && !restored.AccessLocked {
			return document.RestoreState{}, fmt.Errorf("read file %q for session restore: %w", savedTab.Path, err)
		}
		// 只有会话中保存了正文才能沿用基线，否则文件恢复时必须加载正文。
		if savedTab.DraftID == "" {
			restored.Stamp = document.FileStamp{HasBOM: savedTab.Stamp.HasBOM}
		}
		return restored, nil
	}

	if !savedTab.Dirty || savedTab.Stamp.Hash != version.stamp.Hash {
		if classifyDiskChange(savedTab.Dirty, version.text, func() string { return draftText }) == diskChangeNeedsConfirmation {
			restored.DiskChangePending = true
			return restored, nil
		}
		restored.Text = version.text
		restored.Dirty = false
	}
	restored.BOM = savedTab.Stamp.SaveBOMAfter(version.stamp, savedTab.BOM)
	restored.Stamp = version.stamp
	return restored, nil
}

// applyRestoredState 恢复选区和滚动位置，偏移由 MyGo 裁剪。
func applyRestoredState(doc *document.Document, savedTab session.Tab) {
	selections := make([]editor.Selection, 0, len(savedTab.Selections))
	for _, selection := range savedTab.Selections {
		selections = append(selections, editor.Selection{
			Anchor: selection.Anchor,
			Head:   selection.Head,
		})
	}
	doc.Editor.SetSelections(selections...)
	doc.Editor.SetScrollY(savedTab.ScrollY)
	doc.Editor.SetScrollX(savedTab.ScrollX)
}

// onBeforeQuit 在 MyGo 退出时完成会话处理，失败或取消时保留窗口。
func (a *App) onBeforeQuit(e *mygo.QuitEvent) {
	if !a.prepareQuit(e.SessionEnding) {
		e.PreventDefault()
	}
}

// prepareQuit 处理应用退出。Windows/Linux 关窗时在窗口关闭前走同一流程。
func (a *App) prepareQuit(isSessionEnding bool) bool {
	if a.isSessionHandled {
		return true
	}
	if isSessionEnding {
		// MyGo 在 Windows 上直接同意 WM_QUERYENDSESSION，直到 WM_ENDSESSION 才通知应用。
		// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/internal/windows/app.go#L490-L496
		// Win32 允许在征询阶段立即返回 FALSE。Notepad++ 在首次收到普通关机征询时，
		// 若会话快照已关闭且有未保存改动，会返回 FALSE，再异步询问用户。
		// https://learn.microsoft.com/en-us/windows/win32/shutdown/wm-queryendsession
		// https://github.com/notepad-plus-plus/notepad-plus-plus/blob/master/PowerEditor/src/NppBigSwitch.cpp#L2796-L2842
		// 等上游公开可取消的征询回调后，hotExit 为 off 且有未保存改动时，在该阶段确认保存。
		// 用户继续关机时，若已关闭会话恢复，收到最终通知后跳过会话写入。
		if a.hotExit() != "off" {
			_ = a.saveSession()
		}
	} else if !a.prepareSessionClose(a.sessionStore != nil && a.hotExit() != "off") {
		return false
	}
	a.isSessionHandled = true
	a.isQuitting = true
	return true
}

// onWindowClose 根据平台处理关闭按钮。macOS 关窗后仍可从 Dock 重开。
func (a *App) onWindowClose(e *mygo.CloseEvent, isAppQuit bool) {
	if isAppQuit {
		if !a.prepareQuit(false) {
			e.PreventDefault()
		}
		return
	}
	if a.isSessionHandled {
		return
	}
	if !a.prepareSessionClose(a.canHotExitOnWindowClose()) {
		e.PreventDefault()
		return
	}
	a.isSessionHandled = true
}

// prepareSessionClose 根据调用方已经选定的 Hot Exit 策略处理会话；取消或失败会中止退出。
func (a *App) prepareSessionClose(shouldSave bool) bool {
	if shouldSave {
		if err := a.saveSession(); err != nil {
			_ = a.showError(a.window, "Could not Save Session", err)
			return false
		}
		return true
	}
	for _, doc := range a.documents.Documents() {
		if !a.confirmDirtyTab(a.window, doc) {
			return false
		}
	}
	if a.sessionStore != nil {
		if err := a.sessionStore.Clear(); err != nil {
			_ = a.showError(a.window, "Could not Clear Session", err)
			return false
		}
	}
	return true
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
