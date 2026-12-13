package app

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/session"
)

func TestDiskChangeDialogFailureKeepsChangesUnresolved(t *testing.T) {
	for _, name := range []string{"watcher", "session restore"} {
		t.Run(name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			path := filepath.Join(t.TempDir(), "conflict.txt")
			if err := os.WriteFile(path, []byte("old version"), 0o600); err != nil {
				t.Fatal(err)
			}
			doc, err := a.documents.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			stamp := doc.Stamp
			doc.Editor.Buffer.Set("draft")
			if err := a.saveSession(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("new disk version"), 0o600); err != nil {
				t.Fatal(err)
			}
			dialogErr := errors.New("dialog unavailable")
			if name == "watcher" {
				a.windowHasFocus = func() bool { return true }
				dialogs.diskChangeError = dialogErr
				a.handleDiskChange(doc, doc.Path)
				if dialogs.diskChangePrompts != 1 || len(dialogs.errors) != 1 || doc.Stamp != stamp || !doc.IsDirty() || doc.Editor.Buffer.String() != "draft" {
					t.Fatal("failed prompt should leave the disk change unresolved and preserve the draft")
				}
				return
			}

			restored, restoreDialogs := newTestApp(t)
			restored.sessionStore = a.sessionStore
			restoreDialogs.diskChangeError = dialogErr
			if ok, err := restored.restoreSession(); !ok || err != nil || restoreDialogs.diskChangePrompts != 0 || len(restoreDialogs.errors) != 0 {
				t.Fatalf("restoreSession = (%v, %v), prompts=%d, errors=%v, want successful restore without dialogs", ok, err, restoreDialogs.diskChangePrompts, restoreDialogs.errors)
			}
			active := restored.documents.Active()
			restored.windowHasFocus = func() bool { return true }
			restored.checkActiveFile()
			if restoreDialogs.diskChangePrompts != 1 || len(restoreDialogs.errors) != 1 || restored.documents.Active() != active || active.Path != doc.Path || active.Stamp != stamp || !active.IsDirty() || active.Editor.Buffer.String() != "draft" || restored.sessionStore != a.sessionStore {
				t.Fatal("failed conflict prompt after focus should preserve the restored tab, draft, baseline and session store")
			}
		})
	}
}

func TestSessionRestoreKeepsEncodingOfCleanEmptyFile(t *testing.T) {
	a, _ := newTestApp(t)
	path := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := a.documents.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.documents.ReopenWithEncoding(doc, "UTF-16 LE"); err != nil {
		t.Fatal(err)
	}
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}

	restored, _ := newTestApp(t)
	restored.sessionStore = a.sessionStore
	if ok, err := restored.restoreSession(); err != nil || !ok {
		t.Fatalf("restoreSession = (%v, %v), want (true, nil)", ok, err)
	}
	active := restored.documents.Active()
	buffer := active.Editor.Buffer
	if active.Encoding != "UTF-16 LE" || active.IsDirty() || buffer.Len() != 0 {
		t.Errorf("restored file: encoding = %q, dirty = %v, length = %d", active.Encoding, active.IsDirty(), buffer.Len())
	}
	// 已成功读过的空文件有真实正文，外部写入后可以撤销回空白。
	if err := os.WriteFile(path, []byte{'A', 0}, 0o600); err != nil {
		t.Fatal(err)
	}
	restored.handleDiskChange(active, active.Path)
	if buffer.String() != "A" || !buffer.Undo() || buffer.Len() != 0 || !active.IsDirty() {
		t.Fatal("undo should restore the original empty file as an unsaved change")
	}
}

