package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

type contentFixture struct {
	cfg     *platform.Config
	st      *store.Store
	content *ContentService
	actor   *model.User
}

func pushJSON(updatedAt, desc string) string {
	return `{"gitage_platform":"gitea","ref":"refs/heads/master","before":"aaa","after":"bbb","commits":[{"id":"bbb","message":"init commit"}],"head_commit":{"id":"bbb","message":"init commit","author":{"name":"Alice"}},"repository":{"name":"docs","full_name":"alice/docs","description":"` + desc + `","html_url":"https://git.local/alice/docs","updated_at":"` + updatedAt + `","owner":{"login":"alice","username":"alice"}},"pusher":{"login":"alice","username":"alice"}}`
}

func setupContentFixture(t *testing.T) *contentFixture {
	t.Helper()
	cfg := testConfig(t)
	st := testStore(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	root := cfg.Paths.ProjectRoot

	// Branch alice/docs/master
	master := filepath.Join(root, "alice", "docs", "master")
	writeFile(t, filepath.Join(master, "gitage.config.json"), `{"type":"markdown","path":"docs","ignore":["*.tmp"]}`)
	writeFile(t, filepath.Join(master, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "docs repo"))
	writeFile(t, filepath.Join(master, "README.md"), "# branch root readme")
	writeFile(t, filepath.Join(master, "readme.md"), "# branch root readme")
	writeFile(t, filepath.Join(master, "docs", "index.md"), "# Home\n\nWelcome")
	writeFile(t, filepath.Join(master, "docs", "guide.md"), "# Guide\n\n- item")
	writeFile(t, filepath.Join(master, "docs", "sub", "page.md"), "# Page")
	writeFile(t, filepath.Join(master, "docs", "sub", "deep.txt"), "plain text")
	writeFile(t, filepath.Join(master, "docs", "image.png"), "\x89PNG\r\n\x1a\nfake")
	writeFile(t, filepath.Join(master, "docs", "other.js"), "console.log(1)")
	writeFile(t, filepath.Join(master, "docs", ".hidden.md"), "# hidden")
	writeFile(t, filepath.Join(master, "docs", ".assets", "style.css"), "body{}")
	writeFile(t, filepath.Join(master, "docs", "gitage.config.json"), `{}`)
	writeFile(t, filepath.Join(master, "docs", "empty-dir", "only.js"), "x")
	writeFile(t, filepath.Join(master, "docs", "中文 文件.md"), "# 中文")
	_ = os.WriteFile(filepath.Join(master, "docs", "gbk.txt"), []byte{0xD6, 0xD0, 0xCE, 0xC4}, 0o644)

	// Branch alice/docs/feature%2Fx (feature/x)
	feat := filepath.Join(root, "alice", "docs", "feature%2Fx")
	writeFile(t, filepath.Join(feat, "gitage.config.json"), `{"path":"docs"}`)
	writeFile(t, filepath.Join(feat, "gitage.push.json"), pushJSON("2026-12-16T08:00:00Z", "feature branch"))
	writeFile(t, filepath.Join(feat, "docs", "index.md"), "# Feature")
	writeFile(t, filepath.Join(feat, "docs", "index.html"), "<html></html>")

	// Broken branch (invalid push json) -> skipped
	broken := filepath.Join(root, "alice", "docs", "broken")
	writeFile(t, filepath.Join(broken, "gitage.push.json"), "{not json")
	writeFile(t, filepath.Join(broken, "docs", "index.md"), "# x")

	// Internal directories ignored
	writeFile(t, filepath.Join(root, ".staging", "tmp", "file"), "x")
	writeFile(t, filepath.Join(root, "#pending#", "alice#docs#master"), "x")
	writeFile(t, filepath.Join(root, "alice", "docs", ".hiddenbranch", "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "hidden"))

	git := &platform.GitRunner{}
	locks := NewPublishLocks()
	cache := store.NewCache(256)
	content := NewContentService(st, cfg, testLogger(), locks, cache, git)
	return &contentFixture{cfg: cfg, st: st, content: content, actor: actor}
}

func TestContentListingAndOverview(t *testing.T) {
	f := setupContentFixture(t)
	items, total, err := f.content.ListProjects("", "updatedAt", 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("expected 2 branches (broken/hidden skipped), got total=%d", total)
	}
	if items[0].Branch != "master" || items[1].Branch != "feature/x" || items[1].BranchKey != "feature%2Fx" {
		t.Fatalf("ordering/branch decode wrong: %+v", items)
	}
	if items[0].Readme != "README.md" {
		t.Errorf("readme = %q", items[0].Readme)
	}
	if items[0].UpdatedAt.Format(time.RFC3339) != "2026-12-17T08:00:00Z" {
		t.Errorf("updatedAt = %v", items[0].UpdatedAt)
	}
	// Sort by name.
	items, _, _ = f.content.ListProjects("", "name", 1, 10)
	if items[0].Branch != "feature/x" {
		t.Errorf("name sort wrong: %+v", items)
	}
	// Pagination.
	page2, total, _ := f.content.ListProjects("", "updatedAt", 2, 1)
	if total != 2 || len(page2) != 1 || page2[0].Branch != "feature/x" {
		t.Errorf("pagination wrong: %+v", page2)
	}
	// User filter + unknown user.
	items, total, _ = f.content.ListProjects("alice", "", 1, 10)
	if total != 2 {
		t.Errorf("user filter total=%d", total)
	}
	if _, _, err := f.content.UserProjects("nobody", 1, 10); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Errorf("unknown user should 404: %v", err)
	}
	// Overview.
	ov, err := f.content.Overview("alice", "docs", "feature%2Fx")
	if err != nil {
		t.Fatal(err)
	}
	if ov.Branch != "feature/x" || ov.BranchKey != "feature%2Fx" {
		t.Errorf("branch fields: %+v", ov)
	}
	if ov.PageConfig.ContentRoot != "docs" || ov.PageConfig.Type != "" || ov.PageConfig.Index != "index.html" || !ov.PageConfig.HasIndex {
		t.Errorf("page config: %+v", ov.PageConfig)
	}
	if ov.RepoURL != "https://git.local/alice/docs" || ov.BranchURL != "https://git.local/alice/docs/src/branch/feature/x" || ov.EditURLBase != "https://git.local/alice/docs/_edit/feature/x/docs/" {
		t.Errorf("urls: repo=%q branch=%q edit=%q", ov.RepoURL, ov.BranchURL, ov.EditURLBase)
	}
	// Missing branch 404; invalid params 400.
	if _, err := f.content.Overview("alice", "docs", "nope"); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Errorf("missing branch should 404: %v", err)
	}
	if err := ValidateBranchParams("alice", "docs", "../x"); err == nil {
		t.Error("invalid branchKey should fail")
	}
	// Markdown default index fallback to readme.md when index.md absent.
	root := f.cfg.Paths.ProjectRoot
	noIdx := filepath.Join(root, "bob", "book", "master")
	writeFile(t, filepath.Join(noIdx, "gitage.config.json"), `{"type":"markdown","path":"docs"}`)
	writeFile(t, filepath.Join(noIdx, "gitage.push.json"), pushJSON("2026-12-15T08:00:00Z", "book"))
	writeFile(t, filepath.Join(noIdx, "docs", "readme.md"), "# readme")
	ov2, err := f.content.Overview("bob", "book", "master")
	if err != nil {
		t.Fatal(err)
	}
	if ov2.PageConfig.Index != "readme.md" || !ov2.PageConfig.HasIndex {
		t.Errorf("readme fallback: %+v", ov2.PageConfig)
	}
}

func TestContentBranchAndEditURLsByPlatform(t *testing.T) {
	f := setupContentFixture(t)
	root := f.cfg.Paths.ProjectRoot
	cases := []struct {
		platform   string
		repoURL    string
		wantBranch string
		wantEdit   string
	}{
		{
			platform:   model.PlatformGitea,
			repoURL:    "https://git.local/alice/urlsgitea/",
			wantBranch: "https://git.local/alice/urlsgitea/src/branch/feature/x",
			wantEdit:   "https://git.local/alice/urlsgitea/_edit/feature/x/docs/",
		},
		{
			platform:   model.PlatformGogs,
			repoURL:    "https://gogs.local/alice/urlsgogs/",
			wantBranch: "https://gogs.local/alice/urlsgogs/src/feature/x",
			wantEdit:   "https://gogs.local/alice/urlsgogs/_edit/feature/x/docs/",
		},
		{
			platform:   model.PlatformGitLab,
			repoURL:    "https://gitlab.local/alice/urlsgitlab/",
			wantBranch: "https://gitlab.local/alice/urlsgitlab/-/tree/feature/x",
			wantEdit:   "https://gitlab.local/alice/urlsgitlab/-/edit/feature/x/docs/",
		},
		{
			platform:   model.PlatformGitHub,
			repoURL:    "https://github.com/alice/urlsgithub/",
			wantBranch: "https://github.com/alice/urlsgithub/tree/feature/x",
			wantEdit:   "https://github.com/alice/urlsgithub/edit/feature/x/docs/",
		},
	}
	for _, tc := range cases {
		repo := "urls" + tc.platform
		dir := filepath.Join(root, "alice", repo, "feature%2Fx")
		push := map[string]any{
			"gitage_platform": tc.platform,
			"ref":             "refs/heads/feature/x",
			"repository": map[string]any{
				"name":      repo,
				"full_name": "alice/" + repo,
				"html_url":  tc.repoURL,
				"owner":     map[string]any{"login": "alice"},
			},
		}
		raw, _ := json.Marshal(push)
		writeFile(t, filepath.Join(dir, "gitage.config.json"), `{"path":"docs"}`)
		writeFile(t, filepath.Join(dir, "gitage.push.json"), string(raw))
		writeFile(t, filepath.Join(dir, "docs", "index.md"), "# hi")
		ov, err := f.content.Overview("alice", repo, "feature%2Fx")
		if err != nil {
			t.Fatalf("%s overview: %v", tc.platform, err)
		}
		if ov.BranchURL != tc.wantBranch {
			t.Errorf("%s branchUrl = %q, want %q", tc.platform, ov.BranchURL, tc.wantBranch)
		}
		if ov.EditURLBase != tc.wantEdit {
			t.Errorf("%s editUrlBase = %q, want %q", tc.platform, ov.EditURLBase, tc.wantEdit)
		}
	}

	// Legacy payloads without a marker infer the platform from URL/payload shape.
	legacy := []struct {
		name        string
		repoURL     string
		withGitLab  bool
		websiteSame bool
		want        string
	}{
		{"github-host", "https://github.com/o/r", false, false, model.PlatformGitHub},
		{"gitlab-host", "https://gitlab.example.com/o/r", false, false, model.PlatformGitLab},
		{"gitlab-payload", "https://code.example.com/o/r", true, false, model.PlatformGitLab},
		{"gitlab-legacy-normalized", "https://code.example.com/o/r", false, true, model.PlatformGitLab},
		{"gogs-host", "https://gogs.example.com/o/r", false, false, model.PlatformGogs},
		{"gitea-host", "https://gitea.example.com/o/r", false, false, model.PlatformGitea},
		{"unknown-host", "https://git.example.com/o/r", false, false, ""},
		{"ip-host", "http://172.16.3.9/o/r", false, false, ""},
	}
	for _, tc := range legacy {
		repo := map[string]any{"html_url": tc.repoURL}
		if tc.websiteSame {
			repo["website"] = tc.repoURL
		}
		push := map[string]any{"repository": repo}
		if tc.withGitLab {
			push["project"] = map[string]any{"path_with_namespace": "o/r"}
		}
		if got := detectPushPlatform(push, tc.repoURL); got != tc.want {
			t.Errorf("%s: platform = %q, want %q", tc.name, got, tc.want)
		}
	}

	// Multi-level branches keep slash segments and percent-encode each segment.
	if got := encodeBranchPath("feature/中文"); got != "feature/%E4%B8%AD%E6%96%87" {
		t.Errorf("encoded branch = %q", got)
	}
	if got := branchURLFor(model.PlatformGitLab, "https://gitlab.example/o/r", "feature/中文"); got != "https://gitlab.example/o/r/-/tree/feature/%E4%B8%AD%E6%96%87" {
		t.Errorf("encoded gitlab branch url = %q", got)
	}
	// Empty content root adds no extra segment.
	if got := editURLBaseFor(model.PlatformGitea, "https://git.example/o/r", "master", ""); got != "https://git.example/o/r/_edit/master/" {
		t.Errorf("root edit url = %q", got)
	}
	// Unknown platform produces no branch/edit URLs so the UI falls back to repoUrl.
	if got := branchURLFor("", "https://git.example/o/r", "master"); got != "" {
		t.Errorf("unknown platform branch url = %q, want empty", got)
	}
	if got := editURLBaseFor("", "https://git.example/o/r", "master", ""); got != "" {
		t.Errorf("unknown platform edit url = %q, want empty", got)
	}
}

func TestContentOverviewPrefersBindingPlatform(t *testing.T) {
	f := setupContentFixture(t)
	root := f.cfg.Paths.ProjectRoot
	// Create a Gogs credential + binding for alice/docs/master. The legacy push
	// payload has no marker (and an ambiguous host); the binding must win.
	cred := &model.PlatformCredential{ID: "cred_gogs", Platform: model.PlatformGogs, BaseURL: "https://code.example.com", AuthType: "token", SecretEnc: "enc", Name: "gogs", OwnerUserID: f.actor.ID}
	if err := f.st.CreateCredential(cred); err != nil {
		t.Fatal(err)
	}
	binding := &model.RepositoryBinding{ID: "bind_gogs", CredentialID: cred.ID, Owner: "alice", Repo: "docs", Branch: "master", BranchKey: "master", Enabled: true, OwnerUserID: f.actor.ID}
	if err := f.st.CreateBinding(binding); err != nil {
		t.Fatal(err)
	}
	legacyPush := `{"ref":"refs/heads/master","repository":{"name":"docs","full_name":"alice/docs","html_url":"https://code.example.com/alice/docs"}}`
	writeFile(t, filepath.Join(root, "alice", "docs", "master", "gitage.push.json"), legacyPush)
	ov, err := f.content.Overview("alice", "docs", "master")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.BranchURL != "https://code.example.com/alice/docs/src/master" {
		t.Errorf("branchUrl should use binding platform (gogs), got %q", ov.BranchURL)
	}
	if ov.EditURLBase != "https://code.example.com/alice/docs/_edit/master/docs/" {
		t.Errorf("editUrlBase should use binding platform (gogs), got %q", ov.EditURLBase)
	}
	// Without any binding, an unknown host yields no branch/edit URLs (UI falls back to repoUrl).
	writeFile(t, filepath.Join(root, "bob", "book", "master", "gitage.push.json"), legacyPush)
	writeFile(t, filepath.Join(root, "bob", "book", "master", "gitage.config.json"), `{"path":"docs"}`)
	ov2, err := f.content.Overview("bob", "book", "master")
	if err != nil {
		t.Fatalf("overview unknown: %v", err)
	}
	if ov2.RepoURL == "" || ov2.BranchURL != "" || ov2.EditURLBase != "" {
		t.Errorf("unknown platform URLs wrong: repo=%q branch=%q edit=%q", ov2.RepoURL, ov2.BranchURL, ov2.EditURLBase)
	}
}

func TestContentOverviewFallsBackToBindingRepoURL(t *testing.T) {
	f := setupContentFixture(t)
	root := f.cfg.Paths.ProjectRoot
	// Manual deployments may store a push payload without repository.html_url.
	dir := filepath.Join(root, "bob", "book", "master")
	writeFile(t, filepath.Join(dir, "gitage.config.json"), `{"type":"markdown","path":"文档 目录/sub"}`)
	writeFile(t, filepath.Join(dir, "gitage.push.json"), `{"gitage_platform":"gogs","ref":"refs/heads/master","repository":{"name":"book","full_name":"bob/book"}}`)
	writeFile(t, filepath.Join(dir, "文档 目录", "sub", "index.md"), "# hi")

	// Without a binding there is no repository URL; the UI hides repo/edit links.
	ov, err := f.content.Overview("bob", "book", "master")
	if err != nil {
		t.Fatalf("overview without binding: %v", err)
	}
	if ov.RepoURL != "" || ov.EditURLBase != "" {
		t.Errorf("expected empty URLs without binding/url, got repo=%q edit=%q", ov.RepoURL, ov.EditURLBase)
	}

	// With a binding the URL is derived from the credential base URL, and the
	// content root is percent-encoded segment by segment.
	cred := &model.PlatformCredential{ID: "cred_fallback", Platform: model.PlatformGitLab, BaseURL: "https://gitlab.example.com/", AuthType: "token", SecretEnc: "enc", Name: "gitlab", OwnerUserID: f.actor.ID}
	if err := f.st.CreateCredential(cred); err != nil {
		t.Fatal(err)
	}
	binding := &model.RepositoryBinding{ID: "bind_fallback", CredentialID: cred.ID, Owner: "bob", Repo: "book", Branch: "master", BranchKey: "master", Enabled: true, OwnerUserID: f.actor.ID}
	if err := f.st.CreateBinding(binding); err != nil {
		t.Fatal(err)
	}
	ov, err = f.content.Overview("bob", "book", "master")
	if err != nil {
		t.Fatalf("overview with binding: %v", err)
	}
	if ov.RepoURL != "https://gitlab.example.com/bob/book" {
		t.Errorf("fallback repoUrl = %q", ov.RepoURL)
	}
	if ov.BranchURL != "https://gitlab.example.com/bob/book/-/tree/master" {
		t.Errorf("fallback branchUrl = %q", ov.BranchURL)
	}
	wantEdit := "https://gitlab.example.com/bob/book/-/edit/master/%E6%96%87%E6%A1%A3%20%E7%9B%AE%E5%BD%95/sub/"
	if ov.EditURLBase != wantEdit {
		t.Errorf("fallback editUrlBase = %q, want %q", ov.EditURLBase, wantEdit)
	}

	// Binding owner paths may be GitLab subgroups; every segment is preserved.
	if got := repoURLFromBinding("https://gitlab.example.com/", "group/sub", "book"); got != "https://gitlab.example.com/group/sub/book" {
		t.Errorf("subgroup repo url = %q", got)
	}
	if got := repoURLFromBinding("javascript:alert(1)", "bob", "book"); got != "" {
		t.Errorf("non-http base should be rejected, got %q", got)
	}
}

func TestContentTreeAndCatalog(t *testing.T) {
	f := setupContentFixture(t)
	// Tree root.
	nodes, err := f.content.Tree("alice", "docs", "master", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) < 5 {
		t.Fatalf("too few tree nodes: %d", len(nodes))
	}
	if nodes[0].Type != "dir" || nodes[0].Name != "empty-dir" {
		t.Errorf("dirs should come first (empty-dir < sub): %+v", nodes[0])
	}
	if nodes[1].Type != "dir" || nodes[1].Name != "sub" {
		t.Errorf("second node should be sub dir: %+v", nodes[1])
	}
	seen := map[string]model.TreeNode{}
	for _, n := range nodes {
		seen[n.Name] = n
	}
	for _, hidden := range []string{".hidden.md", ".assets", "gitage.config.json", "gitage.push.json", "empty-dir"} {
		if _, ok := seen[hidden]; ok && hidden != "empty-dir" {
			t.Errorf("hidden/internal node listed: %s", hidden)
		}
	}
	img, ok := seen["image.png"]
	if !ok || img.Type != "file" || !img.IsImage || img.IsSvg || img.PreviewType != model.PreviewImage || img.Ext != ".png" || img.Size == 0 {
		t.Errorf("image node wrong: %+v", img)
	}
	guide, ok := seen["guide.md"]
	if !ok || guide.PreviewType != model.PreviewMarkdown || guide.Path != "guide.md" {
		t.Errorf("guide node wrong: %+v", guide)
	}
	if _, ok := seen["other.js"]; !ok || seen["other.js"].PreviewType != model.PreviewCode {
		t.Errorf("js node should be present with code preview: %+v", seen["other.js"])
	}
	// Tree subdir.
	sub, err := f.content.Tree("alice", "docs", "master", "sub")
	if err != nil {
		t.Fatal(err)
	}
	if len(sub) != 2 || sub[0].Path != "sub/deep.txt" || sub[1].Path != "sub/page.md" {
		t.Errorf("sub tree wrong: %+v", sub)
	}
	// Path safety.
	if _, err := f.content.Tree("alice", "docs", "master", "../x"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("traversal should be 400: %v", err)
	}
	if _, err := f.content.Tree("alice", "docs", "master", ".."); err == nil {
		t.Error("dotdot should fail")
	}
	if _, err := f.content.Tree("alice", "docs", "master", "missingdir"); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Errorf("missing dir should 404: %v", err)
	}

	// Catalog.
	cat, err := f.content.Catalog("alice", "docs", "master")
	if err != nil {
		t.Fatal(err)
	}
	catByType := map[string]bool{}
	var walk func(items []model.CatalogNode)
	walk = func(items []model.CatalogNode) {
		for _, n := range items {
			if n.Type == "dir" {
				if len(n.Children) == 0 {
					t.Errorf("empty dir should not be included: %s", n.Name)
				}
				walk(n.Children)
			} else {
				catByType[n.Name] = true
			}
		}
	}
	walk(cat)
	for _, want := range []string{"index.md", "guide.md", "page.md", "deep.txt", "image.png", "中文 文件.md"} {
		if !catByType[want] {
			t.Errorf("catalog missing %s", want)
		}
	}
	for _, unwanted := range []string{"other.js", ".hidden.md", "gitage.config.json"} {
		if catByType[unwanted] {
			t.Errorf("catalog should exclude %s", unwanted)
		}
	}
	// Catalog file encoding for spaces and Chinese.
	var findNode func(items []model.CatalogNode) *model.CatalogNode
	findNode = func(items []model.CatalogNode) *model.CatalogNode {
		for i := range items {
			if items[i].Type == "dir" {
				if r := findNode(items[i].Children); r != nil {
					return r
				}
			} else if items[i].Name == "中文 文件.md" {
				return &items[i]
			}
		}
		return nil
	}
	node := findNode(cat)
	if node == nil || node.File != "%E4%B8%AD%E6%96%87%20%E6%96%87%E4%BB%B6.md" {
		t.Errorf("catalog file encoding: %+v", node)
	}
	// Catalog cache remains valid until the branch generation is bumped.
	var hasFile func(items []model.CatalogNode, want string) bool
	hasFile = func(items []model.CatalogNode, want string) bool {
		for _, n := range items {
			if n.Type == "dir" {
				if hasFile(n.Children, want) {
					return true
				}
			} else if n.Name == want {
				return true
			}
		}
		return false
	}
	writeFile(t, filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "docs", "master", "docs", "new-file.md"), "# new")
	cachedCat, err := f.content.Catalog("alice", "docs", "master")
	if err != nil || hasFile(cachedCat, "new-file.md") {
		t.Fatalf("catalog cache should be reused before bump: err=%v has=%v", err, hasFile(cachedCat, "new-file.md"))
	}
	f.content.BumpBranch("alice", "docs", "master")
	rebuiltCat, err := f.content.Catalog("alice", "docs", "master")
	if err != nil || !hasFile(rebuiltCat, "new-file.md") {
		t.Fatalf("catalog cache should be invalidated after bump: err=%v", err)
	}
}

