package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type recordedReq struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   string
}

func TestHostClientGitea(t *testing.T) {
	var mu sync.Mutex
	var reqs []recordedReq
	var hookID = "1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, recordedReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), string(body)})
		mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/user":
			if r.Header.Get("Authorization") != "token pat123" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "alice"})
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "config": map[string]any{"url": "http://old/hook/"}}})
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			hookID = "2"
			_ = json.NewEncoder(w).Encode(map[string]any{"id": hookID})
		case r.Method == "PATCH" && r.URL.Path == "/api/v1/repos/o/r/hooks/1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1})
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/v1/repos/o/r/hooks/"):
			w.WriteHeader(204)
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/contents/gitage.config.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(`{"type":"markdown"}`))})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client := NewHostClient("gitea", srv.URL, "token", "", "pat123")
	ctx := context.Background()
	u, err := client.TestConnection(ctx)
	if err != nil || u != "alice" {
		t.Fatalf("test connection: %q %v", u, err)
	}
	hooks, err := client.ListHooks(ctx, "o", "r")
	if err != nil || len(hooks) != 1 || hooks[0].URL != "http://old/hook/" || hooks[0].ID != "1" {
		t.Fatalf("list hooks: %+v %v", hooks, err)
	}
	id, err := client.CreateHook(ctx, "o", "r", "http://new/hook/", "sec", []string{"push", "create"})
	if err != nil || id != "2" {
		t.Fatalf("create hook: %q %v", id, err)
	}
	if err := client.UpdateHook(ctx, "o", "r", "1", "http://new/hook/", "sec2", nil); err != nil {
		t.Fatalf("update hook: %v", err)
	}
	if err := client.DeleteHook(ctx, "o", "r", "2"); err != nil {
		t.Fatalf("delete hook: %v", err)
	}
	// Deleting missing (404) should be treated as success.
	if err := client.DeleteHook(ctx, "o", "r", "999"); err != nil {
		t.Fatalf("delete missing hook should succeed: %v", err)
	}
	data, err := client.GetFile(ctx, "o", "r", "master", "gitage.config.json")
	if err != nil || !strings.Contains(string(data), "markdown") {
		t.Fatalf("get file: %q %v", data, err)
	}
	// Verify hook body.
	foundCreate := false
	for _, r := range reqs {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/hooks") {
			foundCreate = true
			var body map[string]any
			_ = json.Unmarshal([]byte(r.Body), &body)
			cfg := body["config"].(map[string]any)
			if cfg["secret"] != "sec" || cfg["url"] != "http://new/hook/" || body["type"] != "gitea" {
				t.Fatalf("unexpected gitea hook body: %s", r.Body)
			}
		}
	}
	if !foundCreate {
		t.Fatal("create hook request not recorded")
	}
}

