package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/session"
)

type fakeDialogs struct {
	openPath                  string
	savePath                  string
	saveDefaultPath           string
	beforeSave                func()
	beforeClose               func(string)
	closeChoices              []closeChoice
	diskChangeChoices         []diskChangeChoice
	diskChangePrompts         int
	diskChangeError           error
	fileReadPrompts           []bool
	fileReadChoice            fileReadChoice
	settingsRestorePrompts    []bool
	isSettingsRestoreSelected bool
	updatePrompts             []string
	errors                    []string
}

// Open 返回测试预设的打开路径。
func (f *fakeDialogs) Open(*mygo.Window) (string, error) {
	return f.openPath, nil
}

// Save 记录建议路径，允许测试模拟另存窗口打开期间的变化。
func (f *fakeDialogs) Save(_ *mygo.Window, defaultPath string) (string, error) {
	f.saveDefaultPath = defaultPath
	if f.beforeSave != nil {
		f.beforeSave()
	}
	return f.savePath, nil
}

// ConfirmClose 按顺序返回预设的关闭选项，未指定时取消关闭。
func (f *fakeDialogs) ConfirmClose(_ *mygo.Window, name string) (closeChoice, error) {
	if f.beforeClose != nil {
		f.beforeClose(name)
	}
	if len(f.closeChoices) == 0 {
		return closeCancel, nil
	}
	choice := f.closeChoices[0]
	f.closeChoices = f.closeChoices[1:]
	return choice, nil
}

// ConfirmDiskChange 记录磁盘冲突提示，按顺序返回预设的选择。
func (f *fakeDialogs) ConfirmDiskChange(*mygo.Window, string) (diskChangeChoice, error) {
	f.diskChangePrompts++
	if f.diskChangeError != nil {
		return diskChangeKeepChanges, f.diskChangeError
	}
	if len(f.diskChangeChoices) == 0 {
		return diskChangeKeepChanges, nil
	}
	choice := f.diskChangeChoices[0]
	f.diskChangeChoices = f.diskChangeChoices[1:]
	return choice, nil
}

// ConfirmFileReadFailure 记录提示时文档是否有可用正文。
func (f *fakeDialogs) ConfirmFileReadFailure(_ *mygo.Window, _ string, _ bool, hasContents bool) (fileReadChoice, error) {
	f.fileReadPrompts = append(f.fileReadPrompts, hasContents)
	return f.fileReadChoice, nil
}

// ShowSettingsError 记录设置错误，并模拟用户是否选择恢复默认值。
func (f *fakeDialogs) ShowSettingsError(_ string, _ error, isRestoreAvailable bool) (bool, error) {
	f.settingsRestorePrompts = append(f.settingsRestorePrompts, isRestoreAvailable)
	return isRestoreAvailable && f.isSettingsRestoreSelected, nil
}

// ShowUpdate 记录显示的版本并关闭提示。
func (f *fakeDialogs) ShowUpdate(_ *mygo.Window, _, latest string) (bool, error) {
	f.updatePrompts = append(f.updatePrompts, latest)
	return false, nil
}

// Error 保留错误标题和内容供测试核对。
func (f *fakeDialogs) Error(_ *mygo.Window, title string, err error) error {
	f.errors = append(f.errors, title+": "+err.Error())
	return nil
}

type fakeWatcherHub struct {
	callbacks map[string]func()
	unwatched map[string]int
}

// newFakeWatcherHub 创建可手动投递文件事件的测试监听器。
func newFakeWatcherHub() *fakeWatcherHub {
	return &fakeWatcherHub{
		callbacks: make(map[string]func()),
		unwatched: make(map[string]int),
	}
}

// watch 记录路径回调，并返回用于核对取消订阅次数的函数。
func (h *fakeWatcherHub) watch(path string, onChange func()) (func(), error) {
	h.callbacks[path] = onChange
	return func() {
		h.unwatched[path]++
		delete(h.callbacks, path)
	}, nil
}

// notify 向指定路径投递一次文件变化事件，未注册监听时使测试失败。
func (h *fakeWatcherHub) notify(t *testing.T, path string) {
	t.Helper()
	callback := h.callbacks[path]
	if callback == nil {
		t.Fatalf("no active watcher for %q", path)
	}
	callback()
}

// newTestApp 使用临时目录和模拟对话框创建测试应用。
func newTestApp(t *testing.T) (*App, *fakeDialogs) {
	t.Helper()
	a := New()
	dialogs := &fakeDialogs{}
	a.dialogs = dialogs
	a.watchFile = newFakeWatcherHub().watch
	t.Cleanup(a.unwatchAllDocuments)
	a.settings.SetPath(filepath.Join(t.TempDir(), "settings.json"))
	a.sessionStore = session.NewStore(filepath.Join(t.TempDir(), "session"))
	a.prepareStartup()
	return a, dialogs
}

func TestReadOnlyTabSaveMenu(t *testing.T) {
	a, _ := newTestApp(t)
	state := document.RestoreState{
		TabID:        "locked-tab",
		Encoding:     "UTF-8",
		Path:         filepath.Join(t.TempDir(), "locked.txt"),
		AccessLocked: true,
	}
	doc, err := a.documents.Restore(state)
	if err != nil {
		t.Fatal(err)
	}
	menu := a.menu()
	for _, label := range []string{saveMenuLabel, saveAsMenuLabel} {
		if item := menu.ItemByID(label); item == nil || item.IsEnabled() {
			t.Errorf("%s should be disabled on a read-only tab without contents", label)
		}
	}
	// 已读到的空文件可以另存，恢复时从未读到正文的空标签不可以。
	doc.Stamp = document.NewFileStamp(nil, "", false)
	if item := a.menu().ItemByID(saveAsMenuLabel); item == nil || !item.IsEnabled() {
		t.Fatal("Save As should be enabled on a read-only tab with cached contents")
	}
}

// TestSidebarKeepsEditorFocused 验证侧栏空白区、活动标签和新建按钮都保留编辑器焦点。
func TestSidebarKeepsEditorFocused(t *testing.T) {
	application, _ := newTestApp(t)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Frame()
	editor := application.documents.Active().Editor
	if !editor.Focused() {
		t.Fatal("editor should be focused initially")
	}
	tester.ClickAt(ui.Point{X: 40, Y: 300})
	if !editor.Focused() {
		t.Error("clicking empty sidebar area lost editor focus")
	}
	for _, label := range []string{"Untitled", "New Tab"} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		if !editor.Focused() {
			t.Errorf("clicking %q lost editor focus", label)
		}
	}
}

// TestClickingOtherAreasKeepsEditorFocused 分别从聚焦状态点击静态状态项，避免一次失焦影响后续判断。
func TestClickingOtherAreasKeepsEditorFocused(t *testing.T) {
	for _, label := range []string{"Plain Text", "Spaces: 2"} {
		t.Run(label, func(t *testing.T) {
			application, _ := newTestApp(t)
			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			tester.Frame()
			editor := application.documents.Active().Editor
			if !editor.Focused() {
				t.Fatal("editor should be focused initially")
			}
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
			if !editor.Focused() {
				t.Errorf("clicking %q lost editor focus", label)
			}
		})
	}
}
