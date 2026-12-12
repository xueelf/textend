// Package settings 实现 settings.json 的读取和主题的文本级修改。
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/xueelf/textend/internal/atomicfile"
)

// Config 是读取设置后生效的值。
type Config struct {
	Editor EditorConfig `json:"editor"`
	Files  FileConfig   `json:"files"`
	Tabs   TabConfig    `json:"tabs"`
	Theme  string       `json:"theme"`
}

// EditorConfig 控制编辑器的行号与滚动。
type EditorConfig struct {
	LineNumbers     string `json:"lineNumbers"`
	NoScrollPastEnd bool   `json:"noScrollPastEnd"`
}

// FileConfig 控制退出时的会话保留策略。
type FileConfig struct {
	HotExit string `json:"hotExit"`
}

// TabConfig 控制侧栏的位置与宽度。
type TabConfig struct {
	Position string `json:"position"`
	Width    int    `json:"width"`
}

// Service 管理生效的设置及其磁盘文件。
type Service struct {
	mu       sync.RWMutex
	defaults Config
	current  Config
	themeIDs []string
	changed  []func(Config, Config)
	path     string
}

// New 使用应用提供的主题族与默认主题初始化设置。
func New(defaultTheme string, themeIDs []string) *Service {
	defaults := Config{
		Editor: EditorConfig{LineNumbers: "on"},
		Files:  FileConfig{HotExit: "onExit"},
		Tabs:   TabConfig{Position: "left", Width: 160},
		Theme:  defaultTheme,
	}
	return &Service{defaults: defaults, current: defaults, themeIDs: slices.Clone(themeIDs)}
}

// SetPath 设置 settings.json 的位置。
func (s *Service) SetPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
}

// FilePath 返回 settings.json 的位置。
func (s *Service) FilePath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

// Current 返回当前生效设置的一份快照。
func (s *Service) Current() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// Load 读取嵌套设置。单个字段无效时使用默认值，根对象无效时保留当前配置。
func (s *Service) Load() error {
	path := s.FilePath()
	data, err := readSettingsFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("settings: read %q: %w", path, err)
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte(jsonUTF8BOM)), &root); err != nil {
		return fmt.Errorf("settings: decode %q: %w", path, err)
	}
	if root == nil {
		return fmt.Errorf("settings: decode %q: root is not an object", path)
	}
	var tabs, editor, files map[string]json.RawMessage
	_ = json.Unmarshal(root["tabs"], &tabs)
	_ = json.Unmarshal(root["editor"], &editor)
	_ = json.Unmarshal(root["files"], &files)
	current := s.defaults
	current.Theme = enumValue(root["theme"], current.Theme, s.themeIDs...)
	current.Tabs.Position = enumValue(tabs["position"], current.Tabs.Position, "left", "right")
	current.Editor.LineNumbers = enumValue(editor["lineNumbers"], current.Editor.LineNumbers, "on", "relative", "off")
	current.Files.HotExit = enumValue(files["hotExit"], current.Files.HotExit, "onExit", "onExitAndWindowClose", "off")
	var width int
	if json.Unmarshal(tabs["width"], &width) == nil && width > 0 {
		current.Tabs.Width = width
	}
	_ = json.Unmarshal(editor["noScrollPastEnd"], &current.Editor.NoScrollPastEnd)

	s.setCurrent(current)
	return nil
}

// readSettingsFile 在打开设置文件前拒绝会阻塞读取的管道等特殊文件。
func readSettingsFile(path string) ([]byte, error) {
	if err := requireRegularSettingsFile(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// requireRegularSettingsFile 确认设置路径指向已有的普通文件。
func requireRegularSettingsFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	return nil
}

// enumValue 读取已知枚举，缺失或无效的值回退到默认值。
func enumValue(raw json.RawMessage, fallback string, options ...string) string {
	var value string
	if json.Unmarshal(raw, &value) == nil && slices.Contains(options, value) {
		return value
	}
	return fallback
}

// EnsureFile 在 settings.json 缺失时写入一份规范 JSON；已有文件不改。
func (s *Service) EnsureFile() error {
	path, err := s.writeTarget()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("settings: stat %q: %w", path, err)
	}
	data, err := canonical(s.Current())
	if err != nil {
		return err
	}
	return writeSettingsAtomic(path, data)
}