func TestContentSearchFiles(t *testing.T) {
	f := setupContentFixture(t)
	dir := filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "search", "master")
	writeFile(t, filepath.Join(dir, "gitage.config.json"), `{"path":"docs"}`)
	writeFile(t, filepath.Join(dir, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "search repo"))
	files := map[string]string{
		"docs/report.md":             "# report",
		"docs/sub/report-final.md":   "# final",
		"docs/my-report.md":          "# mine",
		"docs/guide.md":              "# guide",
		"docs/中文报告.md":               "# unic",
		"docs/.hidden-report.md":     "# hidden",
		"docs/.assets/report.css":    "body{}",
		"docs/sub.assets/report.md":  "# assets",
		"docs/#pending#/report.md":   "# pending",
		"docs/.staging/report.md":    "# staging",
		"docs/gitage.config.json":    "{}",
		"docs/gitage.push.json":      "{}",
		"docs/data/report-nested.md": "# data",
	}
	for rel, content := range files {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
	}
	// Symlinks inside the content root must not be searched.
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "report-link.md")
	writeFile(t, outsideFile, "# outside")
	_ = os.Symlink(outsideFile, filepath.Join(dir, "docs", "report-link.md"))

	// Empty query is rejected.
	if _, err := f.content.SearchFiles("alice", "search", "master", "", 10); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("empty q should be 400: %v", err)
	}
	if _, err := f.content.SearchFiles("alice", "search", "master", "   ", 10); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("blank q should be 400: %v", err)
	}
	if _, err := f.content.SearchFiles("alice", "search", "nope", "report", 10); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Errorf("missing branch should be 404: %v", err)
	}

	// Prefix matches sort before non-prefix matches, then by path case-insensitively.
	res, err := f.content.SearchFiles("alice", "search", "master", "report", 10)
	if err != nil {
		t.Fatalf("search report: %v", err)
	}
	if res.Total != 4 || res.Truncated || len(res.Items) != 4 {
		t.Fatalf("search report result = %+v", res)
	}
	wantPaths := []string{"data/report-nested.md", "report.md", "sub/report-final.md", "my-report.md"}
	for i, want := range wantPaths {
		if res.Items[i].Path != want {
			t.Errorf("item[%d].path = %q, want %q (all=%+v)", i, res.Items[i].Path, want, res.Items)
		}
	}
	first := res.Items[0]
	if first.Name != "report-nested.md" || first.Dir != "data" || first.Ext != ".md" || first.PreviewType != model.PreviewMarkdown {
		t.Errorf("nested data search item fields = %+v", first)
	}
	second := res.Items[1]
	if second.Name != "report.md" || second.Dir != "" || second.Ext != ".md" || second.PreviewType != model.PreviewMarkdown {
		t.Errorf("second search item fields = %+v", second)
	}

	// Case-insensitive matching and limit truncation.
	res, err = f.content.SearchFiles("alice", "search", "master", "REPORT", 2)
	if err != nil {
		t.Fatalf("search REPORT: %v", err)
	}
	if res.Total != 4 || !res.Truncated || len(res.Items) != 2 {
		t.Fatalf("truncated search = %+v", res)
	}

	// Queries containing '/' match the relative path.
	res, err = f.content.SearchFiles("alice", "search", "master", "sub/", 10)
	if err != nil {
		t.Fatalf("search sub/: %v", err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].Path != "sub/report-final.md" {
		t.Fatalf("path search = %+v", res)
	}

	// Unicode file names.
	res, err = f.content.SearchFiles("alice", "search", "master", "中文", 10)
	if err != nil || res.Total != 1 || res.Items[0].Path != "中文报告.md" || res.Items[0].PreviewType != model.PreviewMarkdown {
		t.Fatalf("unicode search = %+v err=%v", res, err)
	}

	// Limit bounds: <=0 uses default, >200 clamps; result still reports all matches.
	res, err = f.content.SearchFiles("alice", "search", "master", "md", 1)
	if err != nil {
		t.Fatalf("search md: %v", err)
	}
	if res.Total != 6 || !res.Truncated || len(res.Items) != 1 || res.Items[0].Path != "data/report-nested.md" {
		t.Fatalf("md search limit 1 = %+v", res)
	}
	for _, lim := range []int{0, 500} {
		res, err = f.content.SearchFiles("alice", "search", "master", "report", lim)
		if err != nil || res.Total != 4 || res.Truncated || len(res.Items) != 4 {
			t.Fatalf("search limit %d = %+v err=%v", lim, res, err)
		}
	}

	// File list is cached per branch generation until BumpBranch.
	writeFile(t, filepath.Join(dir, "docs", "report-new.md"), "# new")
	res, err = f.content.SearchFiles("alice", "search", "master", "report", 10)
	if err != nil || res.Total != 4 {
		t.Fatalf("cached search should ignore new file before bump: %+v err=%v", res, err)
	}
	f.content.BumpBranch("alice", "search", "master")
	res, err = f.content.SearchFiles("alice", "search", "master", "report", 10)
	if err != nil || res.Total != 5 || res.Truncated {
		t.Fatalf("search after bump = %+v err=%v", res, err)
	}
	foundNew := false
	for _, it := range res.Items {
		if it.Path == "report-new.md" {
			foundNew = true
		}
	}
	if !foundNew {
		t.Fatalf("search after bump missing report-new.md: %+v", res.Items)
	}

	// Missing content root yields an empty non-nil result.
	missingDir := filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "nocontent", "master")
	writeFile(t, filepath.Join(missingDir, "gitage.config.json"), `{"path":"missing"}`)
	writeFile(t, filepath.Join(missingDir, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "empty"))
	res, err = f.content.SearchFiles("alice", "nocontent", "master", "anything", 10)
	if err != nil || res.Total != 0 || res.Truncated || res.Items == nil || len(res.Items) != 0 {
		t.Fatalf("missing content root search = %+v err=%v", res, err)
	}
}

