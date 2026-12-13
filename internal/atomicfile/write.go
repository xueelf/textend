// Package atomicfile 通过同目录临时文件替换目标文件。
package atomicfile

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Write 以指定权限原子替换目标。
func Write(path string, mode os.FileMode, write func(io.Writer) error) error {
	return writeFile(path, &mode, write)
}

// writeFile 流式写入同目录临时文件并替换目标。exactMode 为 nil 时由系统确定新文件权限。
func writeFile(path string, exactMode *os.FileMode, write func(io.Writer) error) (err error) {
	createMode := os.FileMode(0o666)
	if exactMode != nil {
		createMode = 0o600
	}
	name := filepath.Join(filepath.Dir(path), ".textend-"+rand.Text())
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, createMode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = os.Remove(name)
		}
	}()
	if err := write(file); err != nil {
		return err
	}
	if exactMode != nil {
		if err := file.Chmod(*exactMode); err != nil {
			return err
		}
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// WriteBytes 写入已解析的目标路径，保留已有文件权限，新文件使用系统创建权限。
func WriteBytes(path string, data []byte) error {
	return writeBytes(path, data, true)
}

// WriteNewFileBytes 按系统的新文件权限写入字节，原子替换目标。
func WriteNewFileBytes(path string, data []byte) error {
	return writeBytes(path, data, false)
}

// writeBytes 检查将被重命名覆盖的目录项本身，避免替换软链或管道。
func writeBytes(path string, data []byte, preserveMode bool) error {
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info != nil && !info.Mode().IsRegular() {
		return &os.PathError{Op: "write", Path: path, Err: ErrNotRegularFile}
	}
	var exactMode *os.FileMode
	if info != nil && preserveMode {
		mode := info.Mode().Perm()
		exactMode = &mode
	}
	return writeFile(path, exactMode, func(writer io.Writer) error {
		_, err := writer.Write(data)
		return err
	})
}
