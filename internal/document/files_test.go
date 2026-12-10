package document

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestClosedDocumentCannotOverwriteFile 验证保存和另存都在写盘前拒绝已关闭的文档。
func TestClosedDocumentCannotOverwriteFile(t *testing.T) {
	directory := t.TempDir()
	original := filepath.Join(directory, "original.txt")
	target := filepath.Join(directory, "target.txt")
	for _, path := range []string{original, target} {
		if err := os.WriteFile(path, []byte("saved"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := newTestService()
	doc, err := service.Open(original)
	if err != nil {
		t.Fatal(err)
	}
	doc.Editor.Buffer.Set("draft")
	if err := service.Close(doc, nil); err != nil {
		t.Fatal(err)
	}
	if err := service.Save(doc); !errors.Is(err, errDocumentNotOpen) {
		t.Errorf("Save = %v, want %v", err, errDocumentNotOpen)
	}
	if _, _, err := service.SaveAs(doc, target); !errors.Is(err, errDocumentNotOpen) {
		t.Errorf("SaveAs = %v, want %v", err, errDocumentNotOpen)
	}
	for _, path := range []string{original, target} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "saved" {
			t.Errorf("file %q after rejected save = (%q, %v)", path, data, err)
		}
	}
}
