package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/theme"
)

// commandSpec 描述一个命令，带参数的命令只在进入参数层时生成候选。
type commandSpec struct {
	Name      string
	Doc       string
	IsEnabled bool
	Args      func() []paletteCell
	Run       func(*mygo.Window) error
}

// paletteCell 是补全栏中的候选项。Matches 补充显示名称之外的匹配。
type paletteCell struct {
	Label    string
	Doc      string
	IsActive bool
	HasArgs  bool
	Matches  func(string) bool
	Preview  func()
	Run      func(*mygo.Window) error
}

// paletteResolution 保存已排序的补全结果及其所在的命令或参数层。
type paletteResolution struct {
	Items      []paletteCell
	Filter     string
	Command    string
	CommandDoc string
}

// description 返回当前参数层或选中命令的说明。
func (r paletteResolution) description(selected int) string {
	switch {
	case r.Command != "":
		return r.CommandDoc
	case selected >= 0 && selected < len(r.Items):
		return r.Items[selected].Doc
	case len(r.Items) > 0 && r.Items[0].Label == r.Filter:
		return r.Items[0].Doc
	default:
		return ""
	}
}

// paletteContext 保存影响候选或说明的状态，便于跳过与命令无关的界面更新。
type paletteContext struct {
	hasDocument         bool
	hasEditableDocument bool
	hasDiskPath         bool
	isSaveAsAvailable   bool
	encoding            string
	lineEnding          string
	themeID             string
}

// paletteContext 读取当前文档和已提交的主题。
func (a *App) paletteContext() paletteContext {
	doc := a.documents.Active()
	state := paletteContext{
		hasDocument: doc != nil,
		hasDiskPath: doc != nil && doc.Path != "",
		encoding:    document.EncodingLabel(doc),
		themeID:     a.committedThemeID(),
	}
	if doc != nil {
		state.hasEditableDocument = !doc.Editor.ReadOnly
		state.isSaveAsAvailable = doc.CanSaveAs()
		state.lineEnding = document.LineEndingLabel(doc.Editor.Buffer)
	}
	return state
}

// themePaletteItems 构造主题参数候选，并为其绑定预览和提交。
func (a *App) themePaletteItems(current string) []paletteCell {
	variants := theme.Variants()
	items := make([]paletteCell, 0, len(variants))
	for _, variant := range variants {
		items = append(items, paletteCell{
			Label:    variant.ID,
			IsActive: current == variant.ID,
			Preview:  func() { a.applyThemeVariant(variant.ID) },
			Run: func(win *mygo.Window) error {
				return a.setTheme(win, variant.ID)
			},
		})
	}
	return items
}

// encodingPaletteItems 构造重开或保存编码所用的参数候选。
func (a *App) encodingPaletteItems(current string, isSave bool) []paletteCell {
	encodings := document.Encodings()
	items := make([]paletteCell, 0, len(encodings))
	for _, encoding := range encodings {
		items = append(items, paletteCell{
			Label:    encoding.ID,
			IsActive: encoding.ID == current,
			Matches:  encoding.Matches,
			Run: func(win *mygo.Window) error {
				return a.applyDocumentEncoding(win, isSave, encoding.ID)
			},
		})
	}
	return items
}

// eolPaletteItems 构造行尾参数候选，Mixed 状态下没有生效的目标项。
func (a *App) eolPaletteItems(current string) []paletteCell {
	items := make([]paletteCell, 0, len(eolOptions))
	for _, option := range eolOptions {
		items = append(items, paletteCell{
			Label:    option.Label,
			IsActive: option.Label == current,
			Run: func(*mygo.Window) error {
				a.applyLineEnding(a.documents.Active(), option.Ending)
				return nil
			},
		})
	}
	return items
}

