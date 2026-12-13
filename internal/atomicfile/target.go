package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/text/unicode/norm"
)

// ErrNotRegularFile 表示目标是目录、管道等非普通文件。
var ErrNotRegularFile = errors.New("not a regular file")

// StatRegular 跟随软链检查目标，避免打开管道等特殊文件时阻塞。
func StatRegular(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		return nil, &os.PathError{Op: "read", Path: path, Err: ErrNotRegularFile}
	}
	return info, err
}

// ReadRegular 读取普通文件，同时返回读盘前取得的文件信息。
func ReadRegular(path string) ([]byte, os.FileInfo, error) {
	info, err := StatRegular(path)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(path)
	return data, info, err
}

// CheckAccess 试打开普通文件，不创建或修改内容。读写受限时仍返回已取得的文件信息。
func CheckAccess(path string) (os.FileInfo, error) {
	info, err := StatRegular(path)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, syscall.EROFS) {
		return info, fmt.Errorf("%w: %w", os.ErrPermission, err)
	}
	if err != nil {
		return info, err
	}
	return info, file.Close()
}

// ResolveTarget 解析写入目标的绝对路径。新文件使用已解析的父目录。
// 无法解析时返回原绝对路径和错误，标签索引仍可用原路径表示不可用文件。
func ResolveTarget(path string) (string, error) {
	if path == "" {
		return "", errors.New("path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return absolute, err
	}
	// 路径末尾如果本身存在，解析失败可能是链接的目标不存在。
	// 只有路径本身缺失时才允许调用者创建新文件。
	if _, statErr := os.Lstat(absolute); !errors.Is(statErr, os.ErrNotExist) {
		if statErr != nil {
			return absolute, statErr
		}
		return absolute, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if errors.Is(err, os.ErrNotExist) {
		return absolute, nil
	}
	if err != nil {
		return absolute, err
	}
	return filepath.Join(parent, filepath.Base(absolute)), nil
}

// EqualFold 判断路径是否仅在大小写或 Unicode 规范形式上有差异。
// 监听事件可据此触发复查，合并标签前仍须用 SameTarget 核对文件身份。
func EqualFold(first, second string) bool {
	return first == second || strings.EqualFold(norm.NFC.String(first), norm.NFC.String(second))
}

// SameTarget 比较已解析的路径，包括文件系统接受的大小写和 Unicode 规范等价别名。
func SameTarget(first, second string) bool {
	if first == second {
		return true
	}
	if !EqualFold(first, second) || !sameFile(first, second) {
		return false
	}
	firstDirectory, firstName := filepath.Split(first)
	secondDirectory, secondName := filepath.Split(second)
	if firstDirectory != secondDirectory && !sameFile(firstDirectory, secondDirectory) {
		return false
	}
	if firstName == secondName {
		return true
	}
	// 两种拼法都在目录中实际存在时，它们是独立路径，即使是硬链接。
	entries, err := os.ReadDir(firstDirectory)
	if err != nil {
		return false
	}
	var hasFirst, hasSecond bool
	for _, entry := range entries {
		hasFirst = hasFirst || entry.Name() == firstName
		hasSecond = hasSecond || entry.Name() == secondName
	}
	return !hasFirst || !hasSecond
}

// sameFile 判断两个存在的路径是否引用同一个文件系统对象。
func sameFile(first, second string) bool {
	firstInfo, err := os.Stat(first)
	if err != nil {
		return false
	}
	secondInfo, err := os.Stat(second)
	return err == nil && os.SameFile(firstInfo, secondInfo)
}
