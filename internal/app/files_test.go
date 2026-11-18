package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
