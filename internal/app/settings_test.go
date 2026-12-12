package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/settings"
)

func TestRestoreStartupSettings(t *testing.T) {
	for _, test := range []struct {
		name              string
		isRestoreSelected bool
		isReadOnly        bool
	}{
		{name: "quit"},
		{name: "restore", isRestoreSelected: true},
		{name: "write denied", isRestoreSelected: true, isReadOnly: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			path := application.settings.FilePath()
			defaults := application.settings.Current()
			const invalid = `{"theme":"ayu-dark",`
			if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
				t.Fatal(err)
			}
			if test.isReadOnly {
				removeWritePermission(t, path)
			}
			loadErr := application.settings.Load()
			if loadErr == nil {
				t.Fatal("invalid settings should fail to load")
			}
			dialogs.isSettingsRestoreSelected = test.isRestoreSelected
			wantContinue := test.isRestoreSelected && !test.isReadOnly
			if isContinuing := application.restoreStartupSettings(loadErr); isContinuing != wantContinue {
				t.Fatalf("continue startup = %t, want %t", isContinuing, wantContinue)
			}
			wantPrompts := []bool{true}
			if test.isReadOnly {
				wantPrompts = append(wantPrompts, false)
			}
			if !slices.Equal(dialogs.settingsRestorePrompts, wantPrompts) {
				t.Fatalf("restore options = %v, want %v", dialogs.settingsRestorePrompts, wantPrompts)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if wantContinue {
				var saved settings.Config
				if err := json.Unmarshal(data, &saved); err != nil || saved != defaults {
					t.Fatalf("restored file = %+v, err = %v, want defaults %+v", saved, err, defaults)
				}
			} else if string(data) != invalid {
				t.Fatalf("original configuration was changed: %q", data)
			}
		})
	}
}

