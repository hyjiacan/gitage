package model

import "testing"

func TestBranchKeyRoundTrip(t *testing.T) {
	cases := map[string]string{
		"master":      "master",
		"feature/x":   "feature~x",
		"a/b/c":       "a~b~c",
		"feat~x/y":    "feat~~x~y",
		"release/1.0": "release~1.0",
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
	if _, ok := DecodeBranchKey("bad~"); ok {
		t.Error("trailing tilde should fail to decode")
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
	for _, k := range []string{"", "a/b", "a\\b", "a..b", "a:b", "bad~"} {
		if err := ValidateBranchKey(k); err == nil {
			t.Errorf("ValidateBranchKey(%q) expected error", k)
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
