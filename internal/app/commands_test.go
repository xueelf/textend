package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
)

func TestPaletteThemeSwitchAndDirtySettingsSync(t *testing.T) {
	a, _ := newTestApp(t)
	if err := a.openSettings(nil); err != nil {
		t.Fatalf("openSettings: %v", err)
	}
	settingsDoc := a.documents.Active()
	// 模拟用户编辑后尚未保存的有效配置。
	settingsDoc.Editor.Buffer.Set("{\n  \"customKey\": 123,\n  \"theme\": \"ayu-light\"\n}\n")
	if !settingsDoc.IsDirty() {
		t.Fatal("settings.json should be dirty")
	}

	tt := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tt.Close)
	tt.Frame()
	commandText := func() string {
		t.Helper()
		for _, node := range tt.Access().Nodes {
			if node.Label == "Command palette query" {
				return node.Value
			}
		}
		t.Fatal("command palette input was not found")
		return ""
	}

	// 从命令列表末尾进入主题选择，再用鼠标提交。
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	if a.overlaySignal.Peek() != overlayPalette {
		t.Fatalf("after Cmd+Shift+P, overlay = %v, want overlayPalette", a.overlaySignal.Peek())
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if commandText() != "theme" {
		t.Fatalf("after Shift+Tab to last command, paletteQuery = %q, want %q", commandText(), "theme")
	}
	tt.Key(0, ui.KeyEnter)
	if commandText() != "theme " {
		t.Fatalf("after Enter on theme, paletteQuery = %q, want %q", commandText(), "theme ")
	}
	tt.Click("ayu-mirage")

	if a.theme.ID != "ayu-mirage" {
		t.Errorf("theme = %q, want ayu-mirage", a.theme.ID)
	}
	if !settingsDoc.IsDirty() {
		t.Errorf("dirty settings.json should stay dirty after programmatic patch")
	}
	bufText := settingsDoc.Editor.Buffer.String()
	if !strings.Contains(bufText, `"customKey": 123`) || !strings.Contains(bufText, `"theme": "ayu-mirage"`) {
		t.Errorf("settings buffer text = %s", bufText)
	}

	// 用补全键来回预览，确认筛选词不变。输入空格后才进入参数列表。
	a.openPalette()
	tt.Frame()
	tt.Type("th")
	tt.Key(0, ui.KeyTab)
	if got := commandText(); got != "theme" || !tt.HasExactText("close-others") {
		t.Fatalf("after first Tab on 'th': input = %q, candidates = %v", got, tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if commandText() != "close-others" {
		t.Fatalf("after 2nd Tab on 'th': query=%q, want 'close-others'", commandText())
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if commandText() != "theme" {
		t.Fatalf("after Shift+Tab: query=%q, want 'theme'", commandText())
	}
	tt.Type(" ")
	if got := commandText(); got != "theme " || !tt.HasExactText("ayu-light") {
		t.Fatalf("after typing space: input = %q, candidates = %v", got, tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if a.theme.ID != "ayu-light" || a.committedThemeID() != "ayu-mirage" {
		t.Fatalf("1st Tab preview: theme=%q committed=%q, want ayu-light and ayu-mirage", a.theme.ID, a.committedThemeID())
	}
	tt.Key(0, ui.KeyTab)
	if a.theme.ID != "ayu-dark" || a.committedThemeID() != "ayu-mirage" {
		t.Fatalf("2nd Tab preview: theme=%q committed=%q, want ayu-dark and ayu-mirage", a.theme.ID, a.committedThemeID())
	}
	// 按 Esc 取消：应回滚到已提交的 ayu-mirage。
	tt.Key(0, ui.KeyEscape)
	if a.theme.ID != "ayu-mirage" || a.overlaySignal.Peek() != overlayNone {
		t.Fatalf("after Escape cancel: theme=%q overlay=%v, want ayu-mirage and overlayNone", a.theme.ID, a.overlaySignal.Peek())
	}

	// 再次打开，Tab 预览到 ayu-dark，按 Enter 正式提交应用。
	a.openPalette()
	tt.Frame()
	tt.Type("theme ")
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Shift, ui.KeyTab)
	if commandText() != "theme ayu-dark" || a.theme.ID != "ayu-dark" {
		t.Fatalf("after Tab/Shift+Tab in theme args: query=%q theme=%q", commandText(), a.theme.ID)
	}
	tt.Key(0, ui.KeyEnter)
	if a.theme.ID != "ayu-dark" || a.committedThemeID() != "ayu-dark" || a.overlaySignal.Peek() != overlayNone {
		t.Errorf("after Enter on 'theme ayu-dark': theme=%q committed=%q overlay=%v", a.theme.ID, a.committedThemeID(), a.overlaySignal.Peek())
	}

	// 窗口宽度变化时，补全栏和输入行的总高度始终为 60 像素。
	a.openPalette()
	tt.Resize(600, 600)
	tt.Frame()
	narrowPal, ok1 := tt.Find("Command palette")
	tt.Resize(1400, 600)
	tt.Frame()
	widePal, ok2 := tt.Find("Command palette")
	if !ok1 || !ok2 || widePal.H != narrowPal.H || widePal.H != 60 {
		t.Errorf("wildmenu palette height: narrow=%v wide=%v, want both equal to 60", narrowPal.H, widePal.H)
	}
}

// TestPaletteClickKeepsTypingInQuery 验证点击面板空白处或命令后，键盘输入仍用于筛选。
func TestPaletteClickKeepsTypingInQuery(t *testing.T) {
	application, _ := newTestApp(t)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("theme")
	panel, ok := tester.Find("Command palette")
	if !ok {
		t.Fatal("missing command palette")
	}
	// 分别点击命令说明和候选栏的右侧留白。
	for _, y := range []float32{panel.Y + 5, panel.Y + panel.H - statusBarHeight - tabRowHeight/2} {
		tester.ClickAt(ui.Point{X: panel.X + panel.W - 8, Y: y})
		if !tester.Focused("Command palette query") {
			t.Errorf("lost command input after clicking inside the palette at y=%g", y)
		}
	}
	if err := tester.Click("theme"); err != nil {
		t.Fatal(err)
	}
	tester.Type("ayu-d")
	if !tester.HasExactText("ayu-dark") || tester.HasExactText("ayu-light") || application.documents.Active().Editor.Buffer.Len() != 0 {
		t.Fatal("typing after a click should filter theme candidates without editing the document")
	}
}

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

// TestPaletteEncodingCommandsFindAliases 验证编码别名可以用于重开和保存。
func TestPaletteEncodingCommandsFindAliases(t *testing.T) {
	for _, command := range []string{"reopen-encoding", "save-encoding"} {
		t.Run(command, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			doc := application.documents.Active()
			doc.Editor.Buffer.Set("中文")
			dialogs.savePath = filepath.Join(t.TempDir(), "notes.txt")

			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
			tester.Type(command + " CP936")
			if !tester.HasExactText("GBK") {
				t.Fatal("CP936 should show the GBK encoding")
			}
			tester.Key(0, ui.KeyEnter)
			if doc.Encoding != "GBK" || application.overlaySignal.Peek() != overlayNone {
				t.Fatalf("after Enter: encoding = %q, overlay = %v", doc.Encoding, application.overlaySignal.Peek())
			}
			if command == "save-encoding" {
				data, err := os.ReadFile(dialogs.savePath)
				if err != nil || string(data) != "\xd6\xd0\xce\xc4" {
					t.Fatalf("saved GBK bytes = (%x, %v)", data, err)
				}
			}
		})
	}
}

// TestEncodingPalettePrefersDisplayNameMatches 验证编码名称匹配优先于别名匹配。
func TestEncodingPalettePrefersDisplayNameMatches(t *testing.T) {
	application, _ := newTestApp(t)
	items := application.resolvePalette("save-encoding indows", application.paletteContext()).Items
	if len(items) == 0 || items[0].Label != "Windows-1250" {
		t.Fatal("display-name matches should appear before the windows-936 alias")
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
	tt.Key(ui.Cmd, ui.KeyZ)
	if text := document.BufferText(doc.Editor.Buffer); text != mixedText || doc.IsDirty() || !tt.HasExactText("Mixed") || doc.Editor.Buffer.CanUndo() {
		t.Fatalf("undo line ending conversion: text=%q dirty=%v canUndo=%v, want original clean Mixed text after one undo", text, doc.IsDirty(), doc.Editor.Buffer.CanUndo())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if text := document.BufferText(doc.Editor.Buffer); text != crlfText || !doc.IsDirty() || !tt.HasExactText("CRLF") {
		t.Fatalf("redo line ending conversion: text=%q dirty=%v, want CRLF text and dirty", text, doc.IsDirty())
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

// TestPaletteExactLineEnding 验证回车采用完整名称，Tab 仍可选中同前缀的其他行尾。
func TestPaletteExactLineEnding(t *testing.T) {
	application, _ := newTestApp(t)
	buffer := application.documents.Active().Editor.Buffer
	buffer.Set("one\ntwo")
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)

	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("line-ending CR")
	tester.Key(0, ui.KeyEnter)
	if got := document.BufferText(buffer); got != "one\rtwo" {
		t.Fatalf("line-ending CR: got %q, want CR", got)
	}

	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("line-ending cr")
	tester.Key(0, ui.KeyTab)
	tester.Key(0, ui.KeyTab)
	tester.Key(0, ui.KeyEnter)
	if got := document.BufferText(buffer); got != "one\r\ntwo" {
		t.Fatalf("line-ending cr followed by two Tabs: got %q, want CRLF", got)
	}
}
