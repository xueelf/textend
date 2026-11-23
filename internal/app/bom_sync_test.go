package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xueelf/textend/internal/document"
)

const testUTF8BOM = "\xef\xbb\xbf"

func TestSaveUsesCurrentDiskUTF8BOM(t *testing.T) {
	const body = "original text\n"
	const draft = "edited text\n"
	for _, test := range []struct {
		name            string
		originalPrefix  string
		externalPrefix  string
		encodingLabel   string
		hasWatcherEvent bool
	}{
		{name: "watcher receives addition", externalPrefix: testUTF8BOM, encodingLabel: "UTF-8 BOM", hasWatcherEvent: true},
		{name: "save discovers removal", originalPrefix: testUTF8BOM, encodingLabel: "UTF-8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			application.windowHasFocus = func() bool { return true }
			watcher := newFakeWatcherHub()
			application.watchFile = watcher.watch
			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte(test.originalPrefix+body), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := application.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			doc := application.documents.Active()
			doc.Editor.Buffer.Set(draft)
			if err := os.WriteFile(path, []byte(test.externalPrefix+body), 0o600); err != nil {
				t.Fatal(err)
			}
			if test.hasWatcherEvent {
				watcher.notify(t, doc.Path)
				if label := document.EncodingLabel(doc); label != test.encodingLabel || doc.Editor.Buffer.String() != draft || !doc.IsDirty() {
					t.Errorf("after external update, encoding = %q, buffer = %q, dirty = %t", label, doc.Editor.Buffer.String(), doc.IsDirty())
				}
			}
			if err := application.saveActive(nil); err != nil {
				t.Fatal(err)
			}
			assertUTF8BOMDiskText(t, path, test.externalPrefix+draft)
			if label := document.EncodingLabel(doc); label != test.encodingLabel || doc.IsDirty() || dialogs.diskChangePrompts != 0 || len(dialogs.errors) != 0 {
				t.Errorf("after save, encoding = %q, dirty = %t, prompts = %d, errors = %v", label, doc.IsDirty(), dialogs.diskChangePrompts, dialogs.errors)
			}
		})
	}
}

func TestSessionRestoreUsesCurrentDiskUTF8BOM(t *testing.T) {
	const body = "unchanged text\r\n"
	for _, test := range []struct {
		name           string
		originalPrefix string
		externalPrefix string
		encodingLabel  string
	}{
		{name: "addition", externalPrefix: testUTF8BOM, encodingLabel: "UTF-8 BOM"},
		{name: "removal", originalPrefix: testUTF8BOM, encodingLabel: "UTF-8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			original, _ := newTestApp(t)
			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte(test.originalPrefix+body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := original.documents.Open(path); err != nil {
				t.Fatal(err)
			}
			if err := original.saveSession(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(test.externalPrefix+body), 0o600); err != nil {
				t.Fatal(err)
			}

			restored, _ := newTestApp(t)
			restored.sessionStore = original.sessionStore
			if ok, err := restored.restoreSession(); !ok || err != nil {
				t.Fatalf("restoreSession = (%v, %v), want (true, nil)", ok, err)
			}
			doc := restored.documents.Active()
			if label, text := document.EncodingLabel(doc), document.BufferText(doc.Editor.Buffer); label != test.encodingLabel || text != body || doc.IsDirty() {
				t.Errorf("after restore, encoding = %q, buffer = %q, dirty = %t", label, text, doc.IsDirty())
			}
			if err := restored.saveActive(nil); err != nil {
				t.Fatal(err)
			}
			assertUTF8BOMDiskText(t, path, test.externalPrefix+body)
		})
	}
}

func TestSavePreservesReopenedUTF8BOMOnUnchangedDisk(t *testing.T) {
	const body = "original text\n"
	for _, test := range []struct {
		encoding       string
		originalPrefix string
		wantPrefix     string
	}{
		{encoding: "UTF-8", originalPrefix: testUTF8BOM},
		{encoding: "UTF-8 BOM", wantPrefix: testUTF8BOM},
	} {
		t.Run(test.encoding, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte(test.originalPrefix+body), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := application.openDocument(nil, path, "Could not Open"); err != nil {
				t.Fatal(err)
			}
			if err := application.applyDocumentEncoding(nil, false, test.encoding); err != nil {
				t.Fatal(err)
			}
			assertUTF8BOMDiskText(t, path, test.originalPrefix+body)
			if err := application.saveActive(nil); err != nil {
				t.Fatal(err)
			}
			assertUTF8BOMDiskText(t, path, test.wantPrefix+body)
			if label := document.EncodingLabel(application.documents.Active()); label != test.encoding || len(dialogs.errors) != 0 {
				t.Errorf("chosen encoding = %q, want %q, errors = %v", label, test.encoding, dialogs.errors)
			}
		})
	}
}

// assertUTF8BOMDiskText 比较包含 BOM 和逐行行尾的完整文件内容。
func assertUTF8BOMDiskText(t *testing.T, path, want string) {
	t.Helper()
	if actual, err := os.ReadFile(path); err != nil || string(actual) != want {
		t.Errorf("disk = (%q, %v), want (%q, nil)", actual, err, want)
	}
}
