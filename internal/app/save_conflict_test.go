package app

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSaveChecksDiskBeforeWatcherDispatch(t *testing.T) {
	const baseline = "original text"
	const draft = "Textend draft"
	const external = "a newer text!"
	modifiedAt := time.Unix(1_700_000_000, 0)
	for _, test := range []struct {
		name            string
		diskText        string
		choice          diskChangeChoice
		wantBuffer      string
		wantPromptCount int
		isDirty         bool
		isRecreated     bool
	}{
		{name: "Reload", diskText: external, choice: diskChangeReload, wantBuffer: external, wantPromptCount: 1},
		{name: "Keep Changes", diskText: external, choice: diskChangeKeepChanges, wantBuffer: draft, wantPromptCount: 1, isDirty: true},
		{name: "disk text already matches", diskText: draft, wantBuffer: draft},
		{name: "file recreated before notification", diskText: external, choice: diskChangeKeepChanges, wantBuffer: draft, wantPromptCount: 1, isDirty: true, isRecreated: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			application.windowHasFocus = func() bool { return true }
			watcher := newFakeWatcherHub()
			application.watchFile = watcher.watch
			dialogs.diskChangeChoices = []diskChangeChoice{test.choice}

			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte(baseline), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
				t.Fatal(err)
			}
			if err := application.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			document := application.documents.Active()
			document.Editor.Buffer.Set(draft)
			if test.isRecreated {
				if err := os.Remove(document.Path); err != nil {
					t.Fatal(err)
				}
				watcher.notify(t, document.Path)
				if !document.Missing {
					t.Fatal("deleted file should mark the tab missing")
				}
			}
			if err := os.WriteFile(path, []byte(test.diskText), 0o600); err != nil {
				t.Fatal(err)
			}
			// 外部更新保持相同大小和修改时间，保存仍应检查正文。
			if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
				t.Fatal(err)
			}

			assertDiskText := func(want string) {
				t.Helper()
				got, err := os.ReadFile(path)
				if err != nil || string(got) != want {
					t.Errorf("disk = (%q, %v), want (%q, nil)", got, err, want)
				}
			}
			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			tester.Frame()
			tester.Key(ui.Cmd, ui.KeyS)
			if document.Missing || dialogs.saveDefaultPath != "" {
				t.Errorf("saving the existing file: missing = %v, Save As path = %q", document.Missing, dialogs.saveDefaultPath)
			}
			assertDiskText(test.diskText)
			if info, err := os.Stat(path); err != nil {
				t.Error(err)
			} else if !info.ModTime().Equal(modifiedAt) {
				t.Errorf("first save changed disk modification time to %v", info.ModTime())
			}
			if text, isDirty := document.Editor.Buffer.String(), document.IsDirty(); text != test.wantBuffer || isDirty != test.isDirty {
				t.Errorf("after first save, buffer = %q, dirty = %t, want %q and %t", text, isDirty, test.wantBuffer, test.isDirty)
			}
			if dialogs.diskChangePrompts != test.wantPromptCount || len(dialogs.errors) != 0 {
				t.Errorf("first save prompts = %d, errors = %v, want %d disk prompts only", dialogs.diskChangePrompts, dialogs.errors, test.wantPromptCount)
			}

			if test.isDirty {
				tester.Key(ui.Cmd, ui.KeyS)
				assertDiskText(draft)
				if document.IsDirty() {
					t.Error("second save after Keep Changes left the buffer dirty")
				}
			}
			watcher.notify(t, document.Path)
			if dialogs.diskChangePrompts != test.wantPromptCount || len(dialogs.errors) != 0 {
				t.Errorf("after subsequent save/watch, prompts = %d, errors = %v, want %d disk prompts only", dialogs.diskChangePrompts, dialogs.errors, test.wantPromptCount)
			}
		})
	}
}

// TestSaveAsChecksDiskAfterChoosingOriginalPath 模拟另存窗口打开期间发生外部写入。
func TestSaveAsChecksDiskAfterChoosingOriginalPath(t *testing.T) {
	application, dialogs := newTestApp(t)
	application.windowHasFocus = func() bool { return true }

	const draft = "local draft"
	const external = "external change"
	path := filepath.Join(t.TempDir(), "notes.txt")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertDiskText := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("disk = (%q, %v), want (%q, nil)", got, err, want)
		}
	}
	write("original")
	if err := application.openDocument(nil, path, "Could not Open"); err != nil {
		t.Fatal(err)
	}
	doc := application.documents.Active()
	doc.Editor.Buffer.Set(draft)
	dialogs.savePath = path
	dialogs.beforeSave = func() { write(external) }
	dialogs.diskChangeChoices = []diskChangeChoice{diskChangeKeepChanges}

	if isSaved, err := application.saveDocumentAs(nil, doc, ""); isSaved || err != nil {
		t.Fatalf("first Save As = (%v, %v), want (false, nil)", isSaved, err)
	}
	assertDiskText(external)
	if dialogs.diskChangePrompts != 1 || doc.Editor.Buffer.String() != draft || !doc.IsDirty() {
		t.Fatal("Keep Changes should accept the disk baseline and preserve the dirty draft")
	}

	dialogs.beforeSave = nil
	if isSaved, err := application.saveDocumentAs(nil, doc, ""); !isSaved || err != nil {
		t.Fatalf("second Save As = (%v, %v), want (true, nil)", isSaved, err)
	}
	assertDiskText(draft)
	if dialogs.diskChangePrompts != 1 || doc.IsDirty() {
		t.Fatal("the next Save As should save the draft without another conflict prompt")
	}
}

