package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

// TestDocumentWatchReentry 验证启动监听期间再次打开并关闭同一文件不会重复注册或留下订阅。
func TestDocumentWatchReentry(t *testing.T) {
	application, _ := newTestApp(t)
	filePath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(filePath, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	registrations, stops := 0, 0
	application.watchFile = func(path string, _ func()) (func(), error) {
		registrations++
		if registrations == 1 {
			// 模拟 MyGo 等待初始快照时分发的打开和关闭命令。
			if err := application.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			if err := application.closeActiveTab(nil); err != nil {
				t.Fatal(err)
			}
		}
		return func() { stops++ }, nil
	}
	if err := application.openDocument(nil, filePath, "Could not Open"); err != nil {
		t.Fatal(err)
	}
	if registrations != 1 || stops != 1 || len(application.watchers) != 0 {
		t.Fatalf("watch registrations=%d stops=%d active=%d, want 1 1 0", registrations, stops, len(application.watchers))
	}
}

// TestRootWatchLossReregistersDocument 验证恢复订阅后仍接收原路径的变化。
func TestRootWatchLossReregistersDocument(t *testing.T) {
	application, _ := newTestApp(t)
	hub := newFakeWatcherHub()
	application.watchFile = hub.watch
	directory := t.TempDir()
	filePath := filepath.Join(directory, "notes.txt")
	if err := os.WriteFile(filePath, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := application.openDocument(nil, filePath, "Could not Open"); err != nil {
		t.Fatal(err)
	}
	doc := application.documents.Active()
	previous := application.watchers[doc]
	watch := &directoryWatch{subscriptions: map[*watchEntry]struct{}{previous: {}}}
	directory = filepath.Dir(doc.Path)
	application.directoryWatches[directory] = watch
	if err := os.Remove(doc.Path); err != nil {
		t.Fatal(err)
	}
	application.endDirectoryWatch(directory, watch, filepath.Dir(directory), nil)
	if current := application.watchers[doc]; !doc.Missing || current == nil || current == previous {
		t.Fatal("the missing document should retain a new subscription for its original path")
	}
	if err := os.WriteFile(doc.Path, []byte("restored and edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	hub.notify(t, doc.Path)
	if doc.Missing || doc.Editor.Buffer.String() != "restored and edited" {
		t.Fatal("the new subscription should reload the restored file")
	}
}

func TestExternalMoveKeepsOriginalPath(t *testing.T) {
	for _, test := range []struct {
		name        string
		destination string
		event       mygo.FileEvent
	}{
		{name: "same-directory rename", destination: "renamed.txt", event: mygo.FileEvent{Op: mygo.FileRename, OldPath: "original.txt", Path: "renamed.txt"}},
		{name: "cross-directory move", destination: filepath.Join("moved", "original.txt"), event: mygo.FileEvent{Op: mygo.FileRemove, Path: "original.txt"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, _ := newTestApp(t)
			hub := newFakeWatcherHub()
			a.watchFile = hub.watch
			path := filepath.Join(t.TempDir(), "original.txt")
			if err := os.WriteFile(path, []byte("baseline"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := a.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			doc := a.documents.Active()
			buffer, baseline := doc.Editor.Buffer, doc.Stamp
			buffer.Set("local draft")
			oldPath, root := doc.Path, filepath.Dir(doc.Path)
			newPath := filepath.Join(root, test.destination)
			if err := os.MkdirAll(filepath.Dir(newPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(oldPath, newPath); err != nil {
				t.Fatal(err)
			}
			notifyWatchedEvent(t, hub, root, oldPath, test.event)

			if a.documents.Active() != doc || doc.Path != oldPath || doc.DisplayName != "original.txt" || !doc.Missing || a.documents.ByPath(oldPath) != doc || a.documents.ByPath(newPath) != nil {
				t.Fatal("a moved file must leave the active tab at its missing original path")
			}
			if doc.Editor.Buffer != buffer || buffer.String() != "local draft" || doc.Stamp != baseline || !doc.IsDirty() || !buffer.CanUndo() {
				t.Fatal("a moved file must preserve the draft, undo history, and saved baseline")
			}
			if hub.callbacks[oldPath] == nil || hub.unwatched[oldPath] != 0 || hub.callbacks[newPath] != nil {
				t.Fatal("the tab must keep its original watch")
			}
			if err := a.openDocument(nil, newPath, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			if opened := a.documents.Active(); opened == doc || opened.Path != newPath || len(a.documents.Documents()) != 2 {
				t.Fatal("explicitly opening the destination must open a separate tab")
			}
		})
	}
}

func TestExternalRenameRechecksBothWatchedPaths(t *testing.T) {
	a, dialogs := newTestApp(t)
	a.windowHasFocus = func() bool { return true }
	hub := newFakeWatcherHub()
	a.watchFile = hub.watch
	directory := t.TempDir()
	for _, name := range []string{"source.txt", "target.txt"} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(name+" baseline"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := a.openDocument(nil, path, "Could not Open"); err != nil {
			t.Fatal(err)
		}
	}
	documents := a.documents.Documents()
	source, target := documents[0], documents[1]
	sourceBuffer, targetBuffer := source.Editor.Buffer, target.Editor.Buffer
	sourceBuffer.Set("source draft")
	targetBuffer.Set("target draft")
	a.documents.Activate(source)
	oldPath, newPath := source.Path, target.Path
	root := filepath.Dir(oldPath)
	if err := os.Remove(newPath); err != nil {
		t.Fatal(err)
	}
	notifyWatchedEvent(t, hub, root, newPath, mygo.FileEvent{Op: mygo.FileRemove, Path: "target.txt"})
	if !target.Missing {
		t.Fatal("fixture must leave an open tab at the missing target path")
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	event := mygo.FileEvent{Op: mygo.FileRename, OldPath: "source.txt", Path: "target.txt"}
	notifyWatchedEvent(t, hub, root, oldPath, event)
	notifyWatchedEvent(t, hub, root, newPath, event)

	if len(a.documents.Documents()) != 2 || a.documents.Active() != source || source.Path != oldPath || target.Path != newPath || a.documents.ByPath(oldPath) != source || a.documents.ByPath(newPath) != target || !source.Missing || target.Missing {
		t.Fatal("a rename must recheck both paths on their existing tabs")
	}
	if source.Editor.Buffer != sourceBuffer || target.Editor.Buffer != targetBuffer || sourceBuffer.String() != "source draft" || targetBuffer.String() != "target draft" || !source.IsDirty() || !target.IsDirty() || dialogs.diskChangePrompts != 0 {
		t.Fatal("a rename must preserve both drafts without prompting for the inactive tab")
	}
	if hub.callbacks[oldPath] == nil || hub.callbacks[newPath] == nil || hub.unwatched[oldPath] != 0 || hub.unwatched[newPath] != 0 {
		t.Fatal("a rename must preserve both existing watcher subscriptions")
	}
}

func TestWatchedFileChangeFromAncestorWatch(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "missing", "nested", "original.txt")
	for _, test := range []struct {
		name      string
		event     mygo.FileEvent
		isChanged bool
	}{
		{name: "unrelated sibling", event: mygo.FileEvent{Op: mygo.FileCreate, Path: "other", IsDir: true}},
		{name: "case alias written", event: mygo.FileEvent{Op: mygo.FileWrite, Path: "missing/nested/Original.txt"}, isChanged: true},
		{name: "ancestor alias removed", event: mygo.FileEvent{Op: mygo.FileRemove, Path: "Missing/Nested", IsDir: true}, isChanged: true},
		{name: "missing ancestor appears", event: mygo.FileEvent{Op: mygo.FileCreate, Path: "missing", IsDir: true}, isChanged: true},
		{name: "file renamed in its parent", event: mygo.FileEvent{Op: mygo.FileRename, OldPath: "missing/nested/original.txt", Path: "missing/nested/renamed.txt"}, isChanged: true},
		{name: "file moved out of its parent", event: mygo.FileEvent{Op: mygo.FileRename, OldPath: "missing/nested/original.txt", Path: "missing/renamed.txt"}, isChanged: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if isChanged := watchedFileChanged(root, filePath, []mygo.FileEvent{test.event}); isChanged != test.isChanged {
				t.Fatalf("watchedFileChanged = %t, want %t", isChanged, test.isChanged)
			}
		})
	}
}

// notifyWatchedEvent 将目录事件交给文件订阅，模拟原生监听的分发行为。
func notifyWatchedEvent(t *testing.T, hub *fakeWatcherHub, root, filePath string, event mygo.FileEvent) {
	t.Helper()
	if !watchedFileChanged(root, filePath, []mygo.FileEvent{event}) {
		t.Fatalf("watcher for %q ignored event %+v", filePath, event)
	}
	hub.notify(t, filePath)
}
