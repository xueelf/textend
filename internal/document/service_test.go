package document

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

// newTestService 为每个测试文档创建独立的编辑器状态。
func newTestService() *Service {
	return New(func() *editor.State { return &editor.State{} })
}

func TestRestoreDoesNotSwallowBlankUntitled(t *testing.T) {
	s := newTestService()
	file := filepath.Join(t.TempDir(), "clean.txt")
	if err := os.WriteFile(file, []byte("clean content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Restore(RestoreState{TabID: "blank", Encoding: "UTF-8"}); err != nil {
		t.Fatalf("Restore blank untitled: %v", err)
	}
	if _, err := s.Restore(RestoreState{TabID: "file", Path: file, Encoding: "UTF-8", Text: "clean content\n"}); err != nil {
		t.Fatalf("Restore clean file: %v", err)
	}

	tabs := s.Documents()
	if len(tabs) != 2 {
		t.Fatalf("len(Documents()) = %d, want 2 (blank untitled must not be swallowed)", len(tabs))
	}
	if tabs[0].TabID != "blank" || tabs[1].TabID != "file" {
		t.Fatal("restored tabs must retain their original IDs")
	}
	if !tabs[0].IsBlankUntitled() || tabs[0].DisplayName != "Untitled" {
		t.Errorf("tabs[0] = %+v, want blank untitled", tabs[0])
	}
	if tabs[1].DisplayName != "clean.txt" {
		t.Errorf("restored file name = %q, want clean.txt", tabs[1].DisplayName)
	}
	if tabs[1].Editor.Buffer.String() != "clean content\n" {
		t.Errorf("tabs[1] text = %q, want %q", tabs[1].Editor.Buffer.String(), "clean content\n")
	}
}

func TestIsDirtyComparesOriginalLineEndings(t *testing.T) {
	const baseline = "first\r\nsecond\nthird\r"
	doc := Document{
		Path:          "sample.txt",
		Editor:        &editor.State{Buffer: editor.NewBuffer("first\nsecond\nthird\n")},
		Stamp:         NewFileStamp(nil, baseline, false),
		IsMarkedDirty: true,
	}
	if !doc.IsDirty() {
		t.Fatal("different per-line endings must stay dirty")
	}
	doc.Editor.Buffer = editor.NewBuffer(baseline)
	doc.Editor.Buffer.Edit(editor.Edit{Start: 0, End: 5, Text: "other"})
	doc.Editor.Buffer.Edit(editor.Edit{Start: 0, End: 5, Text: "first"})
	if doc.IsDirty() || doc.Editor.Buffer.Modified() {
		t.Fatal("matching per-line endings and text should update the clean baseline")
	}
}

func TestReorderTabs(t *testing.T) {
	s := newTestService()
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Open(path); err != nil {
			t.Fatal(err)
		}
	}

	// 将第一个标签 a.txt 移到末尾。
	s.Reorder([]int{0}, 3)
	tabs := s.Documents()
	got := []string{tabs[0].DisplayName, tabs[1].DisplayName, tabs[2].DisplayName}
	if got[0] != "b.txt" || got[1] != "c.txt" || got[2] != "a.txt" {
		t.Errorf("after Reorder([0], 3), tabs = %v, want [b.txt c.txt a.txt]", got)
	}
}

