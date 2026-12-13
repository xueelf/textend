// Package theme 定义 v1 内置的 Ayu 主题族（Light、Dark、Mirage）。
package theme

import (
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// DefaultID 是首次启动的默认主题变体 ID。
const DefaultID = "ayu-light"

// Variant 描述一个可直接应用到窗口和编辑器的主题变体。
type Variant struct {
	ID         string
	Appearance mygo.ThemeSource
	UI         *ui.Theme
	Editor     *editor.Theme
}

var variants = []Variant{
	newAyuLight(),
	newAyuDark(),
	newAyuMirage(),
}

// Variants 返回全部内置主题变体的切片副本。
func Variants() []Variant {
	return slices.Clone(variants)
}

// IDs 返回全部内置主题变体的 ID 列表，供设置校验使用。
func IDs() []string {
	ids := make([]string, len(variants))
	for i, variant := range variants {
		ids[i] = variant.ID
	}
	return ids
}

// ByID 按 ID 查找主题变体；未找到时回退到默认主题（Ayu Light）。
func ByID(id string) Variant {
	for _, variant := range variants {
		if variant.ID == id {
			return variant
		}
	}
	return variants[0]
}

// ayuVariant 从窗口颜色派生 Ayu 共有的编辑器和焦点颜色。
func ayuVariant(id string, appearance mygo.ThemeSource, base *ui.Theme, activeLineNumber style.Color, activeLineOpacity float32) Variant {
	base.Focus = base.Accent.Alpha(0.55)
	editorTheme := editor.DefaultTheme(base)
	editorTheme.GutterBorder = base.Border
	editorTheme.LineNumber = base.TextMuted
	editorTheme.ActiveLineNumber = activeLineNumber
	editorTheme.ActiveLine = base.Selection.Alpha(activeLineOpacity)
	return Variant{ID: id, Appearance: appearance, UI: base, Editor: editorTheme}
}

// newAyuLight 构造 Ayu Light 变体。
func newAyuLight() Variant {
	base := ui.LightTheme()
	base.Background = style.Hex("#fcfcfc")
	base.Surface = style.Hex("#f5f6f7")
	base.SurfaceHover = style.Hex("#eef1f4")
	base.SurfacePressed = style.Hex("#e2e5e8")
	base.Border = base.SurfacePressed
	base.Text = style.Hex("#5c6166")
	base.TextMuted = style.Hex("#8a9199")
	base.Accent = style.Hex("#ff9940")
	base.AccentHover = style.Hex("#f28f36")
	base.AccentPressed = style.Hex("#e07f2c")
	base.AccentText = style.Hex("#ffffff")
	base.Danger = style.Hex("#e65050")
	base.Warning = style.Hex("#f2ae49")
	base.Success = style.Hex("#86b300")
	base.Selection = style.Hex("#d1e4f4")
	return ayuVariant(DefaultID, mygo.ThemeLight, base, style.Hex("#2f6f9f"), 0.55)
}

// newAyuDark 构造 Ayu Dark 变体。
func newAyuDark() Variant {
	base := ui.DarkTheme()
	base.Background = style.Hex("#0b0e14")
	base.Surface = style.Hex("#0f131a")
	base.SurfaceHover = style.Hex("#151a24")
	base.SurfacePressed = style.Hex("#1c2230")
	base.Border = base.SurfacePressed
	base.Text = style.Hex("#bfbdb6")
	base.TextMuted = style.Hex("#636a72")
	base.Accent = style.Hex("#ff8f40")
	base.AccentHover = style.Hex("#f28235")
	base.AccentPressed = style.Hex("#e07428")
	base.AccentText = base.Background
	base.Danger = style.Hex("#f07178")
	base.Warning = style.Hex("#ffb454")
	base.Success = style.Hex("#aad94c")
	base.Selection = style.Hex("#1b2738")
	return ayuVariant("ayu-dark", mygo.ThemeDark, base, style.Hex("#59c2ff"), 0.65)
}

// newAyuMirage 构造 Ayu Mirage 变体。
func newAyuMirage() Variant {
	base := ui.DarkTheme()
	base.Background = style.Hex("#1f2430")
	base.Surface = style.Hex("#191e2a")
	base.SurfaceHover = style.Hex("#242b38")
	base.SurfacePressed = style.Hex("#2d3648")
	base.Border = style.Hex("#2b3242")
	base.Text = style.Hex("#cbccc6")
	base.TextMuted = style.Hex("#707a8c")
	base.Accent = style.Hex("#ffa759")
	base.AccentHover = style.Hex("#f2994b")
	base.AccentPressed = style.Hex("#e08a3e")
	base.AccentText = base.Background
	base.Danger = style.Hex("#f28779")
	base.Warning = style.Hex("#ffd173")
	base.Success = style.Hex("#bae67e")
	base.Selection = style.Hex("#2b3b54")
	return ayuVariant("ayu-mirage", mygo.ThemeDark, base, style.Hex("#73d0ff"), 0.55)
}
