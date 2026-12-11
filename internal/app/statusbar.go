package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
)

// statusBarHeight 与原型图的状态栏高度一致。
const statusBarHeight = 30

var iconChevronDown = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" d="m6 9 6 6 6-6"/></svg>`))

// statusBar 绘制 30px 的核心状态区。
func (a *App) statusBar() {
	// MyGo v0.11.1 点击静态项时会保留焦点。#2899 在 1.0 恢复了 KeepFocus，
	// 但 beta.10 和 beta.11 的命中检测仍跳过静态区域。点击 Spaces 或 Plain Text 时，
	// KeepFocus 检查找不到状态栏，编辑器随即失焦。
	// 上游修复后，确认 TestClickingOtherAreasKeepsEditorFocused 通过，再移除此注释。
	// https://github.com/egoist/mygo/pull/2899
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
	encodingAnchor := statusActionItem(encoding, func() bool { return false },
		func() bool { return a.overlaySignal.Get() == overlayEncoding },
		func() { a.toggleStatusPicker(overlayEncoding) })
	eolAnchor := statusActionItem(func() string { return eol.Get().Label }, func() bool { return eol.Get().IsMixed },
		func() bool { return a.overlaySignal.Get() == overlayEOL },
		func() { a.toggleStatusPicker(overlayEOL) })

	ui.Show(func() bool { return a.overlaySignal.Get() == overlayEOL }, func() { a.renderEOLPicker(eolAnchor) })
	ui.Show(func() bool { return a.overlaySignal.Get() == overlayEncoding }, func() { a.renderEncodingPicker(encodingAnchor) })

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

// statusActionItem 绘制带下拉箭头的状态栏项，主题配色与标签栏统一。
func statusActionItem(label func() string, hasAccent, isSelected func() bool, onClick func()) ui.Element {
	return ui.Row().Label(label).OnClick(onClick).Style(
		s.Height(s.Fill), s.Align(s.Center), s.Gap(3), s.Padding(0, 8), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			text, hover := s.Palette.TextMuted, s.Palette.Text
			background, hoverBackground := s.Transparent, s.Palette.SurfaceHover
			if isSelected() {
				text = s.Palette.Text
				background, hoverBackground = s.Palette.Background, s.Palette.Background
			}
			if hasAccent() {
				text, hover = s.Palette.Accent, s.Palette.Accent
			}
			return s.Of(s.TextColor(text), s.Background(background),
				s.Hover(s.Background(hoverBackground), s.TextColor(hover)))
		}),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(11))
		ui.Icon(iconChevronDown).Style(s.Width(10), s.Height(10))
	})
}
