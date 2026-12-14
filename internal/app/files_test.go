package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// writeTestFile 用文件名作为正文，便于核对打开的是哪个文件。
func writeTestFile(t *testing.T, directory, name string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestRecentDocuments 验证主动打开和另存才更新最近文件，切换标签、普通保存和恢复会话不改变顺序。
func TestRecentDocuments(t *testing.T) {
	a, dialogs := newTestApp(t)
	var recorded []string
	a.addRecentDocument = func(path string) error {
		recorded = append(recorded, filepath.Base(path))
		return nil
	}
	dir := t.TempDir()
	dialogs.openPath = writeTestFile(t, dir, "first.txt")
	if err := a.openFile(nil); err != nil {
		t.Fatal(err)
	}
	first := a.documents.Active()
	first.Editor.Buffer.Set("draft")
	a.openFiles(dir, "missing", writeTestFile(t, dir, "README"), "first.txt")
	if len(dialogs.errors) != 1 || a.documents.Active() != first || !first.IsDirty() {
		t.Fatal("opening an existing path should preserve its draft")
	}
	if err := a.saveActive(nil); err != nil {
		t.Fatal(err)
	}
	dialogs.savePath = filepath.Join(dir, "copy.txt")
	if err := a.saveActiveAs(nil); err != nil {
		t.Fatal(err)
	}
	if err := a.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	a.documents.Activate(first)
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}
	if restored, err := a.restoreSession(); err != nil || !restored {
		t.Fatalf("restoreSession = %v, %v", restored, err)
	}
	if want := []string{"first.txt", "README", "first.txt", "copy.txt"}; !slices.Equal(recorded, want) {
		t.Fatalf("recent documents = %q, want %q", recorded, want)
	}
}

// TestRecentOrderDuringWatchStartup 验证启动监听期间打开的第二个文件排在最近文件首位。
func TestRecentOrderDuringWatchStartup(t *testing.T) {
	a, _ := newTestApp(t)
	dir := t.TempDir()
	first := writeTestFile(t, dir, "first.txt")
	second := writeTestFile(t, dir, "second.txt")
	var latest string
	a.addRecentDocument = func(path string) error {
		latest = filepath.Base(path)
		return nil
	}
	a.watchFile = func(path string, _ func()) (func(), error) {
		if filepath.Base(path) == "first.txt" {
			a.openFiles("", second)
		}
		return func() {}, nil
	}
	a.openFiles("", first)
	if latest != "second.txt" {
		t.Fatalf("most recent file = %q, want second.txt", latest)
	}
}

// TestFirstSaveRecordsOnlySuccessfulPath 验证取消和写入失败不留记录，历史写入失败也不影响正文保存。
func TestFirstSaveRecordsOnlySuccessfulPath(t *testing.T) {
	a, dialogs := newTestApp(t)
	var recorded []string
	a.addRecentDocument = func(path string) error {
		recorded = append(recorded, path)
		return os.ErrPermission
	}
	doc := a.documents.Active()
	doc.Editor.Buffer.Set("draft")
	if err := a.saveActive(nil); err != nil {
		t.Fatal(err)
	}
	dialogs.savePath = t.TempDir()
	if err := a.saveActive(nil); err == nil {
		t.Fatal("saving to a directory should fail")
	}
	dialogs.savePath = filepath.Join(dialogs.savePath, "saved.txt")
	if err := a.saveActive(nil); err != nil {
		t.Fatal(err)
	}
	if len(recorded) != 1 || recorded[0] != doc.Path || doc.IsDirty() || len(dialogs.errors) != 1 {
		t.Fatalf("recorded %q, path %q, errors %v", recorded, doc.Path, dialogs.errors)
	}
}

