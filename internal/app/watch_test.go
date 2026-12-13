package app

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
)

func TestWatchRegistrationReconcilesChangesSinceRead(t *testing.T) {
	a, _ := newTestApp(t)
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.watchFile = func(path string, _ func()) (func(), error) {
		// 模拟初始快照只看到已经变化的版本，因此没有事件。
		if err := os.WriteFile(path, []byte("updated before watch"), 0o600); err != nil {
			t.Fatal(err)
		}
		return func() {}, nil
	}
	if err := a.openDocument(nil, path, "Could not Open"); err != nil {
		t.Fatal(err)
	}
	doc := a.documents.Active()
	if doc.Editor.Buffer.String() != "updated before watch" || doc.IsDirty() {
		t.Fatal("a disk change before the first watch snapshot should reload the clean document")
	}
}

func TestExternalFileChangesAndMissingState(t *testing.T) {
	a, d := newTestApp(t)
	hub := newFakeWatcherHub()
	a.watchFile = hub.watch

	dir := t.TempDir()
	rawPath := filepath.Join(dir, "draft.txt")
	const originalText = "saved\r\nline\rtext"
	if err := os.WriteFile(rawPath, []byte(originalText), 0o644); err != nil {
		t.Fatal(err)
	}
	d.openPath = rawPath
	if err := a.openFile(nil); err != nil {
		t.Fatal(err)
	}
	targetTab := a.documents.Active()
	canonicalPath := targetTab.Path

	// 1. 后台无修改的标签在磁盘仅修改行尾时静默重载且不切换活动标签。
	if err := a.newFile(nil); err != nil {
		t.Fatal(err)
	}
	activeBlank := a.documents.Active()
	const updatedDiskText = "saved\nline\r\ntext"
	if err := os.WriteFile(canonicalPath, []byte(updatedDiskText), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, canonicalPath)

	if a.documents.Active() != activeBlank {
		t.Errorf("background clean reload switched active tab")
	}
	if targetTab.Stamp.Hash != sha256.Sum256([]byte(updatedDiskText)) {
		t.Errorf("reloaded stamp did not match %q", updatedDiskText)
	}
	if text := document.BufferText(targetTab.Editor.Buffer); text != updatedDiskText {
		t.Errorf("clean reload text = %q, want %q", text, updatedDiskText)
	}
	if targetTab.IsDirty() || d.diskChangePrompts != 0 {
		t.Errorf("clean reload: dirty=%v prompts=%d", targetTab.IsDirty(), d.diskChangePrompts)
	}
	buffer := targetTab.Editor.Buffer
	if !buffer.Undo() || document.BufferText(buffer) != originalText || !targetTab.IsDirty() {
		t.Fatal("undo must restore the original line endings as unsaved changes")
	}
	if !buffer.Redo() || document.BufferText(buffer) != updatedDiskText || targetTab.IsDirty() {
		t.Fatal("redo must restore the clean disk version")
	}

	// 2. 磁盘和编辑器都有修改时，选择 Keep Changes 保留本地文本并把 Stamp 更新为新磁盘内容。
	a.windowHasFocus = func() bool { return true }
	a.documents.Activate(targetTab)
	targetTab.Editor.Buffer.Set("local draft")
	d.diskChangeChoices = []diskChangeChoice{diskChangeKeepChanges}
	if err := os.WriteFile(canonicalPath, []byte("external v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, canonicalPath)

	if d.diskChangePrompts != 1 {
		t.Fatalf("diskChangePrompts = %d, want 1", d.diskChangePrompts)
	}
	if targetTab.Editor.Buffer.String() != "local draft" || targetTab.Stamp.Hash != sha256.Sum256([]byte("external v2")) || !targetTab.IsDirty() {
		t.Errorf("after Keep Changes: text=%q dirty=%v", targetTab.Editor.Buffer.String(), targetTab.IsDirty())
	}

	// 3. 外部写入的内容与编辑器一致时，静默更新基线并清除未保存标记。
	if err := os.WriteFile(canonicalPath, []byte("local draft"), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, canonicalPath)
	if d.diskChangePrompts != 1 || targetTab.IsDirty() || targetTab.Stamp.Hash != sha256.Sum256([]byte("local draft")) {
		t.Errorf("matching disk text should converge silently: prompts=%d dirty=%v", d.diskChangePrompts, targetTab.IsDirty())
	}

	// 4. 磁盘和编辑器都有修改时，手动重载后仍能撤销到本地草稿及更早的版本。
	targetTab.Editor.Buffer.Set("unsaved edit")
	d.diskChangeChoices = []diskChangeChoice{diskChangeReload}
	if err := os.WriteFile(canonicalPath, []byte("reloaded disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, canonicalPath)
	if d.diskChangePrompts != 2 || targetTab.IsDirty() || targetTab.Editor.Buffer.String() != "reloaded disk" {
		t.Errorf("after Reload: prompts=%d dirty=%v text=%q", d.diskChangePrompts, targetTab.IsDirty(), targetTab.Editor.Buffer.String())
	}
	for _, want := range []string{"unsaved edit", "local draft"} {
		if !buffer.Undo() || buffer.String() != want || !targetTab.IsDirty() {
			t.Fatalf("after undo: got %q, want unsaved %q", buffer.String(), want)
		}
	}
	if !buffer.Redo() || !buffer.Redo() || buffer.String() != "reloaded disk" || targetTab.IsDirty() {
		t.Fatal("redo must return to the reloaded disk version")
	}

	// 5. 文件仍存在但无读取权限时锁定编辑，文件名不标为缺失。
	a.readFile = func(string) ([]byte, error) {
		return nil, os.ErrPermission
	}
	hub.notify(t, canonicalPath)
	if targetTab.Missing {
		t.Errorf("permission error should not mark document missing")
	}
	if !targetTab.Editor.ReadOnly {
		t.Error("read permission loss should lock the existing editor")
	}
	a.readFile = os.ReadFile
	hub.notify(t, canonicalPath)

	// 6. 切到已删除文件的标签时直接标记缺失，文件重新出现后清除标记。
	a.documents.Activate(activeBlank)
	if err := os.Remove(canonicalPath); err != nil {
		t.Fatal(err)
	}
	a.documents.Activate(targetTab)
	if !targetTab.Missing {
		t.Errorf("activating a deleted file should mark it Missing before the watcher reports it")
	}

	if err := os.WriteFile(canonicalPath, []byte("reloaded disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, canonicalPath)
	if targetTab.Missing {
		t.Errorf("recreated file with same baseline should clear Missing")
	}

	// 7. 关闭标签页时自动停止文件监听器。
	if err := a.closeTab(nil, targetTab); err != nil {
		t.Fatal(err)
	}
	if hub.unwatched[canonicalPath] != 1 {
		t.Errorf("unwatched count = %d, want 1", hub.unwatched[canonicalPath])
	}
}

func TestDiskConflictWaitsForFocusedActiveTab(t *testing.T) {
	for _, test := range []struct {
		name            string
		isTabInactive   bool
		latestText      string
		wantPromptCount int
	}{
		{name: "inactive tab in focused window", isTabInactive: true, latestText: "latest disk text", wantPromptCount: 1},
		{name: "active tab in unfocused window", latestText: "latest disk text", wantPromptCount: 1},
		{name: "disk and draft converge before focus", latestText: "draft"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			hub := newFakeWatcherHub()
			a.watchFile = hub.watch
			isWindowFocused := test.isTabInactive
			a.windowHasFocus = func() bool { return isWindowFocused }
			path := filepath.Join(t.TempDir(), "draft.txt")
			if err := os.WriteFile(path, []byte("baseline"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := a.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			doc := a.documents.Active()
			stamp := doc.Stamp
			doc.Editor.Buffer.Set("draft")
			if test.isTabInactive {
				if err := a.newFile(nil); err != nil {
					t.Fatal(err)
				}
			}
			active := a.documents.Active()
			dialogs.diskChangeChoices = []diskChangeChoice{diskChangeReload}
			if err := os.WriteFile(path, []byte("first disk change"), 0o600); err != nil {
				t.Fatal(err)
			}
			hub.notify(t, doc.Path)
			if dialogs.diskChangePrompts != 0 || a.documents.Active() != active || doc.Editor.Buffer.String() != "draft" || doc.Stamp != stamp || !doc.IsDirty() {
				t.Fatal("a deferred disk conflict must keep the active tab, draft and baseline unchanged")
			}

			// 再次写盘但不投递文件监听器事件，聚焦时必须读取最新版本。
			if err := os.WriteFile(path, []byte(test.latestText), 0o600); err != nil {
				t.Fatal(err)
			}
			if test.isTabInactive {
				a.documents.Activate(doc)
			} else {
				isWindowFocused = true
				a.checkActiveFile()
			}
			a.checkActiveFile()
			if dialogs.diskChangePrompts != test.wantPromptCount || a.documents.Active() != doc || doc.IsDirty() || doc.Editor.Buffer.String() != test.latestText || doc.Stamp.Hash != sha256.Sum256([]byte(test.latestText)) {
				t.Fatalf("after focus: prompts=%d, dirty=%v, text=%q; want %d prompt(s) and %q", dialogs.diskChangePrompts, doc.IsDirty(), doc.Editor.Buffer.String(), test.wantPromptCount, test.latestText)
			}
		})
	}
}

func TestReadAccessLossKeepsDraftAndCanSaveAs(t *testing.T) {
	a, dialogs := newTestApp(t)
	hub := newFakeWatcherHub()
	a.watchFile = hub.watch
	isWindowFocused := true
	a.windowHasFocus = func() bool { return isWindowFocused }
	path := filepath.Join(t.TempDir(), "permission.txt")
	if err := os.WriteFile(path, []byte("baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := a.documents.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	originalPath := doc.Path
	buffer := doc.Editor.Buffer
	buffer.Set("open draft\n")
	a.watchDocument(doc)
	background, err := a.documents.New()
	if err != nil {
		t.Fatal(err)
	}

	// 权限错误由文件监听器提交，但打开在后台的标签不抢焦点。
	denyOriginalRead := func(path string) ([]byte, error) {
		if path == originalPath {
			return nil, os.ErrPermission
		}
		return os.ReadFile(path)
	}
	a.readFile = denyOriginalRead
	hub.notify(t, originalPath)
	if !doc.Editor.ReadOnly || doc.Missing || a.documents.Active() != background || len(dialogs.fileReadPrompts) != 0 {
		t.Fatal("background document should lock without becoming active or prompting")
	}
	isWindowFocused = false
	a.documents.Activate(doc)
	hub.notify(t, originalPath)
	if len(dialogs.fileReadPrompts) != 0 {
		t.Fatal("active document in an unfocused window should not prompt")
	}
	isWindowFocused = true
	a.checkActiveFile()
	hub.notify(t, originalPath)
	if len(dialogs.fileReadPrompts) != 1 || doc.Editor.Buffer != buffer || !doc.IsDirty() || !buffer.CanUndo() {
		t.Fatal("keeping the read-only tab open should preserve its dirty buffer and undo history, with one prompt")
	}

	tester := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Type("blocked input")
	a.applyLineEnding(doc, "\r\n")
	if text := document.BufferText(buffer); text != "open draft\n" {
		t.Fatalf("read-only buffer was changed: %q", text)
	}
	if err := a.saveActive(nil); err != nil || dialogs.saveDefaultPath != "" {
		t.Fatalf("plain Save on a locked tab should have no effect: %v", err)
	}
	if data, err := os.ReadFile(originalPath); err != nil || string(data) != "baseline\n" {
		t.Fatalf("original file = (%q, %v), want baseline", data, err)
	}

	// 权限恢复但磁盘内容相同时，不替换缓冲区或打断撤销历史。
	a.readFile = os.ReadFile
	hub.notify(t, originalPath)
	if doc.Editor.ReadOnly || doc.HasPendingFileReadWarning || doc.Editor.Buffer != buffer || !buffer.CanUndo() || !doc.IsDirty() || dialogs.diskChangePrompts != 0 {
		t.Fatal("rereading the same baseline should unlock without resynchronizing the draft")
	}

	// 窗口重新聚焦时权限已经恢复，不补弹过期提示。
	isWindowFocused = false
	a.readFile = denyOriginalRead
	hub.notify(t, originalPath)
	a.readFile = os.ReadFile
	isWindowFocused = true
	a.checkActiveFile()
	if doc.Editor.ReadOnly || len(dialogs.fileReadPrompts) != 1 || doc.Editor.Buffer != buffer || !doc.IsDirty() {
		t.Fatal("permission restored before focus should unlock silently and preserve the draft")
	}

	// 下一次读取失败可通过原生提示走另存；副本成功后同一标签恢复可编辑。
	a.readFile = denyOriginalRead
	dialogs.fileReadChoice = fileReadSaveAs
	dialogs.savePath = filepath.Join(t.TempDir(), "copy.txt")
	hub.notify(t, originalPath)
	if doc.Editor.ReadOnly || doc.IsDirty() || doc.DisplayName != "copy.txt" || a.documents.Active() != doc || hub.unwatched[originalPath] != 1 {
		t.Fatal("saving a copy should unlock the same tab and switch its watcher")
	}
	if data, err := os.ReadFile(doc.Path); err != nil || string(data) != "open draft\n" {
		t.Fatalf("saved copy = (%q, %v), want open draft", data, err)
	}
}

// TestEditAfterDiskTextChanges 验证正文变化后沿用的旧光标不会切开 UTF-8 字符。
func TestEditAfterDiskTextChanges(t *testing.T) {
	for _, scenario := range []string{"reload", "restore"} {
		t.Run(scenario, func(t *testing.T) {
			application, _ := newTestApp(t)
			path := filepath.Join(t.TempDir(), "note.txt")
			if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := application.openDocument(nil, path, "Open"); err != nil {
				t.Fatal(err)
			}
			doc := application.documents.Active()
			doc.Editor.Select(1, 1)
			if scenario == "restore" {
				if err := application.saveSession(); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte("中文"), 0o600); err != nil {
				t.Fatal(err)
			}
			if scenario == "restore" {
				restarted, _ := newTestApp(t)
				restarted.sessionStore = application.sessionStore
				if restored, err := restarted.restoreSession(); err != nil || !restored {
					t.Fatalf("restoreSession = %v, %v", restored, err)
				}
				application = restarted
			} else {
				application.handleDiskChange(doc, doc.Path)
			}
			view := ui.NewTester(application.View, 900, 600)
			t.Cleanup(view.Close)
			view.Frame()
			view.Type("X")
			view.Key(ui.Cmd, ui.KeyS)
			if data, err := os.ReadFile(path); err != nil || string(data) != "X中文" {
				t.Fatalf("saved %q, %v, want X中文", data, err)
			}
		})
	}
}
