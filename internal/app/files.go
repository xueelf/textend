package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/xueelf/textend/internal/document"
)

// applyLineEnding 在行尾转换后刷新状态栏和标签。
func (a *App) applyLineEnding(doc *document.Document, ending string) {
	if doc != nil && doc.ConvertLineEndings(ending) {
		a.invalidateWindow()
	}
}

// applyDocumentEncoding 对当前活动文档应用编码（重开、预设或另存）。
func (a *App) applyDocumentEncoding(win *mygo.Window, isSave bool, encodingID string) error {
	doc := a.documents.Active()
	if doc == nil || doc.Editor.ReadOnly {
		return nil
	}
	if isSave {
		_, err := a.saveDocument(win, doc, encodingID)
		return err
	}
	if doc.Path == "" {
		if info, ok := document.FindEncoding(encodingID); ok {
			doc.SetEncodingPreset(info)
		}
		return nil
	}
	if err := a.documents.ReopenWithEncoding(doc, encodingID); err != nil {
		return a.showError(win, "Could not Reopen with Encoding", err)
	}
	return nil
}

// openFile 显示原生 Open 对话框并打开选中的文件。
func (a *App) openFile(win *mygo.Window) error {
	path, err := a.dialogs.Open(a.parentWindow(win))
	if err != nil {
		return a.showError(win, "Could not Open", err)
	}
	if path == "" {
		return nil
	}
	return a.openDocument(win, path, "Could not Open")
}

// openFiles 按顺序打开系统或拖放传入的文件。单个文件失败时提示错误，继续处理其余文件。
func (a *App) openFiles(workingDir string, args ...string) {
	if len(args) == 0 {
		return
	}
	a.closeOverlay()
	for _, arg := range args {
		path, err := resolveFilePath(arg, workingDir)
		if err != nil {
			_ = a.showError(a.window, "Could not Open", err)
			continue
		}
		_ = a.openDocument(a.window, path, "Could not Open")
	}
}

// resolveFilePath 解析 Linux 桌面入口传入的文件 URL，相对路径以发起进程的目录为准。
func resolveFilePath(arg, workingDir string) (string, error) {
	if strings.HasPrefix(arg, "file://") {
		data, err := transfer.URLData(arg)
		if err != nil {
			return "", err
		}
		paths, err := data.Files()
		if err != nil || len(paths) != 1 {
			return "", fmt.Errorf("invalid local file URL: %q", arg)
		}
		return paths[0], nil
	}
	if workingDir != "" && !filepath.IsAbs(arg) {
		return filepath.Join(workingDir, arg), nil
	}
	return arg, nil
}

// openDocument 打开或聚焦一个路径，并统一注册文件监听。
func (a *App) openDocument(win *mygo.Window, path, errorTitle string) error {
	doc, err := a.documents.Open(path)
	if err != nil {
		return a.showError(win, errorTitle, err)
	}
	// 启动监听期间可能收到下一次打开请求，先记录当前文件以保留打开顺序。
	a.recordRecent(doc)
	a.watchDocument(doc)
	return nil
}

// recordRecent 只记录用户主动打开或另存的文件。历史写入失败不影响文件操作。
func (a *App) recordRecent(doc *document.Document) {
	if a.isSettingsFile(doc) {
		return
	}
	if err := a.addRecentDocument(doc.Path); err != nil {
		log.Printf("textend: record recent document: %v", err)
	}
}

// saveActive 保存当前文档。
func (a *App) saveActive(win *mygo.Window) error {
	doc := a.documents.Active()
	if doc == nil || doc.Editor.ReadOnly {
		return nil
	}
	_, err := a.saveDocument(win, doc, "")
	return err
}

// saveActiveAs 为当前文档选择保存路径。
func (a *App) saveActiveAs(win *mygo.Window) error {
	doc := a.documents.Active()
	if doc == nil {
		return nil
	}
	_, err := a.saveDocumentAs(win, doc, "")
	return err
}

// saveDocument 保存文档，encodingID 为空时保留当前编码。
func (a *App) saveDocument(win *mygo.Window, doc *document.Document, encodingID string) (bool, error) {
	if doc.Path == "" || doc.Editor.ReadOnly {
		return a.saveDocumentAs(win, doc, encodingID)
	}
	return a.saveOriginal(win, doc, encodingID, "")
}

