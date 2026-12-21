package model

import (
	"strings"
)

// EncodeBranchKey encodes a real branch name into a single path segment.
// '~' becomes '~~' and '/' becomes '~', e.g. "feature/x" -> "feature~x".
func EncodeBranchKey(branch string) string {
	var b strings.Builder
	for _, r := range branch {
		switch r {
		case '~':
			b.WriteString("~~")
		case '/':
			b.WriteString("~")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DecodeBranchKey reverses EncodeBranchKey.
func DecodeBranchKey(key string) (string, bool) {
	var b strings.Builder
	runes := []rune(key)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '~' {
			if i+1 >= len(runes) {
				return "", false
			}
			if runes[i+1] == '~' {
				b.WriteRune('~')
				i++
			} else {
				b.WriteRune('/')
			}
		} else {
			b.WriteRune(runes[i])
		}
	}
	return b.String(), true
}

// ValidateBranchName validates a real branch name (may contain '/').
// Rejects names unsafe as file paths or URL segments.
func ValidateBranchName(name string) error {
	if name == "" || len(name) > 200 {
		return NewValidation("分支名不能为空且不超过 200 字符", map[string]any{"field": "branch"})
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, "//") {
		return NewValidation("分支名不能以 / 开头/结尾或包含 //", map[string]any{"field": "branch"})
	}
	if strings.Contains(name, "..") {
		return NewValidation("分支名不能包含 ..", map[string]any{"field": "branch"})
	}
	if strings.HasSuffix(name, ".lock") {
		return NewValidation("分支名不能以 .lock 结尾", map[string]any{"field": "branch"})
	}
	parts := strings.Split(name, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return NewValidation("分支名包含非法路径段", map[string]any{"field": "branch"})
		}
		if strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") {
			return NewValidation("分支路径段不能以点或空格结尾", map[string]any{"field": "branch"})
		}
		if isWindowsReservedName(p) {
			return NewValidation("分支路径段使用了系统保留名称", map[string]any{"field": "branch"})
		}
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return NewValidation("分支名包含控制字符", map[string]any{"field": "branch"})
		}
		switch r {
		case '\\', ':', '*', '?', '"', '<', '>', '|', ' ', '\t', '~', '^', '[':
			// '~' is rejected because git itself forbids it in ref names and the
			// branchKey encoding (~ for '/', ~~ for '~') would be ambiguous when
			// both characters are adjacent.
			return NewValidation("分支名包含非法字符", map[string]any{"field": "branch"})
		}
	}
	return nil
}

func isWindowsReservedName(name string) bool {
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

// ValidateBranchKey validates that a branchKey is a safe single path segment and decodes cleanly.
func ValidateBranchKey(key string) error {
	if key == "" || len(key) > 250 {
		return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
	}
	if strings.Contains(key, "/") || strings.Contains(key, "\\") || strings.Contains(key, "..") {
		return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
		}
		switch r {
		case ':', '*', '?', '"', '<', '>', '|':
			return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
		}
	}
	if strings.HasSuffix(key, ".") || strings.HasSuffix(key, " ") || isWindowsReservedName(key) {
		return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
	}
	branch, ok := DecodeBranchKey(key)
	if !ok {
		return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
	}
	if err := ValidateBranchName(branch); err != nil {
		return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
	}
	return nil
}
