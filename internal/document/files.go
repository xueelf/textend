package document

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/atomicfile"
)

// ErrNoPath 表示文档还没有保存路径。
var ErrNoPath = errors.New("document: no save path")

// ErrFileAccessDenied 表示文件权限不足，未进入普通保存的写入阶段。
var ErrFileAccessDenied = fmt.Errorf("file access denied: %w", os.ErrPermission)

// Open 打开并激活文档。优先聚焦已有标签，否则复用当前的空白未命名标签。
func (s *Service) Open(path string) (*Document, error) {
	canonical, err := canonicalPath(path)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	if doc := s.documentAtPathLocked(canonical); doc != nil {
		s.mu.RUnlock()
		s.Activate(doc)
		return doc, nil
	}
	s.mu.RUnlock()

	data, info, err := readDiskFile(canonical)
	if err != nil {
		return nil, fmt.Errorf("document: open %q: %w", path, err)
	}
	text, encodingID, hasBOM := decodeDocument(data)
	stamp := NewFileStamp(info, text, hasBOM)
	isAccessLocked := errors.Is(atomicfile.CheckAccess(canonical), os.ErrPermission)

	s.mu.Lock()
	if doc := s.documentAtPathLocked(canonical); doc != nil {
		s.mu.Unlock()
		s.Activate(doc)
		return doc, nil
	}
	doc := s.active
	if doc.IsBlankUntitled() {
		doc.Editor.Buffer = editor.NewBuffer(text)
	} else {
		if s.newEditor == nil {
			s.mu.Unlock()
			return nil, errors.New("document: missing editor factory")
		}
		doc = s.newDocument(editor.NewBuffer(text), rand.Text())
		s.documents = append(s.documents, doc)
		s.active = doc
	}
	s.setPathLocked(doc, canonical)
	doc.setDiskBaseline(stamp, encodingID, hasBOM)
	doc.SetAccessLocked(isAccessLocked)
	s.mu.Unlock()

	s.notify()
	return doc, nil
}

// Save 按当前编码和逐行行尾将文档写回原路径。
func (s *Service) Save(doc *Document) error {
	if doc == nil {
		return errors.New("document: missing document")
	}
	return s.save(doc, doc.Encoding, doc.BOM, false)
}

// save 把指定编码写回原路径，写入成功后才更新编码与保存基线。
func (s *Service) save(doc *Document, encodingID string, hasBOM, isExplicitConversion bool) error {
	if doc.Path == "" {
		return ErrNoPath
	}
	if !s.Contains(doc) {
		return errDocumentNotOpen
	}
	if doc.Editor.ReadOnly {
		return fmt.Errorf("cannot save over %q: %w", doc.Path, ErrFileAccessDenied)
	}
	accessErr := atomicfile.CheckAccess(doc.Path)
	if errors.Is(accessErr, os.ErrPermission) {
		return fmt.Errorf("%w: %w", ErrFileAccessDenied, accessErr)
	}
	target, err := atomicfile.ResolveTarget(doc.Path)
	if err != nil {
		return fmt.Errorf("document: save %q: %w", doc.Path, err)
	}
	// 无正文或 BOM 变更时保留磁盘字节，避免把合法的重复编码转成另一组字节。
	if !isExplicitConversion && accessErr == nil && hasBOM == doc.Stamp.HasBOM && !doc.IsDirty() {
		return nil
	}
	stamp, err := writeDocument(doc.Editor.Buffer, target, encodingID, hasBOM, atomicfile.WriteBytes)
	if err != nil {
		return err
	}
	doc.markSaved(stamp, encodingID, hasBOM)
	s.notify()
	return nil
}

// SaveAs 将文档另存到指定路径。明确覆盖权限受限的原路径时按新文件写入。
// 目标已在其他标签打开时，只激活该标签并返回已打开标记。
func (s *Service) SaveAs(doc *Document, path string) (*Document, bool, error) {
	if doc == nil {
		return nil, false, errors.New("document: missing document")
	}
	return s.saveAs(doc, path, doc.Encoding, doc.BOM)
}

// SaveAsWithEncoding 按指定编码另存，只有写入成功才更新文档的路径和编码。
// 目标已在其他标签打开时，只激活该标签并返回已打开标记。
func (s *Service) SaveAsWithEncoding(doc *Document, path, encodingID string) (*Document, bool, error) {
	if doc == nil {
		return nil, false, errors.New("document: missing document")
	}
	info, ok := FindEncoding(encodingID)
	if !ok {
		return nil, false, fmt.Errorf("document: unsupported encoding %q", encodingID)
	}
	encodingID, hasBOM := info.encodingPreset()
	return s.saveAs(doc, path, encodingID, hasBOM)
}

