package app

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// openPalette 打开底部命令栏。
func (a *App) openPalette() {
	a.overlaySignal.Set(overlayPalette)
}

// renderPalette 在状态栏位置显示命令输入框，补全列表位于它上方。
// Tab 预览只改输入框和选中项。手动输入才更新过滤词。
func (a *App) renderPalette() {
	query := ui.NewSignal("")
	filter := ui.NewSignal("")
	selected := ui.NewSignal(-1)
	context := ui.NewMemo(func() paletteContext {
		a.documentRevision.Get()
		return a.paletteContext()
	})
	matches := ui.NewMemoFunc(func() paletteResolution {
		return a.resolvePalette(filter.Get(), context.Get())
	}, nil)
	var input *ui.TextInputElement
	isReplacingQuery := false

	setFilter := func(text string) {
		filter.Set(text)
		selected.Set(-1)
	}
	replaceQuery := func(text string) {
		// ReplaceText 同步触发 OnChange。程序化补全保留其撤销记录，
		// 但只有用户编辑会重新过滤候选或回滚主题预览。
		isReplacingQuery = true
		input.ReplaceText(0, math.MaxInt, text)
		isReplacingQuery = false
		// 文本已相同时 ReplaceText 不移动光标。SetTextSelection 会把偏移限制在末尾。
		input.SetTextSelection(math.MaxInt, math.MaxInt)
	}
	advance := func(delta int) {
		resolution := matches.Peek()
		if count := len(resolution.Items); count > 0 {
			index := selected.Peek()
			if index < 0 && delta == -1 {
				index = 0
			}
			index = (index + delta + count) % count
			selected.Set(index)
			item := resolution.Items[index]
			if item.Preview != nil {
				item.Preview()
			}
			text := item.Label
			if resolution.Command != "" {
				text = resolution.Command + " " + text
			}
			replaceQuery(text)
		}
	}
	executeOrDrill := func(resolution paletteResolution, index int) {
		if len(resolution.Items) == 0 {
			return
		}
		if index < 0 || index >= len(resolution.Items) {
			index = 0
		}
		item := resolution.Items[index]
		if item.HasArgs {
			text := item.Label + " "
			replaceQuery(text)
			setFilter(text)
			return
		}
		if item.Run != nil && item.Run(nil) == nil {
			a.closeOverlay()
		}
	}
	handleKey := func(key ui.TextKey) bool {
		switch {
		case key.Key == ui.KeyTab && (key.Mods == 0 || key.Mods == ui.Shift):
			if key.Mods == ui.Shift {
				advance(-1)
			} else {
				advance(1)
			}
		case key.Mods != 0:
			return false
		case key.Key == ui.KeyDown:
			advance(1)
		case key.Key == ui.KeyUp:
			advance(-1)
		case key.Key == ui.KeyEnter:
			index := selected.Peek()
			resolution := matches.Peek()
			if index < 0 && key.Text() != filter.Peek() {
				resolution = a.resolvePalette(key.Text(), context.Peek())
			}
			executeOrDrill(resolution, index)
		case key.Key == ui.KeyEscape:
			a.closeOverlay()
		default:
			return false
		}
		return true
	}

	// 面板空白区接收点击，防止点击穿透到正文，同时让输入框保留焦点。
	ui.Column().TabStop(false).KeepFocus().
		Role(ui.RoleDialog).
		Label("Command palette").
		OnPressOutside(a.closeOverlay).
		OverlayShortcut(0, ui.KeyEscape, a.closeOverlay).
		Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0)).
		Children(func() {
			description := ui.NewMemo(func() string {
				return matches.Get().description(selected.Get())
			})
			ui.Show(func() bool { return description.Get() != "" }, func() {
				ui.Row().Style(
					s.Height(28), s.Padding(0, 10), s.Align(s.Center),
					s.Background(s.Palette.Background), s.BorderWidth(1, 1, 0, 0), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(description).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})

			ui.Dynamic(func() {
				resolution := matches.Get()
				if len(resolution.Items) == 0 {
					return
				}
				rows := make([]ui.Element, len(resolution.Items))
				ui.ScrollView().Scrollbars(false).Style(
					s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Height(tabRowHeight), s.Width(s.Fill),
					s.Background(s.Palette.Surface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
				).Children(func() {
					for index, item := range resolution.Items {
						rows[index] = paletteRow(item, func() bool { return selected.Get() == index }, func() {
							executeOrDrill(resolution, index)
						})
					}
				})
				revealOverlayRow(selected, rows)
			})

			ui.Row().Style(
				s.Height(statusBarHeight), s.Width(s.Fill), s.Padding(0, tabLabelPadding), s.Gap(6), s.Align(s.Center),
				s.Background(s.Palette.Background), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Text(">").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
				input = ui.TextInputBase(query).Placeholder("Type a command…").OnTextKey(handleKey).OnChange(func() {
					if isReplacingQuery {
						return
					}
					setFilter(query.Peek())
					a.applyThemeVariant(a.committedThemeID())
				})
				input.Label("Command palette query").AutoFocus().Style(s.Grow(1), s.FontSize(12), s.TextColor(s.Palette.Text))
			})
		})
}

// paletteRow 绘制命令补全栏中的单行候选项。
func paletteRow(item paletteCell, isSelected func() bool, onClick func()) ui.Element {
	textColor := s.TextColor(func() s.Color {
		switch {
		case item.IsActive:
			return s.Palette.Accent
		case isSelected():
			return s.Palette.Text
		default:
			return s.Palette.TextMuted
		}
	})
	hover := s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))
	if item.IsActive {
		hover = s.Hover(s.Background(s.Palette.SurfaceHover))
	}

	return ui.Row().OnClick(onClick).Style(
		s.Height(tabRowHeight), s.Shrink(0), s.Padding(0, 10), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			if isSelected() {
				return s.Palette.SurfaceHover
			}
			return s.Palette.Surface
		}), textColor, hover,
	).Children(func() {
		ui.Text(item.Label).Style(s.SingleLine(true), s.FontSize(12))
	})
}
