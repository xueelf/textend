package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/egoist/mygo"
)

func TestLatestRelease(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   int
		location string
		want     string
		hasError bool
	}{
		{"published", 302, "/releases/tag/v1.10.0", "v1.10.0", false},
		{"no releases", 302, "/releases", "", false},
		{"foreign host", 302, "https://example.org/releases/tag/v1.0.0", "", true},
		{"different repository", 302, "/other/releases/tag/v1.0.0", "", true},
		{"invalid tag", 302, "/releases/tag/nightly", "", true},
		{"missing location", 302, "", "", true},
		{"unexpected page", 200, "", "", true},
		{"rate limited", 403, "", "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodHead || r.URL.Path != "/releases/latest" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if test.location != "" {
					w.Header().Set("Location", test.location)
				}
				w.WriteHeader(test.status)
			}))
			defer server.Close()

			got, err := latestRelease(server.URL + "/releases")
			if got != test.want || (err != nil) != test.hasError {
				t.Fatalf("latestRelease = %q, %v", got, err)
			}
		})
	}
}

func TestUpdateMessage(t *testing.T) {
	for _, test := range []struct {
		current, latest, message string
		hasReleaseLink           bool
	}{
		{"0.1.0", "", "No releases are available yet.", false},
		{"v1.2.3", "v1.2.3", "Textend is up to date.", false},
		{"1.10.0", "v1.9.0", "Textend is up to date.", false},
		{"1.9.0", "v1.10.0", "Textend v1.10.0 is available.", true},
		{"1.0.0-beta.1", "v1.0.0", "Textend v1.0.0 is available.", true},
		{"", "v0.1.0", "Textend v0.1.0 is available.", true},
	} {
		options := updateMessage(test.current, test.latest)
		buttons := []string{"OK"}
		if test.hasReleaseLink {
			buttons = []string{"View Release", "Cancel"}
		}
		if options.Message != test.message || !slices.Equal(options.Buttons, buttons) || options.CancelButton != len(buttons)-1 {
			t.Errorf("current %q, latest %q: %q %v, cancel %d", test.current, test.latest, options.Message, options.Buttons, options.CancelButton)
		}
	}
}

func TestUpdateCheckAfterWindowReopens(t *testing.T) {
	a, dialogs := newTestApp(t)
	item := a.menu().ItemByID("check-updates")
	commands := a.resolvePalette("check-updates", a.paletteContext()).Items
	if item == nil || item.Click == nil || len(commands) != 1 || commands[0].Run == nil {
		t.Fatal("missing update menu item or palette command")
	}

	// 模拟关窗时仍在查询，重开后只有再次请求才应收到结果。
	a.isCheckingUpdates = true
	a.updateWindow = &mygo.Window{}
	a.window = &mygo.Window{}
	a.finishUpdateCheck("v1.0.0", nil)
	if len(dialogs.updatePrompts) != 0 || a.isCheckingUpdates {
		t.Fatal("stale result reached the new window or blocked a new request")
	}
	a.isCheckingUpdates = true
	item.Click(item, a.window)
	a.window = &mygo.Window{}
	if err := commands[0].Run(nil); err != nil {
		t.Fatal(err)
	}
	a.finishUpdateCheck("v1.1.0", nil)
	if !slices.Equal(dialogs.updatePrompts, []string{"v1.1.0"}) || a.isCheckingUpdates || a.updateWindow != nil {
		t.Fatal("expected one result for the last requesting window")
	}
	a.isCheckingUpdates = true
	item.Click(item, a.window)
	a.finishUpdateCheck("", errors.New("offline"))
	if len(dialogs.errors) != 1 || len(dialogs.updatePrompts) != 1 || a.isCheckingUpdates {
		t.Fatal("failed check should show only the error and allow another check")
	}
}
