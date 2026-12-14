package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestDockTabs 验证菜单跟随侧栏顺序，区分未命名草稿并标记活动标签。
func TestDockTabs(t *testing.T) {
	a, _ := newTestApp(t)
	if a.dockMenu() != nil {
		t.Fatal("a single tab should use the system window item")
	}
	a.openFiles("", writeTestFile(t, t.TempDir(), "notes.txt"))
	file := a.documents.Active()
	if err := a.newFile(nil); err != nil {
		t.Fatal(err)
	}
	a.documents.Active().Editor.Buffer.Set("draft")
	if err := a.newFile(nil); err != nil {
		t.Fatal(err)
	}
	a.documents.Reorder([]int{0}, 3)
	items := a.dockMenu().Items()
	if len(items) != 3 || items[0].Label != "Untitled 1 *" || items[1].Label != "Untitled 2" ||
		items[2].Label != "notes.txt" || items[2].ToolTip != file.Path {
		t.Fatalf("unexpected Dock menu: %+v", items)
	}
	if items[0].Checked || !items[1].Checked || items[2].Checked {
		t.Fatal("expected only the active tab to be checked")
	}
}

func TestLastBlankTabLifecycle(t *testing.T) {
	a, d := newTestApp(t)
	tt := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tt.Close)
	tt.Frame()

	if len(a.documents.Documents()) != 1 {
		t.Fatalf("initial tabs = %d, want 1", len(a.documents.Documents()))
	}

	// 最后一个空白 Untitled 点击关闭按钮不应关闭。
	if err := tt.Click("Close tab"); err != nil {
		t.Fatal(err)
	}
	if len(a.documents.Documents()) != 1 || !a.documents.Active().IsBlankUntitled() {
		t.Fatalf("after clicking Close tab on last blank untitled: tabs=%d", len(a.documents.Documents()))
	}

	// 关闭最后一个有内容的标签并放弃修改后，应自动补一个空白标签。
	a.documents.Active().Editor.Buffer.Set("non-empty")
	d.closeChoices = []closeChoice{closeDontSave}
	tt.Frame()
	if err := tt.Click("Close tab"); err != nil {
		t.Fatal(err)
	}
	if len(a.documents.Documents()) != 1 || !a.documents.Active().IsBlankUntitled() {
		t.Fatalf("after closing last dirty tab, expected 1 fresh blank untitled, got tabs=%d", len(a.documents.Documents()))
	}
}

func TestSwitchingDocumentsPreservesEditorState(t *testing.T) {
	application, _ := newTestApp(t)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)

	first := application.documents.Active()
	state, buffer := first.Editor, first.Editor.Buffer
	tester.Type("first")
	selection := state.Selection()

	tester.Key(ui.Cmd, ui.KeyT)
	second := application.documents.Active()
	if second == first || second.Editor == state || second.Editor.Buffer == buffer {
		t.Fatal("new tab did not get its own document, editor and buffer")
	}
	tester.Type("second")

	application.documents.Activate(first)
	tester.Frame()
	if first.Editor != state || first.Editor.Buffer != buffer || state.Selection() != selection {
		t.Fatal("switching back lost the original editor, buffer or selection")
	}
	if !tester.Focused("Textend editor") {
		t.Fatal("activated editor did not regain focus")
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if got := buffer.String(); got != "" {
		t.Errorf("first text after undo = %q, want empty", got)
	}
	if got := second.Editor.Buffer.String(); got != "second" {
		t.Errorf("undo affected second text = %q", got)
	}
}

func TestCloseTabsBelowWithCancel(t *testing.T) {
	a, d := newTestApp(t)
	dir := t.TempDir()
	for _, name := range []string{"one.txt", "two.txt", "three.txt"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := a.documents.Open(p); err != nil {
			t.Fatal(err)
		}
	}
	tabs := a.documents.Documents()
	if len(tabs) != 3 {
		t.Fatalf("len(tabs) = %d, want 3", len(tabs))
	}

	// 修改 two.txt 后不保存，测试 Close Below 在 Cancel 时中止后续关闭。
	tabs[1].Editor.Buffer.Set("dirty two")
	d.closeChoices = []closeChoice{closeCancel}
	if err := a.closeTabsBelow(nil, tabs[0]); err != nil {
		t.Fatal(err)
	}
	if len(a.documents.Documents()) != 3 {
		t.Fatalf("after Cancel in closeTabsBelow, len(tabs) = %d, want 3", len(a.documents.Documents()))
	}

	// 选择 Don't Save 关闭 one.txt 下方的 two.txt 和 three.txt。
	d.closeChoices = []closeChoice{closeDontSave}
	if err := a.closeTabsBelow(nil, tabs[0]); err != nil {
		t.Fatal(err)
	}
	if len(a.documents.Documents()) != 1 || a.documents.Documents()[0].DisplayName != "one.txt" {
		t.Fatalf("after closeTabsBelow Don't Save: tabs = %d", len(a.documents.Documents()))
	}
}

