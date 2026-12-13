package app

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/mod/semver"
)

const releasesURL = "https://github.com/xueelf/textend/releases"

// latestRelease 仅读取 GitHub 最新发布链接的跳转目标，首个版本发布前返回空字符串。
func latestRelease(releases string) (string, error) {
	client := http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Head(releases + "/latest")
	if err != nil {
		return "", fmt.Errorf("contact GitHub: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 300 || response.StatusCode >= 400 {
		return "", fmt.Errorf("unexpected response from GitHub: %s", response.Status)
	}
	location, err := response.Location()
	if err != nil {
		return "", fmt.Errorf("read GitHub release link: %w", err)
	}
	if location.String() == releases {
		return "", nil
	}
	tag, ok := strings.CutPrefix(location.String(), releases+"/tag/")
	if !ok || !semver.IsValid(tag) {
		return "", fmt.Errorf("unexpected GitHub release link: %s", location)
	}
	return tag, nil
}

// checkForUpdates 复用正在进行的查询，将结果交给最后一次请求的窗口。
func (a *App) checkForUpdates(win *mygo.Window) error {
	a.updateWindow = a.parentWindow(win)
	if a.isCheckingUpdates {
		return nil
	}
	a.isCheckingUpdates = true
	go func() {
		latest, err := latestRelease(releasesURL)
		mygo.RunOnMain(func() { a.finishUpdateCheck(latest, err) })
	}()
	return nil
}

// finishUpdateCheck 在主线程显示结果，窗口已关闭时丢弃本次提示。
func (a *App) finishUpdateCheck(latest string, err error) {
	window := a.updateWindow
	a.isCheckingUpdates = false
	a.updateWindow = nil
	if a.isQuitting || a.window != window {
		return
	}
	if err != nil {
		_ = a.showError(window, "Could Not Check for Updates", err)
		return
	}
	current := mygo.App.Version()
	if mygo.IsDev() {
		current = ""
	}
	shouldOpen, err := a.dialogs.ShowUpdate(window, current, latest)
	if err != nil {
		_ = a.showError(window, "Could Not Show Update", err)
		return
	}
	if shouldOpen {
		if err := mygo.Shell.OpenExternal(releasesURL + "/tag/" + latest); err != nil {
			_ = a.showError(window, "Could Not Open Release", err)
		}
	}
}

// updateMessage 比较构建版本与发布标签，开发版只显示可用版本。
func updateMessage(current, latest string) mygo.MessageOptions {
	options := mygo.MessageOptions{
		Title:   "Textend",
		Type:    mygo.MessageInfo,
		Buttons: []string{"OK"},
	}
	version := "v" + strings.TrimPrefix(current, "v")
	hasVersion := semver.IsValid(version)
	if hasVersion && latest != "" {
		options.Detail = "You’re running Textend " + version + "."
	}
	switch {
	case latest == "":
		options.Message = "No releases are available yet."
	case hasVersion && semver.Compare(latest, version) <= 0:
		options.Message = "Textend is up to date."
	default:
		options.Message = "Textend " + latest + " is available."
		options.Buttons = []string{"View Release", "Cancel"}
		options.CancelButton = 1
	}
	return options
}
