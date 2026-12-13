package app

import (
	"errors"
	"os"

	"github.com/egoist/mygo"
	"github.com/xueelf/textend/internal/atomicfile"
	"github.com/xueelf/textend/internal/document"
)

// watchFunc 订阅一个路径的文件变更。
type watchFunc func(path string, onChange func()) (stop func(), err error)

// watchEntry 记录一个打开文档的关联监听路径及其释放函数。
type watchEntry struct {
	document *document.Document
	path     string
	stop     func()
}

// diskVersion 是一次磁盘读取取得的正文和对应指纹。
type diskVersion struct {
	text  string
	stamp document.FileStamp
}

// diskCheckResult 表示保存前核对后如何继续。
type diskCheckResult uint8

const (
	diskCheckUnchanged diskCheckResult = iota
	diskCheckSynced
	diskCheckStopSave
)

// errNotRegularFile 表示旧路径仍存在，但指向的已不是普通文件。
var errNotRegularFile = errors.New("not a regular file")

// watchDocument 监听文档路径。另存为改变路径后，先建立新监听，再释放旧监听。
func (a *App) watchDocument(doc *document.Document) {
	a.registerDocumentWatch(doc, "")
}

// registerDocumentWatch 从指定祖先重新监听时，还会用正文补查重新注册前的改动。
func (a *App) registerDocumentWatch(doc *document.Document, watchRoot string) {
	if doc == nil || doc.Path == "" {
		return
	}
	path := doc.Path

	a.watchMu.Lock()
	previous := a.watchers[doc]
	if previous != nil && previous.path == path {
		a.watchMu.Unlock()
		return
	}
	delete(a.watchers, doc)
	watchFile := a.watchFile
	a.watchMu.Unlock()

	if watchRoot != "" {
		defer a.handleDiskChange(doc, path)
	}
	entry := &watchEntry{document: doc, path: path}
	var stop func()
	var err error
	if watchFile == nil {
		stop, err = a.watchNativeFile(entry, watchRoot)
	} else {
		stop, err = watchFile(path, func() { a.handleDiskChange(doc, path) })
	}
	if previous != nil {
		previous.stop()
	}
	if err != nil || stop == nil {
		return
	}

	a.watchMu.Lock()
	if doc.Path != path || !a.documents.Contains(doc) {
		a.watchMu.Unlock()
		stop()
		return
	}
	previous = a.watchers[doc]
	entry.stop = stop
	a.watchers[doc] = entry
	a.watchMu.Unlock()
	if previous != nil {
		previous.stop()
	}
	if watchRoot != "" {
		return
	}
	// MyGo 的初始快照不发送事件，补查读盘到注册监听之间发生的变化。
	switch info, err := statDiskFile(path); {
	case err == nil && (doc.Missing || !doc.Stamp.SameTimeAndSize(info)),
		isDiskFileMissing(err) && !doc.Missing,
		errors.Is(err, os.ErrPermission) && !doc.Editor.ReadOnly:
		a.handleDiskChange(doc, path)
	}
}

// unwatchDocument 停止指定文档的文件监听。
func (a *App) unwatchDocument(doc *document.Document) {
	a.watchMu.Lock()
	entry, ok := a.watchers[doc]
	if ok {
		delete(a.watchers, doc)
	}
	a.watchMu.Unlock()
	if ok {
		entry.stop()
	}
}

// unwatchAllDocuments 停止全部打开文档的文件监听。
func (a *App) unwatchAllDocuments() {
	a.watchMu.Lock()
	entries := make([]*watchEntry, 0, len(a.watchers))
	for doc, entry := range a.watchers {
		entries = append(entries, entry)
		delete(a.watchers, doc)
	}
	a.watchMu.Unlock()
	for _, entry := range entries {
		entry.stop()
	}
}

// statDiskFile 检查标签关联的路径是否仍指向可读取的文件类型。
func statDiskFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		return nil, &os.PathError{Op: "read", Path: path, Err: errNotRegularFile}
	}
	return info, err
}

// isDiskFileMissing 报告路径上是否已没有标签要读取的普通文件。
func isDiskFileMissing(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, errNotRegularFile)
}

// readDiskVersion 检查原文件仍能读写，再以文档当前编码解码正文。
func (a *App) readDiskVersion(path, encodingID string) (diskVersion, error) {
	info, err := statDiskFile(path)
	if err != nil {
		return diskVersion{}, err
	}
	if err := atomicfile.CheckAccess(path); errors.Is(err, os.ErrPermission) {
		return diskVersion{}, err
	}
	return a.readDiskVersionWithInfo(path, encodingID, info)
}