func TestPublishLocksReleaseIdleEntries(t *testing.T) {
	p := NewPublishLocks()
	runlock := p.RLock("alice/docs/master")
	if len(p.locks) != 1 {
		t.Fatalf("expected 1 publish lock entry, got %d", len(p.locks))
	}
	runlock2 := p.RLock("alice/docs/master")
	runlock()
	if len(p.locks) != 1 {
		t.Fatalf("entry evicted while another reader active: %d", len(p.locks))
	}
	unlock2 := p.Lock("alice/docs/feature%2Fx") // distinct key shares the map while active
	if len(p.locks) != 2 {
		t.Fatalf("expected 2 lock entries, got %d", len(p.locks))
	}
	runlock2()
	if len(p.locks) != 1 {
		t.Fatalf("idle entry not released correctly: %d", len(p.locks))
	}
	unlock2()
	if len(p.locks) != 0 {
		t.Fatalf("all entries should be evicted: %d", len(p.locks))
	}
}

func TestPublishLocksEvictsIdleKeys(t *testing.T) {
	p := NewPublishLocks()
	runlock := p.RLock("alice/docs/master")
	if len(p.locks) != 1 {
		t.Fatalf("expected 1 lock entry, got %d", len(p.locks))
	}
	runlock()
	if len(p.locks) != 0 {
		t.Fatalf("idle read lock entry not evicted: %d", len(p.locks))
	}
	unlock := p.Lock("alice/docs/master")
	if len(p.locks) != 1 {
		t.Fatalf("expected 1 lock entry, got %d", len(p.locks))
	}
	unlock()
	if len(p.locks) != 0 {
		t.Fatalf("idle publish lock entry not evicted: %d", len(p.locks))
	}
}