// TestOpenFilesResolvesSenderPathsAndFileURLs 验证相对路径、绝对路径和文件 URL 共用标签。
func TestOpenFilesResolvesSenderPathsAndFileURLs(t *testing.T) {
	a, dialogs := newTestApp(t)
	dir := t.TempDir()
	first := writeTestFile(t, dir, "README")
	second := writeTestFile(t, dir, "第二份 #100%.txt")
	data, err := transfer.FileData(second)
	if err != nil {
		t.Fatal(err)
	}
	urls, err := data.URLs()
	if err != nil {
		t.Fatal(err)
	}

	a.openFiles(dir, "README", urls[0])
	if len(dialogs.errors) != 0 || a.documents.Count() != 2 || a.documents.Active() != a.documents.ByPath(second) {
		t.Fatalf("expected both files to open in order, errors: %v", dialogs.errors)
	}
	a.openFiles(t.TempDir(), first)
	if a.documents.Count() != 2 || a.documents.Active() != a.documents.ByPath(first) {
		t.Fatal("an absolute path should focus the tab opened by relative path")
	}
}

// TestDropFilesOpensTabsAndPreservesDraft 验证拖入文件时复用空标签并保留已打开的草稿。
func TestDropFilesOpensTabsAndPreservesDraft(t *testing.T) {
	a, dialogs := newTestApp(t)
	tester := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Frame()

	dir := t.TempDir()
	first := writeTestFile(t, dir, "第一份 文件.TXT")
	second := writeTestFile(t, dir, "README")

	firstTab := a.documents.Active()
	if !tester.DropFiles(ui.Point{X: 400, Y: 200}, first, second) {
		t.Fatal("editor did not accept files")
	}
	if a.documents.Count() != 2 || a.documents.ByPath(first) != firstTab || a.documents.Active() != a.documents.ByPath(second) {
		t.Fatal("drop should reuse the blank tab and activate the last file")
	}
	if len(a.watchers) != 2 || a.documents.Active().Editor.Buffer.String() != "README" {
		t.Fatal("dropped files should be loaded and watched")
	}

	firstTab.Editor.Buffer.Set("unsaved")
	if !tester.DropFiles(ui.Point{X: 40, Y: 90}, first) {
		t.Fatal("sidebar did not accept files")
	}
	if a.documents.Count() != 2 || a.documents.Active() != firstTab || firstTab.Editor.Buffer.String() != "unsaved" || !firstTab.IsDirty() {
		t.Fatal("dropping an open file should focus its existing draft")
	}
	if len(dialogs.errors) != 0 {
		t.Fatal(dialogs.errors)
	}
}

// TestDropFilesReportsOpenErrorAndContinues 验证拖放与 Open File 使用相同的错误提示。
func TestDropFilesReportsOpenErrorAndContinues(t *testing.T) {
	a, dialogs := newTestApp(t)
	tester := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Frame()

	draft := a.documents.Active()
	draft.Editor.Buffer.Set("draft")
	dialogs.openPath = t.TempDir()
	if err := a.openFile(nil); err == nil || len(dialogs.errors) != 1 {
		t.Fatal("Open File should report an error for a directory")
	}
	path := writeTestFile(t, dialogs.openPath, "file.txt")
	if !tester.DropFiles(ui.Point{X: 400, Y: 585}, dialogs.openPath, path) {
		t.Fatal("status bar did not accept files")
	}
	if len(dialogs.errors) != 2 || dialogs.errors[1] != dialogs.errors[0] {
		t.Fatalf("drop should report the same error as Open File: %v", dialogs.errors)
	}
	if a.documents.Count() != 2 || a.documents.Active() != a.documents.ByPath(path) || draft.Editor.Buffer.String() != "draft" {
		t.Fatal("drop should keep the draft and open the remaining file")
	}
}

