package handler

import (
	"path/filepath"
	"strings"
	"testing"
)

func seedBranchAt(t *testing.T, app *testApp, dir, owner, repo string) {
	t.Helper()
	hWriteFile(t, filepath.Join(dir, "gitage.config.json"), `{"type":"markdown","path":"docs"}`)
	hWriteFile(t, filepath.Join(dir, "gitage.push.json"), `{"ref":"refs/heads/master","repository":{"name":"`+repo+`","full_name":"`+owner+`/`+repo+`","description":"demo","owner":{"login":"`+owner+`"}},"head_commit":{"message":"init","author":{"name":"Alice"}}}`)
	hWriteFile(t, filepath.Join(dir, "docs", "index.md"), "# Subgroup Home")
	hWriteFile(t, filepath.Join(dir, "docs", "guide.md"), "# Guide")
}

func TestSubgroupAndPercentEncodedRoutesHTTP(t *testing.T) {
	app := newTestApp(t)
	// Canonical layout: owner dir is percent-encoded ("group%2Fsub"), branch key is "feature%2Fx".
	dir := filepath.Join(app.cfg.Paths.ProjectRoot, "group%2Fsub", "docs", "feature%2Fx")
	seedBranchAt(t, app, dir, "group/sub", "docs")

	base := "/api/v1/projects/group%2Fsub/docs/feature%2Fx"
	// Overview.
	r := app.do(reqOpts{path: base})
	if r.Status != 200 {
		t.Fatalf("overview: %d %s", r.Status, r.Body)
	}
	ov := r.JSON(t)
	if ov["owner"] != "group/sub" || ov["repo"] != "docs" || ov["branch"] != "feature/x" || ov["branchKey"] != "feature%2Fx" {
		t.Fatalf("overview fields wrong: %s", r.Body)
	}
	// Tree / catalog / file / file-meta / search.
	for _, p := range []string{base + "/tree", base + "/catalog", base + "/file?path=index.md", base + "/file-meta?paths=index.md", base + "/search?q=guide"} {
		if r := app.do(reqOpts{path: p}); r.Status != 200 {
			t.Fatalf("%s: %d %s", p, r.Status, r.Body)
		}
	}
	if r := app.do(reqOpts{path: base + "/file?path=guide.md"}); r.Status != 200 || !strings.Contains(r.String(), `"path":"guide.md"`) {
		t.Fatalf("read guide.md: %d %s", r.Status, r.Body)
	}
	if r := app.do(reqOpts{path: base + "/search?q=guide"}); r.Status != 200 || !strings.Contains(r.String(), `"path":"guide.md"`) {
		t.Fatalf("search guide: %d %s", r.Status, r.Body)
	}
	if r := app.do(reqOpts{path: base + "/file-meta?paths=index.md"}); r.Status != 200 || !strings.Contains(r.String(), `"items"`) {
		t.Fatalf("file-meta: %d %s", r.Status, r.Body)
	}
	// User projects endpoint with encoded subgroup owner.
	if r := app.do(reqOpts{path: "/api/v1/users/group%2Fsub/projects"}); r.Status != 200 || !strings.Contains(r.String(), `"owner":"group/sub"`) || !strings.Contains(r.String(), `"branchKey":"feature%2Fx"`) {
		t.Fatalf("user projects: %d %s", r.Status, r.Body)
	}
	// Raw file and raw directory redirect (canonical target).
	r = app.do(reqOpts{path: "/raw/group%2Fsub/docs/feature%2Fx/guide.md"})
	if r.Status != 200 || !strings.Contains(r.String(), "# Guide") {
		t.Fatalf("raw file: %d %s", r.Status, r.Body)
	}
	r = app.do(reqOpts{path: "/raw/group%2Fsub/docs/feature%2Fx/"})
	if r.Status != 302 || r.Header.Get("Location") != "/projects/group%2Fsub/docs/feature%2Fx/?view=dir" {
		t.Fatalf("raw dir redirect: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	// Trailing-slash redirect preserves percent-encoding.
	r = app.do(reqOpts{path: "/projects/group%2Fsub/docs/feature%2Fx"})
	if r.Status != 301 || r.Header.Get("Location") != "/projects/group%2Fsub/docs/feature%2Fx/" {
		t.Fatalf("page trailing slash redirect: %d loc=%q", r.Status, r.Header.Get("Location"))
	}
	// Page URL goes through SPA fallback.
	if r := app.do(reqOpts{path: "/projects/group%2Fsub/docs/feature%2Fx/"}); r.Status != 200 || !strings.Contains(r.String(), "PUBLIC-ENTRY") {
		t.Fatalf("public page: %d %s", r.Status, r.Body)
	}

	// The removed legacy '~' branch encoding is no longer accepted.
	if r := app.do(reqOpts{path: "/api/v1/projects/group%2Fsub/docs/feature~x"}); r.Status != 404 {
		t.Fatalf("legacy tilde API should be rejected: %d %s", r.Status, r.Body)
	}
	if r := app.do(reqOpts{path: "/raw/group%2Fsub/docs/feature~x/guide.md"}); r.Status != 404 {
		t.Fatalf("legacy tilde raw should be rejected: %d %s", r.Status, r.Body)
	}

	// Invalid / traversal inputs are rejected.
	for _, p := range []string{
		"/api/v1/projects/group%2F..%2Fx/docs/master",
		"/raw/group%2Fsub/docs/feature%2Fx/%2e%2e/%2e%2e/secret",
	} {
		if r := app.do(reqOpts{path: p}); r.Status != 404 {
			t.Fatalf("invalid path %s: status=%d body=%s", p, r.Status, r.Body)
		}
	}
}