func TestClosingBackgroundDirtyTabRestoresActiveTab(t *testing.T) {
	const originalText, draftText = "original", "unsaved draft"
	for _, testCase := range []struct {
		name     string
		choice   closeChoice
		wantDisk string
	}{
		{"Don't Save", closeDontSave, originalText},
		{"Save", closeSave, draftText},
		{"Cancel", closeCancel, originalText},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			directory := t.TempDir()
			for _, name := range []string{"first.txt", "second.txt", "third.txt"} {
				path := filepath.Join(directory, name)
				if err := os.WriteFile(path, []byte(originalText), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := application.documents.Open(path); err != nil {
					t.Fatal(err)
				}
			}
			documents := application.documents.Documents()
			original, background := documents[0], documents[1]
			background.Editor.Buffer.Set(draftText)
			dialogs.closeChoices = []closeChoice{testCase.choice}
			dialogs.beforeClose = func(name string) {
				if name != background.DisplayName || application.documents.Active() != background {
					t.Errorf("close prompt for %q should activate %q", name, background.DisplayName)
				}
			}

			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			if err := tester.Click(original.DisplayName); err != nil {
				t.Fatal(err)
			}
			if application.documents.Active() != original {
				t.Fatalf("expected %q to be active before Close", original.DisplayName)
			}
			neighbor := documents[2]
			application.documents.OnDidChange(func() {
				if application.documents.Active() == neighbor {
					t.Errorf("closing the background tab activated neighbor %q", neighbor.DisplayName)
				}
			})
			if err := tester.RightClick(background.DisplayName); err != nil {
				t.Fatal(err)
			}
			if err := tester.ChooseMenuItem("Close"); err != nil {
				t.Fatal(err)
			}
			if len(dialogs.closeChoices) != 0 {
				t.Fatal("closing the dirty tab should prompt")
			}
			wantActive := original
			isCanceled := testCase.choice == closeCancel
			if isCanceled {
				wantActive = background
				if background.Editor.Buffer.String() != draftText || !background.IsDirty() {
					t.Error("Cancel should preserve unsaved edits")
				}
			}
			if application.documents.Contains(background) != isCanceled {
				t.Errorf("background tab should remain open only after Cancel")
			}
			active := application.documents.Active()
			if active == nil {
				t.Fatalf("no active tab after Close, want %q", wantActive.DisplayName)
			}
			if active != wantActive {
				t.Errorf("active tab after Close = %q, want %q", active.DisplayName, wantActive.DisplayName)
			}
			if data, err := os.ReadFile(background.Path); err != nil || string(data) != testCase.wantDisk {
				t.Errorf("disk after Close = (%q, %v), want %q", data, err, testCase.wantDisk)
			}
		})
	}
}

