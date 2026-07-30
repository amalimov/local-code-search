// Package files provides safe repository traversal and Git root resolution.
//
// # Limitations
//
// Full .gitignore support is not implemented in v1. Only .git and vendor
// directories are excluded automatically.
package files

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const generatedCheckBytes = 2048

// DiscoverConfig controls file discovery behaviour.
type DiscoverConfig struct {
	// MaxFileSize is the upper byte limit for included files.
	// Zero or negative falls back to 2 MiB.
	MaxFileSize int64
	// SkipDirs is a set of directory names (not paths) to skip during traversal.
	// ".git" and "vendor" are always skipped regardless of this list.
	SkipDirs map[string]struct{}
}

func (c DiscoverConfig) maxSize() int64 {
	if c.MaxFileSize > 0 {
		return c.MaxFileSize
	}
	return 2 * 1024 * 1024
}

// Discover returns lexically sorted absolute paths of Go source files under
// root, applying all exclusion rules. Symlinks are never followed. The
// context is checked on every file entry.
func Discover(ctx context.Context, root string, cfg DiscoverConfig) ([]string, error) {
	maxSize := cfg.maxSize()
	var paths []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Never follow symlinks.
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" {
				return filepath.SkipDir
			}
			if _, skip := cfg.SkipDirs[name]; skip {
				return filepath.SkipDir
			}
			return nil
		}

		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxSize {
			return nil
		}

		gen, err := IsGenerated(path)
		if err != nil {
			return err
		}
		if gen {
			return nil
		}

		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(paths)
	return paths, nil
}

// IsGenerated reports whether the file at path contains the standard
// "Code generated ... DO NOT EDIT." marker in its first 2 KiB.
func IsGenerated(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, generatedCheckBytes))
	if err != nil {
		return false, err
	}
	content := string(buf)
	return strings.Contains(content, "Code generated") &&
		strings.Contains(content, "DO NOT EDIT"), nil
}
