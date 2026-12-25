package model

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestValidateHookName(t *testing.T) {
	okCases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"  custom-hook  ", "custom-hook"},
		{"钩子-01", "钩子-01"},
		{strings.Repeat("a", HookNameMaxRunes), strings.Repeat("a", HookNameMaxRunes)},
		{strings.Repeat("钩", HookNameMaxRunes), strings.Repeat("钩", HookNameMaxRunes)},
	}
	for _, tc := range okCases {
		got, err := ValidateHookName(tc.raw)
		if err != nil {
			t.Fatalf("ValidateHookName(%q) unexpected error: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("ValidateHookName(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	badCases := []string{
		"line\nbreak",
		"tab\tname",
		"carriage\rreturn",
		"nul\x00name",
		"del\x7fname",
		"c1\u0085name",
		strings.Repeat("a", HookNameMaxRunes+1),
		strings.Repeat("钩", HookNameMaxRunes+1),
	}
	for _, raw := range badCases {
		if _, err := ValidateHookName(raw); err == nil {
			t.Fatalf("ValidateHookName(%q) should fail", raw)
		} else {
			ae := AsAPIError(err)
			if ae.HTTPStatus != 400 || ae.Code != CodeValidation {
				t.Fatalf("ValidateHookName(%q) error = %+v, want 400 validation", raw, ae)
			}
		}
	}
}

func TestDefaultHookNameFormula(t *testing.T) {
	if got, want := DefaultHookName("group/sub", "docs", "feature/x"), "gitage-group/sub/docs-feature/x"; got != want {
		t.Fatalf("DefaultHookName = %q, want %q", got, want)
	}
	// Disallowed runes are replaced with '-', preserving ASCII / . - _.
	got := DefaultHookName("o", "r", "feature/测试#1")
	if want := "gitage-o/r-feature/---1"; got != want {
		t.Fatalf("DefaultHookName(normalized) = %q, want %q", got, want)
	}
	for _, r := range got {
		if r > 0x7f {
			t.Fatalf("default hook name should be pure ASCII, got %q", got)
		}
	}
	if got != DefaultHookName("o", "r", "feature/测试#1") {
		t.Fatal("default hook name must be deterministic")
	}
}

func TestDefaultHookNameTruncationWithHash(t *testing.T) {
	owner, repo := "o", "r"
	branch := strings.Repeat("a", 150)
	full := "gitage-o/r-" + branch
	sum := sha256.Sum256([]byte(full))
	suffix := hex.EncodeToString(sum[:])[:HookNameHashSuffixLen]
	want := string([]rune(full)[:HookNameMaxRunes-1-HookNameHashSuffixLen]) + "-" + suffix

	got := DefaultHookName(owner, repo, branch)
	if got != want {
		t.Fatalf("DefaultHookName(long) = %q, want %q", got, want)
	}
	if n := len([]rune(got)); n != HookNameMaxRunes {
		t.Fatalf("truncated length = %d, want %d", n, HookNameMaxRunes)
	}
	if !strings.HasSuffix(got, "-"+suffix) {
		t.Fatalf("truncated name %q missing hash suffix %q", got, suffix)
	}
	if got != DefaultHookName(owner, repo, branch) {
		t.Fatal("truncation must be stable/reproducible")
	}
	if again := TruncateHookName(full); again != got {
		t.Fatalf("TruncateHookName(%q) = %q, want %q", full, again, got)
	}
	// Names exactly at the limit are untouched.
	exact := strings.Repeat("b", HookNameMaxRunes)
	if TruncateHookName(exact) != exact {
		t.Fatalf("name at limit should not be truncated")
	}
}

func TestEffectiveHookName(t *testing.T) {
	if got := EffectiveHookName("  custom  ", "o", "r", "main"); got != "custom" {
		t.Fatalf("EffectiveHookName custom = %q", got)
	}
	if got := EffectiveHookName("", "o", "r", "main"); got != "gitage-o/r-main" {
		t.Fatalf("EffectiveHookName auto = %q", got)
	}
	if got := EffectiveHookName("   ", "o", "r", "main"); got != "gitage-o/r-main" {
		t.Fatalf("EffectiveHookName blank = %q", got)
	}
}
