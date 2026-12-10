package settings

import (
	"encoding/json"
	"errors"
	"strings"
)

const jsonUTF8BOM = "\ufeff"

// TextEdit 替换原始 JSON 中的字节范围 [Start, End)。
type TextEdit struct {
	Start, End int
	Text       string
}

// apply 将范围修改应用到生成它的文本。
func (edit TextEdit) apply(text string) string {
	return text[:edit.Start] + edit.Text + text[edit.End:]
}

// Changes 判断应用范围修改是否会改变文本字节。
func (edit TextEdit) Changes(text string) bool {
	return text[edit.Start:edit.End] != edit.Text
}

// themeEdit 定位顶层 theme；重复键与设置加载规则一致，以最后一个为准。
func themeEdit(text, id string) (TextEdit, error) {
	source := strings.TrimPrefix(text, jsonUTF8BOM)
	prefixLength := len(text) - len(source)
	if !json.Valid([]byte(source)) {
		return TextEdit{}, errors.New("settings: invalid JSON")
	}
	decoder := json.NewDecoder(strings.NewReader(source))
	opening, _ := decoder.Token()
	if opening != json.Delim('{') {
		return TextEdit{}, errors.New("settings: root is not an object")
	}
	first := prefixLength + int(decoder.InputOffset())
	afterOpening := text[first:]
	space := afterOpening[:len(afterOpening)-len(strings.TrimLeft(afterOpening, " \t\r\n"))]
	quoted, _ := json.Marshal(id)
	var target TextEdit
	hasTheme := false
	last := first
	for decoder.More() {
		key, _ := decoder.Token()
		var value json.RawMessage
		_ = decoder.Decode(&value)
		last = prefixLength + int(decoder.InputOffset())
		if key == "theme" {
			target = TextEdit{Start: last - len(value), End: last, Text: string(quoted)}
			hasTheme = true
		}
	}
	if hasTheme {
		return target, nil
	}
	ending, indent := lineStyle(space)
	if last != first {
		member := `"theme":` + string(quoted)
		if ending != "" {
			member = insertionLineEnding(text, last) + indent + `"theme": ` + string(quoted)
		}
		return TextEdit{Start: last, End: last, Text: "," + member}, nil
	}

	if ending != "" {
		position := first + len(space) - len(indent)
		return TextEdit{Start: position, End: position, Text: indent + `  "theme": ` + string(quoted) + insertionLineEnding(text, position)}, nil
	}
	return TextEdit{Start: first, End: first, Text: `"theme":` + string(quoted)}, nil
}

// insertionLineEnding 让新成员沿用插入处所在行的行尾，末行沿用上一行。
func insertionLineEnding(text string, offset int) string {
	if index := strings.IndexAny(text[offset:], "\r\n"); index >= 0 {
		start := offset + index
		if strings.HasPrefix(text[start:], "\r\n") {
			return "\r\n"
		}
		return text[start : start+1]
	}
	ending, _ := lineStyle(text[:offset])
	return ending
}

// lineStyle 返回首个成员或空对象右括号前的最后一个行尾与缩进。
func lineStyle(space string) (ending, indent string) {
	index := strings.LastIndexAny(space, "\r\n")
	if index < 0 {
		return "", ""
	}
	start := index
	if space[index] == '\n' && index > 0 && space[index-1] == '\r' {
		start--
	}
	return space[start : index+1], space[index+1:]
}
