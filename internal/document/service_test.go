package document

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

// newTestService 为每个测试文档创建独立的编辑器状态。
func newTestService() *Service {
	return New(func() *editor.State { return &editor.State{} })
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

func TestDetectUTF8WithSingleNUL(t *testing.T) {
	const text = "\x00abc"
	if decoded, encoding, hasBOM := decodeDocument([]byte(text)); decoded != text || encoding != "UTF-8" || hasBOM {
		t.Errorf("decodeDocument(%q) = (%q, %q, %t), want UTF-8 text without BOM", text, decoded, encoding, hasBOM)
	}
}
