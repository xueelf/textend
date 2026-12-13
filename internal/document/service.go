package document

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/atomicfile"
)

var errDocumentNotOpen = errors.New("document is not open")

// RestoreState 是从会话恢复一个标签所需的最小状态。
type RestoreState struct {
	TabID string
	Path  string
	// Text 是调用方已准备好的缓冲区文本，包含逐行行尾。
	Text              string
	Encoding          string
	BOM               bool
	Dirty             bool
	Missing           bool
	AccessLocked      bool
	Stamp             FileStamp
	DiskChangePending bool
}

// Service 持有已打开文档、标签顺序和活动文档。
type Service struct {
	mu        sync.RWMutex
	documents []*Document
	active    *Document
	byPath    map[string]*Document
	changed   []func()
	newEditor func() *editor.State
}

// New 创建文档服务，由 newEditor 为每个标签提供独立的编辑器状态。
func New(newEditor func() *editor.State) *Service {
	return &Service{byPath: make(map[string]*Document), newEditor: newEditor}
}

// New 优先激活已有的空白未命名标签，找不到时再新建。
func (s *Service) New() (*Document, error) {
	if s.newEditor == nil {
		return nil, errors.New("document: missing editor factory")
	}

	s.mu.Lock()
	if doc := s.blankDocumentLocked(); doc != nil {
		wasActive := s.active == doc
		s.active = doc
		s.mu.Unlock()
		if !wasActive {
			s.notify()
		}
		return doc, nil
	}

	doc := s.newDocument(editor.NewBuffer(""), rand.Text())
	s.documents = append(s.documents, doc)
	s.active = doc
	s.mu.Unlock()

	s.notify()
	return doc, nil
}

// newDocument 为指定标签创建独立的编辑器状态。
func (s *Service) newDocument(buffer *editor.Buffer, tabID string) *Document {
	state := s.newEditor()
	state.Buffer = buffer
	return &Document{
		TabID:       tabID,
		DisplayName: "Untitled",
		Editor:      state,
		Encoding:    "UTF-8",
	}
}

// Reset 清空所有标签和路径表，不创建新的空白标签。
func (s *Service) Reset() {
	s.mu.Lock()
	s.documents = nil
	s.active = nil
	s.byPath = make(map[string]*Document)
	s.mu.Unlock()
	s.notify()
}

// Restore 恢复一个标签。路径冲突时中止恢复，避免合并标签后丢失其中一份草稿。
func (s *Service) Restore(state RestoreState) (*Document, error) {
	if s.newEditor == nil {
		return nil, errors.New("document: missing editor factory")
	}
	var path string
	if state.Path != "" {
		canonical, err := canonicalPath(state.Path)
		if err != nil {
			return nil, err
		}
		path = canonical
	}

	buffer := editor.NewBuffer(state.Text)

	s.mu.Lock()
	if path != "" && s.documentAtPathLocked(path) != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("document: cannot restore %q: multiple tabs refer to %q", state.Path, path)
	}
	doc := s.newDocument(buffer, state.TabID)
	if path != "" {
		s.setPathLocked(doc, path)
	}
	doc.Encoding = state.Encoding
	doc.BOM = state.BOM
	doc.Stamp = state.Stamp
	doc.IsMarkedDirty = state.Dirty
	doc.Missing = state.Missing
	doc.DiskChangePending = state.DiskChangePending
	doc.SetAccessLocked(state.AccessLocked)
	s.documents = append(s.documents, doc)
	s.active = doc
	s.mu.Unlock()

	s.notify()
	return doc, nil
}

// Reorder 把选中的标签移动到原列表中下标 to 的位置之前。
func (s *Service) Reorder(rows []int, to int) {
	s.mu.Lock()
	if len(rows) == 0 || to < 0 || to > len(s.documents) {
		s.mu.Unlock()
		return
	}
	for _, row := range rows {
		if row < 0 || row >= len(s.documents) {
			s.mu.Unlock()
			return
		}
	}
	s.documents = ui.MoveItems(s.documents, rows, to)
	s.mu.Unlock()
	s.notify()
}

// Active 返回当前文档，没有活动标签时返回 nil。
func (s *Service) Active() *Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.active
}

// Count 返回打开的标签数，无需复制整个文档列表。
func (s *Service) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.documents)
}

// Documents 返回按当前标签顺序排列的文档快照。
func (s *Service) Documents() []*Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.documents)
}

// Contains 报告 doc 是否仍属于打开的文档列表。
func (s *Service) Contains(doc *Document) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Contains(s.documents, doc)
}

// ByPath 查找指定路径已打开的文档；未打开时返回 nil。
func (s *Service) ByPath(path string) *Document {
	canonical, err := canonicalPath(path)
	if err != nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.documentAtPathLocked(canonical)
}

// documentAtPathLocked 在持有读锁或写锁时查找路径及其在文件系统中的别名。
func (s *Service) documentAtPathLocked(path string) *Document {
	if doc := s.byPath[path]; doc != nil {
		return doc
	}
	for _, doc := range s.documents {
		if doc.Path != "" && atomicfile.SameTarget(doc.Path, path) {
			return doc
		}
	}
	return nil
}

// Activate 激活文档。忽略已关闭的文档。
func (s *Service) Activate(doc *Document) {
	s.mu.Lock()
	if s.active == doc || !slices.Contains(s.documents, doc) {
		s.mu.Unlock()
		return
	}
	s.active = doc
	s.mu.Unlock()
	s.notify()
}

// Close 关闭标签后，恢复此前的活动标签。若该标签已关闭，优先选择原位置的下一个标签。
func (s *Service) Close(doc, previousActive *Document) error {
	s.mu.Lock()
	index := slices.Index(s.documents, doc)
	if index < 0 {
		s.mu.Unlock()
		return errDocumentNotOpen
	}

	if path := doc.Path; path != "" && s.byPath[path] == doc {
		delete(s.byPath, path)
	}
	wasActive := s.active == doc
	s.documents = slices.Delete(s.documents, index, index+1)
	if wasActive {
		switch {
		case len(s.documents) == 0:
			s.active = nil
		case slices.Contains(s.documents, previousActive):
			s.active = previousActive
		default:
			s.active = s.documents[min(index, len(s.documents)-1)]
		}
	}
	s.mu.Unlock()

	s.notify()
	return nil
}

// OnDidChange 在标签新建、打开、激活、保存、排序或关闭后调用 fn。
func (s *Service) OnDidChange(fn func()) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	s.changed = append(s.changed, fn)
	s.mu.Unlock()
}

// blankDocumentLocked 返回第一个空白 Untitled，调用方持有锁。
func (s *Service) blankDocumentLocked() *Document {
	for _, doc := range s.documents {
		if doc.IsBlankUntitled() {
			return doc
		}
	}
	return nil
}

// notify 在锁之外调用所有变更监听。
func (s *Service) notify() {
	s.mu.RLock()
	listeners := slices.Clone(s.changed)
	s.mu.RUnlock()
	for _, fn := range listeners {
		fn()
	}
}