func TestOpenAndSaveAsKeepDocumentIdentity(t *testing.T) {
	service := newTestService()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(dir, "first.txt")
	secondPath := filepath.Join(dir, "second.txt")
	for path, text := range map[string]string{firstPath: "first", secondPath: "second"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	blank, err := service.New()
	if err != nil {
		t.Fatal(err)
	}
	state, tabID := blank.Editor, blank.TabID
	first, err := service.Open(firstPath)
	if err != nil {
		t.Fatal(err)
	}
	if tabID == "" || first.TabID != tabID {
		t.Fatalf("opening a file changed the blank tab ID from %q to %q", tabID, first.TabID)
	}
	if first != blank || first.Editor != state || first.Editor.Buffer.String() != "first" {
		t.Fatal("Open must reuse the active blank document and its editor")
	}
	buffer := first.Editor.Buffer

	second, err := service.Open(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if second.TabID == "" || second.TabID == tabID {
		t.Fatal("opening another file must allocate a distinct tab ID")
	}
	service.Activate(first)
	buffer.Set("unsaved first")
	saved, alreadyOpen, err := service.SaveAs(first, secondPath)
	if err != nil || !alreadyOpen || saved != second || service.Active() != second {
		t.Fatalf("SaveAs collision = (%v, %v, %v), active = %v", saved, alreadyOpen, err, service.Active())
	}
	if data, err := os.ReadFile(secondPath); err != nil || string(data) != "second" {
		t.Fatalf("colliding target = %q, %v", data, err)
	}
	if service.ByPath(firstPath) != first || first.Editor != state || first.Editor.Buffer != buffer || !first.IsDirty() {
		t.Fatal("SaveAs collision must preserve the original document, state and dirty buffer")
	}

	newPath := filepath.Join(dir, "renamed.txt")
	saved, alreadyOpen, err = service.SaveAs(first, newPath)
	if err != nil || alreadyOpen || saved != first {
		t.Fatalf("SaveAs new path = (%v, %v, %v)", saved, alreadyOpen, err)
	}
	if first.TabID != tabID || service.ByPath(firstPath) != nil || service.ByPath(newPath) != first || !service.Contains(first) {
		t.Fatal("SaveAs must update the path index and preserve the document identity")
	}
	if first.Editor != state || first.Editor.Buffer != buffer || first.IsDirty() {
		t.Fatal("SaveAs must preserve the state and keep the saved buffer clean")
	}
}

func TestSaveAsInSymlinkDirectoryReopensExistingTab(t *testing.T) {
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(dir, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a directory symlink: %v", err)
		}
		t.Fatal(err)
	}

	service := newTestService()
	doc, err := service.New()
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Buffer.Set("saved text")
	linkPath := filepath.Join(linkDir, "notes.txt")
	saved, alreadyOpen, err := service.SaveAs(doc, linkPath)
	if err != nil || alreadyOpen || saved != doc {
		t.Fatalf("SaveAs(%q) returned original document: %t, already open: %t, error: %v",
			linkPath, saved == doc, alreadyOpen, err)
	}

	other, err := service.New()
	if err != nil {
		t.Fatal(err)
	}
	other.Editor.Buffer.Set("another draft")
	for _, path := range []string{linkPath, filepath.Join(realDir, "notes.txt")} {
		service.Activate(other)
		opened, err := service.Open(path)
		if err != nil {
			t.Fatalf("Open(%q): %v", path, err)
		}
		if count := len(service.Documents()); opened != doc || service.Active() != doc || count != 2 {
			t.Fatalf("Open(%q) returned original document: %t, activated original: %t, tabs: %d (want 2)",
				path, opened == doc, service.Active() == doc, count)
		}
	}
}

func TestEncodingAndLineEndingsPreserved(t *testing.T) {
	s := newTestService()
	dir := t.TempDir()

	// 混合行尾的字节应原样保留。
	mixedPath := filepath.Join(dir, "mixed.txt")
	mixedBytes := []byte("first\r\nsecond\nthird\r")
	if err := os.WriteFile(mixedPath, mixedBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Open(mixedPath)
	if err != nil {
		t.Fatal(err)
	}
	if label, isMixed := LineEndingLabel(doc.Editor.Buffer); label != "Mixed" || !isMixed {
		t.Errorf("LineEndingLabel(mixed) = (%q, %v), want (\"Mixed\", true)", label, isMixed)
	}
	if err := s.Save(doc); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(mixedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, mixedBytes) {
		t.Errorf("saved mixed EOL = %q, want %q", saved, mixedBytes)
	}

	// 按 GBK 重新打开文件，验证普通保存保留原始字节。
	gbkPath := filepath.Join(dir, "gbk.txt")
	// "你好" 的 GBK 字节：C4 E3 BA C3
	gbkBytes := []byte{0xC4, 0xE3, 0xBA, 0xC3}
	if err := os.WriteFile(gbkPath, gbkBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	gbkDoc, err := s.Open(gbkPath)
	if err != nil {
		t.Fatal(err)
	}
	if gbkDoc.Encoding != "ISO-8859-1" {
		t.Errorf("initial fallback encoding = %q, want ISO-8859-1", gbkDoc.Encoding)
	}
	if err := s.ReopenWithEncoding(gbkDoc, "GBK"); err != nil {
		t.Fatalf("ReopenWithEncoding(GBK): %v", err)
	}
	if gbkDoc.Encoding != "GBK" || gbkDoc.Editor.Buffer.String() != "你好" {
		t.Errorf("after ReopenWithEncoding(GBK): enc=%q text=%q", gbkDoc.Encoding, gbkDoc.Editor.Buffer.String())
	}
	if err := s.Save(gbkDoc); err != nil {
		t.Fatalf("Save GBK: %v", err)
	}
	savedGBK, _ := os.ReadFile(gbkPath)
	if !bytes.Equal(savedGBK, gbkBytes) {
		t.Errorf("saved GBK = %x, want %x", savedGBK, gbkBytes)
	}
}

func TestSaveAsWithEncodingCommitsAfterWrite(t *testing.T) {
	const text = "你好\r\nsecond\nthird\r"
	service := newTestService()
	doc, err := service.Restore(RestoreState{TabID: "draft", Text: text, Encoding: "UTF-8", Dirty: true})
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	path := filepath.Join(directory, "notes.txt")
	if _, _, err := service.SaveAsWithEncoding(doc, path, "ISO-8859-1"); err == nil {
		t.Fatal("SaveAsWithEncoding succeeded with unencodable text")
	}
	if _, _, err := service.SaveAsWithEncoding(doc, directory, "UTF-8 BOM"); err == nil {
		t.Fatal("SaveAsWithEncoding succeeded when the target was a directory")
	}
	if doc.Path != "" || EncodingLabel(doc) != "UTF-8" || !doc.IsDirty() || doc.Stamp != (FileStamp{}) {
		t.Fatalf("failed SaveAsWithEncoding changed the document: %+v", doc)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unencodable text created the target: %v", err)
	}

	saved, alreadyOpen, err := service.SaveAsWithEncoding(doc, path, "UTF-8 BOM")
	if err != nil || alreadyOpen || saved != doc || EncodingLabel(doc) != "UTF-8 BOM" || doc.IsDirty() {
		t.Fatalf("SaveAsWithEncoding = (%p, %t, %v), document = %+v", saved, alreadyOpen, err, doc)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != utf8BOM+text {
		t.Fatalf("encoded text = %q, %v; want %q", data, err, utf8BOM+text)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := NewFileStamp(info, text, true); doc.Stamp != want {
		t.Errorf("saved stamp = %+v, want %+v", doc.Stamp, want)
	}
}

func TestUTF16SavePreservesBOMAndLeadingCharacter(t *testing.T) {
	for _, format := range []struct {
		encoding string
		prefix   string
		letter   string
	}{
		{encoding: "UTF-16 LE", prefix: "\xff\xfe", letter: "a\x00"},
		{encoding: "UTF-16 BE", prefix: "\xfe\xff", letter: "\x00a"},
	} {
		for _, test := range []struct {
			name   string
			bytes  string
			text   string
			hasBOM bool
		}{
			{name: "single BOM", bytes: format.prefix + format.letter, text: "a", hasBOM: true},
			{name: "leading U+FEFF", bytes: format.prefix + format.prefix + format.letter, text: "\ufeffa", hasBOM: true},
			{name: "without BOM", bytes: format.letter, text: "a"},
		} {
			t.Run(format.encoding+"/"+test.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "utf16.txt")
				if err := os.WriteFile(path, []byte(test.bytes), 0o600); err != nil {
					t.Fatal(err)
				}
				service := newTestService()
				doc, err := service.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				checkSave := func(operation string) {
					t.Helper()
					if doc.Encoding != format.encoding || doc.BOM != test.hasBOM || doc.Editor.Buffer.String() != test.text {
						t.Fatalf("%s: encoding=%q BOM=%v text=%q, want %q %v %q", operation,
							doc.Encoding, doc.BOM, doc.Editor.Buffer.String(), format.encoding, test.hasBOM, test.text)
					}
					if err := service.Save(doc); err != nil {
						t.Fatal(err)
					}
					stored, err := os.ReadFile(path)
					if err != nil || string(stored) != test.bytes {
						t.Fatalf("%s then Save wrote %x, %v; want %x", operation, stored, err, test.bytes)
					}
				}
				if test.hasBOM {
					checkSave("Open")
				}
				if err := service.ReopenWithEncoding(doc, format.encoding); err != nil {
					t.Fatal(err)
				}
				checkSave("ReopenWithEncoding")
			})
		}
	}
}

func TestReopenAndDetectSavedUTF16WithoutBOM(t *testing.T) {
	const text = "a\r\n"
	for _, format := range []struct {
		encoding string
		bytes    string
	}{
		{encoding: "UTF-16 LE", bytes: "a\x00\r\x00\n\x00"},
		{encoding: "UTF-16 BE", bytes: "\x00a\x00\r\x00\n"},
	} {
		t.Run(format.encoding, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			service := newTestService()
			doc, err := service.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.SaveWithEncoding(doc, format.encoding); err != nil {
				t.Fatal(err)
			}
			if err := service.Close(doc, doc); err != nil {
				t.Fatal(err)
			}
			doc, err = service.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			checkDocument := func(operation string) {
				t.Helper()
				if encoding, contents := EncodingLabel(doc), BufferText(doc.Editor.Buffer); encoding != format.encoding || contents != text || doc.BOM {
					t.Errorf("%s: encoding=%q text=%q BOM=%t, want %q %q without BOM", operation, encoding, contents, doc.BOM, format.encoding, text)
				}
			}
			checkDocument("Open")
			if err := service.ReopenWithEncoding(doc, "UTF-8"); err != nil {
				t.Fatal(err)
			}
			if err := service.DetectEncoding(doc); err != nil {
				t.Fatal(err)
			}
			checkDocument("DetectEncoding")
			if err := service.Save(doc); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != format.bytes {
				t.Errorf("Save wrote %x, %v; want %x", data, err, format.bytes)
			}
		})
	}
}

func TestDetectUTF8WithSingleNUL(t *testing.T) {
	const text = "\x00abc"
	if decoded, encoding, hasBOM := decodeDocument([]byte(text)); decoded != text || encoding != "UTF-8" || hasBOM {
		t.Errorf("decodeDocument(%q) = (%q, %q, %t), want UTF-8 text without BOM", text, decoded, encoding, hasBOM)
	}
}
