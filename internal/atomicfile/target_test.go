package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestSameTargetAliasesAndHardLinks 按当前文件系统的实际行为区分别名和独立目录项。
func TestSameTargetAliasesAndHardLinks(t *testing.T) {
	for _, name := range []string{"café.txt", "Cafe\u0301.txt", "other.txt"} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			original := filepath.Join(directory, "Café.txt")
			candidate := filepath.Join(directory, name)
			if err := os.WriteFile(original, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			// 若可创建硬链接，两条路径就能被独立替换，即便指向相同的文件。
			err := os.Link(original, candidate)
			isAlias := errors.Is(err, os.ErrExist)
			if err != nil && !isAlias {
				t.Fatal(err)
			}
			if got := SameTarget(original, candidate); got != isAlias {
				t.Errorf("SameTarget(%q, %q) = %t, want %t", original, candidate, got, isAlias)
			}
		})
	}
}