func TestHostClientGitLab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.EscapedPath() == "/api/v4/user":
			if r.Header.Get("PRIVATE-TOKEN") != "glpat" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"username": "bob"})
		case r.Method == "GET" && r.URL.EscapedPath() == "/api/v4/projects/o%2Fr/hooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 7, "url": "http://old/hook/"}})
		case r.Method == "POST" && r.URL.EscapedPath() == "/api/v4/projects/o%2Fr/hooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["token"] != "sec" || body["push_events"] != true || body["tag_push_events"] != true {
				t.Errorf("unexpected gitlab hook body: %v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 8})
		case r.Method == "PUT" && r.URL.EscapedPath() == "/api/v4/projects/o%2Fr/hooks/8":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 8})
		case r.Method == "GET" && strings.HasPrefix(r.URL.EscapedPath(), "/api/v4/projects/o%2Fr/repository/files/"):
			_, _ = w.Write([]byte(`{"type":"markdown"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client := NewHostClient("gitlab", srv.URL, "token", "", "glpat")
	ctx := context.Background()
	u, err := client.TestConnection(ctx)
	if err != nil || u != "bob" {
		t.Fatalf("gitlab connection: %q %v", u, err)
	}
	hooks, err := client.ListHooks(ctx, "o", "r")
	if err != nil || len(hooks) != 1 || hooks[0].ID != "7" {
		t.Fatalf("gitlab list hooks: %+v %v", hooks, err)
	}
	id, err := client.CreateHook(ctx, "o", "r", "http://h/hook/", "sec", nil)
	if err != nil || id != "8" {
		t.Fatalf("gitlab create hook: %q %v", id, err)
	}
	if err := client.UpdateHook(ctx, "o", "r", "8", "http://h/hook/", "sec", nil); err != nil {
		t.Fatalf("gitlab update hook: %v", err)
	}
	data, err := client.GetFile(ctx, "o", "r", "main", "gitage.config.json")
	if err != nil || !strings.Contains(string(data), "markdown") {
		t.Fatalf("gitlab get file: %q %v", data, err)
	}
}

func TestHostClientGitHubAndGogs(t *testing.T) {
	// GitHub
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			if r.Header.Get("Authorization") != "Bearer ghtok" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "carol"})
		case r.Method == "POST" && r.URL.Path == "/repos/o/r/hooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "web" || body["config"].(map[string]any)["secret"] != "sec" {
				t.Errorf("unexpected github hook body: %v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 11})
		case r.Method == "PATCH" && r.URL.Path == "/repos/o/r/hooks/11":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 11})
		default:
			w.WriteHeader(404)
		}
	}))
	defer gh.Close()
	ghc := NewHostClient("github", gh.URL, "token", "", "ghtok")
	u, err := ghc.TestConnection(context.Background())
	if err != nil || u != "carol" {
		t.Fatalf("github connection: %q %v", u, err)
	}
	id, err := ghc.CreateHook(context.Background(), "o", "r", "http://h/hook/", "sec", nil)
	if err != nil || id != "11" {
		t.Fatalf("github create hook: %q %v", id, err)
	}
	if err := ghc.UpdateHook(context.Background(), "o", "r", "11", "http://h/hook/", "sec", nil); err != nil {
		t.Fatalf("github update hook: %v", err)
	}

	// Gogs with raw file endpoint.
	gogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"username": "dave"})
		case r.URL.Path == "/api/v1/repos/o/r/raw/gitage.config.json":
			_, _ = w.Write([]byte(`{"type":"markdown"}`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 3})
		default:
			w.WriteHeader(404)
		}
	}))
	defer gogs.Close()
	gc := NewHostClient("gogs", gogs.URL, "basic", "dave", "pw")
	u, err = gc.TestConnection(context.Background())
	if err != nil || u != "dave" {
		t.Fatalf("gogs connection: %q %v", u, err)
	}
	data, err := gc.GetFile(context.Background(), "o", "r", "master", "gitage.config.json")
	if err != nil || !strings.Contains(string(data), "markdown") {
		t.Fatalf("gogs get file: %q %v", data, err)
	}
	id, err = gc.CreateHook(context.Background(), "o", "r", "http://h/hook/?secret=abc", "sec", nil)
	if err != nil || id != "3" {
		t.Fatalf("gogs create hook: %q %v", id, err)
	}
}

func TestHostClientRestrictedRedirects(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		_ = json.NewEncoder(w).Encode(map[string]any{"login": "redirected"})
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
	}))
	defer redirector.Close()

	restricted := NewHostClient("gitea", redirector.URL, "token", "", "pat123")
	restricted.RestrictRedirects = true
	if _, err := restricted.TestConnection(context.Background()); err == nil {
		t.Fatal("restricted client should reject cross-origin redirect")
	}
	if targetHits != 0 {
		t.Fatalf("restricted client reached redirect target %d times", targetHits)
	}

	// Admin/unrestricted credentials keep following legitimate platform redirects.
	unrestricted := NewHostClient("gitea", redirector.URL, "token", "", "pat123")
	if u, err := unrestricted.TestConnection(context.Background()); err != nil || u != "redirected" {
		t.Fatalf("unrestricted redirect failed: %q %v", u, err)
	}
	if targetHits != 1 {
		t.Fatalf("unrestricted client target hits = %d, want 1", targetHits)
	}
}

func TestHostClientRestrictedSameOriginRedirectAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/user":
			http.Redirect(w, r, "/api/v1/user/", http.StatusMovedPermanently)
		case "/api/v1/user/":
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "same-origin"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	restricted := NewHostClient("gitea", srv.URL, "token", "", "pat123")
	restricted.RestrictRedirects = true
	u, err := restricted.TestConnection(context.Background())
	if err != nil || u != "same-origin" {
		t.Fatalf("same-origin redirect should be allowed: %q %v", u, err)
	}
}

func TestHostClientRestrictedRedirectPolicy(t *testing.T) {
	c := NewHostClient("gitea", "https://git.example.com", "token", "", "pat123")
	c.RestrictRedirects = true
	mk := func(raw string) *http.Request {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("new request %q: %v", raw, err)
		}
		return req
	}
	orig := mk("https://git.example.com/api/v1/user")
	allowed := []string{
		"https://git.example.com/api/v1/user/",
		"https://GIT.EXAMPLE.COM/api/v1/user",
		"https://git.example.com:443/api/v1/user",
	}
	for _, raw := range allowed {
		if err := c.checkRedirect(mk(raw), []*http.Request{orig}); err != nil {
			t.Errorf("same-origin redirect to %s blocked: %v", raw, err)
		}
	}
	blocked := []string{
		"http://git.example.com/api/v1/user",
		"https://git.example.com:8443/api/v1/user",
		"https://evil.example.com/api/v1/user",
		"http://127.0.0.1/api/v1/user",
		"http://10.0.0.5/api/v1/user",
		"http://169.254.169.254/latest/meta-data",
		"http://[::1]/api/v1/user",
		"http://[fc00::1]/api/v1/user",
		"http://[fe80::1]/api/v1/user",
		"http://localhost/api/v1/user",
	}
	for _, raw := range blocked {
		if err := c.checkRedirect(mk(raw), []*http.Request{orig}); err == nil {
			t.Errorf("restricted redirect to %s should be blocked", raw)
		}
	}
}

func TestHostClientErrorDoesNotLeakSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte("bad token supersecret"))
	}))
	defer srv.Close()
	c := NewHostClient("gitea", srv.URL, "token", "", "supersecret")
	_, err := c.TestConnection(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("secret leaked in error: %v", err)
	}
	if StatusCode(err) != 401 {
		t.Fatalf("expected status 401, got %d", StatusCode(err))
	}
}

func hostListRepoItem(platformName string, idx int) map[string]any {
	owner := fmt.Sprintf("o%d", idx)
	repo := fmt.Sprintf("r%d", idx)
	if platformName == "gitlab" {
		vis := "private"
		if idx%2 == 1 {
			vis = "public"
		}
		return map[string]any{
			"id":                  idx,
			"name":                repo,
			"path":                repo,
			"path_with_namespace": owner + "/" + repo,
			"default_branch":      "main",
			"description":         fmt.Sprintf("desc %d", idx),
			"visibility":          vis,
			"web_url":             fmt.Sprintf("https://gitlab.local/%s/%s/", owner, repo),
			"namespace":           map[string]any{"full_path": owner, "path": owner, "name": owner},
		}
	}
	return map[string]any{
		"id":             idx,
		"name":           repo,
		"full_name":      owner + "/" + repo,
		"default_branch": "master",
		"description":    fmt.Sprintf("desc %d", idx),
		"private":        idx%2 == 0,
		"html_url":       fmt.Sprintf("https://git.local/%s/%s/", owner, repo),
		"owner":          map[string]any{"login": owner, "username": owner},
	}
}

func hostListInvalidRepoItem(platformName string) map[string]any {
	if platformName == "gitlab" {
		return map[string]any{
			"name": "repo", "path": "repo", "path_with_namespace": "bad owner/repo",
			"web_url": "https://gitlab.local/bad%20owner/repo",
		}
	}
	return map[string]any{
		"name": "repo", "full_name": "bad owner/repo",
		"owner": map[string]any{"login": "bad owner"},
	}
}

func hostListNestedGitLabRepoItem() map[string]any {
	return map[string]any{
		"id": 999, "name": "docs", "path": "docs", "path_with_namespace": "group/sub/docs",
		"default_branch": "main", "description": "nested subgroup repo",
		"visibility": "private", "web_url": "https://gitlab.local/group/sub/docs",
		"namespace": map[string]any{"full_path": "group/sub", "path": "sub", "name": "sub"},
	}
}

func hostListBranchItem(platformName string, idx int) map[string]any {
	name := fmt.Sprintf("b%03d", idx)
	if idx == 0 {
		if platformName == "gitlab" {
			name = "main"
		} else {
			name = "dev"
		}
	}
	item := map[string]any{"name": name, "commit": map[string]any{"id": "sha"}}
	if platformName == "gitlab" && idx == 0 {
		item["default"] = true
	}
	return item
}

type hostListSpec struct {
	platform      string
	authType      string
	pageSize      int
	reposPath     string
	reposQuery    string
	branchesPath  string
	branchesQuery string
	metaPath      string
	expAuthHeader string
	expAuthValue  string
}

func hostListSpecs() []hostListSpec {
	return []hostListSpec{
		{
			platform: "gitea", authType: "token", pageSize: 50,
			reposPath: "/api/v1/user/repos", reposQuery: "limit=50&page=1",
			branchesPath: "/api/v1/repos/o/r/branches", branchesQuery: "limit=50&page=1",
			metaPath:      "/api/v1/repos/o/r",
			expAuthHeader: "Authorization", expAuthValue: "token pat123",
		},
		{
			platform: "gogs", authType: "token", pageSize: 50,
			reposPath: "/api/v1/user/repos", reposQuery: "limit=50&page=1",
			branchesPath: "/api/v1/repos/o/r/branches", branchesQuery: "limit=50&page=1",
			metaPath:      "/api/v1/repos/o/r",
			expAuthHeader: "Authorization", expAuthValue: "token pat123",
		},
		{
			platform: "gitlab", authType: "token", pageSize: 100,
			reposPath: "/api/v4/projects", reposQuery: "membership=true&simple=true&per_page=100&page=1",
			branchesPath: "/api/v4/projects/o%2Fr/repository/branches", branchesQuery: "per_page=100&page=1",
			metaPath:      "/api/v4/projects/o%2Fr",
			expAuthHeader: "PRIVATE-TOKEN", expAuthValue: "pat123",
		},
		{
			platform: "github", authType: "token", pageSize: 100,
			reposPath: "/user/repos", reposQuery: "per_page=100&page=1&affiliation=owner,collaborator,organization_member&sort=updated",
			branchesPath: "/repos/o/r/branches", branchesQuery: "per_page=100&page=1",
			metaPath:      "/repos/o/r",
			expAuthHeader: "Authorization", expAuthValue: "Bearer pat123",
		},
	}
}

func TestHostClientListReposPlatforms(t *testing.T) {
	for _, spec := range hostListSpecs() {
		spec := spec
		t.Run(spec.platform, func(t *testing.T) {
			var mu sync.Mutex
			var paths, queries []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(spec.expAuthHeader) != spec.expAuthValue {
					w.WriteHeader(401)
					return
				}
				mu.Lock()
				paths = append(paths, r.URL.EscapedPath())
				queries = append(queries, r.URL.RawQuery)
				mu.Unlock()
				if r.URL.EscapedPath() != spec.reposPath {
					w.WriteHeader(404)
					return
				}
				page := r.URL.Query().Get("page")
				if page == "1" {
					items := make([]map[string]any, 0, spec.pageSize)
					for i := 0; i < spec.pageSize-1; i++ {
						items = append(items, hostListRepoItem(spec.platform, i))
					}
					items = append(items, hostListInvalidRepoItem(spec.platform))
					_ = json.NewEncoder(w).Encode(items)
					return
				}
				if page == "2" {
					_ = json.NewEncoder(w).Encode([]map[string]any{hostListRepoItem(spec.platform, spec.pageSize-1)})
					return
				}
				_ = json.NewEncoder(w).Encode([]map[string]any{})
			}))
			defer srv.Close()
			client := NewHostClient(spec.platform, srv.URL, spec.authType, "", "pat123")
			repos, truncated, err := client.ListRepos(context.Background())
			if err != nil {
				t.Fatalf("ListRepos: %v", err)
			}
			if truncated {
				t.Fatalf("unexpected truncation")
			}
			if len(repos) != spec.pageSize {
				t.Fatalf("repo count = %d, want %d (invalid entry filtered, page 2 included)", len(repos), spec.pageSize)
			}
			first := repos[0]
			if first.Owner != "o0" || first.Repo != "r0" || first.FullName != "o0/r0" || first.Description != "desc 0" {
				t.Fatalf("first repo fields wrong: %+v", first)
			}
			wantBranch := "master"
			if spec.platform == "gitlab" {
				wantBranch = "main"
			}
			if first.DefaultBranch != wantBranch {
				t.Fatalf("default branch = %q, want %q", first.DefaultBranch, wantBranch)
			}
			if !first.Private {
				t.Fatalf("first repo should be private: %+v", first)
			}
			if repos[1].Private {
				t.Fatalf("second repo should be public: %+v", repos[1])
			}
			if !strings.HasPrefix(first.WebURL, "https://") || strings.HasSuffix(first.WebURL, "/") {
				t.Fatalf("web url not parsed/trimmed: %q", first.WebURL)
			}
			last := repos[spec.pageSize-1]
			wantLast := fmt.Sprintf("o%d", spec.pageSize-1)
			if last.Owner != wantLast || last.Repo != fmt.Sprintf("r%d", spec.pageSize-1) {
				t.Fatalf("page 2 repo missing: %+v", last)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(paths) != 2 || paths[0] != spec.reposPath || paths[1] != spec.reposPath {
				t.Fatalf("request paths = %v", paths)
			}
			wantQuery2 := strings.Replace(spec.reposQuery, "&page=1", "&page=2", 1)
			if queries[0] != spec.reposQuery || queries[1] != wantQuery2 {
				t.Fatalf("queries = %v, want [%s %s]", queries, spec.reposQuery, wantQuery2)
			}
		})
	}
}

func TestHostClientListReposTruncatedAtPageCap(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		items := make([]map[string]any, 0, 50)
		for i := 0; i < 50; i++ {
			items = append(items, hostListRepoItem("gitea", pages*1000+i))
		}
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()
	client := NewHostClient("gitea", srv.URL, "token", "", "pat123")
	repos, truncated, err := client.ListRepos(context.Background())
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	if !truncated {
		t.Fatal("expected truncated at page cap")
	}
	if len(repos) != 500 || pages != 10 {
		t.Fatalf("repos=%d pages=%d, want 500/10", len(repos), pages)
	}
}

func TestHostClientListReposGiteaServerLimitCap(t *testing.T) {
	// Simulate a Gitea/Gogs server enforcing MAX_RESPONSE_ITEMS=50 even if a
	// client requests more. Pagination must continue past page 1 and not hide
	// repositories or wrongly report truncation.
	const total = 120
	var limits []int
	pageCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageCalls++
		limit := 0
		_, _ = fmt.Sscanf(r.URL.Query().Get("limit"), "%d", &limit)
		limits = append(limits, limit)
		if limit > 50 {
			limit = 50
		}
		page := 1
		_, _ = fmt.Sscanf(r.URL.Query().Get("page"), "%d", &page)
		start := (page - 1) * limit
		items := make([]map[string]any, 0)
		for i := start; i < total && i < start+limit; i++ {
			items = append(items, hostListRepoItem("gitea", i))
		}
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()
	client := NewHostClient("gitea", srv.URL, "token", "", "pat123")
	repos, truncated, err := client.ListRepos(context.Background())
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	if truncated {
		t.Fatal("unexpected truncation")
	}
	if len(repos) != total {
		t.Fatalf("repo count = %d, want %d", len(repos), total)
	}
	if pageCalls != 3 {
		t.Fatalf("page calls = %d, want 3", pageCalls)
	}
	for _, l := range limits {
		if l != 50 {
			t.Fatalf("requested limit = %d, want 50 for gitea/gogs", l)
		}
	}
}

func TestHostClientListReposGitLabNestedSubgroup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			hostListNestedGitLabRepoItem(),
			hostListRepoItem("gitlab", 1),
		})
	}))
	defer srv.Close()
	client := NewHostClient("gitlab", srv.URL, "token", "", "pat123")
	repos, truncated, err := client.ListRepos(context.Background())
	if err != nil || truncated {
		t.Fatalf("ListRepos: truncated=%v err=%v", truncated, err)
	}
	if len(repos) != 2 {
		t.Fatalf("repo count = %d, want 2 (nested repo reported, not silently dropped): %+v", len(repos), repos)
	}
	var nested *HostRepo
	var normal *HostRepo
	for i := range repos {
		if repos[i].FullName == "group/sub/docs" {
			nested = &repos[i]
		}
		if repos[i].FullName == "o1/r1" {
			normal = &repos[i]
		}
	}
	if nested == nil || !nested.Unsupported || nested.SkipReason == "" {
		t.Fatalf("nested subgroup repo not marked unsupported: %+v", repos)
	}
	if normal == nil || normal.Unsupported {
		t.Fatalf("normal repo marked wrong: %+v", normal)
	}
}

func TestHostClientListBranchesPlatforms(t *testing.T) {
	for _, spec := range hostListSpecs() {
		spec := spec
		t.Run(spec.platform, func(t *testing.T) {
			var mu sync.Mutex
			var branchPaths, branchQueries []string
			metaCalls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(spec.expAuthHeader) != spec.expAuthValue {
					w.WriteHeader(401)
					return
				}
				escaped := r.URL.EscapedPath()
				if escaped == spec.branchesPath {
					mu.Lock()
					branchPaths = append(branchPaths, escaped)
					branchQueries = append(branchQueries, r.URL.RawQuery)
					mu.Unlock()
					page := r.URL.Query().Get("page")
					if page == "1" {
						items := make([]map[string]any, 0, spec.pageSize)
						for i := 0; i < spec.pageSize; i++ {
							item := hostListBranchItem(spec.platform, i)
							if i == 1 {
								item["name"] = "" // skipped
							}
							items = append(items, item)
						}
						_ = json.NewEncoder(w).Encode(items)
						return
					}
					_ = json.NewEncoder(w).Encode([]map[string]any{hostListBranchItem(spec.platform, spec.pageSize)})
					return
				}
				if escaped == spec.metaPath {
					metaCalls++
					_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "dev"})
					return
				}
				w.WriteHeader(404)
			}))
			defer srv.Close()
			client := NewHostClient(spec.platform, srv.URL, spec.authType, "", "pat123")
			branches, truncated, err := client.ListBranches(context.Background(), "o", "r")
			if err != nil {
				t.Fatalf("ListBranches: %v", err)
			}
			if truncated {
				t.Fatal("unexpected truncation")
			}
			if len(branches) != spec.pageSize {
				t.Fatalf("branch count = %d, want %d", len(branches), spec.pageSize)
			}
			wantDefault := "dev"
			if spec.platform == "gitlab" {
				wantDefault = "main"
			}
			defaults := 0
			for _, b := range branches {
				if b.Default {
					defaults++
					if b.Name != wantDefault {
						t.Fatalf("default branch = %q, want %q", b.Name, wantDefault)
					}
				}
			}
			if defaults != 1 {
				t.Fatalf("default branch count = %d, want 1: %+v", defaults, branches)
			}
			mu.Lock()
			pathsCopy := append([]string(nil), branchPaths...)
			queriesCopy := append([]string(nil), branchQueries...)
			mu.Unlock()
			if len(pathsCopy) != 2 || pathsCopy[0] != spec.branchesPath || pathsCopy[1] != spec.branchesPath {
				t.Fatalf("branch request paths = %v", pathsCopy)
			}
			wantQuery2 := strings.Replace(spec.branchesQuery, "&page=1", "&page=2", 1)
			if queriesCopy[0] != spec.branchesQuery || queriesCopy[1] != wantQuery2 {
				t.Fatalf("branch queries = %v", queriesCopy)
			}
			if spec.platform == "gitlab" {
				if metaCalls != 0 {
					t.Fatalf("gitlab should use default flag from branch payload, metaCalls=%d", metaCalls)
				}
			} else if metaCalls != 1 {
				t.Fatalf("expected 1 metadata fallback call, got %d", metaCalls)
			}
		})
	}
}

func TestHostClientListEmptyResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	client := NewHostClient("gitea", srv.URL, "token", "", "pat123")
	repos, truncated, err := client.ListRepos(context.Background())
	if err != nil || truncated || repos == nil || len(repos) != 0 {
		t.Fatalf("empty repos: %+v truncated=%v err=%v", repos, truncated, err)
	}
	branches, truncated, err := client.ListBranches(context.Background(), "o", "r")
	if err != nil || truncated || branches == nil || len(branches) != 0 {
		t.Fatalf("empty branches: %+v truncated=%v err=%v", branches, truncated, err)
	}
}

func TestHostClientListErrorsRedactSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/branches") {
			w.WriteHeader(500)
			_, _ = w.Write([]byte("branch failure supersecret"))
			return
		}
		w.WriteHeader(401)
		_, _ = w.Write([]byte("bad token supersecret"))
	}))
	defer srv.Close()
	client := NewHostClient("gitea", srv.URL, "token", "", "supersecret")
	if _, _, err := client.ListRepos(context.Background()); err == nil {
		t.Fatal("expected repo list error")
	} else if strings.Contains(err.Error(), "supersecret") || StatusCode(err) != 401 {
		t.Fatalf("repo error not redacted/status wrong: %v (%d)", err, StatusCode(err))
	}
	if _, _, err := client.ListBranches(context.Background(), "o", "r"); err == nil {
		t.Fatal("expected branch list error")
	} else if strings.Contains(err.Error(), "supersecret") || StatusCode(err) != 500 {
		t.Fatalf("branch error not redacted/status wrong: %v (%d)", err, StatusCode(err))
	}

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer badJSON.Close()
	c2 := NewHostClient("gitea", badJSON.URL, "token", "", "pat123")
	if _, _, err := c2.ListRepos(context.Background()); err == nil {
		t.Fatal("expected parse error for malformed repo list")
	}
	if _, _, err := c2.ListBranches(context.Background(), "o", "r"); err == nil {
		t.Fatal("expected parse error for malformed branch list")
	}
}

func TestHostClientGetFileEscapesPathSegments(t *testing.T) {
	owner, repo := "o o", "r#r"
	ref, filePath := "feature~x/bad?", "a b/c#d.md"
	wantRefQuery := "ref=feature~x%2Fbad%3F"
	cases := []struct {
		platform string
		wantPath string
		body     string
	}{
		{"gogs", "/api/v1/repos/o%20o/r%23r/raw/a%20b/c%23d.md", "hi"},
		{"gitea", "/api/v1/repos/o%20o/r%23r/contents/a%20b/c%23d.md", `{"content":"aGk=","encoding":"base64"}`},
		{"gitlab", "/api/v4/projects/o%20o%2Fr%23r/repository/files/a%20b%2Fc%23d.md/raw", "hi"},
	}
	for _, tc := range cases {
		t.Run(tc.platform, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("escaped path = %q, want %q", r.URL.EscapedPath(), tc.wantPath)
				}
				if r.URL.RawQuery != wantRefQuery {
					t.Errorf("raw query = %q, want %q", r.URL.RawQuery, wantRefQuery)
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			client := NewHostClient(tc.platform, srv.URL, "token", "", "tok")
			data, err := client.GetFile(context.Background(), owner, repo, ref, filePath)
			if err != nil || string(data) != "hi" {
				t.Fatalf("GetFile = %q, %v", data, err)
			}
		})
	}
}