func TestClosingTabsPreservesEditorScroll(t *testing.T) {
	for _, testCase := range []struct {
		name            string
		isClosingActive bool
		isCanceled      bool
	}{
		{name: "close active and return to neighbor", isClosingActive: true},
		{name: "close background"},
		{name: "cancel close", isCanceled: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			directory := t.TempDir()
			for _, name := range []string{"first.txt", "second.txt"} {
				path := filepath.Join(directory, name)
				if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 400)), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := application.documents.Open(path); err != nil {
					t.Fatal(err)
				}
			}
			documents := application.documents.Documents()
			first, second := documents[0], documents[1]
			tester := ui.NewTester(application.View, 900, 600)
			t.Cleanup(tester.Close)
			if err := tester.Click(first.DisplayName); err != nil {
				t.Fatal(err)
			}
			if testCase.isCanceled {
				tester.Type("draft ")
				dialogs.closeChoices = []closeChoice{closeCancel}
			}
			tester.Scroll(ui.Point{X: 450, Y: 280}, 0, 1000)
			scroll, cursor := first.Editor.ScrollY(), first.Editor.CursorPos()
			if scroll <= first.Editor.ViewportHeight() || cursor.Line != 0 {
				t.Fatalf("expected first-line caret outside the viewport, got cursor %+v and scroll %g", cursor, scroll)
			}

			switch {
			case testCase.isCanceled:
				tester.Key(ui.Cmd, ui.KeyW)
				if len(dialogs.closeChoices) != 0 || !first.IsDirty() {
					t.Fatal("Cancel should keep the original dirty tab open")
				}
			case testCase.isClosingActive:
				if err := tester.Click(second.DisplayName); err != nil {
					t.Fatal(err)
				}
				tester.Key(ui.Cmd, ui.KeyW)
			default:
				if err := tester.RightClick(second.DisplayName); err != nil {
					t.Fatal(err)
				}
				if err := tester.ChooseMenuItem("Close"); err != nil {
					t.Fatal(err)
				}
			}
			if application.documents.Active() != first || application.documents.Contains(second) != testCase.isCanceled {
				t.Fatal("close action did not leave the expected open and active tabs")
			}
			if !tester.Focused("Textend editor") {
				t.Error("editor should have focus after the close action")
			}
			if got := first.Editor.ScrollY(); got != scroll {
				t.Errorf("editor scroll after close action = %g, want %g", got, scroll)
			}
		})
	}
}

func TestTabSidebarDragReorder(t *testing.T) {
	a, _ := newTestApp(t)
	dir := t.TempDir()
	for _, name := range []string{"first.txt", "second.txt", "third.txt"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := a.documents.Open(p); err != nil {
			t.Fatal(err)
		}
	}

	tt := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tt.Close)
	tt.Frame()

	firstRect, ok1 := tt.Find("first.txt")
	thirdRect, ok3 := tt.Find("third.txt")
	if !ok1 || !ok3 {
		t.Fatalf("Find tabs: first=%v third=%v", ok1, ok3)
	}

	// 1. 悬停在标签页上时鼠标指针应为 CursorPointer。
	start := ui.Point{X: firstRect.X + 20, Y: firstRect.Y + firstRect.H/2}
	tt.MoveTo(start)
	if got := tt.Cursor(); got != style.CursorPointer {
		t.Errorf("hover tab cursor = %v, want %v", got, style.CursorPointer)
	}

	// 2. 拖拽 first.txt 到 third.txt 下半部分之后。
	target := ui.Point{X: thirdRect.X + 20, Y: thirdRect.Y + thirdRect.H}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X, Y: start.Y + 8})
	tt.MoveTo(target)
	tt.Release(target)

	tabs := a.documents.Documents()
	got := []string{tabs[0].DisplayName, tabs[1].DisplayName, tabs[2].DisplayName}
	if got[0] != "second.txt" || got[1] != "third.txt" || got[2] != "first.txt" {
		t.Fatalf("after drag reorder, tabs = %v, want [second.txt third.txt first.txt]", got)
	}

	// 3. 拖拽下方标签（third.txt）并移出第一个标签页上方区域（y < 0）：松手后落到最上方。
	secondRowRect, _ := tt.Find("third.txt")
	start = ui.Point{X: secondRowRect.X + 20, Y: secondRowRect.Y + secondRowRect.H/2}
	target = ui.Point{X: start.X, Y: -20}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X, Y: start.Y - 10})
	tt.MoveTo(target)
	tt.Release(target)

	tabs = a.documents.Documents()
	got = []string{tabs[0].DisplayName, tabs[1].DisplayName, tabs[2].DisplayName}
	if got[0] != "third.txt" || got[1] != "second.txt" || got[2] != "first.txt" {
		t.Fatalf("after drop above first tab, tabs = %v, want [third.txt second.txt first.txt]", got)
	}

	// 4. 拖拽过程中切换应用窗口（窗口失焦 SetFocused(false)）：拖拽立即取消，不应触发重排。
	secondRowRect, _ = tt.Find("second.txt")
	start = ui.Point{X: secondRowRect.X + 20, Y: secondRowRect.Y + secondRowRect.H/2}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X, Y: start.Y + 15})
	tt.SetFocused(false)
	tt.SetFocused(true)
	tabs = a.documents.Documents()
	got = []string{tabs[0].DisplayName, tabs[1].DisplayName, tabs[2].DisplayName}
	if got[0] != "third.txt" || got[1] != "second.txt" || got[2] != "first.txt" {
		t.Errorf("canceled drag on window blur should not reorder tabs, got %v", got)
	}
}