func TestWorktreeLocksEvictIdleKeys(t *testing.T) {
	c := &ContentService{}
	unlock := c.LockWorktree("alice", "docs", "master")
	if len(c.worktrees) != 1 {
		t.Fatalf("expected 1 worktree lock entry, got %d", len(c.worktrees))
	}
	unlock()
	if len(c.worktrees) != 0 {
		t.Fatalf("idle worktree lock entry not evicted: %d", len(c.worktrees))
	}
}

func TestContentFileReadAndRawResolve(t *testing.T) {
	f := setupContentFixture(t)
	resp, err := f.content.ReadFile("alice", "docs", "master", "guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if resp.PreviewType != model.PreviewMarkdown || resp.Content != "# Guide\n\n- item" || resp.Encoding != "utf-8" || resp.Size == 0 {
		t.Errorf("read markdown wrong: %+v", resp)
	}
	// GBK decoding via API.
	gbk, err := f.content.ReadFile("alice", "docs", "master", "gbk.txt")
	if err != nil {
		t.Fatal(err)
	}
	if gbk.Content != "中文" || gbk.Encoding != "gb18030" || gbk.PreviewType != model.PreviewText {
		t.Errorf("gbk decode wrong: %+v", gbk)
	}
	// Binary file returns metadata + rawUrl, no content.
	bin, err := f.content.ReadFile("alice", "docs", "master", "image.png")
	if err != nil {
		t.Fatal(err)
	}
	if bin.Content != "" || bin.RawURL != "/raw/alice/docs/master/image.png" || bin.PreviewType != model.PreviewImage {
		t.Errorf("binary read wrong: %+v", bin)
	}
	// Canonical branchKey is preserved and path segments are escaped.
	writeFile(t, filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "docs", "feature%2Fx", "docs", "pic one#.png"), "fake")
	esc, err := f.content.ReadFile("alice", "docs", "feature%2Fx", "pic one#.png")
	if err != nil {
		t.Fatal(err)
	}
	if esc.RawURL != "/raw/alice/docs/feature%2Fx/pic%20one%23.png" {
		t.Errorf("escaped rawUrl wrong: %q", esc.RawURL)
	}
	// Rejections.
	for _, p := range []string{"", "../x", ".hidden.md", "..", "gitage.config.json", ".assets/x.css", "a\\b"} {
		if _, err := f.content.ReadFile("alice", "docs", "master", p); err == nil {
			t.Errorf("ReadFile(%q) should fail", p)
		}
	}
	if _, err := f.content.ReadFile("alice", "docs", "master", "missing.md"); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Errorf("missing file should 404: %v", err)
	}
	// .assets direct file read is allowed.
	jsAsset := filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "docs", "master", "docs", ".assets", "img.png")
	writeFile(t, jsAsset, "data")
	asset, err := f.content.ReadFile("alice", "docs", "master", ".assets/img.png")
	if err != nil || asset.PreviewType != model.PreviewImage {
		t.Errorf(".assets direct read should work: %+v %v", asset, err)
	}

	// ResolveRaw: readme exception at branch root.
	r, err := f.content.ResolveRaw("alice", "docs", "master", "/readme.md")
	if err != nil || r.IsDir || !filepath.IsAbs(r.AbsPath) || filepath.Base(r.AbsPath) != "readme.md" {
		t.Errorf("readme resolve wrong: %+v %v", r, err)
	}
	if r2, err := f.content.ResolveRaw("alice", "docs", "master", "/README.md"); err != nil || r2.IsDir || filepath.Base(r2.AbsPath) != "README.md" {
		t.Errorf("case-insensitive readme exception should resolve branch root: %+v %v", r2, err)
	}
	// Root directory.
	r, err = f.content.ResolveRaw("alice", "docs", "master", "/")
	if err != nil || !r.IsDir || r.Rel != "" || r.ContentRoot != "docs" {
		t.Errorf("root resolve wrong: %+v %v", r, err)
	}
	// File and sub dir.
	r, err = f.content.ResolveRaw("alice", "docs", "master", "/guide.md")
	if err != nil || r.IsDir || r.Rel != "guide.md" {
		t.Errorf("file resolve wrong: %+v %v", r, err)
	}
	r, err = f.content.ResolveRaw("alice", "docs", "master", "/sub")
	if err != nil || !r.IsDir || r.Rel != "sub" {
		t.Errorf("dir resolve wrong: %+v %v", r, err)
	}
	// Traversal / hidden / missing.
	for _, p := range []string{"/../secret", "/.hidden.md", "/missing.md", "/gitage.config.json"} {
		if _, err := f.content.ResolveRaw("alice", "docs", "master", p); err == nil {
			t.Errorf("ResolveRaw(%q) should fail", p)
		}
	}
}

