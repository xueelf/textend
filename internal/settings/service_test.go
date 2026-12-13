package settings

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/xueelf/textend/internal/atomicfile"
)

// newTestService 为每个测试设置独立的配置路径。
func newTestService(t *testing.T) *Service {
	t.Helper()
	service := New("ayu-light", []string{"ayu-light", "ayu-dark", "ayu-mirage"})
	service.SetPath(filepath.Join(t.TempDir(), "settings.json"))
	return service
}

func TestLoadUsesNestedSettingsAndNotifiesOnce(t *testing.T) {
	service := newTestService(t)
	data := []byte(`{"tabs":{"width":125,"position":"up"},"tabs.width":320,"Tabs":{"width":480},"editor":{"noScrollPastEnd":true,"lineNumbers":false},"files":{"hotExit":"off"},"theme":"bad"}`)
	if err := os.WriteFile(service.FilePath(), data, 0o644); err != nil {
		t.Fatal(err)
	}
	initial := service.Current()
	expected := initial
	expected.Tabs.Width = 125
	expected.Editor.NoScrollPastEnd = true
	expected.Files.HotExit = "off"
	changes := 0
	service.OnDidChange(func(previous, current Config) {
		changes++
		if previous != initial || current != expected {
			t.Errorf("change = (%+v, %+v), want (%+v, %+v)", previous, current, initial, expected)
		}
	})
	if err := service.Load(); err != nil {
		t.Fatal(err)
	}
	if actual := service.Current(); actual != expected || changes != 1 {
		t.Fatalf("config = %+v, changes = %d, want %+v with one change", actual, changes, expected)
	}
	if err := service.Load(); err != nil || changes != 1 {
		t.Fatalf("Load unchanged: err = %v, changes = %d", err, changes)
	}
	for _, invalid := range []string{`{"tabs":`, `[]`, `null`} {
		if err := os.WriteFile(service.FilePath(), []byte(invalid), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := service.Load(); err == nil || service.Current() != expected || changes != 1 {
			t.Errorf("Load %q: err = %v, config = %+v, changes = %d", invalid, err, service.Current(), changes)
		}
	}
}

func TestSettingsRejectNonRegularFile(t *testing.T) {
	service := newTestService(t)
	initial := service.Current()
	if err := os.Mkdir(service.FilePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if service.CanRestoreDefaults() {
		t.Fatal("a directory must not be eligible for restore")
	}
	for name, operation := range map[string]func() error{
		"Load":            service.Load,
		"EnsureFile":      service.EnsureFile,
		"SetTheme":        func() error { return service.SetTheme("ayu-dark") },
		"RestoreDefaults": service.RestoreDefaults,
	} {
		if err := operation(); !errors.Is(err, atomicfile.ErrNotRegularFile) {
			t.Errorf("%s: expected a non-regular-file error, got %v", name, err)
		}
	}
	if current := service.Current(); current != initial {
		t.Fatalf("settings changed after a failed read: %+v", current)
	}
}

// TestThemeEditBlankFile 验证空白文件保留 BOM 并一次写入当前设置和所选主题。
func TestThemeEditBlankFile(t *testing.T) {
	service := newTestService(t)
	const text = "\ufeff \r\n"
	edit, err := service.ThemeEdit(text, "ayu-dark")
	if err != nil {
		t.Fatal(err)
	}
	config := service.Current()
	config.Theme = "ayu-dark"
	want, err := canonical(config)
	if err != nil {
		t.Fatal(err)
	}
	if got := edit.apply(text); got != jsonUTF8BOM+string(want) {
		t.Errorf("unexpected settings after theme edit: %q", got)
	}
}

func TestSetThemePreservesDiskAndBufferBytes(t *testing.T) {
	service := newTestService(t)
	disk := "\ufeff{\r\n\t\"unknown\":[1,{\"a\":\"x,y\"}],\r\n\t\"theme\" : \"ayu-light\"\r\n}\r\n"
	if err := os.WriteFile(service.FilePath(), []byte(disk), 0o644); err != nil {
		t.Fatal(err)
	}
	var themes []string
	service.OnDidChange(func(_, current Config) { themes = append(themes, current.Theme) })
	expectedDisk := "\ufeff{\r\n\t\"unknown\":[1,{\"a\":\"x,y\"}],\r\n\t\"theme\" : \"ayu-dark\"\r\n}\r\n"
	if err := service.SetTheme("ayu-dark"); err != nil {
		t.Fatal(err)
	}
	modified := time.Unix(946684800, 0)
	if err := os.Chtimes(service.FilePath(), modified, modified); err != nil {
		t.Fatal(err)
	}
	if err := service.SetTheme("ayu-dark"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(service.FilePath()); err != nil || !info.ModTime().Equal(modified) {
		t.Errorf("settings file rewritten when theme was already selected: stat = (%v, %v)", info, err)
	}
	buffer := `{"theme":"ayu-dark","custom":true}`
	edit, err := service.ThemeEdit(buffer, "ayu-mirage")
	if err != nil {
		t.Fatal(err)
	}
	buffer = edit.apply(buffer)
	if buffer != `{"theme":"ayu-mirage","custom":true}` || service.Current().Theme != "ayu-dark" {
		t.Fatalf("editing the text should change only the theme key without applying the setting, got %q", buffer)
	}
	service.ApplyTheme("ayu-mirage")
	edit, err = service.ThemeEdit(buffer, "ayu-mirage")
	if err != nil || edit.Changes(buffer) {
		t.Fatalf("setting the same theme again should not edit the buffer: %v", err)
	}
	if service.Current().Theme != "ayu-mirage" || len(themes) != 2 || themes[0] != "ayu-dark" || themes[1] != "ayu-mirage" {
		t.Fatalf("theme = %q, events = %v", service.Current().Theme, themes)
	}
	actualDisk, err := os.ReadFile(service.FilePath())
	if err != nil || string(actualDisk) != expectedDisk {
		t.Fatalf("settings after editing buffer = (%q, %v), want %q", actualDisk, err, expectedDisk)
	}
}

func TestSettingsWritesPreserveDanglingSymlink(t *testing.T) {
	for _, operation := range []struct {
		name  string
		write func(*Service) error
	}{
		{name: "initialize", write: (*Service).EnsureFile},
		{name: "change theme", write: func(service *Service) error { return service.SetTheme("ayu-dark") }},
		{name: "restore defaults", write: (*Service).RestoreDefaults},
	} {
		t.Run(operation.name, func(t *testing.T) {
			service := newTestService(t)
			link := service.FilePath()
			target := filepath.Join(filepath.Dir(link), "missing.json")
			if err := os.Symlink(target, link); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("cannot create a file symlink: %v", err)
				}
				t.Fatal(err)
			}
			if err := operation.write(service); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("writing settings through a dangling link = %v, want missing target error", err)
			}
			if actual, err := os.Readlink(link); err != nil || actual != target {
				t.Errorf("settings symlink = (%q, %v), want (%q, nil)", actual, err, target)
			}
			if service.Current().Theme != "ayu-light" {
				t.Error("a failed write must preserve the active theme")
			}
		})
	}
}

