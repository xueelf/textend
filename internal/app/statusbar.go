package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
)

// statusBarHeight 与原型图的状态栏高度一致。
const statusBarHeight = 30

// statusBar 绘制 30px 的核心状态区。
func (a *App) statusBar() {
	// MyGo beta.10 的命中检测会跳过静态项，点击 Spaces 或 Plain Text 时 KeepFocus 无法保焦。
	// 上游修复后，确认 TestClickingOtherAreasKeepsEditorFocused 通过，再移除此注释。
	// https://github.com/egoist/mygo/blob/v1.0.0-beta.10/ui/input.go#L303-L310
	// https://github.com/egoist/mygo/blob/v1.0.0-beta.10/ui/input.go#L905-L922
	ui.Row().KeepFocus().Style(
		s.Height(statusBarHeight), s.Width(s.Fill), s.Padding(0, 8), s.Gap(4), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool {
			a.documentRevision.Get()
			return a.documents.Active() != nil
		}, a.statusItems)
	})
}

// statusItems 绑定当前标签的编辑状态，并保留编码和行尾弹窗的锚点。
func (a *App) statusItems() {
	statusStaticItem(func() string {
		a.documentRevision.Get()
		doc := a.documents.Active()
		if doc == nil {
			return ""
		}
		pos := doc.Editor.CursorPos()
		return fmt.Sprintf("Ln %d, Col %d", pos.Line+1, pos.Col+1)
	})
	encoding := func() string {
		a.documentRevision.Get()
		return document.EncodingLabel(a.documents.Active())
	}
	eol := ui.NewMemo(func() eolStatus {
		a.documentRevision.Get()
		doc := a.documents.Active()
		if doc == nil {
			return eolStatus{}
		}
		doc.Editor.Version()
		label, isMixed := document.LineEndingLabel(doc.Editor.Buffer)
		return eolStatus{Label: label, IsMixed: isMixed}
	})

	statusStaticItem(encoding)
	statusStaticItem(func() string { return eol.Get().Label })
	statusStaticItem(fmt.Sprintf("Spaces: %d", defaultTabSize))
	statusStaticItem("Plain Text")
}

// eolStatus 汇总状态栏行尾文本和 Mixed 强调色。
type eolStatus struct {
	Label   string
	IsMixed bool
}

// statusStaticItem 绘制静态不可点击的状态栏项。
func statusStaticItem[V ui.StringValue](label V) {
	ui.Row().Style(s.Height(s.Fill), s.Padding(0, 8), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}