// readDiskVersionWithInfo 读取已检查的普通文件，保留实际的编码标记和磁盘基线。
func (a *App) readDiskVersionWithInfo(path, encodingID string, info os.FileInfo) (diskVersion, error) {
	data, err := a.readFile(path)
	if err != nil {
		return diskVersion{}, err
	}
	text, hasBOM, err := document.DecodeDiskBytes(encodingID, data)
	if err != nil {
		return diskVersion{}, err
	}
	return diskVersion{text: text, stamp: document.NewFileStamp(info, text, hasBOM)}, nil
}

// handleDiskChange 处理监听发现的磁盘变化，区分文件缺失与权限不足。
func (a *App) handleDiskChange(doc *document.Document, path string) {
	if doc.Path != path || !a.documents.Contains(doc) {
		return
	}
	version, err := a.readDiskVersion(path, doc.Encoding)
	if err != nil {
		a.applyDiskAccessFailure(doc, err)
		a.showFileAccessWarning(a.window, doc)
		return
	}
	_, _ = a.reconcileDiskChange(a.window, doc, path, version)
}

// applyDiskAccessFailure 共用监听与激活检查的文件状态更新，保留已有正文。
func (a *App) applyDiskAccessFailure(doc *document.Document, err error) {
	switch {
	case isDiskFileMissing(err):
		doc.DiskChangePending = false
		if doc.Missing {
			return
		}
		doc.Missing = true
		doc.SetAccessLocked(false)
		doc.HasPendingFileReadWarning = !doc.HasFileContents()
		a.updateSaveMenu()
		a.invalidateWindow()
	case errors.Is(err, os.ErrPermission):
		doc.DiskChangePending = false
		a.lockFileAccess(doc)
	}
}

// reconcileDiskChange 共用于文件监听和保存前核对，返回本次保存能否继续。
func (a *App) reconcileDiskChange(win *mygo.Window, doc *document.Document, path string, version diskVersion) (diskCheckResult, error) {
	a.clearDiskUnavailable(doc)

	if doc.Stamp.Hash == version.stamp.Hash {
		doc.DiskChangePending = false
		hasBOM := doc.BOM
		doc.SyncDiskStamp(version.stamp)
		if doc.BOM != hasBOM {
			a.invalidateWindow()
		}
		return diskCheckUnchanged, nil
	}

	choice := classifyDiskChange(doc.IsDirty(), version.text, func() string {
		return document.BufferText(doc.Editor.Buffer)
	})
	result := diskCheckSynced
	if choice == diskChangeNeedsConfirmation {
		result = diskCheckStopSave
		doc.DiskChangePending = true
		if a.isFileDialogOpen || !a.canShowFileDialog(doc) {
			return result, nil
		}
		a.isFileDialogOpen = true
		defer func() { a.isFileDialogOpen = false }()
		baseline := doc.Stamp
		var err error
		choice, err = a.dialogs.ConfirmDiskChange(a.parentWindow(win), doc.DisplayName)
		if doc.Path != path || !a.documents.Contains(doc) {
			return result, nil
		}
		if err == nil && choice == diskChangeReload {
			// 弹窗期间文件可能已再次写入。以确认之后的读盘结果为准。
			version, err = a.readDiskVersion(path, doc.Encoding)
			if errors.Is(err, os.ErrPermission) {
				a.isFileDialogOpen = false
				a.applyDiskAccessFailure(doc, err)
				_, err = a.showFileAccessWarning(win, doc)
				return result, err
			}
		} else if doc.Stamp != baseline || doc.Missing || doc.Editor.ReadOnly {
			return result, nil
		}
		if err != nil {
			if a.canShowFileDialog(doc) {
				_ = a.showError(win, "Could not Resolve File Change", err)
			}
			return result, err
		}
		a.clearDiskUnavailable(doc)
	}
	a.acceptDiskChange(doc, version.text, version.stamp, choice)
	return result, nil
}

// clearDiskUnavailable 在确认文件可读写后恢复标签的可用状态。
func (a *App) clearDiskUnavailable(doc *document.Document) {
	if doc.Missing || doc.Editor.ReadOnly {
		doc.Missing = false
		doc.HasPendingFileReadWarning = false
		doc.SetAccessLocked(false)
		a.updateSaveMenu()
		a.invalidateWindow()
	}
}

// classifyDiskChange 为监听和会话恢复判断新的磁盘版本是否需要确认。
func classifyDiskChange(isDirty bool, diskText string, currentText func() string) diskChangeChoice {
	if !isDirty {
		return diskChangeReload
	}
	if currentText() == diskText {
		return diskChangeAlreadyMatched
	}
	return diskChangeNeedsConfirmation
}

