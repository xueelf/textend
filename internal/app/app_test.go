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
	a.addRecentDocument = func(string) error { return nil }
	a.watchFile = newFakeWatcherHub().watch
	t.Cleanup(a.unwatchAllDocuments)
	a.settings.SetPath(filepath.Join(t.TempDir(), "settings.json"))
	a.sessionStore = session.NewStore(filepath.Join(t.TempDir(), "session"))
	a.prepareStartup()
	return a, dialogs
}

// TestOpenRecentMenu 验证打开文件命令后紧跟原生最近文件子菜单。
func TestOpenRecentMenu(t *testing.T) {
	a, _ := newTestApp(t)
	for _, menu := range a.menu().Items() {
		if menu.Label != "File" {
			continue
		}
		for index, item := range menu.Submenu {
			if item.Role == mygo.RoleOpenRecent && index > 0 && menu.Submenu[index-1].Label == openFileMenuLabel {
				return
			}
		}
	}
	t.Fatal("expected Open Recent after Open File")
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

// TestClickingOtherAreasKeepsEditorFocused 验证静态状态项和状态栏空白区都保留正文焦点。
func TestClickingOtherAreasKeepsEditorFocused(t *testing.T) {
	application, _ := newTestApp(t)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	for _, label := range []string{"Ln 1, Col 1", "Spaces: 2", "Plain Text"} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		if !application.documents.Active().Editor.Focused() {
			t.Fatalf("clicking %q lost editor focus", label)
		}
	}
	tester.ClickAt(ui.Point{X: 200, Y: 585})
	tester.Type("中文")
	if got := application.documents.Active().Editor.Buffer.String(); got != "中文" {
		t.Fatalf("typing after clicking the empty status area produced %q", got)
	}
}

// TestTabMenuKeepsFindFocus 验证退出标签菜单后，输入仍进入查找框。
func TestTabMenuKeepsFindFocus(t *testing.T) {
	application, _ := newTestApp(t)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("find")
	tester.Key(0, ui.KeyEnter)
	if err := tester.RightClick("Untitled"); err != nil {
		t.Fatal(err)
	}
	tester.CloseMenu()
	tester.Type("needle")
	editor := application.documents.Active().Editor
	if editor.FindQuery().Text != "needle" || editor.Buffer.Len() != 0 {
		t.Fatal("typing after dismissing the tab menu should stay in the find field")
	}
}