func TestSessionRestoreKeepsBothScrollAxes(t *testing.T) {
	original, _ := newTestApp(t)
	path := filepath.Join(t.TempDir(), "wide.txt")
	line := strings.Repeat("long text ", 45) + "\n"
	if err := os.WriteFile(path, []byte(strings.Repeat(line, 120)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := original.openDocument(nil, path, "Could not Open"); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(original.View, 900, 600)
	t.Cleanup(view.Close)
	view.Frame()
	bounds, isFound := view.Find("Textend editor")
	if !isFound {
		t.Fatal("editor not found")
	}
	view.Scroll(bounds.Center(), 0, 300)
	view.Scroll(bounds.Center(), 420, 0)
	state := original.documents.Active().Editor
	horizontal, vertical := state.ScrollX(), state.ScrollY()
	if horizontal <= 0 || vertical <= 0 {
		t.Fatalf("editor did not scroll on both axes: X=%g Y=%g", horizontal, vertical)
	}
	if err := original.saveSession(); err != nil {
		t.Fatal(err)
	}

	restarted, _ := newTestApp(t)
	restarted.sessionStore = original.sessionStore
	if isRestored, err := restarted.restoreSession(); err != nil || !isRestored {
		t.Fatalf("restoreSession = (%t, %v), want (true, nil)", isRestored, err)
	}
	restartedView := ui.NewTester(restarted.View, 900, 600)
	t.Cleanup(restartedView.Close)
	restartedView.Frame()
	state = restarted.documents.Active().Editor
	if gotX, gotY := state.ScrollX(), state.ScrollY(); gotX != horizontal || gotY != vertical {
		t.Errorf("restored scroll = (X=%g Y=%g), want (X=%g Y=%g)", gotX, gotY, horizontal, vertical)
	}
}

func TestSessionRestoreKeepsOriginalPathAfterExternalMove(t *testing.T) {
	for _, test := range []struct {
		name        string
		destination string
	}{
		{name: "same directory rename", destination: "renamed.txt"},
		{name: "cross directory move", destination: filepath.Join("other", "original.txt")},
	} {
		t.Run(test.name, func(t *testing.T) {
			const draft = "unsaved text"
			directory := t.TempDir()
			source := filepath.Join(directory, "original.txt")
			destination := filepath.Join(directory, test.destination)
			if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, []byte("saved text"), 0o600); err != nil {
				t.Fatal(err)
			}
			original, _ := newTestApp(t)
			doc, err := original.documents.Open(source)
			if err != nil {
				t.Fatal(err)
			}
			doc.Editor.Buffer.Set(draft)
			if err := original.saveSession(); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(source, destination); err != nil {
				t.Fatal(err)
			}

			restarted, _ := newTestApp(t)
			restarted.sessionStore = original.sessionStore
			if ok, err := restarted.restoreSession(); !ok || err != nil {
				t.Fatalf("restoreSession = (%v, %v), want (true, nil)", ok, err)
			}
			restored := restarted.documents.Active()
			if restored == nil || restored.Path != doc.Path || !restored.Missing {
				t.Fatal("session must restore the original path as missing")
			}
			if restarted.documents.ByPath(destination) != nil || !restored.IsDirty() || restored.Editor.Buffer.String() != draft {
				t.Fatal("session must preserve the draft on the original tab without opening the destination")
			}
		})
	}
}

// TestSessionCachesKnownMissingFiles 区分退出前已知缺失的正文和关闭期间丢失的文件。
func TestSessionCachesKnownMissingFiles(t *testing.T) {
	application, _ := newTestApp(t)
	directory := t.TempDir()
	for _, name := range []string{"before.txt", "after.txt"} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := application.documents.Open(path); err != nil {
			t.Fatal(err)
		}
	}
	tabs := application.documents.Documents()
	if err := os.Remove(tabs[0].Path); err != nil {
		t.Fatal(err)
	}
	application.handleDiskChange(tabs[0], tabs[0].Path)
	if err := application.saveSession(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tabs[1].Path); err != nil {
		t.Fatal(err)
	}

	// 连续恢复两次，确认没有正文的标签不会产生空草稿并丢失提示。
	for range 2 {
		if isRestored, err := application.restoreSession(); err != nil || !isRestored {
			t.Fatalf("restoreSession = (%v, %v)", isRestored, err)
		}
		tabs = application.documents.Documents()
		if !tabs[0].Missing || tabs[0].IsDirty() || tabs[0].HasPendingFileReadWarning || tabs[0].Editor.Buffer.String() != "original" {
			t.Fatal("the known missing file should retain its clean contents without a warning")
		}
		if !tabs[1].Missing || tabs[1].HasFileContents() || !tabs[1].HasPendingFileReadWarning {
			t.Fatal("the file lost after exit should still have no draft")
		}
		if err := application.saveSession(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionRestoreClearsMissingTabWhenFileReappears(t *testing.T) {
	const name = "deleted.txt"
	const text = "file content"
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	original, _ := newTestApp(t)
	if _, err := original.documents.Open(path); err != nil {
		t.Fatal(err)
	}
	if err := original.saveSession(); err != nil {
		t.Fatal(err)
	}

	// 只比较同一标签文字区域，忽略编辑器内容变化。
	labelPixels := func(tester *ui.Tester) []byte {
		t.Helper()
		bounds, ok := tester.Find(name)
		if !ok {
			t.Fatalf("tab label %q missing", name)
		}
		area := image.Rect(int(bounds.X), int(bounds.Y), int(bounds.X+bounds.W), int(bounds.Y+bounds.H))
		label := image.NewRGBA(area)
		draw.Draw(label, area, tester.Image(), area.Min, draw.Src)
		return label.Pix
	}
	originalView := ui.NewTester(original.View, 900, 600)
	beforeDeletion := labelPixels(originalView)
	originalView.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	restored, _ := newTestApp(t)
	hub := newFakeWatcherHub()
	restored.watchFile = hub.watch
	restored.sessionStore = original.sessionStore
	if ok, err := restored.restoreSession(); err != nil || !ok {
		t.Fatalf("restoreSession = (%v, %v), want (true, nil)", ok, err)
	}
	doc := restored.documents.Active()
	if !doc.Missing {
		t.Fatal("restored tab is not marked Missing")
	}
	restoredView := ui.NewTester(restored.View, 900, 600)
	t.Cleanup(restoredView.Close)
	if bytes.Equal(labelPixels(restoredView), beforeDeletion) {
		t.Fatal("missing tab label did not show a strikethrough")
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, doc.Path)
	restoredView.Frame()
	if doc.Missing || doc.IsDirty() || doc.Editor.Buffer.String() != text {
		t.Errorf("reappeared file: missing = %v, dirty = %v, text = %q", doc.Missing, doc.IsDirty(), doc.Editor.Buffer.String())
	}
	if doc.Editor.Buffer.CanUndo() {
		t.Error("first load should not add the missing file's placeholder to undo history")
	}
	if !bytes.Equal(labelPixels(restoredView), beforeDeletion) {
		t.Error("tab label still shows a strikethrough after the file reappeared")
	}
}

func TestSessionRestorePromptsOnMissingTabActivation(t *testing.T) {
	for _, test := range []struct {
		name        string
		choice      fileReadChoice
		hasReturned bool
		isDirectory bool
	}{
		{name: "keep open", choice: fileReadKeepOpen},
		{name: "close tab", choice: fileReadCloseTab},
		{name: "file returns before activation", hasReturned: true},
		{name: "same-name directory", isDirectory: true, choice: fileReadKeepOpen},
		{name: "file replaces directory before activation", hasReturned: true, isDirectory: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			const text = "saved contents"
			path := filepath.Join(t.TempDir(), "missing.txt")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			original, _ := newTestApp(t)
			doc, err := original.documents.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := original.documents.New(); err != nil {
				t.Fatal(err)
			}
			if err := original.saveSession(); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if test.isDirectory {
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			}

			restored, dialogs := newTestApp(t)
			hub := newFakeWatcherHub()
			restored.watchFile = hub.watch
			restored.sessionStore = original.sessionStore
			if ok, err := restored.restoreSession(); !ok || err != nil {
				t.Fatalf("restoreSession = (%v, %v), want (true, nil)", ok, err)
			}
			missing := restored.documents.ByPath(doc.Path)
			other := restored.documents.Active()
			if missing == nil || !missing.Missing || missing.Editor.ReadOnly || missing == other || missing.Editor.Buffer.String() != "" {
				t.Fatal("the missing file should restore as an empty background tab")
			}
			restored.windowHasFocus = func() bool { return true }
			restored.checkActiveFile()
			if len(dialogs.fileReadPrompts) != 0 {
				t.Fatal("a background tab should not prompt")
			}

			if test.hasReturned {
				if test.isDirectory {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			dialogs.fileReadChoice = test.choice
			restored.documents.Activate(missing)
			if test.hasReturned {
				if len(dialogs.fileReadPrompts) != 0 || missing.Missing || missing.Editor.Buffer.String() != text {
					t.Fatal("activation should load the returned file without showing a warning")
				}
				return
			}
			if len(dialogs.fileReadPrompts) != 1 || dialogs.fileReadPrompts[0] {
				t.Fatal("activation should offer Close Tab and Keep Open for the missing file")
			}
			if test.choice == fileReadCloseTab {
				if restored.documents.Contains(missing) || restored.documents.Active() != other || hub.callbacks[doc.Path] != nil {
					t.Fatal("Close Tab should close the missing tab and stop watching it")
				}
				return
			}
			restored.documents.Activate(other)
			restored.documents.Activate(missing)
			if restored.documents.Active() != missing || !missing.Missing || len(dialogs.fileReadPrompts) != 1 {
				t.Fatal("Keep Open should retain the missing tab without prompting again")
			}
			if test.isDirectory {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				hub.notify(t, doc.Path)
				if missing.Missing || missing.Editor.Buffer.String() != text {
					t.Fatal("the watcher should reload the file into the original missing tab")
				}
			}
		})
	}
}

func TestSessionRestorePreservesUnreadableDraft(t *testing.T) {
	for _, test := range []struct {
		name            string
		hotExit         string
		isWindowClose   bool
		isSessionEnding bool
	}{
		{name: "quit", hotExit: "onExit"},
		{name: "window close", hotExit: "onExit", isWindowClose: true},
		{name: "window close with hot exit", hotExit: "onExitAndWindowClose", isWindowClose: true},
		{name: "system session ending", hotExit: "onExit", isSessionEnding: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			original, _ := newTestApp(t)
			drafts := []string{"first unsaved edit", "second unsaved edit"}
			directory := t.TempDir()
			for index, draft := range drafts {
				path := filepath.Join(directory, []string{"first.txt", "second.txt"}[index])
				if err := os.WriteFile(path, []byte("saved text"), 0o600); err != nil {
					t.Fatal(err)
				}
				doc, err := original.documents.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				doc.Editor.Buffer.Set(draft)
			}
			if err := original.saveSession(); err != nil {
				t.Fatal(err)
			}
			store := original.sessionStore
			indexPath := filepath.Join(store.Dir, "index.gob")
			originalIndex, err := os.ReadFile(indexPath)
			if err != nil {
				t.Fatal(err)
			}
			state, err := store.Load()
			if err != nil || state == nil || len(state.Tabs) != len(drafts) {
				t.Fatalf("Load saved drafts = (%+v, %v), want two tabs", state, err)
			}
			// 用目录占住第二份草稿路径，在各平台稳定触发读取失败。
			unreadable := filepath.Join(store.Dir, "drafts", state.Tabs[1].DraftID)
			backup := filepath.Join(directory, "second-draft-backup")
			if err := os.Rename(unreadable, backup); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(unreadable, 0o700); err != nil {
				t.Fatal(err)
			}

			restarted, dialogs := newTestApp(t)
			restarted.documents.Reset()
			restarted.sessionStore = store
			settings := []byte(`{"files":{"hotExit":"` + test.hotExit + `"}}`)
			if err := os.WriteFile(restarted.settings.FilePath(), settings, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := restarted.settings.Load(); err != nil {
				t.Fatal(err)
			}
			if ok, err := restarted.restoreSession(); err == nil || ok {
				t.Errorf("restore with unreadable draft = (%v, %v), want (false, error)", ok, err)
			}
			if count := len(restarted.documents.Documents()); count != 0 {
				t.Errorf("restore with unreadable draft opened %d tabs, want 0", count)
			}
			restarted.prepareStartup()
			closeWasCanceled := func() bool {
				if test.isWindowClose {
					event := &mygo.CloseEvent{}
					restarted.onWindowClose(event, false)
					return event.DefaultPrevented()
				}
				event := &mygo.QuitEvent{SessionEnding: test.isSessionEnding}
				restarted.onBeforeQuit(event)
				return event.DefaultPrevented()
			}
			if !test.isSessionEnding {
				restarted.documents.Active().Editor.Buffer.Set("new edit")
				dialogs.closeChoices = []closeChoice{closeCancel, closeDontSave}
				if !closeWasCanceled() || len(dialogs.closeChoices) != 1 {
					t.Error("new edits should still get a close confirmation after restore failure")
				}
			}
			if closeWasCanceled() || len(dialogs.closeChoices) != 0 {
				t.Error("close did not finish after confirming discard")
			}
			if test.isWindowClose {
				restarted.onWindowClosed()
				if doc := restarted.documents.Active(); !doc.IsBlankUntitled() {
					t.Errorf("window close kept discarded tab %+v", doc)
				}
			}

			if data, err := os.ReadFile(indexPath); err != nil || !bytes.Equal(data, originalIndex) {
				t.Errorf("session index changed after failed restore, read error = %v", err)
			}
			if draft, err := store.ReadDraft(state.Tabs[0].DraftID); err != nil || draft != drafts[0] {
				t.Errorf("readable draft = (%q, %v), want %q", draft, err, drafts[0])
			}
			if err := os.Remove(unreadable); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(backup, unreadable); err != nil {
				t.Fatal(err)
			}
			recovered, _ := newTestApp(t)
			recovered.sessionStore = store
			if ok, err := recovered.restoreSession(); err != nil || !ok {
				t.Fatalf("restore after repairing draft = (%v, %v), want (true, nil)", ok, err)
			}
			tabs := recovered.documents.Documents()
			if len(tabs) != len(drafts) {
				t.Fatalf("recovered %d tabs, want %d", len(tabs), len(drafts))
			}
			for index, doc := range tabs {
				if got := doc.Editor.Buffer.String(); got != drafts[index] || !doc.IsDirty() {
					t.Errorf("recovered tab %d: text = %q, dirty = %v, want %q and dirty", index, got, doc.IsDirty(), drafts[index])
				}
			}
		})
	}
}

// TestSessionRestoreRejectsPathCollision 验证两个路径变成同一目标后，恢复失败仍保留两份草稿。
func TestSessionRestoreRejectsPathCollision(t *testing.T) {
	original, _ := newTestApp(t)
	directory := t.TempDir()
	paths := []string{filepath.Join(directory, "a.txt"), filepath.Join(directory, "b.txt")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("saved"), 0o600); err != nil {
			t.Fatal(err)
		}
		doc, err := original.documents.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		doc.Editor.Buffer.Set("draft " + filepath.Base(path))
	}
	if err := original.saveSession(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths[1]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(paths[0], paths[1]); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a symlink: %v", err)
		}
		t.Fatal(err)
	}
	restarted, _ := newTestApp(t)
	restarted.sessionStore = original.sessionStore
	if isRestored, err := restarted.restoreSession(); isRestored || err == nil || restarted.sessionStore != nil {
		t.Fatalf("restoreSession = (%t, %v), want a failed restore with session writes disabled", isRestored, err)
	}
	restarted.resetDocuments()
	if err := restarted.saveSession(); err != nil {
		t.Fatal(err)
	}
	state, err := original.sessionStore.Load()
	if err != nil || state == nil || len(state.Tabs) != len(paths) {
		t.Fatalf("original session = (%v, %v)", state, err)
	}
	for index, tab := range state.Tabs {
		if text, err := original.sessionStore.ReadDraft(tab.DraftID); err != nil || text != "draft "+filepath.Base(paths[index]) {
			t.Errorf("draft %d = (%q, %v)", index, text, err)
		}
	}
}

func TestSessionRestorePreservesDraftWhenDiskReadFails(t *testing.T) {
	const draftText = "unsaved edits"
	const diskText = "saved text"
	directory := t.TempDir()
	draftPath := filepath.Join(directory, "draft.txt")
	cleanPath := filepath.Join(directory, "clean.txt")
	for _, path := range []string{draftPath, cleanPath} {
		if err := os.WriteFile(path, []byte(diskText), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	original, _ := newTestApp(t)
	draft, err := original.documents.Open(draftPath)
	if err != nil {
		t.Fatal(err)
	}
	draft.Editor.Buffer.Set(draftText)
	clean, err := original.documents.Open(cleanPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := original.saveSession(); err != nil {
		t.Fatal(err)
	}

	restarted, _ := newTestApp(t)
	restarted.sessionStore = original.sessionStore
	restarted.readFile = func(path string) ([]byte, error) {
		if path == clean.Path {
			return nil, io.ErrUnexpectedEOF
		}
		return os.ReadFile(path)
	}
	if ok, err := restarted.restoreSession(); ok || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("restore after disk read failure = (%t, %v), want (false, %v)", ok, err, io.ErrUnexpectedEOF)
	}
	// Run 清空部分恢复的标签，再以空白标签启动。
	restarted.resetDocuments()
	restarted.prepareStartup()
	quit := &mygo.QuitEvent{}
	restarted.onBeforeQuit(quit)
	if quit.DefaultPrevented() {
		t.Fatal("the app could not quit after the failed restore")
	}

	recovered, _ := newTestApp(t)
	recovered.sessionStore = original.sessionStore
	if ok, err := recovered.restoreSession(); !ok || err != nil {
		t.Fatalf("restore after disk read recovers = (%t, %v), want (true, nil)", ok, err)
	}
	tabs := recovered.documents.Documents()
	if len(tabs) != 2 || tabs[0].Path != draft.Path || tabs[1].Path != clean.Path {
		t.Fatal("quitting after the read error did not preserve the original session")
	}
	if got := tabs[0].Editor.Buffer.String(); got != draftText || !tabs[0].IsDirty() {
		t.Errorf("restored draft = %q, dirty = %t, want %q and dirty", got, tabs[0].IsDirty(), draftText)
	}
	if got := tabs[1].Editor.Buffer.String(); got != diskText || tabs[1].IsDirty() {
		t.Errorf("restored file = %q, dirty = %t, want %q and clean", got, tabs[1].IsDirty(), diskText)
	}
}

func TestSessionRestoresLockedContents(t *testing.T) {
	for _, test := range []struct {
		name        string
		isDirty     bool
		wasLocked   bool
		cachedText  string
		shouldClose bool
	}{
		{name: "cached clean document", wasLocked: true, cachedText: "baseline"},
		{name: "dirty document", isDirty: true, cachedText: "draft"},
		{name: "intentionally emptied draft", isDirty: true},
		{name: "keep open without cached contents"},
		{name: "close tab without cached contents", shouldClose: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			original, _ := newTestApp(t)
			path := filepath.Join(t.TempDir(), "permission.txt")
			if err := os.WriteFile(path, []byte("baseline"), 0o600); err != nil {
				t.Fatal(err)
			}
			doc, err := original.documents.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if test.isDirty {
				doc.Editor.Buffer.Set(test.cachedText)
			}
			if test.wasLocked {
				doc.SetAccessLocked(true)
			}
			if err := original.saveSession(); err != nil {
				t.Fatal(err)
			}
			removeReadPermission(t, path)

			restored, dialogs := newTestApp(t)
			hub := newFakeWatcherHub()
			restored.watchFile = hub.watch
			restored.sessionStore = original.sessionStore
			if ok, err := restored.restoreSession(); !ok || err != nil {
				t.Fatalf("restoreSession = (%v, %v)", ok, err)
			}
			locked := restored.documents.Active()
			hasContents := test.wasLocked || test.isDirty
			if locked == nil || !locked.Editor.ReadOnly || locked.Missing || locked.IsDirty() != test.isDirty || locked.Editor.Buffer.String() != test.cachedText || locked.CanSaveAs() != hasContents {
				t.Fatalf("restored document = %+v, want a locked document with only its available cached contents", locked)
			}
			if test.shouldClose {
				dialogs.fileReadChoice = fileReadCloseTab
			}
			dialogs.closeChoices = []closeChoice{closeCancel}
			if len(dialogs.fileReadPrompts) != 0 || !locked.HasPendingFileReadWarning {
				t.Fatal("restoring a locked tab should defer its warning until the window is focused")
			}
			restored.windowHasFocus = func() bool { return true }
			for range 2 {
				restored.checkActiveFile()
			}
			if len(dialogs.fileReadPrompts) != 1 || dialogs.fileReadPrompts[0] != hasContents || locked.HasPendingFileReadWarning || len(dialogs.closeChoices) != 1 || dialogs.saveDefaultPath != "" {
				t.Fatal("the warning should reflect available contents and appear once without another prompt")
			}
			if test.shouldClose {
				tabs := restored.documents.Documents()
				if len(tabs) != 1 || !tabs[0].IsBlankUntitled() || restored.documents.Active() != tabs[0] || hub.unwatched[locked.Path] != 1 || hub.callbacks[locked.Path] != nil {
					t.Fatal("closing the restored tab should stop its watcher and activate a fresh blank tab")
				}
				return
			}
			if restored.documents.Active() != locked || !locked.Editor.ReadOnly || hub.callbacks[locked.Path] == nil {
				t.Fatal("keeping the restored tab open should preserve its lock and watcher")
			}
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			hub.notify(t, locked.Path)
			wantText := "baseline"
			if test.isDirty {
				wantText = test.cachedText
			}
			if locked.Editor.ReadOnly || locked.HasPendingFileReadWarning || locked.Editor.Buffer.String() != wantText || locked.IsDirty() != test.isDirty || dialogs.diskChangePrompts != 0 {
				t.Fatalf("readable document: text=%q, dirty=%v, locked=%v, disk prompts=%d", locked.Editor.Buffer.String(), locked.IsDirty(), locked.Editor.ReadOnly, dialogs.diskChangePrompts)
			}
			if !hasContents && locked.Editor.Buffer.CanUndo() {
				t.Error("first load should not add the unreadable file's placeholder to undo history")
			}
		})
	}
}

// TestWindowCloseCancelsThemePreview 验证成功关窗后复用 Esc 的清理，取消关窗时保留预览。
func TestWindowCloseCancelsThemePreview(t *testing.T) {
	for _, hotExit := range []string{"onExit", "onExitAndWindowClose"} {
		t.Run(hotExit, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			config := []byte(`{"theme":"ayu-mirage","files":{"hotExit":"` + hotExit + `"}}`)
			if err := os.WriteFile(application.settings.FilePath(), config, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := application.settings.Load(); err != nil {
				t.Fatal(err)
			}
			application.documents.Active().Editor.Buffer.Set("draft")
			application.openPalette()
			application.applyThemeVariant("ayu-dark")

			if hotExit == "onExit" {
				dialogs.closeChoices = []closeChoice{closeCancel}
				event := &mygo.CloseEvent{}
				application.onWindowClose(event, false)
				if !event.DefaultPrevented() || application.theme.ID != "ayu-dark" || application.overlaySignal.Peek() != overlayPalette {
					t.Fatal("canceling window close should keep the theme preview and palette")
				}
				dialogs.closeChoices = []closeChoice{closeDontSave}
			}

			event := &mygo.CloseEvent{}
			application.onWindowClose(event, false)
			if event.DefaultPrevented() {
				t.Fatal("window close was unexpectedly prevented")
			}
			application.onWindowClosed()
			if theme, overlay := application.theme.ID, application.overlaySignal.Peek(); theme != "ayu-mirage" || overlay != overlayNone {
				t.Errorf("after window close: theme = %q, overlay = %v, want ayu-mirage and no overlay", theme, overlay)
			}
		})
	}
}

func TestWindowCloseHotExitPolicy(t *testing.T) {
	for _, test := range []struct {
		name        string
		hotExit     string
		isAppQuit   bool
		wantSession bool
	}{
		{name: "Windows and Linux default", hotExit: "onExit", isAppQuit: true, wantSession: true},
		{name: "Windows and Linux onExitAndWindowClose", hotExit: "onExitAndWindowClose", isAppQuit: true, wantSession: true},
		{name: "Windows and Linux off", hotExit: "off", isAppQuit: true},
		{name: "macOS default", hotExit: "onExit"},
		{name: "macOS onExitAndWindowClose", hotExit: "onExitAndWindowClose", wantSession: true},
		{name: "macOS off", hotExit: "off"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			config := []byte(`{"files":{"hotExit":"` + test.hotExit + `"}}`)
			if err := os.WriteFile(a.settings.FilePath(), config, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := a.settings.Load(); err != nil {
				t.Fatal(err)
			}
			if err := a.saveSession(); err != nil {
				t.Fatal(err)
			}
			const draft = "unsaved contents"
			doc := a.documents.Active()
			doc.Editor.Buffer.Set(draft)
			dialogs.closeChoices = []closeChoice{closeCancel}
			closeEvent := &mygo.CloseEvent{}
			a.onWindowClose(closeEvent, test.isAppQuit)
			if test.wantSession {
				if len(dialogs.closeChoices) != 1 {
					t.Fatal("Hot Exit should not ask whether to save the draft")
				}
			} else {
				if !closeEvent.DefaultPrevented() || len(dialogs.closeChoices) != 0 || a.isSessionHandled || a.isQuitting ||
					a.documents.Active() != doc || doc.Editor.Buffer.String() != draft {
					t.Fatal("Cancel should keep the window and its unsaved text open")
				}
				dialogs.closeChoices = []closeChoice{closeDontSave}
				closeEvent = &mygo.CloseEvent{}
				a.onWindowClose(closeEvent, test.isAppQuit)
				if len(dialogs.closeChoices) != 0 {
					t.Fatal("closing without Hot Exit should confirm the unsaved tab")
				}
			}
			if closeEvent.DefaultPrevented() || !a.isSessionHandled || a.isQuitting != test.isAppQuit {
				t.Fatal("closing the window should use the selected application or window policy")
			}
			beforeClosed, err := a.sessionStore.Load()
			if err != nil {
				t.Fatal(err)
			}
			a.onWindowClosed()
			if test.isAppQuit {
				// MyGo 在关闭窗口后发送退出事件，不能再次保存或询问。
				quitEvent := &mygo.QuitEvent{}
				dialogs.closeChoices = []closeChoice{closeCancel}
				a.onBeforeQuit(quitEvent)
				if quitEvent.DefaultPrevented() || len(dialogs.closeChoices) != 1 {
					t.Fatal("the subsequent quit event should not repeat the close confirmation")
				}
			} else if test.wantSession {
				if a.documents.Active() != doc {
					t.Fatal("macOS Dock reopen should keep the tab when window-close Hot Exit is enabled")
				}
			} else if !a.documents.Active().IsBlankUntitled() {
				t.Fatal("macOS Dock reopen should start with a blank tab")
			}

			saved, err := a.sessionStore.Load()
			if err != nil {
				t.Fatal(err)
			}
			if !test.wantSession {
				if saved != nil {
					t.Fatal("the previous session should be cleared when closing without Hot Exit")
				}
				return
			}
			if beforeClosed == nil || saved == nil || len(beforeClosed.Tabs) != 1 || len(saved.Tabs) != 1 ||
				saved.Tabs[0].DraftID != beforeClosed.Tabs[0].DraftID {
				t.Fatal("the session should be saved exactly once before the window closes")
			}
			reopened, _ := newTestApp(t)
			reopened.sessionStore = a.sessionStore
			if ok, err := reopened.restoreSession(); !ok || err != nil {
				t.Fatalf("restoreSession = (%v, %v)", ok, err)
			}
			if restored := reopened.documents.Active(); restored.Editor.Buffer.String() != draft || !restored.IsDirty() {
				t.Fatal("restarting should restore the unsaved draft")
			}
		})
	}
}

func TestSessionEndingRespectsHotExitOff(t *testing.T) {
	application, dialogs := newTestApp(t)
	settings := []byte(`{"files":{"hotExit":"off"}}`)
	if err := os.WriteFile(application.settings.FilePath(), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := application.settings.Load(); err != nil {
		t.Fatal(err)
	}
	application.documents.Active().Editor.Buffer.Set("unsaved edit")
	dialogs.closeChoices = []closeChoice{closeCancel}
	sessionDir := application.sessionStore.Dir

	quit := &mygo.QuitEvent{SessionEnding: true}
	application.onBeforeQuit(quit)
	if quit.DefaultPrevented() || len(dialogs.closeChoices) != 1 {
		t.Error("system session ending initiated a close confirmation")
	}
	if _, err := os.Stat(sessionDir); !os.IsNotExist(err) {
		t.Errorf("session directory after system session ending should not exist, stat error = %v", err)
	}

	windowClose := &mygo.CloseEvent{}
	application.onWindowClose(windowClose, true)
	if windowClose.DefaultPrevented() || len(dialogs.closeChoices) != 1 {
		t.Error("window close during system session ending initiated a close confirmation")
	}
	if _, err := os.Stat(sessionDir); !os.IsNotExist(err) {
		t.Errorf("session directory after window close should not exist, stat error = %v", err)
	}
}

func TestSessionCloseStopsWhenClearingFails(t *testing.T) {
	for _, name := range []string{"quit with hot exit off", "window close"} {
		t.Run(name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			doc := a.documents.Active()
			doc.Editor.Buffer.Set("draft")
			if err := a.saveSession(); err != nil {
				t.Fatal(err)
			}
			directory := a.sessionStore.Dir
			if err := os.Chmod(directory, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(directory, 0o700); err != nil {
					t.Error(err)
				}
			})
			if file, err := os.CreateTemp(directory, "probe-"); err == nil {
				_ = file.Close()
				t.Skip("directory permission bits do not prevent writing")
			} else if !errors.Is(err, os.ErrPermission) {
				t.Fatal(err)
			}
			dialogs.closeChoices = []closeChoice{closeDontSave}
			var isPrevented bool
			if name == "window close" {
				event := &mygo.CloseEvent{}
				a.onWindowClose(event, false)
				isPrevented = event.DefaultPrevented()
			} else {
				settings := []byte(`{"files":{"hotExit":"off"}}`)
				if err := os.WriteFile(a.settings.FilePath(), settings, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := a.settings.Load(); err != nil {
					t.Fatal(err)
				}
				event := &mygo.QuitEvent{}
				a.onBeforeQuit(event)
				isPrevented = event.DefaultPrevented()
			}
			if !isPrevented || a.isSessionHandled || a.isQuitting || len(dialogs.errors) != 1 || a.documents.Active() != doc || doc.Editor.Buffer.String() != "draft" || !doc.IsDirty() {
				t.Fatalf("clearing failure should keep the app and draft open, prevented=%v errors=%v", isPrevented, dialogs.errors)
			}
		})
	}
}

func TestSessionRestorePreservesBlankAndCleanTabs(t *testing.T) {
	a, _ := newTestApp(t)
	cleanPath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(cleanPath, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 先写入临时内容，避免打开文件时复用第一个空白标签。
	a.documents.Active().Editor.Buffer.Set("temp")
	if _, err := a.documents.Open(cleanPath); err != nil {
		t.Fatal(err)
	}
	tabs := a.documents.Documents()
	tabs[0].Editor.Buffer.Reset("")
	if err := a.saveSession(); err != nil {
		t.Fatalf("saveSession: %v", err)
	}

	a2, _ := newTestApp(t)
	a2.sessionStore = a.sessionStore
	restored, err := a2.restoreSession()
	if err != nil || !restored {
		t.Fatalf("restoreSession = (%v, %v), want (true, nil)", restored, err)
	}
	restoredTabs := a2.documents.Documents()
	if len(restoredTabs) != 2 {
		t.Fatalf("restored tabs = %d, want 2", len(restoredTabs))
	}
	for index, tab := range tabs {
		if got := restoredTabs[index].TabID; got == "" || got != tab.TabID {
			t.Errorf("restored tab %d ID = %q, want %q", index, got, tab.TabID)
		}
	}
	if !restoredTabs[0].IsBlankUntitled() {
		t.Errorf("tab 0 = %+v, want blank untitled", restoredTabs[0])
	}
	if restoredTabs[1].Path != tabs[1].Path {
		t.Errorf("tab 1 path = %q, want %q", restoredTabs[1].Path, tabs[1].Path)
	}
}

// TestSessionTabIDSurvivesDraftChanges 验证两个同名标签重排、更新草稿和恢复后各自保留身份。
func TestSessionTabIDSurvivesDraftChanges(t *testing.T) {
	application, _ := newTestApp(t)
	first := application.documents.Active()
	first.Editor.Buffer.Set("first")
	second, err := application.documents.New()
	if err != nil {
		t.Fatal(err)
	}
	second.Editor.Buffer.Set("second")
	firstID, secondID := first.TabID, second.TabID
	if firstID == "" || secondID == "" || firstID == secondID {
		t.Fatal("untitled tabs must have distinct IDs before saving")
	}
	if err := application.saveSession(); err != nil {
		t.Fatal(err)
	}
	application.documents.Reorder([]int{0}, 2)
	first.Editor.Buffer.Set("updated")
	if err := application.saveSession(); err != nil {
		t.Fatal(err)
	}
	restarted, _ := newTestApp(t)
	restarted.sessionStore = application.sessionStore
	if isRestored, err := restarted.restoreSession(); err != nil || !isRestored {
		t.Fatalf("restoreSession = (%t, %v)", isRestored, err)
	}
	tabs := restarted.documents.Documents()
	if len(tabs) != 2 || tabs[0].TabID != secondID || tabs[1].TabID != firstID {
		t.Fatal("restoring reordered tabs lost their original IDs")
	}
	if tabs[0].Editor.Buffer.String() != "second" || tabs[1].Editor.Buffer.String() != "updated" {
		t.Fatal("restored tabs must reference their latest drafts")
	}
}

// TestSessionRejectsInvalidTabs 验证损坏的索引不会覆盖当前标签或原会话。
func TestSessionRejectsInvalidTabs(t *testing.T) {
	for _, test := range []struct {
		name string
		tab  session.Tab
	}{
		{"missing ID", session.Tab{Encoding: "UTF-8"}},
		{"duplicate ID", session.Tab{TabID: "first", Encoding: "UTF-8"}},
		{"missing encoding", session.Tab{TabID: "second"}},
		{"unknown encoding", session.Tab{TabID: "second", Encoding: "unknown"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			application, _ := newTestApp(t)
			original := application.documents.Active()
			tabs := []session.Tab{{TabID: "first", Encoding: "UTF-8"}, test.tab}
			if err := application.sessionStore.Save(session.State{Tabs: tabs}); err != nil {
				t.Fatal(err)
			}
			if isRestored, err := application.restoreSession(); isRestored || err == nil {
				t.Fatalf("restoreSession = (%t, %v), want an invalid tab error", isRestored, err)
			}
			if application.sessionStore != nil || application.documents.Active() != original {
				t.Fatal("invalid session must disable writes and leave the active tab intact")
			}
		})
	}
}

func TestSessionRestoreDiskSyncAndMissing(t *testing.T) {
	a, _ := newTestApp(t)
	dir := t.TempDir()
	path1 := filepath.Join(dir, "dirty_conflict.txt")
	path2 := filepath.Join(dir, "dirty_match.txt")
	path3 := filepath.Join(dir, "deleted.txt")
	for _, p := range []string{path1, path2, path3} {
		if err := os.WriteFile(p, []byte("initial"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := a.documents.Open(p); err != nil {
			t.Fatal(err)
		}
	}
	tabs := a.documents.Documents()
	tabs[0].Editor.Buffer.Set("draft 1")
	tabs[1].Editor.Buffer.Set("matched text")
	tabs[2].Editor.Buffer.Set("draft 3")
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}

	// 应用关闭后，第一个文件只变更内容，第二个文件与草稿一致，第三个文件被删除。
	const external = "changed"
	if err := os.WriteFile(tabs[0].Path, []byte(external), 0o644); err != nil {
		t.Fatal(err)
	}
	modified := time.Unix(0, tabs[0].Stamp.ModTime)
	if err := os.Chtimes(tabs[0].Path, modified, modified); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tabs[1].Path, []byte("matched text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tabs[2].Path); err != nil {
		t.Fatal(err)
	}

	a2, d2 := newTestApp(t)
	hub := newFakeWatcherHub()
	a2.watchFile = hub.watch
	a2.sessionStore = a.sessionStore
	d2.diskChangeChoices = []diskChangeChoice{diskChangeKeepChanges}
	restored, err := a2.restoreSession()
	if err != nil || !restored {
		t.Fatalf("restoreSession = (%v, %v)", restored, err)
	}
	if d2.diskChangePrompts != 0 {
		t.Fatalf("diskChangePrompts on restore = %d, want none before window focus and tab activation", d2.diskChangePrompts)
	}
	rt := a2.documents.Documents()
	if len(rt) != 3 {
		t.Fatalf("restored tabs = %d, want 3", len(rt))
	}
	if rt[0].Editor.Buffer.String() != "draft 1" || rt[0].Stamp != tabs[0].Stamp || !rt[0].IsDirty() {
		t.Errorf("restored tab 0 should keep its draft and baseline before activation: text=%q dirty=%v", rt[0].Editor.Buffer.String(), rt[0].IsDirty())
	}
	if rt[1].IsDirty() || rt[1].Stamp.Hash != sha256.Sum256([]byte("matched text")) {
		t.Errorf("tab 1 matching disk should be clean: dirty=%v", rt[1].IsDirty())
	}
	if !rt[2].Missing {
		t.Errorf("tab 2 deleted on disk should be marked Missing")
	}
	a2.windowHasFocus = func() bool { return true }
	a2.checkActiveFile()
	if a2.documents.Active() != rt[2] || d2.diskChangePrompts != 0 || len(d2.fileReadPrompts) != 0 {
		t.Fatal("focusing the missing tab with a draft should show neither a read warning nor another tab's conflict")
	}
	a2.documents.Activate(rt[0])
	if d2.diskChangePrompts != 1 || rt[0].Stamp.Hash != sha256.Sum256([]byte(external)) || rt[0].Editor.Buffer.String() != "draft 1" || !rt[0].IsDirty() {
		t.Errorf("tab 0 after Keep Changes: prompts=%d text=%q dirty=%v", d2.diskChangePrompts, rt[0].Editor.Buffer.String(), rt[0].IsDirty())
	}
	if err := os.WriteFile(rt[2].Path, []byte("initial"), 0o644); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, rt[2].Path)
	if rt[2].Missing || !rt[2].IsDirty() || rt[2].Editor.Buffer.String() != "draft 3" || d2.diskChangePrompts != 1 {
		t.Errorf("tab 2 after original file reappears: missing=%v dirty=%v text=%q prompts=%d", rt[2].Missing, rt[2].IsDirty(), rt[2].Editor.Buffer.String(), d2.diskChangePrompts)
	}
}
