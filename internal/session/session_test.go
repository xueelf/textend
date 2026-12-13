package session

import (
	"encoding/gob"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestStorePreservesPreviousDraftsOnWriteFailure(t *testing.T) {
	store := NewStore(t.TempDir())
	write := func(text string) func(io.Writer) error {
		return func(w io.Writer) error {
			_, err := io.WriteString(w, text)
			return err
		}
	}
	if err := store.Save(State{Tabs: []Tab{{TabID: "first", WriteDraft: write("first original")}, {TabID: "second", WriteDraft: write("second original")}}}); err != nil {
		t.Fatal(err)
	}
	previous, err := store.Load()
	if err != nil || previous == nil {
		t.Fatalf("Load previous = (%v, %v)", previous, err)
	}
	retry := State{Tabs: []Tab{
		{TabID: "first", DraftID: previous.Tabs[0].DraftID, WriteDraft: write("first updated")},
		{TabID: "second", DraftID: previous.Tabs[1].DraftID, WriteDraft: func(io.Writer) error { return errors.New("draft failed") }},
	}}
	if err := store.Save(retry); err == nil {
		t.Fatal("Save succeeded with a failed draft")
	}

	afterFailure, err := store.Load()
	if err != nil || afterFailure == nil {
		t.Fatalf("Load after failure = (%v, %v)", afterFailure, err)
	}
	for index, want := range []string{"first original", "second original"} {
		id := afterFailure.Tabs[index].DraftID
		if id != previous.Tabs[index].DraftID {
			t.Errorf("draft %d ID = %q, want %q", index, id, previous.Tabs[index].DraftID)
		}
		if draft, err := store.ReadDraft(id); err != nil || draft != want {
			t.Errorf("draft %d = (%q, %v), want %q", index, draft, err, want)
		}
	}
	entries, err := os.ReadDir(store.draftsDir())
	if err != nil || len(entries) != len(previous.Tabs) {
		t.Errorf("drafts after failure = (%v, %v), want only the committed drafts", entries, err)
	}
}

func TestStoreRoundTripDraftsAndClear(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")
	store := NewStore(dir)

	got, err := store.Load()
	if err != nil || got != nil {
		t.Fatalf("Load missing = (%v, %v), want (nil, nil)", got, err)
	}

	want := State{
		Active: 1,
		Tabs: []Tab{
			{
				TabID:    "draft",
				Dirty:    true,
				Encoding: "UTF-8",
				WriteDraft: func(w io.Writer) error {
					_, err := io.WriteString(w, "first\r\nsecond\n")
					return err
				},
			},
			{
				TabID:      "file",
				Path:       "/tmp/a.txt",
				Encoding:   "UTF-8",
				Selections: []Selection{{Anchor: 1, Head: 3}},
				ScrollY:    24,
			},
		},
	}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err = store.Load()
	if err != nil || got == nil {
		t.Fatalf("Load: (%v, %v)", got, err)
	}
	if got.Version != Version || got.Active != 1 || len(got.Tabs) != 2 {
		t.Fatalf("got = %+v", got)
	}
	if len(got.Tabs[0].DraftID) != 26 {
		t.Errorf("DraftID = %q, want 26-char random ID", got.Tabs[0].DraftID)
	}
	draft, err := store.ReadDraft(got.Tabs[0].DraftID)
	if err != nil || draft != "first\r\nsecond\n" {
		t.Errorf("ReadDraft = (%q, %v), want %q", draft, err, "first\r\nsecond\n")
	}
	if got.Tabs[1].DraftID != "" {
		t.Errorf("clean file tab should not write a draft file, got DraftID=%q", got.Tabs[1].DraftID)
	}

	if err := store.Save(want); err != nil {
		t.Fatalf("Save again: %v", err)
	}
	if _, err := store.ReadDraft(got.Tabs[0].DraftID); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old draft should be removed after the second Save: %v", err)
	}
	if err := store.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got, err := store.Load(); err != nil || got != nil {
		t.Errorf("after Clear, Load = (%v, %v), want (nil, nil)", got, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Clear should remove the empty session directory: %v", err)
	}
}

func TestStoreKeepsDraftOwnedByAnotherWriter(t *testing.T) {
	for _, operation := range []struct {
		name string
		run  func(*Store) error
	}{
		{name: "Save", run: func(store *Store) error { return store.Save(State{}) }},
		{name: "Clear", run: (*Store).Clear},
	} {
		t.Run(operation.name, func(t *testing.T) {
			directory := filepath.Join(t.TempDir(), "session")
			writer := NewStore(directory)
			other := NewStore(directory)
			if err := other.Save(State{}); err != nil {
				t.Fatal(err)
			}
			orphan := filepath.Join(writer.draftsDir(), "orphan")
			if err := os.WriteFile(orphan, []byte("unknown owner"), 0o600); err != nil {
				t.Fatal(err)
			}
			started := make(chan struct{})
			resume := make(chan struct{})
			result := make(chan error, 1)
			go func() {
				result <- writer.Save(State{Tabs: []Tab{{TabID: "draft", WriteDraft: func(w io.Writer) error {
					close(started)
					<-resume
					_, err := io.WriteString(w, "overlapping draft")
					return err
				}}}})
			}()
			select {
			case <-started:
			case err := <-result:
				t.Fatalf("writer failed before writing its draft: %v", err)
			}
			otherError := operation.run(other)
			close(resume)
			if err := <-result; err != nil || otherError != nil {
				t.Fatalf("overlapping writer: %v, %s: %v", err, operation.name, otherError)
			}
			restored, err := other.Load()
			if err != nil || restored == nil || len(restored.Tabs) != 1 {
				t.Fatalf("Load = (%v, %v), want one tab", restored, err)
			}
			if draft, err := other.ReadDraft(restored.Tabs[0].DraftID); err != nil || draft != "overlapping draft" {
				t.Errorf("ReadDraft = (%q, %v), want overlapping draft", draft, err)
			}
			if draft, err := os.ReadFile(orphan); err != nil || string(draft) != "unknown owner" {
				t.Errorf("unreferenced draft = (%q, %v), want unknown owner", draft, err)
			}
		})
	}
}

func TestClearPreservesDraftWhenIndexCannotBeRemoved(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("需要 chmod 限制目录写入权限")
	}
	store := NewStore(t.TempDir())
	if err := store.Save(State{Tabs: []Tab{{TabID: "draft", WriteDraft: func(w io.Writer) error {
		_, err := io.WriteString(w, "unsaved")
		return err
	}}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store.Dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(store.Dir, 0o700) })

	if err := store.Clear(); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("Clear = %v, want permission error", err)
	}
	state, err := store.Load()
	if err != nil || state == nil || len(state.Tabs) != 1 {
		t.Fatalf("Load after Clear failure = (%v, %v), want one tab", state, err)
	}
	if draft, err := store.ReadDraft(state.Tabs[0].DraftID); err != nil || draft != "unsaved" {
		t.Errorf("ReadDraft after Clear failure = (%q, %v), want unsaved draft", draft, err)
	}
}

func TestLoadReportsUnsupportedVersion(t *testing.T) {
	store := NewStore(t.TempDir())
	index, err := os.Create(store.indexPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := gob.NewEncoder(index).Encode(State{Version: Version + 1}); err != nil {
		_ = index.Close()
		t.Fatal(err)
	}
	if err := index.Close(); err != nil {
		t.Fatal(err)
	}
	if state, err := store.Load(); state != nil || err == nil {
		t.Errorf("Load unsupported version = (%v, %v), want error", state, err)
	}
	if err := store.Save(State{}); err == nil {
		t.Error("Save overwrote an index of an unsupported version")
	}
	if err := store.Clear(); err == nil {
		t.Error("Clear removed an index of an unsupported version")
	}
	if state, err := store.Load(); state != nil || err == nil {
		t.Errorf("Load after Save and Clear = (%v, %v), want original version error", state, err)
	}
}
