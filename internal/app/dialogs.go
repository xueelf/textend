package app

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
)

// closeChoice 表示关闭有未保存修改的标签时用户的选择。
type closeChoice uint8

const (
	closeCancel closeChoice = iota
	closeSave
	closeDontSave
)

// fileReadChoice 是文件读取失败提示的操作。
type fileReadChoice uint8

const (
	fileReadKeepOpen fileReadChoice = iota
	fileReadSaveAs
	fileReadCloseTab
)

// diskChangeChoice 表示磁盘内容的比较结果或用户选择。
type diskChangeChoice uint8

const (
	diskChangeKeepChanges diskChangeChoice = iota
	diskChangeReload
	diskChangeAlreadyMatched
	diskChangeNeedsConfirmation
)

// dialogs 隔离原生对话框，测试可以注入自己的实现。
type dialogs interface {
	Open(parent *mygo.Window) (string, error)
	Save(parent *mygo.Window, defaultPath string) (string, error)
	ConfirmClose(parent *mygo.Window, name string) (closeChoice, error)
	ConfirmDiskChange(parent *mygo.Window, name string) (diskChangeChoice, error)
	ConfirmFileReadFailure(parent *mygo.Window, name string, isMissing, hasContents bool) (fileReadChoice, error)
	ShowSettingsError(title string, settingsErr error, isRestoreAvailable bool) (bool, error)
	ShowUpdate(parent *mygo.Window, current, latest string) (bool, error)
	Error(parent *mygo.Window, title string, err error) error
}

// nativeDialogs 使用 MyGo 的系统原生对话框。
type nativeDialogs struct{}

// Open 选择要打开的文件，取消时返回空路径。
func (nativeDialogs) Open(parent *mygo.Window) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent,
		Title:  "Open File",
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// Save 选择保存路径，取消时返回空路径。
func (nativeDialogs) Save(parent *mygo.Window, defaultPath string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      parent,
		Title:       "Save As",
		DefaultPath: defaultPath,
	})
}

// ConfirmClose 询问用户要保存、放弃修改还是取消关闭。
func (nativeDialogs) ConfirmClose(parent *mygo.Window, name string) (closeChoice, error) {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             parent,
		Type:               mygo.MessageWarning,
		Title:              "Save changes?",
		Message:            fmt.Sprintf("Do you want to save the changes you made to %s?", name),
		Buttons:            []string{"Save", "Don't Save", "Cancel"},
		DefaultButton:      0,
		CancelButton:       2,
		DestructiveButtons: []int{1},
	})
	if err != nil {
		return closeCancel, err
	}
	switch result.Button {
	case 0:
		return closeSave, nil
	case 1:
		return closeDontSave, nil
	default:
		return closeCancel, nil
	}
}

// ConfirmDiskChange 询问用户要重新加载磁盘内容还是保留本地修改。
func (nativeDialogs) ConfirmDiskChange(parent *mygo.Window, name string) (diskChangeChoice, error) {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        parent,
		Type:          mygo.MessageWarning,
		Title:         "File Changed",
		Message:       fmt.Sprintf("%q has changed on disk. Reload it and discard your unsaved changes?", name),
		Buttons:       []string{"Reload", "Keep Changes"},
		DefaultButton: 0,
		CancelButton:  1,
	})
	if err != nil || result.Button != 0 {
		return diskChangeKeepChanges, err
	}
	return diskChangeReload, nil
}

// ConfirmFileReadFailure 在文件缺失或权限不足时，根据可用正文提供另存或关闭。
func (nativeDialogs) ConfirmFileReadFailure(parent *mygo.Window, name string, isMissing, hasContents bool) (fileReadChoice, error) {
	options := mygo.MessageOptions{
		Parent:  parent,
		Type:    mygo.MessageWarning,
		Title:   "File Is Read-Only",
		Message: fmt.Sprintf("Textend needs read and write access to edit %q.", name),
		Detail:  "No file contents were available when the session was restored.",
		Buttons: []string{"Close Tab", "Keep Open"},
	}
	if isMissing {
		options.Title = "File Not Found"
		options.Message = fmt.Sprintf("Textend could not find the original file %q.", name)
	}
	action := fileReadCloseTab
	if hasContents {
		options.Detail = "You can keep the read-only tab open or save the contents to a file."
		options.Buttons[0] = "Save As…"
		action = fileReadSaveAs
	}
	actionIndex, keepOpenIndex := 0, 1
	if runtime.GOOS == "darwin" {
		// AppKit 从右向左放置 NSAlert 按钮，右侧仍然是 Keep Open。
		options.Buttons[0], options.Buttons[1] = options.Buttons[1], options.Buttons[0]
		actionIndex, keepOpenIndex = keepOpenIndex, actionIndex
	}
	options.DefaultButton = keepOpenIndex
	options.CancelButton = keepOpenIndex
	result, err := mygo.Dialog.Message(options)
	if err != nil || result.Button != actionIndex {
		return fileReadKeepOpen, err
	}
	return action, nil
}

// ShowSettingsError 显示独立的启动错误提示，并返回用户是否选择恢复配置。
func (nativeDialogs) ShowSettingsError(title string, settingsErr error, isRestoreAvailable bool) (bool, error) {
	options := mygo.MessageOptions{
		Type:    mygo.MessageError,
		Title:   "Textend",
		Message: title,
		Detail:  settingsErr.Error(),
		Buttons: []string{"Quit Textend"},
	}
	if runtime.GOOS == "darwin" {
		// 独立的 AppKit 警告框会显示应用图标。
		options.Type = mygo.MessageWarning
	}
	if isRestoreAvailable {
		options.Detail += "\n\nRestoring defaults will replace settings.json and discard your custom settings."
		options.Buttons = append(options.Buttons, "Restore Defaults")
		options.DestructiveButtons = []int{1}
	}
	result, err := mygo.Dialog.Message(options)
	return err == nil && isRestoreAvailable && result.Button == 1, err
}

// ShowUpdate 展示检查结果，只有用户选择查看发布页时才返回 true。
func (nativeDialogs) ShowUpdate(parent *mygo.Window, current, latest string) (bool, error) {
	options := updateMessage(current, latest)
	options.Parent = parent
	result, err := mygo.Dialog.Message(options)
	return err == nil && len(options.Buttons) > 1 && result.Button == 0, err
}

// Error 显示错误对话框。
func (nativeDialogs) Error(parent *mygo.Window, title string, err error) error {
	_, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  parent,
		Type:    mygo.MessageError,
		Title:   title,
		Message: err.Error(),
		Buttons: []string{"OK"},
	})
	return dialogErr
}