// saveAs 共用另存为的路径去重、写入以及写入后的文档状态更新。
func (s *Service) saveAs(doc *Document, path, encodingID string, hasBOM bool) (*Document, bool, error) {
	canonical, err := atomicfile.ResolveTarget(path)
	if err != nil {
		return nil, false, fmt.Errorf("document: save %q: %w", path, err)
	}

	s.mu.RLock()
	if !slices.Contains(s.documents, doc) {
		s.mu.RUnlock()
		return nil, false, errDocumentNotOpen
	}
	existing := s.documentAtPathLocked(canonical)
	s.mu.RUnlock()
	if existing != nil && existing != doc {
		s.Activate(existing)
		return existing, true, nil
	}
	if existing == doc {
		canonical = doc.Path
	}

	if !doc.CanSaveAs() {
		return nil, false, fmt.Errorf("cannot save %q because its contents are unavailable: %w", doc.Path, os.ErrPermission)
	}
	writeFile := atomicfile.WriteBytes
	// 只对权限仍受限的原路径采用新文件权限。保存窗口打开期间权限可能已经恢复。
	if canonical == doc.Path && errors.Is(atomicfile.CheckAccess(canonical), os.ErrPermission) {
		writeFile = atomicfile.WriteNewFileBytes
	}
	stamp, err := writeDocument(doc.Editor.Buffer, canonical, encodingID, hasBOM, writeFile)
	if err != nil {
		return nil, false, err
	}

	s.mu.Lock()
	// 写盘期间标签可能已关闭，不能把它重新登记到路径索引。
	if !slices.Contains(s.documents, doc) {
		s.mu.Unlock()
		return nil, false, errDocumentNotOpen
	}
	s.setPathLocked(doc, canonical)
	doc.markSaved(stamp, encodingID, hasBOM)
	s.mu.Unlock()

	doc.SetAccessLocked(false)
	s.notify()
	return doc, false, nil
}

// setPathLocked 在持有锁时同步规范路径、文件名和路径索引。
func (s *Service) setPathLocked(doc *Document, path string) {
	if oldPath := doc.Path; oldPath != path && s.byPath[oldPath] == doc {
		delete(s.byPath, oldPath)
	}
	doc.Path = path
	doc.DisplayName = filepath.Base(path)
	s.byPath[path] = doc
}

// writeDocument 使用同一份包含逐行行尾的正文写盘并计算基线。
// Big5、CP932 有些字符对应多种字节写法。编辑后保存会重新编码全文，未改字符的字节写法也可能改变。
// 等 MyGo 公开实际编辑和撤销范围后，才能识别未改部分并保留其原始字节。
// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/ui/editor/buffer.go#L856-L881
func writeDocument(buffer *editor.Buffer, path, encodingID string, hasBOM bool, writeFile func(string, []byte) error) (FileStamp, error) {
	snapshot := buffer.Snapshot()
	var text bytes.Buffer
	text.Grow(snapshot.Len() + snapshot.LineCount() - 1)
	if _, err := snapshot.WriteTo(&text); err != nil {
		return FileStamp{}, fmt.Errorf("document: encode: %w", err)
	}
	data, err := encodeText(text.Bytes(), encodingID, hasBOM)
	if err != nil {
		return FileStamp{}, err
	}
	if err := writeFile(path, data); err != nil {
		return FileStamp{}, fmt.Errorf("document: save %q: %w", path, err)
	}
	info, _ := os.Stat(path)
	return newFileStamp(info, text.Bytes(), hasBOM), nil
}

// ReopenWithEncoding 按指定编码重新读取文件，重置缓冲区和撤销历史。
func (s *Service) ReopenWithEncoding(doc *Document, encodingID string) error {
	if doc == nil || doc.Path == "" {
		return ErrNoPath
	}
	if doc.Editor.ReadOnly {
		return fmt.Errorf("document: reopen %q: %w", doc.Path, os.ErrPermission)
	}
	info, ok := FindEncoding(encodingID)
	if !ok {
		return fmt.Errorf("document: unsupported encoding %q", encodingID)
	}
	data, statInfo, err := readDiskFile(doc.Path)
	if err != nil {
		return fmt.Errorf("document: reopen %q: %w", doc.Path, err)
	}
	text, hasBOM, err := decodeWith(info, data)
	if err != nil {
		return err
	}
	encodingID, presetBOM := info.encodingPreset()
	// UTF-8 已有带 BOM 的独立选项。UTF-16 重开时保留磁盘上的 BOM。
	doc.Editor.Buffer.Reset(text)
	doc.setDiskBaseline(NewFileStamp(statInfo, text, hasBOM), encodingID, presetBOM || (hasBOM && info.ID != "UTF-8"))
	s.notify()
	return nil
}

// SaveWithEncoding 将文档按指定编码写盘并更新其编码属性。
func (s *Service) SaveWithEncoding(doc *Document, encodingID string) error {
	if doc == nil || doc.Path == "" {
		return ErrNoPath
	}
	info, ok := FindEncoding(encodingID)
	if !ok {
		return fmt.Errorf("document: unsupported encoding %q", encodingID)
	}
	encodingID, hasBOM := info.encodingPreset()
	return s.save(doc, encodingID, hasBOM, true)
}

// DetectEncoding 重新读取磁盘文件并自动检测编码。
func (s *Service) DetectEncoding(doc *Document) error {
	if doc == nil || doc.Path == "" {
		return ErrNoPath
	}
	if doc.Editor.ReadOnly {
		return fmt.Errorf("document: detect %q: %w", doc.Path, os.ErrPermission)
	}
	data, statInfo, err := readDiskFile(doc.Path)
	if err != nil {
		return fmt.Errorf("document: detect %q: %w", doc.Path, err)
	}
	text, encodingID, hasBOM := decodeDocument(data)
	doc.Editor.Buffer.Reset(text)
	doc.setDiskBaseline(NewFileStamp(statInfo, text, hasBOM), encodingID, hasBOM)
	s.notify()
	return nil
}

// canonicalPath 解析标签索引的路径。无法读取的文件仍可按原绝对路径恢复。
func canonicalPath(path string) (string, error) {
	resolved, err := atomicfile.ResolveTarget(path)
	if resolved != "" {
		return resolved, nil
	}
	return "", fmt.Errorf("document: path %q: %w", path, err)
}

// readDiskFile 只读取普通文件，并返回正文和文件信息。
func readDiskFile(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("not a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return data, info, nil
}
