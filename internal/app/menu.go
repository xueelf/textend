package app

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	openFileMenuLabel = "Open File..."
	saveMenuLabel     = "Save"
	saveAsMenuLabel   = "Save As..."
)

// fileMenuItem 定义 File 菜单项及对应的窗口快捷键。空项表示分隔线。
type fileMenuItem struct {
	label     string
	modifiers ui.Modifiers
	key       ui.Key
	run       func(*mygo.Window) error
}

// fileMenuItems 为菜单和窗口快捷键提供同一份命令定义。
func (a *App) fileMenuItems() []fileMenuItem {
	return []fileMenuItem{
		{"New File", ui.Cmd, ui.KeyN, a.newFile},
		{"New Tab", ui.Cmd, ui.KeyT, a.newFile},
		{openFileMenuLabel, ui.Cmd, ui.KeyO, a.openFile},
		{},
		{saveMenuLabel, ui.Cmd, ui.KeyS, a.saveActive},
		{saveAsMenuLabel, ui.Cmd | ui.Shift, ui.KeyS, a.saveActiveAs},
		{},
		{"Settings...", ui.Cmd, ui.KeyComma, a.openSettings},
		{},
		{"Close Tab", ui.Cmd, ui.KeyW, a.closeActiveTab},
	}
}

// menu 通过 Badge 显示快捷键，由 handleKeys 统一处理按键。
// 这样原生菜单不会抢先把 Cmd+W 解释为关闭整个窗口。
func (a *App) menu() *mygo.Menu {
	fileMenuItems := a.fileMenuItems()
	fileMenu := make([]*mygo.MenuItem, 0, len(fileMenuItems))
	for _, item := range fileMenuItems {
		if item.run == nil {
			fileMenu = append(fileMenu, mygo.Separator())
			continue
		}
		menuItem := &mygo.MenuItem{
			Label: item.label,
			Badge: ui.ShortcutText(item.modifiers, item.key),
			Click: func(_ *mygo.MenuItem, win *mygo.Window) {
				_ = item.run(win)
			},
		}
		if item.label == saveMenuLabel || item.label == saveAsMenuLabel {
			menuItem.ID = item.label
			menuItem.Disabled = !a.isSaveMenuItemEnabled(item.label)
		}
		fileMenu = append(fileMenu, menuItem)
		if item.label == openFileMenuLabel {
			fileMenu = append(fileMenu, &mygo.MenuItem{Role: mygo.RoleOpenRecent})
		}
	}
	items := []*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: fileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	}
	update := &mygo.MenuItem{
		ID: "check-updates", Label: "Check for Updates…",
		Click: func(_ *mygo.MenuItem, win *mygo.Window) { _ = a.checkForUpdates(win) },
	}
	if runtime.GOOS == "darwin" {
		items[0].Submenu = []*mygo.MenuItem{
			{Role: mygo.RoleAbout}, update, mygo.Separator(),
			{Role: mygo.RoleServices}, mygo.Separator(),
			{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide},
			mygo.Separator(), {Role: mygo.RoleQuit},
		}
	} else {
		items = append(items, &mygo.MenuItem{Label: "Help", Submenu: []*mygo.MenuItem{update}})
	}
	return mygo.NewMenu(items)
}

// isSaveMenuItemEnabled 根据活动文档的权限和可用正文判断能否保存或另存。
func (a *App) isSaveMenuItemEnabled(label string) bool {
	doc := a.documents.Active()
	if label == saveAsMenuLabel {
		return doc != nil && doc.CanSaveAs()
	}
	return doc != nil && !doc.Editor.ReadOnly
}

// updateSaveMenu 在活动文档或其读取权限变化时刷新保存菜单项。
func (a *App) updateSaveMenu() {
	menu := mygo.App.Menu()
	if menu == nil {
		return
	}
	for _, label := range [...]string{saveMenuLabel, saveAsMenuLabel} {
		isEnabled := a.isSaveMenuItemEnabled(label)
		if item := menu.ItemByID(label); item != nil && item.IsEnabled() != isEnabled {
			item.SetEnabled(isEnabled)
		}
	}
}
