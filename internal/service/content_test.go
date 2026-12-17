package service

import (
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
	return `{"ref":"refs/heads/master","before":"aaa","after":"bbb","commits":[{"id":"bbb","message":"init commit"}],"head_commit":{"id":"bbb","message":"init commit","author":{"name":"Alice"}},"repository":{"name":"docs","full_name":"alice/docs","description":"` + desc + `","html_url":"https://git.local/alice/docs","updated_at":"` + updatedAt + `","owner":{"login":"alice","username":"alice"}},"pusher":{"login":"alice","username":"alice"}}`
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

	// Branch alice/docs/feature~x (feature/x)
	feat := filepath.Join(root, "alice", "docs", "feature~x")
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
	if items[0].Branch != "master" || items[1].Branch != "feature/x" || items[1].BranchKey != "feature~x" {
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
	ov, err := f.content.Overview("alice", "docs", "feature~x")
	if err != nil {
		t.Fatal(err)
	}
	if ov.Branch != "feature/x" || ov.BranchKey != "feature~x" {
		t.Errorf("branch fields: %+v", ov)
	}
	if ov.PageConfig.ContentRoot != "docs" || ov.PageConfig.Type != "" || ov.PageConfig.Index != "index.html" || !ov.PageConfig.HasIndex {
		t.Errorf("page config: %+v", ov.PageConfig)
	}
	if ov.RepoURL != "https://git.local/alice/docs" || ov.EditURLBase != "https://git.local/alice/docs/_edit/feature/x/docs/" {
		t.Errorf("urls: %q %q", ov.RepoURL, ov.EditURLBase)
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
	// Catalog carries meta.
	cat, _ := f.content.Catalog("alice", "docs", "master")
	var findMeta func(items []model.CatalogNode) model.FileMeta
	findMeta = func(items []model.CatalogNode) model.FileMeta {
		for _, n := range items {
			if n.Type == "dir" {
				if m := findMeta(n.Children); m.Date != "" {
					return m
				}
			} else if n.Name == "guide.md" {
				return n.Meta
			}
		}
		return model.FileMeta{}
	}
	if m := findMeta(cat); m.Message != "update guide" {
		t.Errorf("catalog meta missing: %+v", m)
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