// saveOriginal 核对原路径的磁盘版本。saveAsPath 是已在系统另存窗口确认的目标。
func (a *App) saveOriginal(win *mygo.Window, doc *document.Document, encodingID, saveAsPath string) (bool, error) {
	title := "Could not Save"
	if encodingID != "" && saveAsPath == "" {
		title = "Could not Save with Encoding"
	}
	path := doc.Path
	version, err := a.readDiskVersion(path, doc.Encoding)
	switch {
	case saveAsPath != "" && (isDiskFileMissing(err) || errors.Is(err, os.ErrPermission)):
		// 系统另存窗口已确认目标，沿用缺失文件重建或权限受限文件替换规则。
		return a.writeSaveAs(win, doc, saveAsPath, encodingID)
	case isDiskFileMissing(err):
		return a.saveDocumentAs(win, doc, encodingID)
	case errors.Is(err, os.ErrPermission):
		err = fmt.Errorf("%w: %w", document.ErrFileAccessDenied, err)
	}
	if err != nil {
		return a.finishSave(win, doc, title, err)
	}
	result, err := a.reconcileDiskChange(win, doc, path, version)
	if err != nil || result == diskCheckStopSave {
		// Keep Changes 先接受新的基线，用户再次保存时才写回草稿。
		return false, err
	}
	if result == diskCheckSynced && encodingID == "" {
		a.watchDocument(doc)
		return true, nil
	}
	if saveAsPath != "" {
		return a.writeSaveAs(win, doc, saveAsPath, encodingID)
	}
	if encodingID != "" {
		return a.finishSave(win, doc, title, a.documents.SaveWithEncoding(doc, encodingID))
	}
	return a.finishSave(win, doc, title, a.documents.Save(doc))
}

// saveDocumentAs 用原生对话框选择路径。encodingID 为空时沿用当前编码。
func (a *App) saveDocumentAs(win *mygo.Window, doc *document.Document, encodingID string) (bool, error) {
	if !doc.CanSaveAs() {
		return false, nil
	}
	a.documents.Activate(doc)
	defaultPath := doc.Path
	if defaultPath == "" {
		defaultPath = "Untitled.txt"
		if home, err := os.UserHomeDir(); err == nil {
			defaultPath = filepath.Join(home, defaultPath)
		}
	}
	path, err := a.dialogs.Save(a.parentWindow(win), defaultPath)
	if err != nil {
		return a.finishSave(win, doc, "Could not Save", err)
	}
	if path == "" || !a.documents.Contains(doc) {
		return false, nil
	}
	if a.documents.ByPath(path) == doc {
		return a.saveOriginal(win, doc, encodingID, path)
	}
	return a.writeSaveAs(win, doc, path, encodingID)
}

// writeSaveAs 写入已确认的目标，或聚焦已打开该目标的标签。
func (a *App) writeSaveAs(win *mygo.Window, doc *document.Document, path, encodingID string) (bool, error) {
	var isAlreadyOpen bool
	var err error
	if encodingID == "" {
		_, isAlreadyOpen, err = a.documents.SaveAs(doc, path)
	} else {
		_, isAlreadyOpen, err = a.documents.SaveAsWithEncoding(doc, path, encodingID)
	}
	if isAlreadyOpen {
		return false, nil
	}
	if err == nil {
		a.recordRecent(doc)
	}
	return a.finishSave(win, doc, "Could not Save", err)
}

// finishSave 统一显示保存失败，并在成功后更新监听和通知同步结果。
func (a *App) finishSave(win *mygo.Window, doc *document.Document, title string, err error) (bool, error) {
	if errors.Is(err, document.ErrFileAccessDenied) {
		// 写入前确认权限不足，使用文件的只读提示。
		a.applyDiskAccessFailure(doc, err)
		return a.showFileAccessWarning(win, doc)
	}
	if err != nil {
		return false, a.showError(win, title, err)
	}
	a.watchDocument(doc)
	a.onDocumentSynced(doc)
	return true, nil
}

// detectActiveEncoding 重新检测当前活动文件的编码。
func (a *App) detectActiveEncoding(win *mygo.Window) error {
	doc := a.documents.Active()
	if doc == nil || doc.Path == "" || doc.Editor.ReadOnly {
		return nil
	}
	if err := a.documents.DetectEncoding(doc); err != nil {
		return a.showError(win, "Could not Detect Encoding", err)
	}
	return nil
}

// parentWindow 返回对话框可用的父窗口。
func (a *App) parentWindow(win *mygo.Window) *mygo.Window {
	if win != nil {
		return win
	}
	return a.window
}

// showError 显示原生错误对话框，并返回原错误。
func (a *App) showError(win *mygo.Window, title string, err error) error {
	if a.dialogs != nil {
		_ = a.dialogs.Error(a.parentWindow(win), title, err)
	}
	return err
}