func TestOpeningCaseAliasReusesExistingTab(t *testing.T) {
	for _, operation := range []string{"Open", "Save As"} {
		t.Run(operation, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			directory := t.TempDir()
			path, alias := filepath.Join(directory, "Notes.txt"), filepath.Join(directory, "notes.txt")
			const diskText = "original file"
			if err := os.WriteFile(path, []byte(diskText), 0o600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			aliasInfo, err := os.Stat(alias)
			if errors.Is(err, os.ErrNotExist) {
				t.Skip("temporary volume uses case-sensitive file names")
			}
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(info, aliasInfo) {
				t.Fatal("case alias must refer to the same file")
			}

			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			dialogs.openPath = path
			tester.Key(ui.Cmd, ui.KeyO)
			opened := application.documents.Active()
			if opened == nil || opened.Editor.Buffer.String() != diskText {
				t.Fatal("Cmd+O did not open the original file")
			}
			tester.Type("local edit ")
			openText := opened.Editor.Buffer.String()
			if !opened.IsDirty() {
				t.Fatal("the opened tab should have an unsaved edit")
			}
			tester.Key(ui.Cmd, ui.KeyT)
			untitled := application.documents.Active()
			if untitled == opened || !untitled.IsBlankUntitled() {
				t.Fatal("Cmd+T did not activate a separate Untitled tab")
			}

			switch operation {
			case "Open":
				dialogs.openPath = alias
				tester.Key(ui.Cmd, ui.KeyO)
			case "Save As":
				const draft = "unsaved replacement"
				tester.Type(draft)
				dialogs.savePath = alias
				tester.Key(ui.Cmd|ui.Shift, ui.KeyS)
				if untitled.Path != "" || !untitled.IsDirty() || untitled.Editor.Buffer.String() != draft {
					t.Error("Save As to an open file should keep the Untitled draft unsaved")
				}
			}
			if application.documents.Active() != opened || len(application.documents.Documents()) != 2 {
				t.Errorf("%s of a case alias should focus the existing tab without opening another one", operation)
			}
			if opened.Editor.Buffer.String() != openText || !opened.IsDirty() || len(dialogs.errors) != 0 || dialogs.diskChangePrompts != 0 {
				t.Errorf("the existing draft should remain intact without dialogs, errors = %v", dialogs.errors)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != diskText {
				t.Errorf("original file = (%q, %v), want %q", data, err, diskText)
			}
		})
	}
}

func TestSaveAsCanReplaceLockedOriginal(t *testing.T) {
	for _, test := range []struct {
		name        string
		isRecovered bool
	}{
		{name: "read access still denied"},
		{name: "read access returned before replacement", isRecovered: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			hub := newFakeWatcherHub()
			a.watchFile = hub.watch
			directory := t.TempDir()
			path := filepath.Join(directory, "permission.txt")
			if err := os.WriteFile(path, []byte("baseline\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			wantMode := os.FileMode(0o600)
			if !test.isRecovered {
				referencePath := filepath.Join(directory, "reference.txt")
				if err := os.WriteFile(referencePath, nil, 0o666); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(referencePath)
				if err != nil {
					t.Fatal(err)
				}
				wantMode = info.Mode().Perm()
			}
			doc, err := a.documents.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			originalPath := doc.Path
			buffer := doc.Editor.Buffer
			buffer.Set("open draft\n")
			a.watchDocument(doc)
			removeReadPermission(t, path)
			hub.notify(t, originalPath)
			if !doc.Editor.ReadOnly {
				t.Fatal("fixture did not become read-only")
			}
			if test.isRecovered {
				dialogs.beforeSave = func() {
					if err := os.Chmod(path, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			// 模拟用户在系统另存窗口确认替换原文件。
			dialogs.fileReadChoice = fileReadSaveAs
			dialogs.savePath = originalPath
			a.windowHasFocus = func() bool { return true }
			if saved, err := a.showFileAccessWarning(nil, doc); !saved || err != nil {
				t.Fatalf("Save As to original path = (%v, %v), want (true, nil)", saved, err)
			}
			if doc.Editor.ReadOnly || doc.IsDirty() || a.documents.Active() != doc || doc.Path != originalPath || doc.Editor.Buffer != buffer || !buffer.CanUndo() || hub.unwatched[originalPath] != 0 {
				t.Fatal("replacing the file should unlock the same saved tab and preserve its buffer and watcher")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "open draft\n" {
				t.Fatalf("replaced file = (%q, %v), want readable draft", data, err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != wantMode {
				t.Fatalf("replaced file mode: info = %v, err = %v, want %04o", info, err, wantMode)
			}
		})
	}
}

func TestSaveChecksReadPermissionBeforeWatcher(t *testing.T) {
	a, _ := newTestApp(t)
	path := filepath.Join(t.TempDir(), "permission.txt")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := a.documents.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Buffer.Set("draft")
	removeReadPermission(t, path)
	if err := a.saveActive(nil); err != nil || !doc.Editor.ReadOnly || !doc.IsDirty() {
		t.Fatalf("write attempt should lock the dirty tab before an atomic replacement: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("original file = (%q, %v)", data, err)
	}
}

func TestWritePermissionLossLocksTabAndKeepsDraft(t *testing.T) {
	for _, trigger := range []string{"Save before watcher notification", "tab activation"} {
		t.Run(trigger, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			a.windowHasFocus = func() bool { return true }
			path := filepath.Join(t.TempDir(), "permission.txt")
			const original = "original"
			const draft = "unsaved draft"
			if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			doc, err := a.documents.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			buffer := doc.Editor.Buffer
			buffer.Set(draft)
			if trigger == "tab activation" {
				if _, err := a.documents.New(); err != nil {
					t.Fatal(err)
				}
			}
			removeWritePermission(t, path)
			if trigger == "tab activation" {
				a.documents.Activate(doc)
			} else if err := a.saveActive(nil); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != original {
				t.Fatalf("file after losing write permission = (%q, %v), want %q", data, err, original)
			}
			if !doc.Editor.ReadOnly || doc.Missing || doc.Editor.Buffer != buffer || buffer.String() != draft || !doc.IsDirty() || !buffer.CanUndo() {
				t.Fatal("a tab without write permission must lock and keep the unsaved buffer and history")
			}
			a.checkActiveFile()
			if len(dialogs.fileReadPrompts) != 1 || !dialogs.fileReadPrompts[0] || len(dialogs.errors) != 0 || dialogs.saveDefaultPath != "" {
				t.Fatalf("expected one permission prompt with available contents, got %v and errors %v", dialogs.fileReadPrompts, dialogs.errors)
			}
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			a.checkActiveFile()
			if doc.Editor.ReadOnly || doc.Editor.Buffer != buffer || buffer.String() != draft || !doc.IsDirty() || len(dialogs.fileReadPrompts) != 1 {
				t.Fatal("restoring write permission must unlock the same draft without prompting again")
			}
		})
	}
}

func TestOpenOrRestoreReadableFileWithoutWritePermission(t *testing.T) {
	for _, operation := range []string{"open", "restore session"} {
		t.Run(operation, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			path := filepath.Join(t.TempDir(), "permission.txt")
			const contents = "readable contents"
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if operation == "restore session" {
				if _, err := a.documents.Open(path); err != nil {
					t.Fatal(err)
				}
				if err := a.saveSession(); err != nil {
					t.Fatal(err)
				}
			}
			removeWritePermission(t, path)
			if operation == "open" {
				a.windowHasFocus = func() bool { return true }
				if err := a.openDocument(nil, path, "Could not Open"); err != nil {
					t.Fatal(err)
				}
			} else {
				if ok, err := a.restoreSession(); !ok || err != nil {
					t.Fatalf("restore session = (%v, %v)", ok, err)
				}
				if len(dialogs.fileReadPrompts) != 0 {
					t.Fatal("restoring the session must defer prompting until window focus")
				}
			}
			doc := a.documents.Active()
			if doc == nil || !doc.Editor.ReadOnly || doc.Missing || doc.Editor.Buffer.String() != contents || doc.IsDirty() || !doc.CanSaveAs() {
				t.Fatal("opening a readable file without write permission must keep its disk contents in a clean, read-only tab")
			}
			a.windowHasFocus = func() bool { return true }
			a.checkActiveFile()
			if len(dialogs.fileReadPrompts) != 1 || !dialogs.fileReadPrompts[0] || len(dialogs.errors) != 0 {
				t.Fatalf("expected one permission prompt offering Save As, got %v and errors %v", dialogs.fileReadPrompts, dialogs.errors)
			}
		})
	}
}

func TestSaveWriteFailurePreservesDocument(t *testing.T) {
	for _, name := range []string{"Save", "Save As"} {
		t.Run(name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			directory := t.TempDir()
			path := filepath.Join(directory, "note.txt")
			if err := os.WriteFile(path, []byte("baseline"), 0o600); err != nil {
				t.Fatal(err)
			}
			doc, err := a.documents.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			originalPath, stamp, buffer := doc.Path, doc.Stamp, doc.Editor.Buffer
			buffer.Set("draft")
			isReadOnly := name == "Save As"
			if isReadOnly {
				removeReadPermission(t, path)
				doc.SetAccessLocked(true)
			}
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
			dialogs.diskChangeChoices = []diskChangeChoice{diskChangeReload}
			save := a.saveActive
			if isReadOnly {
				save = a.saveActiveAs
				dialogs.savePath = originalPath
			}
			err = save(nil)
			if !errors.Is(err, os.ErrPermission) || len(dialogs.errors) != 1 || !strings.HasPrefix(dialogs.errors[0], "Could not Save: ") {
				t.Fatalf("save error = %v, dialogs = %v, want one save error", err, dialogs.errors)
			}
			if dialogs.diskChangePrompts != 0 || len(dialogs.fileReadPrompts) != 0 || a.documents.Active() != doc || doc.Path != originalPath || doc.Stamp != stamp || doc.Editor.Buffer != buffer || buffer.String() != "draft" || !doc.IsDirty() || doc.Editor.ReadOnly != isReadOnly || !buffer.CanUndo() {
				t.Fatal("failed write should preserve the tab, unsaved contents, and undo history")
			}
			if isReadOnly {
				if err := os.Chmod(path, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "baseline" {
				t.Fatalf("file after failed write = (%q, %v)", data, err)
			}
		})
	}
}

func TestSaveWithEncodingUsesSaveAsRules(t *testing.T) {
	t.Run("failed Untitled save keeps the preset", func(t *testing.T) {
		a, dialogs := newTestApp(t)
		doc := a.documents.Active()
		doc.Editor.Buffer.Set("draft")
		encodingID, hasBOM := doc.Encoding, doc.BOM
		dialogs.savePath = t.TempDir()
		if err := a.applyDocumentEncoding(nil, true, "UTF-8 BOM"); err == nil {
			t.Fatal("saving over a directory should fail")
		}
		if doc.Encoding != encodingID || doc.BOM != hasBOM || doc.Path != "" || !doc.IsDirty() || doc.Editor.Buffer.String() != "draft" || len(dialogs.errors) != 1 {
			t.Fatal("failed save should preserve the Untitled tab and its encoding preset")
		}
	})
	t.Run("deleted file uses the system picker", func(t *testing.T) {
		a, dialogs := newTestApp(t)
		directory := t.TempDir()
		path := filepath.Join(directory, "deleted.txt")
		if err := os.WriteFile(path, []byte("baseline"), 0o600); err != nil {
			t.Fatal(err)
		}
		doc, err := a.documents.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		originalPath := doc.Path
		doc.Editor.Buffer.Set("draft")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		dialogs.savePath = filepath.Join(directory, "copy.txt")
		if err := a.applyDocumentEncoding(nil, true, "UTF-8 BOM"); err != nil {
			t.Fatal(err)
		}
		if dialogs.saveDefaultPath != originalPath || !doc.BOM || doc.IsDirty() || doc.Path == originalPath {
			t.Fatal("save with encoding should choose a path before writing the deleted file")
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("original path was recreated, stat err = %v", err)
		}
		if data, err := os.ReadFile(dialogs.savePath); err != nil || string(data) != "\uFEFFdraft" {
			t.Fatalf("encoded file = (%q, %v)", data, err)
		}
	})
}

// removeReadPermission 使当前测试进程无法读取，但仍可在原目录创建并重命名文件。
func removeReadPermission(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if _, err := os.ReadFile(path); !errors.Is(err, os.ErrPermission) {
		if err == nil {
			t.Skip("platform or account does not enforce read permission bits")
		}
		t.Fatalf("checking read permission: %v", err)
	}
}

// removeWritePermission 使文件仍可读取，但当前进程无法直接写入原文件。
func removeWritePermission(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err == nil {
		_ = file.Close()
		t.Skip("platform or account does not enforce write permission bits")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("checking write permission: %v", err)
	}
}

func TestSaveMissingFilePromptsForLocation(t *testing.T) {
	for _, test := range []struct {
		name            string
		skipWatcher     bool
		makeUnavailable func(*testing.T, string)
	}{
		{name: "writable directory"},
		{name: "before watcher notification", skipWatcher: true},
		{
			name: "removed directory",
			makeUnavailable: func(t *testing.T, directory string) {
				if err := os.Remove(directory); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "unwritable directory",
			makeUnavailable: func(t *testing.T, directory string) {
				if err := os.Chmod(directory, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Chmod(directory, 0o700); err != nil {
						t.Error(err)
					}
				})
				file, err := os.CreateTemp(directory, "probe-")
				if err == nil {
					file.Close()
					t.Skip("directory permissions do not prevent writes")
				}
				if !os.IsPermission(err) {
					t.Fatalf("checking write permission: %v", err)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			hub := newFakeWatcherHub()
			a.watchFile = hub.watch
			const filename = "note.txt"
			const draft = "unsaved contents"
			directory := t.TempDir()
			originalPath := filepath.Join(directory, filename)
			if err := os.WriteFile(originalPath, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			dialogs.openPath = originalPath
			if err := a.openFile(nil); err != nil {
				t.Fatal(err)
			}
			doc := a.documents.Active()
			originalPath = doc.Path
			if err := os.Remove(originalPath); err != nil {
				t.Fatal(err)
			}
			if !test.skipWatcher {
				hub.notify(t, originalPath)
			}
			if test.makeUnavailable != nil {
				test.makeUnavailable(t, directory)
			}
			wasMissing := doc.Missing
			doc.Editor.Buffer.Set(draft)

			if saved, err := a.saveDocument(nil, doc, ""); saved || err != nil {
				t.Fatalf("canceling Save As: saved=%v, err=%v", saved, err)
			}
			if dialogs.saveDefaultPath != originalPath {
				t.Fatalf("Save As suggestion = %q, want original path %q", dialogs.saveDefaultPath, originalPath)
			}
			if doc.Path != originalPath || doc.Missing != wasMissing || !doc.IsDirty() || doc.Editor.Buffer.String() != draft || a.documents.Active() != doc {
				t.Fatal("canceling Save As must preserve the open document and its draft")
			}
			if _, err := os.Stat(originalPath); !os.IsNotExist(err) {
				t.Fatalf("after canceling Save As, stat of original path = %v, want missing file", err)
			}

			dialogs.savePath = originalPath
			if test.makeUnavailable != nil {
				dialogs.savePath = filepath.Join(t.TempDir(), filename)
			}
			if err := a.saveActive(nil); err != nil {
				t.Fatal(err)
			}
			savedText, err := os.ReadFile(dialogs.savePath)
			if err != nil || string(savedText) != draft {
				t.Fatalf("new file = %q, err=%v, want %q", savedText, err, draft)
			}
			savedPath, err := filepath.EvalSymlinks(dialogs.savePath)
			if err != nil || doc.Path != savedPath || a.documents.Active() != doc || len(a.documents.Documents()) != 1 || doc.Missing || doc.IsDirty() || len(dialogs.errors) != 0 {
				t.Fatalf("after saving: path=%q want %q, resolve error=%v, missing=%v dirty=%v dialog errors=%v",
					doc.Path, savedPath, err, doc.Missing, doc.IsDirty(), dialogs.errors)
			}
		})
	}
}
