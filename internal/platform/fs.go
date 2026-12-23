package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gitage/internal/model"
)

// ValidateRelPath validates a slash-separated path relative to a root.
// When allowEmpty is true, an empty path (the root itself) is accepted.
func ValidateRelPath(p string, allowEmpty bool) error {
	if p == "" {
		if allowEmpty {
			return nil
		}
		return model.NewValidation("路径不能为空", map[string]any{"field": "path"})
	}
	if len(p) > 2048 {
		return model.NewValidation("路径过长", map[string]any{"field": "path"})
	}
	if strings.ContainsRune(p, 0) {
		return model.NewValidation("路径包含非法字符", map[string]any{"field": "path"})
	}
	if strings.Contains(p, "\\") {
		return model.NewValidation("路径不能包含反斜杠", map[string]any{"field": "path"})
	}
	if strings.HasPrefix(p, "/") {
		return model.NewValidation("路径不能是绝对路径", map[string]any{"field": "path"})
	}
	// Drive letter / ADS colon.
	if strings.Contains(p, ":") {
		return model.NewValidation("路径包含非法冒号", map[string]any{"field": "path"})
	}
	segments := strings.Split(p, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return model.NewValidation("路径包含非法片段", map[string]any{"field": "path"})
		}
		if len(seg) > 255 {
			return model.NewValidation("路径片段过长", map[string]any{"field": "path"})
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return model.NewValidation("路径片段不能以点或空格结尾", map[string]any{"field": "path"})
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f {
				return model.NewValidation("路径包含控制字符", map[string]any{"field": "path"})
			}
			switch r {
			case '*', '?', '"', '<', '>', '|':
				return model.NewValidation("路径包含非法字符", map[string]any{"field": "path"})
			}
		}
		if isWindowsReserved(seg) {
			return model.NewValidation("路径片段使用了系统保留名称", map[string]any{"field": "path"})
		}
	}
	return nil
}

func isWindowsReserved(name string) bool {
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch strings.ToUpper(base) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

// IsDeniedInternalPath reports whether a relative path touches internal/forbidden directories.
func IsDeniedInternalPath(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		switch seg {
		case ".git", ".staging", ".old", "#pending#":
			return true
		}
	}
	return false
}

// SafeJoin resolves rel under root and verifies the result stays within root,
// including symlink/reparse point resolution when the target exists.
func SafeJoin(root, rel string) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)
	candidate := filepath.Join(rootAbs, filepath.FromSlash(rel))
	candidate = filepath.Clean(candidate)
	relCheck, err := filepath.Rel(rootAbs, candidate)
	if err != nil {
		return "", err
	}
	if relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", model.NewValidation("路径越界", map[string]any{"field": "path"})
	}
	// Symlink check.
	rootReal := rootAbs
	if r, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootReal = r
	}
	if realCandidate, err := filepath.EvalSymlinks(candidate); err == nil {
		relReal, err := filepath.Rel(rootReal, realCandidate)
		if err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) || filepath.IsAbs(relReal) {
			return "", model.NewValidation("路径越界", map[string]any{"field": "path"})
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		// Other resolution errors are treated as invalid.
		return "", model.NewValidation("路径非法", map[string]any{"field": "path"})
	}
	return candidate, nil
}

// WriteFileAtomic writes data to a temp file in the same directory and renames it into place.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return RenameWithRetry(tmpName, path, 20)
}

// RenameWithRetry renames oldpath to newpath, retrying on transient Windows sharing errors.
func RenameWithRetry(oldpath, newpath string, attempts int) error {
	if attempts <= 0 {
		attempts = 1
	}
	var err error
	for i := 0; i < attempts; i++ {
		err = os.Rename(oldpath, newpath)
		if err == nil {
			return nil
		}
		if i < attempts-1 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	return err
}

// CopyFile copies a regular file preserving mode.
func CopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// AlwaysKeepFiles are artifact files that can never be excluded by ignore rules.
var AlwaysKeepFiles = map[string]bool{
	"gitage.config.json": true,
	"gitage.config.yml":  true,
	"gitage.config.yaml": true,
	"gitage.config.toml": true,
	"gitage.push.json":   true,
}

// CopyTreeWithIgnore copies src tree into dst, excluding .git and ignore patterns.
// Symlinks are skipped. Returns number of copied files.
func CopyTreeWithIgnore(src, dst string, ignore []string) (int, error) {
	matcher, err := NewIgnoreMatcher(ignore)
	if err != nil {
		return 0, fmt.Errorf("解析 ignore 规则失败: %w", err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	copied := 0
	err = filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if matcher.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, filepath.FromSlash(relSlash)), 0o755)
		}
		if AlwaysKeepFiles[relSlash] {
			// Root-level artifact files can never be excluded.
			if err := CopyFile(path, filepath.Join(dst, filepath.FromSlash(relSlash))); err != nil {
				return err
			}
			copied++
			return nil
		}
		if matcher.Match(relSlash, false) {
			return nil
		}
		if err := CopyFile(path, filepath.Join(dst, filepath.FromSlash(relSlash))); err != nil {
			return err
		}
		copied++
		return nil
	})
	return copied, err
}

// DirExists reports whether path is an existing directory.
func DirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// FileExists reports whether path is an existing regular file (or symlink to one).
func FileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