func TestContentMetaModesAndDeployStatus(t *testing.T) {
	f := setupContentFixture(t)
	// Ensure index rows exist.
	_ = f.st.UpsertFileMeta("alice", "docs", "master", []store.FileMetaRecord{
		{Path: "guide.md", CommitHash: "c1", Author: "Alice", Date: "2026-12-17T09:00:00Z", Message: "update guide"},
		{Path: "index.md", CommitHash: "c2", Author: "Bob", Date: "2026-12-10T09:00:00Z", Message: "old update"},
	})

	// off mode: empty meta everywhere.
	f.cfg.FileInfo.Mode = model.FileInfoOff
	nodes, _ := f.content.Tree("alice", "docs", "master", "")
	for _, n := range nodes {
		if n.Meta.Date != "" || n.Meta.Message != "" {
			t.Errorf("off mode should have empty meta: %+v", n.Meta)
		}
	}
	items, err := f.content.FileMeta("alice", "docs", "master", []string{"guide.md"})
	if err != nil || len(items) != 1 || items[0].Meta.Date != "" {
		t.Errorf("off mode file-meta: %+v %v", items, err)
	}
	recent, err := f.content.RecentUpdates("alice", "docs", "master", 10)
	if err != nil || len(recent) != 0 {
		t.Errorf("off mode recent updates should be empty: %+v %v", recent, err)
	}

	// indexed mode: tree/catalog/file-meta/recent read from index.
	f.cfg.FileInfo.Mode = model.FileInfoIndexed
	f.content.Cache.Clear()
	f.content.Cache.Bump("branch:" + BranchFullName("alice", "docs", "master"))
	f.content.Cache.Bump("global")
	nodes, _ = f.content.Tree("alice", "docs", "master", "")
	foundGuide := false
	for _, n := range nodes {
		if n.Name == "guide.md" {
			foundGuide = true
			if n.Meta.User != "Alice" || n.Meta.Message != "update guide" || n.Meta.Date == "" {
				t.Errorf("indexed tree meta wrong: %+v", n.Meta)
			}
		}
	}
	if !foundGuide {
		t.Fatal("guide.md missing")
	}
	items, err = f.content.FileMeta("alice", "docs", "master", []string{"guide.md", "index.md"})
	if err != nil || len(items) != 2 {
		t.Fatalf("file-meta indexed: %+v %v", items, err)
	}
	if items[0].Meta.Message != "update guide" || items[1].Meta.User != "Bob" {
		t.Errorf("indexed file-meta wrong: %+v", items)
	}
	// Validation: >50 paths rejected.
	tooMany := make([]string, 51)
	for i := range tooMany {
		tooMany[i] = "a" + string(rune('a'+i%26)) + ".md"
	}
	if _, err := f.content.FileMeta("alice", "docs", "master", tooMany); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf(">50 paths should fail: %v", err)
	}
	recent, err = f.content.RecentUpdates("alice", "docs", "master", 10)
	if err != nil || len(recent) != 2 || recent[0].Path != "guide.md" || recent[1].Path != "index.md" {
		t.Errorf("recent updates wrong: %+v %v", recent, err)
	}
	// Catalog carries meta resolved from the index across multiple directories.
	_ = f.st.UpsertFileMeta("alice", "docs", "master", []store.FileMetaRecord{
		{Path: "sub/page.md", CommitHash: "c3", Author: "Carol", Date: "2026-12-16T09:00:00Z", Message: "update page"},
		{Path: "sub/deep.txt", CommitHash: "c4", Author: "Dave", Date: "2026-12-15T09:00:00Z", Message: "update deep"},
	})
	cat, err := f.content.Catalog("alice", "docs", "master")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	var findMeta func(items []model.CatalogNode, name string) (model.FileMeta, bool)
	findMeta = func(items []model.CatalogNode, name string) (model.FileMeta, bool) {
		for _, n := range items {
			if n.Type == "dir" {
				if m, ok := findMeta(n.Children, name); ok {
					return m, true
				}
			} else if n.Name == name {
				return n.Meta, true
			}
		}
		return model.FileMeta{}, false
	}
	wantCatalogMeta := map[string]struct {
		user string
		msg  string
	}{
		"guide.md": {"Alice", "update guide"},
		"index.md": {"Bob", "old update"},
		"page.md":  {"Carol", "update page"},
		"deep.txt": {"Dave", "update deep"},
	}
	for name, want := range wantCatalogMeta {
		m, ok := findMeta(cat, name)
		if !ok {
			t.Errorf("catalog missing %s", name)
			continue
		}
		if m.User != want.user || m.Message != want.msg || m.Date == "" {
			t.Errorf("catalog meta for %s = %+v, want user=%s msg=%s", name, m, want.user, want.msg)
		}
	}

	// Lazy mode still reads only the in-memory lazy cache after the single-batch refactor.
	f.cfg.FileInfo.Mode = model.FileInfoLazy
	f.content.Cache.Clear()
	genBranch := &branchInfo{Owner: "alice", Repo: "docs", BranchKey: "master"}
	f.content.Cache.Set(f.content.lazyCacheKey(genBranch, "guide.md"), model.FileMeta{User: "Lazy", Date: "2026-12-14T09:00:00Z", Message: "lazy guide"}, f.content.metaGenKey(genBranch))
	f.content.Cache.Set(f.content.lazyCacheKey(genBranch, "sub/page.md"), model.FileMeta{User: "Lazy", Date: "2026-12-13T09:00:00Z", Message: "lazy page"}, f.content.metaGenKey(genBranch))
	lazyCat, err := f.content.Catalog("alice", "docs", "master")
	if err != nil {
		t.Fatalf("lazy catalog: %v", err)
	}
	if m, ok := findMeta(lazyCat, "guide.md"); !ok || m.Message != "lazy guide" {
		t.Errorf("lazy catalog guide meta = %+v ok=%v", m, ok)
	}
	if m, ok := findMeta(lazyCat, "page.md"); !ok || m.Message != "lazy page" {
		t.Errorf("lazy catalog page meta = %+v ok=%v", m, ok)
	}
	if m, ok := findMeta(lazyCat, "index.md"); !ok || m.Date != "" {
		t.Errorf("lazy catalog index meta should be empty: %+v ok=%v", m, ok)
	}

	// Deploy status.
	if st := f.content.DeployStatus("alice", "docs", "master"); st.State != "idle" {
		t.Errorf("expected idle: %+v", st)
	}
	cred := &model.PlatformCredential{ID: "cred_d", Platform: "gitea", BaseURL: "https://git.local", AuthType: "token", SecretEnc: "enc", Name: "d", OwnerUserID: f.actor.ID}
	_ = f.st.CreateCredential(cred)
	binding := &model.RepositoryBinding{ID: "bind_d", CredentialID: cred.ID, Owner: "alice", Repo: "docs", Branch: "master", BranchKey: "master", Enabled: true, OwnerUserID: f.actor.ID}
	_ = f.st.CreateBinding(binding)
	task := &model.DeployTask{ID: "task_d", RepositoryBindingID: binding.ID, Status: model.TaskQueued, Event: "push", Branch: "master"}
	if err := f.st.CreateDeployTask(task); err != nil {
		t.Fatal(err)
	}
	if st := f.content.DeployStatus("alice", "docs", "master"); st.State != "queued" || st.Task == nil || st.Task.ID != "task_d" {
		t.Errorf("queued status wrong: %+v", st)
	}
	_, _ = f.st.ClaimTask("task_d")
	if st := f.content.DeployStatus("alice", "docs", "master"); st.State != "running" {
		t.Errorf("running status wrong: %+v", st)
	}
}