// lockFileAccess 将权限错误反映到现有标签和编辑器，保留正文与草稿。
func (a *App) lockFileAccess(doc *document.Document) {
	if !doc.Editor.ReadOnly {
		doc.Missing = false
		doc.SetAccessLocked(true)
		a.updateSaveMenu()
		a.invalidateWindow()
	}
}

// canShowFileDialog 要求文件所在的标签和窗口同时激活。
func (a *App) canShowFileDialog(doc *document.Document) bool {
	return !a.isQuitting && a.documents.Active() == doc && a.windowHasFocus()
}

// checkActiveFile 在标签或窗口激活时复查文件状态并处理待显示的提示。
func (a *App) checkActiveFile() {
	doc := a.documents.Active()
	if doc == nil || doc.Path == "" || a.isFileDialogOpen || !a.canShowFileDialog(doc) {
		return
	}
	if doc.DiskChangePending {
		a.handleDiskChange(doc, doc.Path)
		return
	}
	// MyGo 的 WatchFiles 不报告纯权限变化，例如单独执行 chmod。
	// 持续聚焦时，单独改权限不会即时刷新。切回窗口、切换标签或保存时会主动检查读写权限。
	// 等上游提供元数据事件后，在目录监听中订阅权限变化，由 handleDiskChange 确认权限。
	// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/watch.go#L21-L26
	// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/watch_test.go#L1412-L1430
	_, err := statDiskFile(doc.Path)
	if err == nil {
		err = atomicfile.CheckAccess(doc.Path)
	}
	if err != nil {
		a.applyDiskAccessFailure(doc, err)
	} else if doc.Editor.ReadOnly || doc.Missing {
		a.handleDiskChange(doc, doc.Path)
		return
	}
	a.showFileAccessWarning(a.window, doc)
}

// showFileAccessWarning 只为活动标签显示一次原生提示，并返回另存为的结果。
func (a *App) showFileAccessWarning(win *mygo.Window, doc *document.Document) (bool, error) {
	if a.isFileDialogOpen || !doc.HasPendingFileReadWarning || !a.canShowFileDialog(doc) {
		return false, nil
	}
	doc.HasPendingFileReadWarning = false
	path := doc.Path
	hasContents := doc.HasFileContents()
	a.isFileDialogOpen = true
	choice, err := a.dialogs.ConfirmFileReadFailure(a.parentWindow(win), doc.DisplayName, doc.Missing, hasContents)
	a.isFileDialogOpen = false
	if err != nil || doc.Path != path || (!doc.Missing && !doc.Editor.ReadOnly) || !a.documents.Contains(doc) {
		return false, err
	}
	switch choice {
	case fileReadSaveAs:
		return a.saveDocumentAs(win, doc, "")
	case fileReadCloseTab:
		if !doc.HasFileContents() {
			return false, a.closeTab(win, doc)
		}
	}
	return false, nil
}

// acceptDiskChange 接受磁盘基线和 BOM，按选择重载正文或保留草稿。
func (a *App) acceptDiskChange(doc *document.Document, diskText string, diskStamp document.FileStamp, choice diskChangeChoice) {
	doc.SyncDiskStamp(diskStamp)
	doc.DiskChangePending = false

	switch choice {
	case diskChangeReload:
		selections := doc.Editor.Selections()
		scrollY := doc.Editor.ScrollY()
		// Reset 能保留逐行行尾，但会清空撤销历史。普通编辑会沿用旧行尾。
		// 升级到支持 EditWithLineEndings 的版本后，让重载可撤销并保留此前历史。
		// https://github.com/egoist/mygo/pull/2836
		doc.Editor.Buffer.Reset(diskText)
		doc.IsMarkedDirty = false
		doc.Editor.SetSelections(selections...)
		doc.Editor.SetScrollY(scrollY)
	case diskChangeAlreadyMatched, diskChangeKeepChanges:
		// 系统确认框等待期间，正文可能已变。
		doc.IsMarkedDirty = choice == diskChangeKeepChanges && document.BufferText(doc.Editor.Buffer) != diskText
		if !doc.IsMarkedDirty {
			doc.Editor.Buffer.MarkSaved()
		}
	}
	if !doc.IsMarkedDirty {
		a.onDocumentSynced(doc)
	}
	a.invalidateWindow()
}

// invalidateWindow 通知界面读取最新的文档和设置。
func (a *App) invalidateWindow() {
	a.documentRevision.Update(func(revision uint64) uint64 { return revision + 1 })
}
