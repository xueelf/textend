// Package atomicfile 通过同目录临时文件替换目标文件。
package atomicfile

import (
	"crypto/rand"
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

// WriteBytes 保留已有文件的权限，新文件遵循系统的创建权限。
func WriteBytes(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return WriteNewFileBytes(path, data)
	}
	mode := info.Mode().Perm()
	return writeBytes(path, &mode, data)
}

// WriteNewFileBytes 按系统的新文件权限写入字节，原子替换目标。
func WriteNewFileBytes(path string, data []byte) error {
	return writeBytes(path, nil, data)
}

// writeBytes 用选定的权限执行原子写入。
func writeBytes(path string, exactMode *os.FileMode, data []byte) error {
	return writeFile(path, exactMode, func(writer io.Writer) error {
		_, err := writer.Write(data)
		return err
	})
}
