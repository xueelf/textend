package document

import (
	"strings"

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