func TestValidateContentRelPath(t *testing.T) {
	valid := []string{"", "a.md", "sub/page.md", ".assets/x.png", "中文 文件.md"}
	for _, p := range valid {
		if _, err := ValidateContentRelPath(p, true); err != nil {
			t.Errorf("valid path %q rejected: %v", p, err)
		}
	}
	invalid := []string{"../x", "/", "a/../b", ".hidden", "sub/.hidden/x", "gitage.config.json", "gitage.push.json", ".git/config", "#pending#/x", ".staging/x", "a\\b", "a//b"}
	for _, p := range invalid {
		if _, err := ValidateContentRelPath(p, true); err == nil {
			t.Errorf("invalid path %q accepted", p)
		}
	}
	if _, err := ValidateContentRelPath("", false); err == nil {
		t.Error("empty should be rejected when allowEmpty=false")
	}
}

func TestContentConfigPathTraversalRejected(t *testing.T) {
	f := setupContentFixture(t)
	root := f.cfg.Paths.ProjectRoot
	branchDir := filepath.Join(root, "alice", "evil", "master")
	// Sibling directory outside the branch directory but inside the repo directory.
	writeFile(t, filepath.Join(root, "alice", "evil", "secret", "leak.md"), "# secret")
	writeFile(t, filepath.Join(branchDir, "gitage.config.json"), `{"type":"markdown","path":"../secret","index":"../secret/leak.md"}`)
	writeFile(t, filepath.Join(branchDir, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "evil"))
	writeFile(t, filepath.Join(branchDir, "docs", "index.md"), "# Safe Home")
	writeFile(t, filepath.Join(branchDir, "docs", "visible.md"), "# Visible")

	ov, err := f.content.Overview("alice", "evil", "master")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.PageConfig.ContentRoot != "docs" || ov.PageConfig.Path != "docs" {
		t.Fatalf("traversal path should fall back to docs, got %+v", ov.PageConfig)
	}
	if ov.PageConfig.Index != "index.md" || !ov.PageConfig.HasIndex {
		t.Fatalf("traversal index should fall back to default index.md, got %+v", ov.PageConfig)
	}

	cat, err := f.content.Catalog("alice", "evil", "master")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	seen := map[string]bool{}
	var walkCat func([]model.CatalogNode)
	walkCat = func(items []model.CatalogNode) {
		for _, n := range items {
			seen[n.Name] = true
			walkCat(n.Children)
		}
	}
	walkCat(cat)
	if seen["leak.md"] || seen["secret"] {
		t.Fatalf("catalog leaked files outside content root: %+v", seen)
	}
	if !seen["visible.md"] {
		t.Fatalf("catalog should include fallback docs content: %+v", seen)
	}
	res, err := f.content.SearchFiles("alice", "evil", "master", "leak", 10)
	if err != nil || res.Total != 0 {
		t.Fatalf("search must not see files outside content root: %+v err=%v", res, err)
	}
	tree, err := f.content.Tree("alice", "evil", "master", "")
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	for _, n := range tree {
		if n.Name == "leak.md" || n.Name == "secret" {
			t.Fatalf("tree leaked outside content root: %+v", tree)
		}
	}
}

