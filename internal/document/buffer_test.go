package document

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TestReloadTextPreservesView 确认改动中间行和首尾行尾时保留选区、查找范围和滚动位置。
func TestReloadTextPreservesView(t *testing.T) {
	wideLine := strings.Repeat("text ", 90)
	first := strings.Repeat(wideLine+"\r\n", 60)
	last := strings.Repeat(wideLine+"\n", 60)
	original := first + "old\r" + last
	updated := strings.ReplaceAll(first, "\r\n", "\n") + "new\n行\r\n" + strings.ReplaceAll(last, "\n", "\r\n")
	state := &editor.State{Buffer: editor.NewBuffer(original)}
	doc := &Document{Editor: state}
	view := ui.NewTester(func() {
		editor.View(state).Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 800, 500)
	t.Cleanup(view.Close)
	view.Frame()
	state.Select(0, 9)
	state.Run(editor.FindInSelection)
	state.SetFindQuery(editor.FindQuery{Text: "text"})
	view.Frame()
	state.SetScrollY(300)
	state.SetScrollX(420)
	view.Frame()
	selection := state.Selection()
	x, y := state.ScrollX(), state.ScrollY()
	if matches, _ := state.FindMatches(); matches != 2 || x <= 0 || y <= 0 {
		t.Fatalf("before reload: matches=%d, scroll=(%g,%g)", matches, x, y)
	}
	doc.ReloadText(updated)
	view.Frame()
	if matches, _ := state.FindMatches(); matches != 2 || state.Selection() != selection || state.ScrollX() != x || state.ScrollY() != y {
		t.Errorf("after reload: matches=%d, selection=%v, scroll=(%g,%g), want 2, %v, (%g,%g)", matches, state.Selection(), state.ScrollX(), state.ScrollY(), selection, x, y)
	}
	if BufferText(state.Buffer) != updated || doc.IsDirty() {
		t.Fatal("reload did not adopt the new disk contents and line endings")
	}
	if !state.Buffer.Undo() || BufferText(state.Buffer) != original || !doc.IsDirty() {
		t.Fatal("one undo should restore the original text and mixed line endings")
	}
}