// CanRestoreDefaults 判断当前设置路径是否允许替换为默认值。
func (s *Service) CanRestoreDefaults() bool {
	return requireRegularSettingsFile(s.FilePath()) == nil
}

// RestoreDefaults 原子替换已有设置文件，并在写入成功后应用默认值。
func (s *Service) RestoreDefaults() error {
	path, err := s.writeTarget()
	if err != nil {
		return err
	}
	if err := requireRegularSettingsFile(path); err != nil {
		return fmt.Errorf("settings: replace %q: %w", path, err)
	}
	data, err := canonical(s.defaults)
	if err != nil {
		return err
	}
	if err := writeSettingsAtomic(path, data); err != nil {
		return err
	}
	s.setCurrent(s.defaults)
	return nil
}

// SetTheme 只改写未打开的设置文件中的 theme，写盘成功后更新内存。
func (s *Service) SetTheme(id string) error {
	path, err := s.writeTarget()
	if err != nil {
		return err
	}
	data, err := readSettingsFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("settings: read %q: %w", path, err)
	}
	text := string(data)
	edit, err := s.ThemeEdit(text, id)
	if err != nil {
		return err
	}
	if edit.Changes(text) {
		if err := writeSettingsAtomic(path, []byte(edit.apply(text))); err != nil {
			return err
		}
	}
	s.ApplyTheme(id)
	return nil
}

// ThemeEdit 根据设置文本生成一次主题范围编辑。
func (s *Service) ThemeEdit(text, id string) (TextEdit, error) {
	if !slices.Contains(s.themeIDs, id) {
		return TextEdit{}, fmt.Errorf("settings: unknown theme %q", id)
	}
	source := text
	if strings.TrimSpace(strings.TrimPrefix(source, jsonUTF8BOM)) == "" {
		data, err := canonical(s.Current())
		if err != nil {
			return TextEdit{}, err
		}
		source = string(data)
		if strings.HasPrefix(text, jsonUTF8BOM) {
			source = jsonUTF8BOM + source
		}
	}
	edit, err := themeEdit(source, id)
	if err != nil {
		return TextEdit{}, err
	}
	if source != text {
		edit = TextEdit{
			Start: 0,
			End:   len(text),
			Text:  edit.apply(source),
		}
	}
	return edit, nil
}

// ApplyTheme 更新已验证的主题，并保留其余已加载的设置。
func (s *Service) ApplyTheme(id string) {
	s.mu.Lock()
	previous := s.current
	s.current.Theme = id
	current := s.current
	s.mu.Unlock()
	s.notify(previous, current)
}

// setCurrent 替换生效配置，并在锁外通知订阅者。
func (s *Service) setCurrent(current Config) {
	s.mu.Lock()
	previous := s.current
	s.current = current
	s.mu.Unlock()
	s.notify(previous, current)
}

// OnDidChange 在生效配置改变后通知一次，回调在锁外执行。
func (s *Service) OnDidChange(fn func(previous, current Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = append(s.changed, fn)
}

// notify 通知订阅者已提交的配置变化。
func (s *Service) notify(previous, current Config) {
	if previous == current {
		return
	}
	s.mu.RLock()
	listeners := slices.Clone(s.changed)
	s.mu.RUnlock()
	for _, fn := range listeners {
		fn(previous, current)
	}
}

// canonical 返回 2 空格缩进及末尾换行的规范 JSON。
func canonical(config Config) ([]byte, error) {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// writeTarget 解析一次 settings.json，后续读取和写入使用同一个文件。
func (s *Service) writeTarget() (string, error) {
	path := s.FilePath()
	target, err := atomicfile.ResolveTarget(path)
	if err != nil {
		return "", fmt.Errorf("settings: resolve %q: %w", path, err)
	}
	return target, nil
}

// writeSettingsAtomic 创建应用设置目录，再原子写入 settings.json。
func writeSettingsAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("settings: create %q: %w", dir, err)
	}
	if err := atomicfile.CheckAccess(path); errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("settings: write %q: %w", path, err)
	}
	if err := atomicfile.WriteBytes(path, data); err != nil {
		return fmt.Errorf("settings: write %q: %w", path, err)
	}
	return nil
}