// TestSavePreservesOriginalBytesWhenClean 覆盖同一字符有多个字节表示时的普通保存。
func TestSavePreservesOriginalBytesWhenClean(t *testing.T) {
	for _, test := range []struct {
		name       string
		encoding   string
		source     string
		wantBuffer string
	}{
		{name: "Big5", encoding: "Big5", source: "\xa2\xcc\r\na", wantBuffer: "十\na"},
		{name: "CP932", encoding: "Shift-JIS", source: "\x87\x90\r\na", wantBuffer: "≒\na"},
	} {
		t.Run(test.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)

			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte(test.source), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := application.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			if err := application.applyDocumentEncoding(nil, false, test.encoding); err != nil {
				t.Fatal(err)
			}
			doc := application.documents.Active()
			if text, isDirty := doc.Editor.Buffer.String(), doc.IsDirty(); text != test.wantBuffer || isDirty {
				t.Fatalf("before save, buffer = %q, dirty = %t, want %q and clean", text, isDirty, test.wantBuffer)
			}

			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			tester.Frame()
			tester.Key(ui.Cmd, ui.KeyS)
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(saved) != test.source {
				t.Errorf("saved bytes = %x, want unchanged %x", saved, test.source)
			}
			if doc.IsDirty() || dialogs.diskChangePrompts != 0 || len(dialogs.errors) != 0 {
				t.Errorf("after save, dirty = %t, prompts = %d, errors = %v, want clean with no dialogs", doc.IsDirty(), dialogs.diskChangePrompts, dialogs.errors)
			}
		})
	}
}

// diskChangeTestDialogs 在原生对话框返回选择前模拟新的外部写入。
type diskChangeTestDialogs struct {
	*fakeDialogs
	beforeReply func()
}

// ConfirmDiskChange 在返回预设选项前执行外部变化。
func (dialog *diskChangeTestDialogs) ConfirmDiskChange(window *mygo.Window, name string) (diskChangeChoice, error) {
	if beforeReply := dialog.beforeReply; beforeReply != nil {
		dialog.beforeReply = nil
		beforeReply()
	}
	return dialog.fakeDialogs.ConfirmDiskChange(window, name)
}

func TestReloadReadsDiskAgainAfterConflictConfirmation(t *testing.T) {
	for _, test := range []struct {
		name          string
		hasNotice     bool
		isReadFailure bool
	}{
		{name: "watcher already notified", hasNotice: true},
		{name: "watcher not yet notified"},
		{name: "confirmed reread fails", isReadFailure: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			application.windowHasFocus = func() bool { return true }
			watcher := newFakeWatcherHub()
			application.watchFile = watcher.watch

			path := filepath.Join(t.TempDir(), "notes.txt")
			write := func(text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("original")
			if err := application.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			doc := application.documents.Active()
			baseline := doc.Stamp
			const draft = "unsaved edit"
			doc.Editor.Buffer.Set(draft)
			write("first external save")
			const latest = "second external save"
			dialogs.diskChangeChoices = []diskChangeChoice{diskChangeReload}
			application.dialogs = &diskChangeTestDialogs{fakeDialogs: dialogs, beforeReply: func() {
				write(latest)
				if test.hasNotice {
					watcher.notify(t, doc.Path)
				}
				if test.isReadFailure {
					application.readFile = func(string) ([]byte, error) { return nil, io.ErrUnexpectedEOF }
				}
			}}

			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			tester.Frame()
			tester.Key(ui.Cmd, ui.KeyS)
			wantBuffer, wantErrorCount := latest, 0
			if test.isReadFailure {
				wantBuffer, wantErrorCount = draft, 1
				if doc.Stamp != baseline {
					t.Error("failed reread changed the saved baseline")
				}
			}
			if got := doc.Editor.Buffer.String(); got != wantBuffer || doc.IsDirty() != test.isReadFailure || doc.DiskChangePending != test.isReadFailure {
				t.Errorf("after Reload: buffer = %q, dirty = %t, pending = %t; want %q, %t, %t", got, doc.IsDirty(), doc.DiskChangePending, wantBuffer, test.isReadFailure, test.isReadFailure)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != latest {
				t.Errorf("after Reload: disk = (%q, %v), want %q", data, err, latest)
			}
			if dialogs.diskChangePrompts != 1 || len(dialogs.errors) != wantErrorCount {
				t.Errorf("prompts = %d, errors = %v, want one conflict prompt and %d errors", dialogs.diskChangePrompts, dialogs.errors, wantErrorCount)
			}
		})
	}
}