func TestThemeCommandRespectsUnopenedFileWritePermission(t *testing.T) {
	a, dialogs := newTestApp(t)
	path := a.settings.FilePath()
	const source = `{"theme":"ayu-light"}`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	removeWritePermission(t, path)
	if err := a.setTheme(nil, "ayu-dark"); !errors.Is(err, os.ErrPermission) || len(dialogs.errors) != 1 {
		t.Fatalf("expected one permission error, got %v and %v", err, dialogs.errors)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != source || a.committedThemeID() != "ayu-light" {
		t.Fatalf("failed write changed the file or theme, file = (%q, %v), theme = %q", data, err, a.committedThemeID())
	}
}

func TestThemeCommandEditsMissingSettingsTabBeforeSaving(t *testing.T) {
	for _, shouldSave := range []bool{false, true} {
		name := "cancel Save As"
		if shouldSave {
			name = "save at the original path"
		}
		t.Run(name, func(t *testing.T) {
			application, dialogs := newTestApp(t)
			application.windowHasFocus = func() bool { return true }
			path := application.settings.FilePath()
			const source = `{"tabs":{"width":220},"customKey":42,"theme":"ayu-light"}`
			want := strings.Replace(source, "ayu-light", "ayu-dark", 1)
			if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := application.settings.Load(); err != nil {
				t.Fatal(err)
			}
			if err := application.openSettings(nil); err != nil {
				t.Fatal(err)
			}
			tab := application.documents.Active()
			if err := application.newFile(nil); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if shouldSave {
				dialogs.savePath = path
			}
			dialogs.beforeSave = func() {
				if application.documents.Active() != tab || tab.Editor.Buffer.String() != want || !tab.IsDirty() {
					t.Fatal("Save As should see the edited settings tab with its other settings intact")
				}
			}
			if err := application.setTheme(nil, "ayu-dark"); err != nil {
				t.Fatal(err)
			}
			if dialogs.saveDefaultPath != tab.Path || tab.Editor.Buffer.String() != want || tab.IsDirty() == shouldSave {
				t.Fatalf("settings tab = %q, dirty = %v, Save As starts at %q", tab.Editor.Buffer.String(), tab.IsDirty(), dialogs.saveDefaultPath)
			}
			data, err := os.ReadFile(path)
			if shouldSave {
				if err != nil || string(data) != want || application.committedThemeID() != "ayu-dark" {
					t.Fatalf("saved settings = (%q, %v), theme = %q", data, err, application.committedThemeID())
				}
			} else if !errors.Is(err, os.ErrNotExist) || application.committedThemeID() != "ayu-light" {
				t.Fatalf("cancel should preserve the edited tab and original theme, disk = (%q, %v)", data, err)
			}
			if application.settings.Current().Tabs.Width != 220 || !tab.Editor.Buffer.Undo() || tab.Editor.Buffer.String() != source {
				t.Fatal("the command must preserve the width and be one undoable edit")
			}
		})
	}
}

func TestOpenSettingsReusesMissingOpenTab(t *testing.T) {
	application, _ := newTestApp(t)
	if err := application.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	settingsTab := application.documents.Active()
	source := settingsTab.Editor.Buffer.String()
	if err := os.Remove(settingsTab.Path); err != nil {
		t.Fatal(err)
	}
	if err := application.newFile(nil); err != nil {
		t.Fatal(err)
	}
	if err := application.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	if application.documents.Active() != settingsTab || settingsTab.Editor.Buffer.String() != source {
		t.Fatal("opening settings should focus the existing tab and keep its contents")
	}
	if _, err := os.Stat(settingsTab.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("focusing the open tab should leave the disk file missing: %v", err)
	}
}

func TestThemeCommandUsesOrdinarySaveConflict(t *testing.T) {
	application, dialogs := newTestApp(t)
	application.windowHasFocus = func() bool { return true }
	path := application.settings.FilePath()
	const source = `{"tabs":{"width":220},"theme":"ayu-light"}`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := application.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	tab := application.documents.Active()
	external := strings.Replace(source, "220", "260", 1)
	if err := os.WriteFile(path, []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}
	dialogs.diskChangeChoices = []diskChangeChoice{diskChangeKeepChanges}
	if err := application.setTheme(nil, "ayu-dark"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(source, "ayu-light", "ayu-dark", 1)
	if dialogs.diskChangePrompts != 1 || tab.Editor.Buffer.String() != want || !tab.IsDirty() {
		t.Fatalf("Keep Changes should retain the edited settings tab, got %q, prompts = %d", tab.Editor.Buffer.String(), dialogs.diskChangePrompts)
	}
	if disk, err := os.ReadFile(path); err != nil || string(disk) != external {
		t.Fatalf("the external version must survive the conflict, got (%q, %v)", disk, err)
	}
}

func TestSettingsSymlinkSurvivesEditingAndThemeCommand(t *testing.T) {
	application, dialogs := newTestApp(t)
	link := application.settings.FilePath()
	relativeTarget := filepath.Join("shared", "preferences.json")
	target := filepath.Join(filepath.Dir(link), relativeTarget)
	if err := os.Mkdir(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	const source = "{\n  \"customKey\": 12,\n  \"theme\": \"ayu-light\",\n  \"editor\": {\"lineNumbers\": \"on\"}\n}\n"
	if err := os.WriteFile(target, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relativeTarget, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a file symlink: %v", err)
		}
		t.Fatal(err)
	}
	assertSaved := func(expected string) {
		t.Helper()
		if actual, err := os.Readlink(link); err != nil || actual != relativeTarget {
			t.Errorf("settings symlink = (%q, %v), want (%q, nil)", actual, err, relativeTarget)
		}
		if actual, err := os.ReadFile(target); err != nil || string(actual) != expected {
			t.Errorf("settings target = (%q, %v), want (%q, nil)", actual, err, expected)
		}
	}

	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyComma)
	tab := application.documents.Active()
	if tab == nil || tab != application.documents.ByPath(target) || tab.Editor.Buffer.String() != source {
		t.Fatal("Cmd+, did not open the linked settings file")
	}
	edited := strings.Replace(source, `"on"`, `"off"`, 1)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(edited)
	tester.Key(ui.Cmd, ui.KeyS)
	assertSaved(edited)
	if application.settings.Current().Editor.LineNumbers != "off" || tab.Editor.LineNumbers != editor.LineNumbersOff || tab.IsDirty() {
		t.Fatal("Cmd+S did not apply the saved setting")
	}

	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("theme ayu-dark")
	tester.Key(0, ui.KeyEnter)
	expected := strings.Replace(edited, "ayu-light", "ayu-dark", 1)
	assertSaved(expected)
	if application.committedThemeID() != "ayu-dark" || application.theme.ID != "ayu-dark" || tab.Editor.Buffer.String() != expected || tab.IsDirty() || len(dialogs.errors) != 0 {
		t.Fatalf("theme command did not update the active theme and saved tab, dialogs = %v", dialogs.errors)
	}
}

func TestSaveSettingsResolvesLinkAfterOpening(t *testing.T) {
	application, _ := newTestApp(t)
	if err := application.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	link := application.settings.FilePath()
	target := filepath.Join(filepath.Dir(link), "preferences.json")
	if err := os.Rename(link, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a file symlink: %v", err)
		}
		t.Fatal(err)
	}
	const edited = `{"tabs":{"width":240}}`
	application.documents.Active().Editor.Buffer.Set(edited)
	if err := application.saveActive(nil); err != nil {
		t.Fatal(err)
	}
	if actual, err := os.Readlink(link); err != nil || actual != target {
		t.Errorf("settings symlink = (%q, %v), want (%q, nil)", actual, err, target)
	}
	if actual, err := os.ReadFile(target); err != nil || string(actual) != edited || application.settings.Current().Tabs.Width != 240 {
		t.Errorf("settings target = (%q, %v), active width = %d, want %q and width 240", actual, err, application.settings.Current().Tabs.Width, edited)
	}
}

