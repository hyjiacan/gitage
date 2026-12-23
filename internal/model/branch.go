package model

import (
	"strings"
)

const maxBranchKeyInput = 1024

// EncodeBranchKey encodes a real branch name into its canonical single path
// segment using RFC 3986 percent-encoding, e.g. "feature/x" -> "feature%2Fx".
func EncodeBranchKey(branch string) string {
	return EncodePathSegment(branch)
}

// DecodeBranchKey reverses EncodeBranchKey by decoding exactly one layer of
// percent-encoding. It does not validate the resulting branch name.
func DecodeBranchKey(key string) (string, bool) {
	return DecodePathSegment(key)
}

// NormalizeBranchKey accepts a percent-encoded branch key and returns
// (canonicalKey, branchName, ok).
func NormalizeBranchKey(key string) (string, string, bool) {
	if key == "" || len(key) > maxBranchKeyInput {
		return "", "", false
	}
	if strings.ContainsAny(key, "/\\") {
		return "", "", false
	}
	branch, ok := DecodePathSegment(key)
	if !ok {
		return "", "", false
	}
	if err := ValidateBranchName(branch); err != nil {
		return "", "", false
	}
	return EncodeBranchKey(branch), branch, true
}

// CanonicalBranchKey returns the canonical encoded key for key, or key itself
// when it cannot be normalized (diagnostic keys only).
func CanonicalBranchKey(key string) string {
	if canonical, _, ok := NormalizeBranchKey(key); ok {
		return canonical
	}
	return key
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
		case '\\', ':', '*', '?', '"', '<', '>', '|', ' ', '\t', '~', '^', '[', '%':
			// '~' and '^' are rejected by git-check-ref-format; '%' is rejected
			// to keep branch names unambiguous when percent-encoded.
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

// ValidateBranchKey validates that a branchKey is a safe single path segment
// and decodes cleanly.
func ValidateBranchKey(key string) error {
	if _, _, ok := NormalizeBranchKey(key); !ok {
		return NewValidation("非法的分支标识", map[string]any{"field": "branch"})
	}
	return nil
}