func TestContentDataAndReposDirsVisibleInsideContent(t *testing.T) {
	f := setupContentFixture(t)
	dir := filepath.Join(f.cfg.Paths.ProjectRoot, "alice", "folders", "master")
	writeFile(t, filepath.Join(dir, "gitage.config.json"), `{"path":"docs"}`)
	writeFile(t, filepath.Join(dir, "gitage.push.json"), pushJSON("2026-12-17T08:00:00Z", "folders"))
	writeFile(t, filepath.Join(dir, "docs", "data", "dataset.md"), "# Data")
	writeFile(t, filepath.Join(dir, "docs", "repos", "list.md"), "# Repos")

	nodes, err := f.content.Tree("alice", "folders", "master", "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, n := range nodes {
		seen[n.Name] = true
	}
	if !seen["data"] || !seen["repos"] {
		t.Fatalf("content dirs named data/repos should be listed in Tree: %+v", nodes)
	}
	res, err := f.content.SearchFiles("alice", "folders", "master", "dataset", 10)
	if err != nil || res.Total != 1 || res.Items[0].Path != "data/dataset.md" {
		t.Fatalf("search should find files under data dir: %+v err=%v", res, err)
	}
	cat, err := f.content.Catalog("alice", "folders", "master")
	if err != nil || len(cat) == 0 {
		t.Fatalf("catalog should include data/repos dirs: %+v err=%v", cat, err)
	}
}

func TestRepoURLFromPushSanitized(t *testing.T) {
	good := map[string]any{"repository": map[string]any{"html_url": "https://git.example.com/o/r/"}}
	if got := repoURLFromPush(good); got != "https://git.example.com/o/r" {
		t.Fatalf("valid repo url should be trimmed: %q", got)
	}
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,<script>", "//evil.example/x", "/relative/path", "ftp://host/r", "  "} {
		push := map[string]any{"repository": map[string]any{"html_url": bad}}
		if got := repoURLFromPush(push); got != "" {
			t.Errorf("repoURLFromPush(%q) = %q, want empty", bad, got)
		}
	}
}