func TestExternalSettingsMatchingDraftTakesEffect(t *testing.T) {
	application, dialogs := newTestApp(t)
	application.windowHasFocus = func() bool { return true }
	watcher := newFakeWatcherHub()
	application.watchFile = watcher.watch
	path := application.settings.FilePath()
	const original = `{"editor":{"lineNumbers":"on"}}`
	const draft = `{"editor":{"lineNumbers":"off"}}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Key(ui.Cmd, ui.KeyComma)
	tab := application.documents.ByPath(path)
	if tab == nil || application.documents.Active() != tab {
		t.Fatal("Cmd+, did not open settings.json")
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(draft)
	buffer := tab.Editor.Buffer
	if !tab.IsDirty() || buffer.String() != draft || tab.Editor.LineNumbers != editor.LineNumbersOn {
		t.Fatal("editing settings without saving should leave line numbers enabled")
	}

	if err := os.WriteFile(path, []byte(draft), 0o600); err != nil {
		t.Fatal(err)
	}
	watcher.notify(t, tab.Path)
	tester.Frame()
	if tab.IsDirty() || tab.Editor.Buffer != buffer || buffer.String() != draft || !buffer.CanUndo() {
		t.Error("an external save matching the draft should make the tab clean and preserve its undo history")
	}
	if dialogs.diskChangePrompts != 0 || len(dialogs.errors) != 0 {
		t.Errorf("external save of the same settings opened dialogs: conflicts = %d, errors = %v", dialogs.diskChangePrompts, dialogs.errors)
	}
	if actual := application.settings.Current().Editor.LineNumbers; actual != "off" || tab.Editor.LineNumbers != editor.LineNumbersOff {
		t.Errorf("after external save, setting is %q and editor is %v, want line numbers off", actual, tab.Editor.LineNumbers)
	}
}

func TestFailedThemeCommandLeavesPaletteAndDraftOpen(t *testing.T) {
	a, dialogs := newTestApp(t)
	if err := a.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	doc := a.documents.Active()
	const draft = `{"theme":`
	doc.Editor.Buffer.Set(draft)
	committed := a.committedThemeID()
	tester := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tester.Close)
	a.openPalette()
	tester.Frame()
	tester.Type("theme ayu-dark")
	tester.Key(0, ui.KeyEnter)
	if len(dialogs.errors) != 1 || a.overlaySignal.Peek() != overlayPalette || a.committedThemeID() != committed || a.documents.Active() != doc || doc.Editor.Buffer.String() != draft || !doc.IsDirty() {
		t.Fatalf("failed theme command changed the palette, theme, or draft, dialogs=%v", dialogs.errors)
	}
}

func TestThemeCommandPreservesSavedSettingsUndoHistory(t *testing.T) {
	application, _ := newTestApp(t)
	path := application.settings.FilePath()
	const original = "{\r\n  \"clés\": 12,\r  \"theme\": \"ayu-light\"\n}\r\n"
	if err := os.WriteFile(path, []byte("\ufeff"+original), 0o600); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	tester.Key(ui.Cmd, ui.KeyComma)
	tab := application.documents.ByPath(path)
	if tab == nil || application.documents.Active() != tab {
		t.Fatal("Cmd+, did not open settings.json")
	}
	assertBuffer := func(want string, wantDirty bool) {
		t.Helper()
		if actual := document.BufferText(tab.Editor.Buffer); actual != want || tab.IsDirty() != wantDirty {
			t.Fatalf("settings buffer = %q, dirty = %v, want %q, dirty = %v", actual, tab.IsDirty(), want, wantDirty)
		}
	}
	assertDisk := func(want string) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != "\ufeff"+want {
			t.Fatalf("settings file = (%q, %v), want %q", data, err, want)
		}
	}

	tester.Type(" ")
	tester.Key(ui.Cmd, ui.KeyS)
	edited := " " + original
	assertBuffer(edited, false)
	assertDisk(edited)

	tester.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tester.Type("theme ayu-dark")
	tester.Key(0, ui.KeyEnter)
	updated := strings.Replace(edited, "ayu-light", "ayu-dark", 1)
	assertBuffer(updated, false)
	assertDisk(updated)
	if application.committedThemeID() != "ayu-dark" {
		t.Fatal("the saved settings with a UTF-8 BOM should take effect")
	}

	tester.Key(ui.Cmd, ui.KeyZ)
	assertBuffer(edited, true)
	tester.Key(ui.Cmd, ui.KeyZ)
	assertBuffer(original, true)
	assertDisk(updated)

	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	assertBuffer(edited, true)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	assertBuffer(updated, false)
	assertDisk(updated)
}

func TestSetThemePreservesDirtySettingsSelectionAndLineEndings(t *testing.T) {
	application, _ := newTestApp(t)
	source := "{\r\n  \"clés\": 12,\r  \"theme\": \"ayu-light\"\n}\r\n"
	if err := os.WriteFile(application.settings.FilePath(), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := application.openSettings(nil); err != nil {
		t.Fatal(err)
	}
	tab := application.documents.Active()
	buffer := tab.Editor.Buffer
	position := strings.Index(buffer.String(), "12") + len("12")
	buffer.Edit(editor.Edit{Start: position, End: position, Text: "3"})
	precedingEdit := strings.Replace(source, "12", "123", 1)
	tester := ui.NewTester(application.View, 900, 600)
	t.Cleanup(tester.Close)
	selection := editor.Selection{Anchor: position - 2, Head: position}
	tab.Editor.SetSelections(selection)
	tester.Frame()

	if err := application.setTheme(nil, "ayu-mirage"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if actual := tab.Editor.Selection(); actual != selection {
		t.Errorf("selection after theme patch = %+v, want %+v", actual, selection)
	}
	readText := func() string {
		t.Helper()
		var text bytes.Buffer
		if _, err := buffer.WriteTo(&text); err != nil {
			t.Fatal(err)
		}
		return text.String()
	}
	expected := strings.Replace(precedingEdit, "ayu-light", "ayu-mirage", 1)
	if text := readText(); text != expected {
		t.Errorf("patched buffer = %q, want %q", text, expected)
	}
	if !buffer.Undo() || readText() != precedingEdit {
		t.Fatalf("undo of theme patch should preserve previous edit and its line endings")
	}
	if !buffer.Undo() || readText() != source {
		t.Fatalf("second undo should restore original buffer exactly")
	}
	disk, err := os.ReadFile(application.settings.FilePath())
	if err != nil || string(disk) != source {
		t.Errorf("disk = (%q, %v), want unchanged bytes %q", disk, err, source)
	}
}
