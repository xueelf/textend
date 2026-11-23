package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
)

// TestPaletteReplacesEncodingPicker 验证同一快捷键可以从编码选择器切换到命令面板，再关闭面板。
func TestPaletteReplacesEncodingPicker(t *testing.T) {
	application, _ := newTestApp(t)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	if err := tester.Click("UTF-8"); err != nil {
		t.Fatal(err)
	}
	if got := application.overlaySignal.Peek(); got != overlayEncoding {
		t.Fatalf("clicking UTF-8 on Untitled: overlay = %v, want overlayEncoding", got)
	}
	for _, want := range []overlayKind{overlayPalette, overlayNone} {
		tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
		if got := application.overlaySignal.Peek(); got != want {
			t.Fatalf("Cmd+Shift+P: overlay = %v, want %v", got, want)
		}
	}
}

func TestPaletteLineEndingRefreshesTab(t *testing.T) {
	a, _ := newTestApp(t)
	file := filepath.Join(t.TempDir(), "line-endings.txt")
	if err := os.WriteFile(file, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := a.documents.Open(file)
	if err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("line-ending CRLF")
	revision := a.documentRevision.Peek()
	tester.Key(0, ui.KeyEnter)

	if got := doc.Editor.Buffer.LineEnding(); got != "\r\n" {
		t.Fatalf("line ending = %q, want CRLF", got)
	}
	if !doc.IsDirty() || a.documentRevision.Peek() == revision {
		t.Error("line ending conversion must mark the buffer dirty and notify the tab view")
	}
	if !tester.HasExactText("CRLF") {
		t.Error("the status bar must show CRLF")
	}
}

func TestEOLAndEncodingPickers(t *testing.T) {
	a, _ := newTestApp(t)
	file := filepath.Join(t.TempDir(), "sample.txt")
	const mixedText = "line1\nline2\r\nline3\rline4"
	const crlfText = "line1\r\nline2\r\nline3\r\nline4"
	if err := os.WriteFile(file, []byte(mixedText), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := a.documents.Open(file)
	if err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tt.Close)
	tt.Frame()

	// 从混合行尾切换到 CRLF，并验证末行无换行的状态也被保留。
	tt.Click("Mixed")
	if a.overlaySignal.Peek() != overlayEOL {
		t.Fatalf("overlay = %v, want overlayEOL", a.overlaySignal.Peek())
	}
	tt.Click("CRLF")
	if a.overlaySignal.Peek() != overlayNone {
		t.Errorf("overlay after choosing CRLF = %v, want overlayNone", a.overlaySignal.Peek())
	}
	if text := document.BufferText(doc.Editor.Buffer); text != crlfText {
		t.Fatalf("converted text = %q, want %q", text, crlfText)
	}
	if doc.Editor.Buffer.CanUndo() {
		t.Errorf("EOL conversion should not enter undo history")
	}

	// 打开编码选择器，检查它是否与状态项的左边缘对齐。
	utf8Btn, ok := tt.Find("UTF-8")
	if !ok {
		t.Fatal("UTF-8 status item not found")
	}
	tt.Click("UTF-8")
	if a.overlaySignal.Peek() != overlayEncoding {
		t.Fatalf("overlay = %v, want overlayEncoding", a.overlaySignal.Peek())
	}
	reopenDialog, ok := tt.Find("Reopen as")
	if !ok {
		t.Fatal("Reopen as dialog not found")
	}
	if reopenDialog.X != utf8Btn.X {
		t.Errorf("Reopen as X = %v, want UTF-8 button X = %v", reopenDialog.X, utf8Btn.X)
	}
	if reopenBottom := reopenDialog.Y + reopenDialog.H; reopenBottom != utf8Btn.Y {
		t.Errorf("Reopen as bottom = %v, want UTF-8 button top = %v (1px border overlap at statusBar top)", reopenBottom, utf8Btn.Y)
	}

	// 单击 CRLF 应直接切换到行尾选择器，并与状态项左对齐。
	crlfBtn, ok := tt.Find("CRLF")
	if !ok {
		t.Fatal("CRLF status item not found")
	}
	tt.Click("CRLF")
	if a.overlaySignal.Peek() != overlayEOL {
		t.Fatalf("single click on CRLF while encoding picker open: overlay = %v, want overlayEOL", a.overlaySignal.Peek())
	}
	eolDialog, ok := tt.Find("Line endings")
	if !ok {
		t.Fatal("Line endings dialog not found")
	}
	if eolDialog.X != crlfBtn.X {
		t.Errorf("Line endings X = %v, want CRLF button X = %v", eolDialog.X, crlfBtn.X)
	}
	if eolBottom := eolDialog.Y + eolDialog.H; eolBottom != crlfBtn.Y {
		t.Errorf("Line endings bottom = %v, want CRLF button top = %v", eolBottom, crlfBtn.Y)
	}

	// 再单击 UTF-8 直接切回编码选择器，再次点击 UTF-8 应关闭它。
	tt.Click("UTF-8")
	if a.overlaySignal.Peek() != overlayEncoding {
		t.Fatalf("single click on UTF-8 while EOL picker open: overlay = %v, want overlayEncoding", a.overlaySignal.Peek())
	}
	tt.Click("UTF-8")
	if a.overlaySignal.Peek() != overlayNone {
		t.Fatalf("second click on UTF-8 should close picker: overlay = %v, want overlayNone", a.overlaySignal.Peek())
	}
	tt.Click("UTF-8")
	// 输入搜索词后选择 GBK。
	tt.Type("GBK")
	tt.Click("GBK")
	if doc.Encoding != "GBK" {
		t.Errorf("doc.Encoding = %q, want GBK", doc.Encoding)
	}
}
