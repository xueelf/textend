package app

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// editorGutterWidth 返回编辑器行号栏的右缘位置。
//
// MyGo 没有公开行号栏宽度或位置，这里按 ui/editor 的 gutterWidth 公式
// 计算。只覆盖 Textend 当前配置：行号开启、NoFolding、无 DiffBase、
// 无 GutterMarks。上游提供公开的行号栏几何信息后删除这个近似值。
// 对应讨论见 https://github.com/egoist/mygo/issues/2127。
func editorGutterWidth(state *editor.State) float32 {
	if state == nil || state.Buffer == nil || state.LineNumbers == editor.LineNumbersOff || !state.NoFolding {
		return 0
	}

	// 与 ui/editor 的 view.setStyle 使用同一默认字体，否则零值 Font
	// 会量出更窄的字符宽度，线会落进行号栏内部。
	font := state.Font
	if font.Family == "" {
		font.Family = "monospace"
	}
	if font.Size <= 0 {
		font.Size = 13
	}

	glyphs := ui.Shape("0", ui.Font{
		Family:   font.Family,
		Size:     font.Size,
		Weight:   font.Weight,
		Italic:   font.Italic,
		Features: font.Features,
	})
	if len(glyphs) == 0 {
		return 0
	}

	digits := state.GutterDigits
	if digits < 1 {
		digits = 3
	}
	digits = max(digits, len(strconv.Itoa(state.Buffer.LineCount())))
	width := float32(digits)*glyphs[0].Advance + glyphs[0].Advance*1.5 + 4
	return float32(math.Ceil(float64(width)))
}
