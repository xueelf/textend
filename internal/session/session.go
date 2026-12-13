// Package session 将标签元数据保存在 index.gob，草稿正文单独写入 drafts 目录。
package session

import (
	"bytes"
	"crypto/rand"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/xueelf/textend/internal/atomicfile"
	"github.com/xueelf/textend/internal/document"
)

// Version 是会话索引格式版本。
const Version = 1

// State 是恢复一次启动所需的全部标签元数据（不含正文字符串）。
type State struct {
	Version int
	// Active 是活动标签在 Tabs 中的下标；越界时恢复方取最后一个。
	Active int
	Tabs   []Tab
}

// Tab 保存单个标签的元数据。TabID 标识标签，DraftID 指向本次会话保存的正文版本。
type Tab struct {
	TabID      string
	DraftID    string
	Path       string
	Dirty      bool
	Encoding   string
	BOM        bool
	Stamp      document.FileStamp
	Selections []Selection
	ScrollX    float32
	ScrollY    float64
	// WriteDraft 在 Save 时将缓冲区内容流式写入草稿文件；gob 会跳过函数字段。
	WriteDraft func(w io.Writer) error
}

// Selection 是一个光标/选区，使用 LF 文本的字节偏移。
type Selection struct {
	Anchor int
	Head   int
}

// Store 管理会话目录（含 index.gob 和 drafts/ 子目录）。
type Store struct {
	Dir string
}

// NewStore 返回使用 dir 目录的会话存储。
func NewStore(dir string) *Store {
	return &Store{Dir: dir}
}

// indexPath 返回会话元数据索引的路径。
func (s *Store) indexPath() string {
	return filepath.Join(s.Dir, "index.gob")
}

// draftsDir 返回保存草稿正文的目录。
func (s *Store) draftsDir() string {
	return filepath.Join(s.Dir, "drafts")
}

// draftPath 返回指定 ID 对应的正文路径。
func (s *Store) draftPath(id string) string {
	return filepath.Join(s.draftsDir(), filepath.Base(id))
}

// Load 读取会话元数据索引；索引不存在时返回 nil, nil。
func (s *Store) Load() (*State, error) {
	data, _, err := atomicfile.ReadRegular(s.indexPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("session: read index: %w", err)
	}

	var state State
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&state); err != nil {
		return nil, fmt.Errorf("session: decode index: %w", err)
	}
	if state.Version != Version {
		return nil, fmt.Errorf("session: unsupported index version %d, expected %d", state.Version, Version)
	}
	return &state, nil
}

// ReadDraft 读取指定 DraftID 的原始草稿文本。
// 如果其他进程替换索引并清理旧草稿，读取会报错，调用方应中止此次恢复。
func (s *Store) ReadDraft(draftID string) (string, error) {
	if draftID == "" {
		return "", nil
	}
	data, _, err := atomicfile.ReadRegular(s.draftPath(draftID))
	if err != nil {
		return "", fmt.Errorf("session: read draft %q: %w", draftID, err)
	}
	return string(data), nil
}

// Save 流式写入草稿并原子更新 index.gob，再清理先前索引引用的草稿。
func (s *Store) Save(state State) error {
	state.Version = Version
	state.Tabs = slices.Clone(state.Tabs)
	draftsDir := s.draftsDir()
	if err := os.MkdirAll(draftsDir, 0o700); err != nil {
		return fmt.Errorf("session: create %q: %w", draftsDir, err)
	}

	// 索引成功提交前，旧索引引用的草稿必须完整保留。
	writtenDrafts := make([]string, 0, len(state.Tabs))
	isCommitted := false
	defer func() {
		if !isCommitted {
			for _, id := range writtenDrafts {
				_ = os.Remove(s.draftPath(id))
			}
		}
	}()
	for i := range state.Tabs {
		tab := &state.Tabs[i]
		if tab.WriteDraft != nil {
			tab.DraftID = rand.Text()
			target := s.draftPath(tab.DraftID)
			if err := atomicfile.Write(target, 0o600, tab.WriteDraft); err != nil {
				return fmt.Errorf("session: write draft %q: %w", tab.DraftID, err)
			}
			writtenDrafts = append(writtenDrafts, tab.DraftID)
		} else {
			tab.DraftID = ""
		}
	}

	previous, err := s.Load()
	if err != nil {
		return err
	}
	if err := atomicfile.Write(s.indexPath(), 0o600, func(w io.Writer) error {
		return gob.NewEncoder(w).Encode(&state)
	}); err != nil {
		return fmt.Errorf("session: write index: %w", err)
	}
	isCommitted = true
	s.removeDrafts(previous)
	return nil
}

// Clear 删除会话索引，再清理其草稿和已空的目录。
func (s *Store) Clear() error {
	previous, err := s.Load()
	if err != nil {
		return err
	}
	// 先提交清除索引，失败时仍需保留该索引引用的全部草稿。
	if err := os.Remove(s.indexPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("session: clear %q: %w", s.Dir, err)
	}
	s.removeDrafts(previous)
	for _, directory := range []string{s.draftsDir(), s.Dir} {
		if info, err := os.Lstat(directory); err == nil && info.IsDir() {
			_ = os.Remove(directory)
		}
	}
	return nil
}

// removeDrafts 只清理已替换的索引所引用的草稿，保留其他写入者的文件。
func (s *Store) removeDrafts(previous *State) {
	if previous == nil {
		return
	}
	for _, tab := range previous.Tabs {
		id := tab.DraftID
		if id != "." && filepath.IsLocal(id) && filepath.Base(id) == id {
			_ = os.Remove(s.draftPath(id))
		}
	}
}
