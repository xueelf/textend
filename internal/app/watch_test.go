package app

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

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
	if err := os.WriteFile(rawPath, []byte("saved\r\nline\rtext"), 0o644); err != nil {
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

	// 4. 磁盘和编辑器都有修改时，选择 Reload 丢弃本地修改并加载磁盘内容。
	targetTab.Editor.Buffer.Set("unsaved edit")
	d.diskChangeChoices = []diskChangeChoice{diskChangeReload}
	if err := os.WriteFile(canonicalPath, []byte("reloaded disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, canonicalPath)
	if d.diskChangePrompts != 2 || targetTab.IsDirty() || targetTab.Editor.Buffer.String() != "reloaded disk" {
		t.Errorf("after Reload: prompts=%d dirty=%v text=%q", d.diskChangePrompts, targetTab.IsDirty(), targetTab.Editor.Buffer.String())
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
