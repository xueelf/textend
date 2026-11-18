package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSessionRestoreKeepsEncodingOfCleanEmptyFile(t *testing.T) {
	a, _ := newTestApp(t)
	path := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := a.documents.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.documents.ReopenWithEncoding(doc, "UTF-16 LE"); err != nil {
		t.Fatal(err)
	}
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}

	restored, _ := newTestApp(t)
	restored.sessionStore = a.sessionStore
	if ok, err := restored.restoreSession(); err != nil || !ok {
		t.Fatalf("restoreSession = (%v, %v), want (true, nil)", ok, err)
	}
	if got := restored.documents.Active(); got.Encoding != "UTF-16 LE" || got.IsDirty() || got.Editor.Buffer.Len() != 0 {
		t.Errorf("restored file: encoding = %q, dirty = %v, length = %d", got.Encoding, got.IsDirty(), got.Editor.Buffer.Len())
	}
}

func TestSessionRestoreKeepsBothScrollAxes(t *testing.T) {
	original, _ := newTestApp(t)
	path := filepath.Join(t.TempDir(), "wide.txt")
	line := strings.Repeat("long text ", 45) + "\n"
	if err := os.WriteFile(path, []byte(strings.Repeat(line, 120)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := original.openDocument(nil, path, "Could not Open"); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(original.View, 900, 600)
	t.Cleanup(view.Close)
	view.Frame()
	bounds, isFound := view.Find("Textend editor")
	if !isFound {
		t.Fatal("editor not found")
	}
	view.Scroll(bounds.Center(), 0, 300)
	view.Scroll(bounds.Center(), 420, 0)
	state := original.documents.Active().Editor
	horizontal, vertical := state.ScrollX(), state.ScrollY()
	if horizontal <= 0 || vertical <= 0 {
		t.Fatalf("editor did not scroll on both axes: X=%g Y=%g", horizontal, vertical)
	}
	if err := original.saveSession(); err != nil {
		t.Fatal(err)
	}

	restarted, _ := newTestApp(t)
	restarted.sessionStore = original.sessionStore
	if isRestored, err := restarted.restoreSession(); err != nil || !isRestored {
		t.Fatalf("restoreSession = (%t, %v), want (true, nil)", isRestored, err)
	}
	restartedView := ui.NewTester(restarted.View, 900, 600)
	t.Cleanup(restartedView.Close)
	restartedView.Frame()
	state = restarted.documents.Active().Editor
	if gotX, gotY := state.ScrollX(), state.ScrollY(); gotX != horizontal || gotY != vertical {
		t.Errorf("restored scroll = (X=%g Y=%g), want (X=%g Y=%g)", gotX, gotY, horizontal, vertical)
	}
}

func TestWindowCloseHotExitPolicy(t *testing.T) {
	for _, test := range []struct {
		name        string
		hotExit     string
		isAppQuit   bool
		wantSession bool
	}{
		{name: "Windows and Linux default", hotExit: "onExit", isAppQuit: true, wantSession: true},
		{name: "Windows and Linux onExitAndWindowClose", hotExit: "onExitAndWindowClose", isAppQuit: true, wantSession: true},
		{name: "Windows and Linux off", hotExit: "off", isAppQuit: true},
		{name: "macOS default", hotExit: "onExit"},
		{name: "macOS onExitAndWindowClose", hotExit: "onExitAndWindowClose", wantSession: true},
		{name: "macOS off", hotExit: "off"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, dialogs := newTestApp(t)
			config := []byte(`{"files":{"hotExit":"` + test.hotExit + `"}}`)
			if err := os.WriteFile(a.settings.FilePath(), config, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := a.settings.Load(); err != nil {
				t.Fatal(err)
			}
			if err := a.saveSession(); err != nil {
				t.Fatal(err)
			}
			const draft = "unsaved contents"
			doc := a.documents.Active()
			doc.Editor.Buffer.Set(draft)
			dialogs.closeChoices = []closeChoice{closeCancel}
			closeEvent := &mygo.CloseEvent{}
			a.onWindowClose(closeEvent, test.isAppQuit)
			if test.wantSession {
				if len(dialogs.closeChoices) != 1 {
					t.Fatal("Hot Exit should not ask whether to save the draft")
				}
			} else {
				if !closeEvent.DefaultPrevented() || len(dialogs.closeChoices) != 0 || a.isSessionHandled || a.isQuitting ||
					a.documents.Active() != doc || doc.Editor.Buffer.String() != draft {
					t.Fatal("Cancel should keep the window and its unsaved text open")
				}
				dialogs.closeChoices = []closeChoice{closeDontSave}
				closeEvent = &mygo.CloseEvent{}
				a.onWindowClose(closeEvent, test.isAppQuit)
				if len(dialogs.closeChoices) != 0 {
					t.Fatal("closing without Hot Exit should confirm the unsaved tab")
				}
			}
			if closeEvent.DefaultPrevented() || !a.isSessionHandled || a.isQuitting != test.isAppQuit {
				t.Fatal("closing the window should use the selected application or window policy")
			}
			beforeClosed, err := a.sessionStore.Load()
			if err != nil {
				t.Fatal(err)
			}
			a.onWindowClosed()
			if test.isAppQuit {
				// MyGo 在关闭窗口后发送退出事件，不能再次保存或询问。
				quitEvent := &mygo.QuitEvent{}
				dialogs.closeChoices = []closeChoice{closeCancel}
				a.onBeforeQuit(quitEvent)
				if quitEvent.DefaultPrevented() || len(dialogs.closeChoices) != 1 {
					t.Fatal("the subsequent quit event should not repeat the close confirmation")
				}
			} else if test.wantSession {
				if a.documents.Active() != doc {
					t.Fatal("macOS Dock reopen should keep the tab when window-close Hot Exit is enabled")
				}
			} else if !a.documents.Active().IsBlankUntitled() {
				t.Fatal("macOS Dock reopen should start with a blank tab")
			}

			saved, err := a.sessionStore.Load()
			if err != nil {
				t.Fatal(err)
			}
			if !test.wantSession {
				if saved != nil {
					t.Fatal("the previous session should be cleared when closing without Hot Exit")
				}
				return
			}
			if beforeClosed == nil || saved == nil || len(beforeClosed.Tabs) != 1 || len(saved.Tabs) != 1 ||
				saved.Tabs[0].DraftID != beforeClosed.Tabs[0].DraftID {
				t.Fatal("the session should be saved exactly once before the window closes")
			}
			reopened, _ := newTestApp(t)
			reopened.sessionStore = a.sessionStore
			if ok, err := reopened.restoreSession(); !ok || err != nil {
				t.Fatalf("restoreSession = (%v, %v)", ok, err)
			}
			if restored := reopened.documents.Active(); restored.Editor.Buffer.String() != draft || !restored.IsDirty() {
				t.Fatal("restarting should restore the unsaved draft")
			}
		})
	}
}

func TestSessionRestorePreservesBlankAndCleanTabs(t *testing.T) {
	a, _ := newTestApp(t)
	cleanPath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(cleanPath, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 先写入临时内容，避免打开文件时复用第一个空白标签。
	a.documents.Active().Editor.Buffer.Set("temp")
	if _, err := a.documents.Open(cleanPath); err != nil {
		t.Fatal(err)
	}
	tabs := a.documents.Documents()
	tabs[0].Editor.Buffer.Reset("")
	if err := a.saveSession(); err != nil {
		t.Fatalf("saveSession: %v", err)
	}

	a2, _ := newTestApp(t)
	a2.sessionStore = a.sessionStore
	restored, err := a2.restoreSession()
	if err != nil || !restored {
		t.Fatalf("restoreSession = (%v, %v), want (true, nil)", restored, err)
	}
	restoredTabs := a2.documents.Documents()
	if len(restoredTabs) != 2 {
		t.Fatalf("restored tabs = %d, want 2", len(restoredTabs))
	}
	if !restoredTabs[0].IsBlankUntitled() {
		t.Errorf("tab 0 = %+v, want blank untitled", restoredTabs[0])
	}
	if restoredTabs[1].Path != tabs[1].Path {
		t.Errorf("tab 1 path = %q, want %q", restoredTabs[1].Path, tabs[1].Path)
	}
}
