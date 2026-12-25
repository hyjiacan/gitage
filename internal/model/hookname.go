package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hook name limits. Platform hook names are stored and sent as UTF-8 strings;
// the maximum is measured in runes so multibyte custom names are counted
// consistently across platforms and the UI.
const (
	// HookNameMaxRunes is the maximum effective hook name length in runes.
	HookNameMaxRunes = 100
	// HookNameHashSuffixLen is the number of hex characters of the SHA-256
	// digest appended when an auto-generated hook name exceeds HookNameMaxRunes.
	HookNameHashSuffixLen = 8
)

// ValidateHookName normalizes and validates a user-supplied hook name.
//
// Semantics shared with the binding API:
//   - control characters (such as \r, \n and \t) are rejected anywhere in the
//     input, even when they appear at the edges;
//   - the value is trimmed; an empty result means "not specified" (auto default
//     on create, clear back to auto default on update);
//   - a non-empty value must be at most HookNameMaxRunes runes long.
//
// The returned trimmed name is safe to persist.
func ValidateHookName(raw string) (string, error) {
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", ValidationField("hookName", "Hook 名称不能包含控制字符（如换行、制表符）")
		}
	}
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", nil
	}
	if n := utf8.RuneCountInString(name); n > HookNameMaxRunes {
		return "", ValidationField("hookName", fmt.Sprintf("Hook 名称不能超过 %d 个字符（当前 %d 个）", HookNameMaxRunes, n))
	}
	return name, nil
}

// normalizeHookNameChars keeps ASCII letters, digits and the characters
// '/', '.', '-', '_', replacing every other rune with '-'. The result is pure
// ASCII and deterministic for the same input.
func normalizeHookNameChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '/', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// DefaultHookName builds the deterministic auto hook name for a binding:
//
//	gitage-<owner>/<repo>-<branch>
//
// Only ASCII letters, digits and '/', '.', '-', '_' are kept; any other rune in
// owner/repo/branch is replaced with '-'. Names longer than HookNameMaxRunes
// (in runes) are truncated to the first (HookNameMaxRunes - 1 - 8) runes plus
// "-" and the first 8 lowercase hex characters of SHA-256 over the full
// untruncated name, keeping the result exactly HookNameMaxRunes runes long and
// stable across calls/machines.
func DefaultHookName(owner, repo, branch string) string {
	raw := "gitage-" + normalizeHookNameChars(strings.TrimSpace(owner)+"/"+strings.TrimSpace(repo)+"-"+strings.TrimSpace(branch))
	return TruncateHookName(raw)
}

// TruncateHookName bounds name to HookNameMaxRunes runes. When truncation is
// needed it returns prefix + "-" + sha256(name)[:8], where prefix is
// HookNameMaxRunes - 1 - HookNameHashSuffixLen runes long. The digest is
// computed over the complete input name so the suffix is stable and
// reproducible.
func TruncateHookName(name string) string {
	runes := []rune(name)
	if len(runes) <= HookNameMaxRunes {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	suffix := hex.EncodeToString(sum[:])[:HookNameHashSuffixLen]
	prefixLen := HookNameMaxRunes - 1 - HookNameHashSuffixLen
	if prefixLen < 0 {
		prefixLen = 0
	}
	return string(runes[:prefixLen]) + "-" + suffix
}

// EffectiveHookName returns the read-only effective hook name for a binding:
// the trimmed custom name when set, otherwise the auto default name.
func EffectiveHookName(custom, owner, repo, branch string) string {
	if name := strings.TrimSpace(custom); name != "" {
		return name
	}
	return DefaultHookName(owner, repo, branch)
}