// commandSpecs 返回按字母顺序排列的命令定义。
func (a *App) commandSpecs(state paletteContext) []commandSpec {
	return []commandSpec{
		{
			Name:      "check-updates",
			Doc:       "Check GitHub Releases for a newer version of Textend.",
			IsEnabled: true,
			Run:       a.checkForUpdates,
		},
		{
			Name:      "close-all",
			Doc:       "Close all open tabs.",
			IsEnabled: state.hasDocument,
			Run:       a.closeAllTabs,
		},
		{
			Name:      "close-below",
			Doc:       "Close all tabs below the active tab.",
			IsEnabled: state.hasDocument,
			Run: func(win *mygo.Window) error {
				return a.closeTabsBelow(win, a.documents.Active())
			},
		},
		{
			Name:      "close-others",
			Doc:       "Close all tabs except the active tab.",
			IsEnabled: state.hasDocument,
			Run: func(win *mygo.Window) error {
				return a.closeOtherTabs(win, a.documents.Active())
			},
		},
		{
			Name:      "close-tab",
			Doc:       fmt.Sprintf("Close the active tab (%s).", ui.ShortcutText(ui.Cmd, ui.KeyW)),
			IsEnabled: state.hasDocument,
			Run:       a.closeActiveTab,
		},
		{
			Name:      "detect-encoding",
			Doc:       "Re-detect the active file's character encoding from disk.",
			IsEnabled: state.hasEditableDocument && state.hasDiskPath,
			Run:       a.detectActiveEncoding,
		},
		{
			Name:      "find",
			Doc:       fmt.Sprintf("Find text in the active file (%s).", ui.ShortcutText(ui.Cmd, ui.KeyF)),
			IsEnabled: state.hasDocument,
			Run:       a.runEditorCommand(editor.Find),
		},
		{
			Name:      "line-ending",
			Doc:       fmt.Sprintf("Convert line endings of the active buffer (current: %s).", state.lineEnding),
			IsEnabled: state.hasEditableDocument,
			Args:      func() []paletteCell { return a.eolPaletteItems(state.lineEnding) },
		},
		{
			Name:      "new-file",
			Doc:       fmt.Sprintf("Create or activate a blank untitled tab (%s).", ui.ShortcutText(ui.Cmd, ui.KeyN)),
			IsEnabled: true,
			Run:       a.newFile,
		},
		{
			Name:      "open-file",
			Doc:       fmt.Sprintf("Open a file from disk (%s).", ui.ShortcutText(ui.Cmd, ui.KeyO)),
			IsEnabled: true,
			Run:       a.openFile,
		},
		{
			Name:      "open-settings",
			Doc:       fmt.Sprintf("Open settings.json in a tab (%s).", ui.ShortcutText(ui.Cmd, ui.KeyComma)),
			IsEnabled: true,
			Run:       a.openSettings,
		},
		{
			Name:      "reopen-encoding",
			Doc:       fmt.Sprintf("Reopen or set the active buffer's character encoding (current: %s).", state.encoding),
			IsEnabled: state.hasEditableDocument,
			Args:      func() []paletteCell { return a.encodingPaletteItems(state.encoding, false) },
		},
		{
			Name:      "replace",
			Doc:       fmt.Sprintf("Find and replace text in the active file (%s).", ui.ShortcutText(ui.Cmd|ui.Alt, ui.KeyF)),
			IsEnabled: state.hasEditableDocument,
			Run:       a.runEditorCommand(editor.FindReplace),
		},
		{
			Name:      "save",
			Doc:       fmt.Sprintf("Save the active file to disk (%s).", ui.ShortcutText(ui.Cmd, ui.KeyS)),
			IsEnabled: state.hasEditableDocument,
			Run:       a.saveActive,
		},
		{
			Name:      "save-as",
			Doc:       fmt.Sprintf("Save the active file to a new path (%s).", ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyS)),
			IsEnabled: state.isSaveAsAvailable,
			Run:       a.saveActiveAs,
		},
		{
			Name:      "save-encoding",
			Doc:       "Save the active file with a chosen character encoding.",
			IsEnabled: state.hasEditableDocument,
			Args:      func() []paletteCell { return a.encodingPaletteItems(state.encoding, true) },
		},
		{
			Name:      "theme",
			Doc:       fmt.Sprintf("Change the editor color theme (current: %s).", state.themeID),
			IsEnabled: true,
			Args:      func() []paletteCell { return a.themePaletteItems(state.themeID) },
		},
	}
}

// resolvePalette 返回命令或参数补全，前缀匹配排在子串匹配之前。
func (a *App) resolvePalette(query string, state paletteContext) paletteResolution {
	raw := strings.TrimPrefix(query, ">")
	specs := a.commandSpecs(state)
	if command, args, hasArgs := strings.Cut(raw, " "); hasArgs {
		name := strings.ToLower(strings.TrimSpace(command))
		for _, spec := range specs {
			if spec.IsEnabled && spec.Args != nil && spec.Name == name {
				return paletteResolution{
					Items:      matchPaletteCells(spec.Args(), strings.ToLower(strings.TrimSpace(args))),
					Command:    spec.Name,
					CommandDoc: spec.Doc,
				}
			}
		}
	}

	cells := make([]paletteCell, 0, len(specs))
	for _, spec := range specs {
		if spec.IsEnabled {
			cells = append(cells, paletteCell{
				Label:   spec.Name,
				Doc:     spec.Doc,
				HasArgs: spec.Args != nil,
				Run:     spec.Run,
			})
		}
	}
	filter := strings.ToLower(strings.TrimSpace(raw))
	return paletteResolution{Items: matchPaletteCells(cells, filter), Filter: filter}
}

// matchPaletteCells 优先列出完整名称，再按前缀、子串和其他匹配分组，组内保留原序。
func matchPaletteCells(cells []paletteCell, filter string) []paletteCell {
	if filter == "" {
		return cells
	}
	var exact, prefixes, substrings, additionalMatches []paletteCell
	for _, cell := range cells {
		label := strings.ToLower(cell.Label)
		switch {
		case label == filter:
			exact = append(exact, cell)
		case strings.HasPrefix(label, filter):
			prefixes = append(prefixes, cell)
		case strings.Contains(label, filter):
			substrings = append(substrings, cell)
		case cell.Matches != nil && cell.Matches(filter):
			additionalMatches = append(additionalMatches, cell)
		}
	}
	return slices.Concat(exact, prefixes, substrings, additionalMatches)
}

// runEditorCommand 在当前活动编辑器上执行内置命令（如 Find / FindReplace）。
func (a *App) runEditorCommand(command editor.Command) func(*mygo.Window) error {
	return func(*mygo.Window) error {
		if doc := a.documents.Active(); doc != nil {
			doc.Editor.Run(command)
			a.requestEditorFocus()
		}
		return nil
	}
}
