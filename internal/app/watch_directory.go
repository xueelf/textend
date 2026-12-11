package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/xueelf/textend/internal/atomicfile"
)

// directoryWatch 让同目录下的文件共享 MyGo 的快照和原生监听。
type directoryWatch struct {
	watcher       *mygo.FileWatcher
	subscriptions map[*watchEntry]struct{}
}

// watchNativeFile 为文件加入父目录监听，最后一个订阅退出时关闭监听。
func (a *App) watchNativeFile(subscription *watchEntry, watchRoot string) (func(), error) {
	filePath := subscription.path
	directory := filepath.Dir(filePath)
	key := directory
	a.watchMu.Lock()
	watch := a.directoryWatches[key]
	if watch == nil {
		// WatchFiles 在主线程启动期间仍会处理事件，不能持有订阅锁。
		a.watchMu.Unlock()
		watcher, err := openDirectoryWatch(directory, "", watchRoot)
		if errors.Is(err, mygo.ErrWatchLimit) {
			// 目录超出 MyGo 的快照上限时仍监听旧路径的写入和删除。
			key = filePath
			watcher, err = openDirectoryWatch(directory, filepath.Base(filePath), watchRoot)
		}
		if err != nil {
			return nil, err
		}
		a.watchMu.Lock()
		watch = a.directoryWatches[key]
		if watch == nil {
			watch = &directoryWatch{watcher: watcher, subscriptions: make(map[*watchEntry]struct{})}
			a.directoryWatches[key] = watch
			go a.receiveDirectoryEvents(key, watch)
		} else {
			_ = watcher.Close()
		}
	}
	watch.subscriptions[subscription] = struct{}{}
	a.watchMu.Unlock()
	return func() {
		a.watchMu.Lock()
		defer a.watchMu.Unlock()
		delete(watch.subscriptions, subscription)
		if len(watch.subscriptions) == 0 && a.directoryWatches[key] == watch {
			delete(a.directoryWatches, key)
			_ = watch.watcher.Close()
		}
	}, nil
}

// openDirectoryWatch 从最近存在的祖先目录监听尚未出现的父目录。
// fileName 非空时只收录目标文件，用于超出目录快照上限时保留普通文件监听。
func openDirectoryWatch(directory, fileName, root string) (*mygo.FileWatcher, error) {
	if root == "" {
		root = directory
	}
	for {
		options := mygo.FileWatchOptions{Debounce: 300 * time.Millisecond}
		if root != directory {
			relative, err := filepath.Rel(root, directory)
			if err != nil {
				return nil, err
			}
			targetDirectory := filepath.ToSlash(relative)
			options.Recursive = true
			options.Ignore = func(entry string, isDirectory bool) bool {
				if isDirectory {
					return !matchesWatchPath(targetDirectory, entry, true)
				}
				return !atomicfile.EqualFold(path.Dir(entry), targetDirectory) ||
					(fileName != "" && !atomicfile.EqualFold(path.Base(entry), fileName))
			}
		} else if fileName != "" {
			options.Ignore = func(entry string, _ bool) bool { return !atomicfile.EqualFold(entry, fileName) }
		}
		watcher, err := mygo.WatchFiles(context.Background(), root, options)
		if !errors.Is(err, os.ErrNotExist) || root == filepath.Dir(root) {
			return watcher, err
		}
		root = filepath.Dir(root)
	}
}

// receiveDirectoryEvents 按原生事件顺序在主线程通知文档。
func (a *App) receiveDirectoryEvents(key string, watch *directoryWatch) {
	defer watch.watcher.Close()
	root := watch.watcher.Root()
	for {
		events, err := watch.watcher.Next(context.Background())
		// MyGo 在根目录移走后发出最后一个 FileRemove，再结束监听。
		isRootRemoved := slices.ContainsFunc(events, func(event mygo.FileEvent) bool {
			return event.Path == "." && event.Op == mygo.FileRemove
		})
		if err != nil || isRootRemoved {
			var watchRoot string
			if isRootRemoved {
				watchRoot = filepath.Dir(root)
			}
			mygo.RunOnMain(func() { a.endDirectoryWatch(key, watch, watchRoot, err) })
			return
		}
		mygo.RunOnMain(func() {
			a.watchMu.Lock()
			subscriptions := slices.Collect(maps.Keys(watch.subscriptions))
			a.watchMu.Unlock()
			for _, subscription := range subscriptions {
				if watchedFileChanged(root, subscription.path, events) {
					a.handleDiskChange(subscription.document, subscription.path)
				}
			}
		})
	}
}

// endDirectoryWatch 清除终止的订阅。根目录移走后从祖先继续监听同一路径。
func (a *App) endDirectoryWatch(key string, watch *directoryWatch, watchRoot string, err error) {
	a.watchMu.Lock()
	if a.directoryWatches[key] != watch {
		a.watchMu.Unlock()
		return
	}
	delete(a.directoryWatches, key)
	subscriptions := slices.Collect(maps.Keys(watch.subscriptions))
	a.watchMu.Unlock()

	for _, subscription := range subscriptions {
		doc := subscription.document
		a.watchMu.Lock()
		if a.watchers[doc] != subscription {
			a.watchMu.Unlock()
			continue
		}
		delete(a.watchers, doc)
		a.watchMu.Unlock()
		// 祖先监听下的目录重建后也可能超限，重新注册会走现有的单文件回退。
		if (watchRoot != "" || (errors.Is(err, mygo.ErrWatchLimit) && key != subscription.path)) &&
			!a.isQuitting && doc.Path == subscription.path && a.documents.Contains(doc) {
			a.registerDocumentWatch(doc, watchRoot)
		}
	}
}

// watchedFileChanged 判断事件是否影响订阅路径。外部改名会使来源和目标路径各自复查。
func watchedFileChanged(root, filePath string, events []mygo.FileEvent) bool {
	relative, err := filepath.Rel(root, filePath)
	if err != nil {
		return false
	}
	relative = filepath.ToSlash(relative)
	for _, event := range events {
		if event.Path == "." || matchesWatchPath(relative, event.Path, event.IsDir) ||
			matchesWatchPath(relative, event.OldPath, event.IsDir) {
			return true
		}
	}
	return false
}

// matchesWatchPath 按事件中的实际拼写复查文件或其祖先。删除后已无法通过文件身份比对。
func matchesWatchPath(target, entry string, isDirectory bool) bool {
	if entry == "" {
		return false
	}
	for {
		if atomicfile.EqualFold(target, entry) {
			return true
		}
		if !isDirectory || target == "." {
			return false
		}
		target = path.Dir(target)
	}
}
