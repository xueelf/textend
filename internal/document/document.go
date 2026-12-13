// Package document 管理已打开的文档、编码转换以及原子文件读写。
package document

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"os"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// FileStamp 记录磁盘文件最后同步时的修改时间、大小、正文摘要和 BOM。
type FileStamp struct {
	ModTime int64
	Size    int64
	Hash    [32]byte
	HasBOM  bool
}

// NewFileStamp 由文件信息、解码后的文本和磁盘 BOM 构造 FileStamp。
func NewFileStamp(info os.FileInfo, text string, hasBOM bool) FileStamp {
	return newFileStamp(info, []byte(text), hasBOM)
}

// newFileStamp 同时支持从保存缓冲区和从磁盘解码得到的正文。
func newFileStamp(info os.FileInfo, text []byte, hasBOM bool) FileStamp {
	var modTime, size int64
	if info != nil {
		modTime = info.ModTime().UnixNano()
		size = info.Size()
	}
	return FileStamp{
		ModTime: modTime,
		Size:    size,
		Hash:    sha256.Sum256(text),
		HasBOM:  hasBOM,
	}
}

// SaveBOMAfter 同步磁盘 BOM，同时保留与原磁盘 BOM 不同的显式保存预设。
func (s FileStamp) SaveBOMAfter(latest FileStamp, saveWithBOM bool) bool {
	if saveWithBOM != s.HasBOM {
		return saveWithBOM
	}
	return latest.HasBOM
}

// SameTimeAndSize 报告磁盘文件的修改时间和大小是否未发生变化。
func (s FileStamp) SameTimeAndSize(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	return s.ModTime == info.ModTime().UnixNano() && s.Size == info.Size()
}

// matchesBuffer 流式比较包含逐行行尾的缓冲区内容与磁盘快照。
func (s FileStamp) matchesBuffer(buffer *editor.Buffer) bool {
	hash := sha256.New()
	// 复用 WriteTo 写出 LF 文本块时所需的字节缓存。
	writer := bufio.NewWriter(hash)
	_, _ = buffer.WriteTo(writer)
	_ = writer.Flush()
	var digest [sha256.Size]byte
	return bytes.Equal(s.Hash[:], hash.Sum(digest[:0]))
}

// Document 持有一个已打开标签的文件身份与编辑器状态。
// Editor.Buffer 是正文，切换标签时沿用同一份状态。Untitled 的 Path 为空。
type Document struct {
	// TabID 在创建标签时分配，复用空白标签、另存和恢复会话时保持不变。
	TabID       string
	Path        string
	DisplayName string
	Editor      *editor.State
	// Encoding 是编码名，例如 "UTF-8"；BOM 表示保存时是否写回 BOM。
	Encoding string
	BOM      bool
	// Stamp 是上次从磁盘读取、保存或接受外部更改时的文件指纹。
	Stamp FileStamp
	// IsMarkedDirty 记录会话草稿或外部冲突留下的未保存状态。常规编辑由 Buffer.Modified 判断。
	IsMarkedDirty bool
	Missing       bool
	// DiskChangePending 表示磁盘版本与未保存正文冲突，等待用户处理。
	DiskChangePending bool
	// HasPendingFileReadWarning 表示尚未告知用户文件缺失或权限不足。
	HasPendingFileReadWarning bool
}

// SetEncodingPreset 设置选择器选中的编码及其 BOM 预设，不读取或写入文件。
func (d *Document) SetEncodingPreset(info EncodingInfo) {
	d.Encoding, d.BOM = info.encodingPreset()
}

// SyncDiskStamp 接受最新的磁盘指纹并同步保存用的 BOM。
func (d *Document) SyncDiskStamp(stamp FileStamp) {
	d.BOM = d.Stamp.SaveBOMAfter(stamp, d.BOM)
	d.Stamp = stamp
}

// setDiskBaseline 更新已同步的磁盘基线和编码。
func (d *Document) setDiskBaseline(stamp FileStamp, encodingID string, hasBOM bool) {
	d.Stamp = stamp
	d.Encoding = encodingID
	d.BOM = hasBOM
	d.IsMarkedDirty = false
	d.Missing = false
	d.DiskChangePending = false
	d.HasPendingFileReadWarning = false
}

// markSaved 记录已经成功写入磁盘的基线，并保留编辑历史。
func (d *Document) markSaved(stamp FileStamp, encodingID string, hasBOM bool) {
	d.setDiskBaseline(stamp, encodingID, hasBOM)
	d.Editor.Buffer.MarkSaved()
}

// SetAccessLocked 切换文件的权限锁定状态，保留原有缓冲区、选区和视图。
func (d *Document) SetAccessLocked(isAccessLocked bool) {
	if d.Editor.ReadOnly == isAccessLocked {
		return
	}
	// MyGo ReadOnly 只禁止修改正文，聚焦时光标仍可移动并闪烁。
	// 等上游支持后，保留锁定前的选区，并在原位置显示常亮光标。键盘和鼠标都不能移动它。
	// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/ui/editor/state.go#L54-L55
	// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/ui/editor/mount.go#L1003-L1029
	d.Editor.ReadOnly = isAccessLocked
	d.HasPendingFileReadWarning = isAccessLocked
	d.Editor.Refresh()
}

// CanSaveAs 判断文档能否另存。只读标签必须有可用正文，避免把读取失败当作空文件。
func (d *Document) CanSaveAs() bool {
	return !d.Editor.ReadOnly || d.HasFileContents()
}

// HasFileContents 报告标签是否有读取过的正文或未保存的编辑，包含确实为空的正文。
func (d *Document) HasFileContents() bool {
	return d.Stamp.Hash != ([32]byte{}) || d.IsDirty()
}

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

// IsDirty 判断文档是否有未保存的修改。
func (d *Document) IsDirty() bool {
	if d == nil || d.Editor == nil || d.Editor.Buffer == nil {
		return false
	}
	buffer := d.Editor.Buffer
	if d.IsMarkedDirty {
		if d.Path != "" && d.Stamp.matchesBuffer(buffer) {
			buffer.MarkSaved()
			d.IsMarkedDirty = false
			return false
		}
		return true
	}
	return buffer.Modified()
}

// IsBlankUntitled 判断文档是否无路径且正文为空。输入后删空仍可复用，保留撤销历史。
func (d *Document) IsBlankUntitled() bool {
	return d != nil && d.Path == "" && d.Editor != nil && d.Editor.Buffer != nil && d.Editor.Buffer.Len() == 0
}
