package atomicfile

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewFileWritesUseSystemPermissions(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("checks Unix file creation permissions")
	}
	const childVariable = "TEXTEND_TEST_NEW_FILE_PERMISSIONS"
	if os.Getenv(childVariable) != "1" {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		pattern := "^" + t.Name() + "$"
		for _, mask := range []string{"077", "002"} {
			t.Run(mask, func(t *testing.T) {
				command := exec.Command("sh", "-c", `umask "$1" && exec "$2" -test.run "$3"`, "permissions-test", mask, executable, pattern)
				command.Env = append(os.Environ(), childVariable+"=1")
				if output, err := command.CombinedOutput(); err != nil {
					t.Fatalf("file creation under umask %s: %v\n%s", mask, err, output)
				}
			})
		}
		return
	}

	directory := t.TempDir()
	reference := filepath.Join(directory, "reference.txt")
	if err := os.WriteFile(reference, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	referenceInfo, err := os.Stat(reference)
	if err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(directory, "new.txt")
	if err := WriteBytes(newPath, []byte("new")); err != nil {
		t.Fatal(err)
	}
	replacementPath := filepath.Join(directory, "replacement.txt")
	if err := os.WriteFile(replacementPath, []byte("old"), 0o200); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewFileBytes(replacementPath, []byte("replacement")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{newPath, replacementPath} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != referenceInfo.Mode().Perm() {
			t.Errorf("%s permissions = %04o, want %04o from ordinary file creation", filepath.Base(path), info.Mode().Perm(), referenceInfo.Mode().Perm())
		}
	}
}

func TestWritePreservesTargetUntilCommit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	writeErr := errors.New("interrupted write")
	err := Write(path, 0o644, func(writer io.Writer) error {
		if _, err := io.WriteString(writer, "partial"); err != nil {
			return err
		}
		return writeErr
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("Write error = %v, want %v", err, writeErr)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
		t.Fatalf("target after failed Write = %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("directory after failed Write = %v, %v", entries, err)
	}

	if err := WriteBytes(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
		t.Fatalf("target after WriteBytes = %q, %v", data, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("target permissions = %o, want 600", info.Mode().Perm())
	}
}