func TestThemeEditKeepsOriginalJSON(t *testing.T) {
	for _, tc := range []struct{ name, input, expected string }{
		{"compact insertion", `{"list":[1,{"a":"x,y"}]}`, `{"list":[1,{"a":"x,y"}],"theme":"ayu-dark"}`},
		{"duplicate key", `{"theme":"ayu-light","th\u0065me": "ayu-mirage"}`, `{"theme":"ayu-light","th\u0065me": "ayu-dark"}`},
		{"multiline insertion", "{\r\n\t\"tabs\":{\"width\":180}\r\n}\r\n", "{\r\n\t\"tabs\":{\"width\":180},\r\n\t\"theme\": \"ayu-dark\"\r\n}\r\n"},
		{"mixed insertion", "{\r\n\t\"tabs\":{\"width\":180}\n}\r\n", "{\r\n\t\"tabs\":{\"width\":180},\n\t\"theme\": \"ayu-dark\"\n}\r\n"},
		{"empty multiline", "{\r\n\t}\r\n", "{\r\n\t  \"theme\": \"ayu-dark\"\r\n\t}\r\n"},
		{"compact empty spaces", "{ }", "{\"theme\":\"ayu-dark\" }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edit, err := themeEdit(tc.input, "ayu-dark")
			if err != nil {
				t.Fatal(err)
			}
			if actual := tc.input[:edit.Start] + edit.Text + tc.input[edit.End:]; actual != tc.expected {
				t.Errorf("patched = %q, want %q", actual, tc.expected)
			}
		})
	}
}
