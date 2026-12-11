package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xueelf/textend/internal/document"
)

// eolOption 描述行尾选择器中的一个目标行尾。
type eolOption struct {
	Label       string
	Description string
	Ending      string
}

var eolOptions = []eolOption{
	{Label: "LF", Description: "Unix", Ending: "\n"},
	{Label: "CRLF", Description: "Windows", Ending: "\r\n"},
	{Label: "CR", Description: "Classic Mac", Ending: "\r"},
}

// toggleStatusPicker 切换状态栏的编码或行尾弹窗，只允许为可编辑文档打开。
func (a *App) toggleStatusPicker(kind overlayKind) {
	if a.overlaySignal.Peek() == kind {
		a.closeOverlay()
		return
	}
	if doc := a.documents.Active(); doc != nil && !doc.Editor.ReadOnly {
		a.overlaySignal.Set(kind)
	}
}

// closeOverlay 关闭浮层，回滚未提交的主题预览，并恢复编辑器焦点。
func (a *App) closeOverlay() {
	a.overlaySignal.Set(overlayNone)
	a.applyThemeVariant(a.committedThemeID())
	a.requestEditorFocus()
}

// revealOverlayRow 将键盘选中的行滚入补全栏或编码列表的视口。
func revealOverlayRow(selected *ui.Signal[int], rows []ui.Element) {
	ui.Watch(selected.Get, func(index, _ int) {
		if index >= 0 && index < len(rows) {
			rows[index].ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

// attachPicker 在状态项左上方按零间距打开选择器。
func (a *App) attachPicker(anchor ui.Element, label string, width int, build func(ui.Element)) {
	ui.AttachTo(anchor, ui.Placement{Side: ui.SideTop, Align: s.Start, EdgeMargin: -1}, func(panel ui.Element) {
		panel.KeepFocus().Role(ui.RoleDialog).Label(label).
			OnPressOutside(a.closeOverlay).
			OverlayShortcut(0, ui.KeyEscape, a.closeOverlay).
			Style(s.Width(width), s.Padding(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		build(panel)
	})
}

// renderEOLPicker 绘制无内边距的行尾选择器。
func (a *App) renderEOLPicker(anchor ui.Element) {
	doc := a.documents.Active()
	currentLabel, isMixed := document.LineEndingLabel(doc.Editor.Buffer)
	initial := 0
	for index, option := range eolOptions {
		if !isMixed && option.Label == currentLabel {
			initial = index
			break
		}
	}
	selected := ui.NewSignal(initial)
	apply := func(index int) {
		a.applyLineEnding(doc, eolOptions[index].Ending)
		a.closeOverlay()
	}

	a.attachPicker(anchor, "Line endings", 144, func(panel ui.Element) {
		// 打开时接收键盘导航，关闭时把焦点交回编辑器。
		panel.Focusable().AutoFocus().OverlayShortcut(0, ui.KeyDown, func() {
			advancePickerRow(selected, len(eolOptions), 1)
		}).OverlayShortcut(0, ui.KeyUp, func() {
			advancePickerRow(selected, len(eolOptions), -1)
		}).OverlayShortcut(0, ui.KeyEnter, func() {
			apply(selected.Peek())
		}).Children(func() {
			for index, option := range eolOptions {
				pickerRow(option.Label, option.Description, !isMixed && option.Label == currentLabel,
					func() bool { return selected.Get() == index }, func() { apply(index) })
			}
		})
	})
}

// renderEncodingPicker 绘制无内边距的编码选择器。
func (a *App) renderEncodingPicker(anchor ui.Element) {
	currentLabel := document.EncodingLabel(a.documents.Active())
	all := document.Encodings()
	initial := 0
	for index, encoding := range all {
		if encoding.ID == currentLabel {
			initial = index
			break
		}
	}
	query := ui.NewSignal("")
	selected := ui.NewSignal(initial)
	matches := ui.NewMemoFunc(func() []document.EncodingInfo {
		text := query.Get()
		filtered := make([]document.EncodingInfo, 0, len(all))
		for _, encoding := range all {
			if encoding.Matches(text) {
				filtered = append(filtered, encoding)
			}
		}
		return filtered
	}, nil)
	apply := func(encodingID string) {
		a.closeOverlay()
		_ = a.applyDocumentEncoding(nil, false, encodingID)
		a.invalidateWindow()
	}

	a.attachPicker(anchor, "Reopen as", 204, func(panel ui.Element) {
		panel.Children(func() {
			ui.Row().Style(
				s.Height(tabRowHeight), s.Width(s.Fill), s.Padding(0, tabLabelPadding), s.Align(s.Center),
				s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.TextInputBase(query).Placeholder("Search encodings…").OnChange(func() {
					selected.Set(0)
				}).OnTextKey(func(key ui.TextKey) bool {
					if key.Mods != 0 {
						return false
					}
					options := matches.Peek()
					switch key.Key {
					case ui.KeyDown:
						advancePickerRow(selected, len(options), 1)
					case ui.KeyUp:
						advancePickerRow(selected, len(options), -1)
					case ui.KeyEnter:
						if index := selected.Peek(); index < len(options) {
							apply(options[index].ID)
						}
					default:
						return false
					}
					return true
				}).Label("Search encodings…").AutoFocus().Style(s.Grow(1), s.FontSize(12), s.TextColor(s.Palette.Text))
			})

			ui.ScrollView().Scrollbars(false).Style(s.Width(s.Fill), s.MaxHeight(240), s.Padding(0)).Children(func() {
				ui.Dynamic(func() {
					options := matches.Get()
					rows := make([]ui.Element, len(options))
					for index, encoding := range options {
						rows[index] = pickerRow(encoding.ID, encoding.Description, encoding.ID == currentLabel,
							func() bool { return selected.Get() == index }, func() { apply(encoding.ID) })
					}
					revealOverlayRow(selected, rows)
				})
			})
		})
	})
}

// advancePickerRow 在选择器选项间循环移动键盘选中态。
func advancePickerRow(selected *ui.Signal[int], count, delta int) {
	if count > 0 {
		selected.Set((selected.Peek() + count + delta) % count)
	}
}

// pickerRow 绘制编码或行尾选择器中的 30px 整行项。
func pickerRow(name, description string, isActive bool, isSelected func() bool, onClick func()) ui.Element {
	background := s.Background(func() s.Color {
		switch {
		case isActive:
			return s.Palette.Background
		case isSelected():
			return s.Palette.SurfaceHover
		default:
			return s.Palette.Surface
		}
	})
	textColor := s.TextColor(func() s.Color {
		switch {
		case isActive:
			return s.Palette.Accent
		case isSelected():
			return s.Palette.Text
		default:
			return s.Palette.TextMuted
		}
	})
	attrs := []s.Attr{
		s.Height(tabRowHeight), s.Width(s.Fill), s.Padding(0, tabLabelPadding), s.Gap(8),
		s.Align(s.Center), s.Cursor(s.CursorPointer), background, textColor,
	}
	metaColor, metaOpacity := s.Palette.TextMuted, float32(1)
	if isActive {
		metaColor, metaOpacity = s.Palette.Accent, 0.85
	} else {
		attrs = append(attrs, s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
	}
	return ui.Row().OnClick(onClick).Style(attrs...).Children(func() {
		ui.Text(name).Style(s.SingleLine(true), s.Grow(1), s.FontSize(12))
		if description != "" {
			ui.Text(description).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(metaColor), s.Opacity(metaOpacity))
		}
	})
}
