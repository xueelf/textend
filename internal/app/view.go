package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/document"
)

// View 挂载标签侧栏、编辑器、状态栏和浮层。
func (a *App) View() {
	window := ui.Current()
	ui.Watch(func() *ui.Theme {
		a.documentRevision.Get()
		return a.theme.UI
	}, func(current, _ *ui.Theme) {
		window.SetTheme(current)
	})
	a.handleKeys()

	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.tabSidebar().Style(style.Order(func() int {
			a.documentRevision.Get()
			_, position := a.tabSidebarConfig()
			if position == "right" {
				return 1
			}
			return 0
		}))
		a.mainColumn()
	})
}

// mainColumn 保留编辑区布局，并在底部原地切换状态栏和命令输入框。
func (a *App) mainColumn() {
	ui.Column().Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
		ui.Box().Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(func() *document.Document {
				a.documentRevision.Get()
				return a.documents.Active()
			}, func(doc *document.Document) {
				if doc != nil {
					a.mountEditor(doc.Editor)
				}
			})
		})
		ui.Show(func() bool { return a.overlaySignal.Get() == overlayPalette }, func() {
			ui.Box().Style(style.Height(statusBarHeight), style.Width(style.Fill))
			a.renderPalette()
		}, a.statusBar)
	})
}

// mountEditor 只在切换活动标签时挂载对应 editor.State。
func (a *App) mountEditor(state *editor.State) {
	view := editor.View(state).Style(style.Width(style.Fill), style.Height(style.Fill))
	ui.Watch(func() uint64 {
		if a.overlaySignal.Get() != overlayNone {
			return 0
		}
		return a.focusRevision.Get()
	}, func(request, _ uint64) {
		if request != 0 && !view.FocusWithin() {
			view.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})

	gutterWidth := ui.NewMemo(func() float32 {
		a.documentRevision.Get()
		state.Version()
		return editorGutterWidth(state)
	})
	ui.Show(func() bool { return gutterWidth.Get() > 0 }, func() {
		ui.Box().Style(
			style.Position(style.Absolute),
			style.Left(func() float32 { return gutterWidth.Get() }),
			style.Top(0),
			style.Bottom(0),
			style.Width(1),
			style.Background(style.Palette.Border),
		).PassThrough(true)
	})
}

// requestEditorFocus 在新建标签或关闭浮层后把焦点交回活动编辑器。
func (a *App) requestEditorFocus() {
	a.focusRevision.Update(func(request uint64) uint64 { return request + 1 })
}

// handleKeys 注册窗口级快捷键；浮层打开时暂停普通文件命令。
func (a *App) handleKeys() {
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, func() {
		if a.overlaySignal.Peek() == overlayPalette {
			a.closeOverlay()
		} else {
			a.openPalette()
		}
	})
	for _, item := range a.fileMenuItems() {
		if item.run == nil {
			continue
		}
		ui.Shortcut(item.modifiers, item.key, func() {
			if a.overlaySignal.Peek() == overlayNone {
				_ = item.run(nil)
			}
		})
	}
}
