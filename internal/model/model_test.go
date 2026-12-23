package model

import "testing"

func TestBranchKeyRoundTrip(t *testing.T) {
	cases := map[string]string{
		"master":      "master",
		"feature/x":   "feature%2Fx",
		"a/b/c":       "a%2Fb%2Fc",
		"release/1.0": "release%2F1.0",
		"中文/x":        "%E4%B8%AD%E6%96%87%2Fx",
	}
	for branch, wantKey := range cases {
		key := EncodeBranchKey(branch)
		if key != wantKey {
			t.Errorf("EncodeBranchKey(%q) = %q, want %q", branch, key, wantKey)
		}
		got, ok := DecodeBranchKey(key)
		if !ok || got != branch {
			t.Errorf("DecodeBranchKey(%q) = %q, %v; want %q", key, got, ok, branch)
		}
	}
	// Decoding is single-pass: %252F becomes literal %2F, never '/'.
	if got, ok := DecodeBranchKey("feature%252Fx"); !ok || got != "feature%2Fx" {
		t.Errorf("double-encoded decode = %q, %v", got, ok)
	}
	for _, bad := range []string{"bad%", "bad%2", "bad%ZZ", "%00", "a%2", string([]byte{0xff})} {
		if _, ok := DecodePathSegment(bad); ok {
			t.Errorf("DecodePathSegment(%q) should fail", bad)
		}
	}
	for _, bad := range []string{"bad~", "feature~x", "a/b", "a\\b", "%2E%2E", "a%2F..%2Fb"} {
		if _, _, ok := NormalizeBranchKey(bad); ok {
			t.Errorf("NormalizeBranchKey(%q) should fail", bad)
		}
	}
}

func TestValidateBranchName(t *testing.T) {
	valid := []string{"master", "main", "feature/x", "release-1.0", "a_b.c", "user/fix/bug"}
	for _, b := range valid {
		if err := ValidateBranchName(b); err != nil {
			t.Errorf("ValidateBranchName(%q) unexpected error: %v", b, err)
		}
		if err := ValidateBranchKey(EncodeBranchKey(b)); err != nil {
			t.Errorf("ValidateBranchKey(encode(%q)) unexpected error: %v", b, err)
		}
	}
	invalid := []string{
		"", "/master", "master/", "a//b", "a/../b", "../master", "foo.lock", "a\\b",
		"a:b", "a*b", "a?b", "a\"b", "a<b", "a>b", "a|b", "with space", "trail.", "trail ",
		"dir/CON", "NUL", "a\tb",
		"feat~x/y", "~", "~/x", "x/~", "a^b", "a[b",
	}
	for _, b := range invalid {
		if err := ValidateBranchName(b); err == nil {
			t.Errorf("ValidateBranchName(%q) expected error", b)
		}
	}
	for _, k := range []string{"", "a/b", "a\\b", "a..b", "a:b", "bad~", "bad%zz", "%2e%2e"} {
		if err := ValidateBranchKey(k); err == nil {
			t.Errorf("ValidateBranchKey(%q) expected error", k)
		}
	}
	for _, k := range []string{"feature%2Fx", "release%2F1.0", "%E4%B8%AD%E6%96%87%2Fx"} {
		if err := ValidateBranchKey(k); err != nil {
			t.Errorf("ValidateBranchKey(%q) unexpected error: %v", k, err)
		}
	}
}

func TestIsValidOwnerOrRepo(t *testing.T) {
	for _, s := range []string{"teamcity", "a.b", "a_b", "a-b", "A1"} {
		if !IsValidOwnerOrRepo(s) {
			t.Errorf("IsValidOwnerOrRepo(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", ".hidden", "-dash", "_under", "a/b", "a b", "a\\b", "a:b", "中文", "a?b"} {
		if IsValidOwnerOrRepo(s) {
			t.Errorf("IsValidOwnerOrRepo(%q) = true, want false", s)
		}
	}
	for _, s := range []string{"group", "group/sub", "group/sub/deep", "a.b/c_d/e-f"} {
		if !IsValidOwnerPath(s) {
			t.Errorf("IsValidOwnerPath(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "group/", "/sub", "group//sub", "group/..", "group/bad name", "group/%2E%2E", "group/sub\\x"} {
		if IsValidOwnerPath(s) {
			t.Errorf("IsValidOwnerPath(%q) = true, want false", s)
		}
	}
}

func TestErrorHelpers(t *testing.T) {
	if e := AsAPIError(ErrNotFound("x")); e.HTTPStatus != 404 || e.Code != CodeNotFound {
		t.Fatalf("unexpected error mapping: %+v", e)
	}
	if e := AsAPIError(ValidationField("name", "bad")); e.HTTPStatus != 400 || e.Details["field"] != "name" {
		t.Fatalf("unexpected validation error: %+v", e)
	}
}

func TestParseTime(t *testing.T) {
	if got := ParseTime("2026-12-17T08:00:00Z"); got.IsZero() {
		t.Fatal("expected valid time")
	}
	if got := ParseTime("not-a-time"); !got.IsZero() {
		t.Fatalf("expected zero time, got %v", got)
	}
	if l := TimeToString(ParseTime("2026-12-17T08:00:00+08:00")); l != "2026-12-17T00:00:00Z" {
		t.Fatalf("unexpected normalized time: %s", l)
	}
}
