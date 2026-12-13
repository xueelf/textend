package document

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
)

// BufferText 导出缓冲区的完整文本，保留每行原有的行尾。
func BufferText(buffer *editor.Buffer) string {
	if buffer == nil {
		return ""
	}
	snapshot := buffer.Snapshot()
	var text strings.Builder
	// 快照按 LF 计算长度，为每个可能的 CRLF 预留一个额外字节。
	text.Grow(snapshot.Len() + snapshot.LineCount() - 1)
	_, _ = snapshot.WriteTo(&text)
	return text.String()
}

// LineEndingLabel 返回缓冲区的行尾摘要，混合行尾显示为 Mixed。
func LineEndingLabel(buffer *editor.Buffer) string {
	if buffer == nil {
		return "LF"
	}
	if buffer.MixedLineEndings() {
		return "Mixed"
	}
	switch buffer.LineEnding() {
	case "\r\n":
		return "CRLF"
	case "\r":
		return "CR"
	default:
		return "LF"
	}
}

// ConvertLineEndings 将所有换行符改为指定行尾，返回正文是否改变。
func (d *Document) ConvertLineEndings(ending string) bool {
	if d.Editor.ReadOnly {
		return false
	}
	buffer := d.Editor.Buffer
	if buffer.LineCount() < 2 || (!buffer.MixedLineEndings() && buffer.LineEnding() == ending) {
		return false
	}
	// 编辑偏移按 LF 计算，替换文本携带目标行尾。撤销时由 MyGo 恢复每行原来的行尾。
	snapshot := buffer.Snapshot()
	buffer.EditWithLineEndings(editor.Edit{
		End:  snapshot.Len(),
		Text: strings.ReplaceAll(snapshot.String(), "\n", ending),
	})
	return true
}

// ReloadText 将磁盘正文记为一步可撤销的编辑，保留选区和滚动位置。
func (d *Document) ReloadText(text string) {
	state := d.Editor
	selections := state.Selections()
	scrollX, scrollY := state.ScrollX(), state.ScrollY()
	replaceChangedLines(state.Buffer, text)
	state.Buffer.MarkSaved()
	d.IsMarkedDirty = false
	d.RestoreView(selections, scrollX, scrollY)
}

// RestoreView 在当前正文中恢复旧选区和滚动位置。正文变化后，旧字节偏移可能落在字符内部。
func (d *Document) RestoreView(selections []editor.Selection, scrollX float32, scrollY float64) {
	snapshot := d.Editor.Buffer.Snapshot()
	runeStart := func(offset int) int {
		offset = min(max(offset, 0), snapshot.Len())
		for offset > 0 && offset < snapshot.Len() && !utf8.RuneStart(snapshot.Slice(offset, offset+1)[0]) {
			offset--
		}
		return offset
	}
	for index, selection := range selections {
		selections[index] = editor.Selection{Anchor: runeStart(selection.Anchor), Head: runeStart(selection.Head)}
	}
	d.Editor.SetSelections(selections...)
	d.Editor.SetScrollY(scrollY)
	d.Editor.SetScrollX(scrollX)
}

// replaceChangedLines 只替换有变化的连续行，首尾行的行尾变化与正文分开处理。
func replaceChangedLines(buffer *editor.Buffer, diskText string) {
	// 缓冲区偏移按 LF 计算，磁盘偏移保留实际行尾。只比较完整行，避免截断 CRLF。
	text := buffer.String()
	start, diskStart := 0, 0
	for {
		line, _, hasBreak := strings.Cut(text[start:], "\n")
		if !hasBreak || !strings.HasPrefix(diskText[diskStart:], line) {
			break
		}
		next := diskStart + len(line)
		if next == len(diskText) || diskText[next] != '\r' && diskText[next] != '\n' {
			break
		}
		start += len(line) + 1
		diskStart = next + 1
		if strings.HasPrefix(diskText[next:], "\r\n") {
			diskStart++
		}
	}

	end, diskEnd := len(text), len(diskText)
	for end > start && diskEnd > diskStart {
		line, endingSize := lastLine(text[start:end])
		diskLine, diskEndingSize := lastLine(diskText[diskStart:diskEnd])
		if line != diskLine || (endingSize == 0) != (diskEndingSize == 0) {
			break
		}
		end -= len(line) + endingSize
		diskEnd -= len(diskLine) + diskEndingSize
	}

	// 首尾行只有行尾可能变化，单独提交使 MyGo 保留这些行上的查找范围。
	buffer.EditWithLineEndings(
		editor.Edit{Start: 0, End: start, Text: diskText[:diskStart]},
		editor.Edit{Start: start, End: end, Text: diskText[diskStart:diskEnd]},
		editor.Edit{Start: end, End: len(text), Text: diskText[diskEnd:]},
	)
}

// lastLine 返回最后一行的正文和行尾占用的字节数。
func lastLine(text string) (line string, endingSize int) {
	body := strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
	return body[strings.LastIndexAny(body, "\r\n")+1:], len(text) - len(body)
}
