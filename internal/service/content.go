package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// refLock is a per-key lock with a reference count used to evict idle entries.
type refLock struct {
	mu   sync.RWMutex
	refs int
}

// PublishLocks provides per-fullName read-write locks shared between content reads and deploys.
type PublishLocks struct {
	mu    sync.Mutex
	locks map[string]*refLock
}

func NewPublishLocks() *PublishLocks {
	return &PublishLocks{locks: map[string]*refLock{}}
}

func (p *PublishLocks) get(name string) *refLock {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.locks == nil {
		p.locks = map[string]*refLock{}
	}
	l, ok := p.locks[name]
	if !ok {
		l = &refLock{}
		p.locks[name] = l
	}
	l.refs++
	return l
}

func (p *PublishLocks) release(name string, l *refLock) {
	p.mu.Lock()
	l.refs--
	if l.refs == 0 && p.locks[name] == l {
		delete(p.locks, name)
	}
	p.mu.Unlock()
}

// Lock acquires the write lock for fullName and returns the unlock function.
func (p *PublishLocks) Lock(name string) func() {
	l := p.get(name)
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		p.release(name, l)
	}
}

// RLock acquires the read lock for fullName and returns the unlock function.
func (p *PublishLocks) RLock(name string) func() {
	l := p.get(name)
	l.mu.RLock()
	return func() {
		l.mu.RUnlock()
		p.release(name, l)
	}
}

// ContentService derives all content views from projects/ and serves them.
type ContentService struct {
	Store    *store.Store
	Cfg      *platform.Config
	Log      *platform.Logger
	Locks    *PublishLocks
	Cache    *store.Cache
	Git      *platform.GitRunner
	indexSem chan struct{}

	worktreeMu sync.Mutex
	worktrees  map[string]*refLock
}

// LockWorktree serializes git operations on one branch's checkout worktree
// (deploy sync/checkout, metadata indexing and lazy git log lookups).
func (c *ContentService) LockWorktree(owner, repo, branchKey string) func() {
	full := BranchFullName(owner, repo, branchKey)
	c.worktreeMu.Lock()
	if c.worktrees == nil {
		c.worktrees = map[string]*refLock{}
	}
	m, ok := c.worktrees[full]
	if !ok {
		m = &refLock{}
		c.worktrees[full] = m
	}
	m.refs++
	c.worktreeMu.Unlock()
	m.mu.Lock()
	return func() {
		m.mu.Unlock()
		c.releaseWorktreeRef(full, m)
	}
}

// tryLockWorktree acquires the worktree lock only when it is free, so
// best-effort readers (e.g. recent-updates fallback while the background
// indexer holds the worktree) never block request handlers.
func (c *ContentService) tryLockWorktree(owner, repo, branchKey string) (func(), bool) {
	full := BranchFullName(owner, repo, branchKey)
	c.worktreeMu.Lock()
	if c.worktrees == nil {
		c.worktrees = map[string]*refLock{}
	}
	m, ok := c.worktrees[full]
	if !ok {
		m = &refLock{}
		c.worktrees[full] = m
	}
	m.refs++
	c.worktreeMu.Unlock()
	if !m.mu.TryLock() {
		c.releaseWorktreeRef(full, m)
		return nil, false
	}
	return func() {
		m.mu.Unlock()
		c.releaseWorktreeRef(full, m)
	}, true
}

func (c *ContentService) releaseWorktreeRef(full string, m *refLock) {
	c.worktreeMu.Lock()
	m.refs--
	if m.refs == 0 && c.worktrees[full] == m {
		delete(c.worktrees, full)
	}
	c.worktreeMu.Unlock()
}

func NewContentService(st *store.Store, cfg *platform.Config, log *platform.Logger, locks *PublishLocks, cache *store.Cache, git *platform.GitRunner) *ContentService {
	return &ContentService{
		Store:    st,
		Cfg:      cfg,
		Log:      log,
		Locks:    locks,
		Cache:    cache,
		Git:      git,
		indexSem: make(chan struct{}, 4),
	}
}

// BranchFullName returns the canonical full name owner/repo/branchKey.
func BranchFullName(owner, repo, branchKey string) string {
	return owner + "/" + repo + "/" + model.CanonicalBranchKey(branchKey)
}

// BranchDirPath returns the canonical on-disk branch artifact directory.
// Owner is percent-encoded as a single directory segment (subgroup owner
// "group/sub" -> "group%2Fsub") so the layout stays owner/repo/branchKey.
func BranchDirPath(root, owner, repo, branchKey string) string {
	return filepath.Join(root, model.OwnerDirName(owner), repo, model.CanonicalBranchKey(branchKey))
}

// BranchDir returns the canonical on-disk branch artifact directory.
func (c *ContentService) BranchDir(owner, repo, branchKey string) string {
	return BranchDirPath(c.Cfg.Paths.ProjectRoot, owner, repo, branchKey)
}

// ValidateBranchParams validates owner/repo/branchKey path params.
func ValidateBranchParams(owner, repo, branchKey string) error {
	if !model.IsValidOwnerPath(owner) {
		return model.ValidationField("user", "非法的用户名")
	}
	if !model.IsValidOwnerOrRepo(repo) {
		return model.ValidationField("project", "非法的项目名")
	}
	if err := model.ValidateBranchKey(branchKey); err != nil {
		return err
	}
	return nil
}

// BumpBranch invalidates caches for one branch and the global listing.
func (c *ContentService) BumpBranch(owner, repo, branchKey string) {
	full := BranchFullName(owner, repo, branchKey)
	c.Cache.Bump("global", "branch:"+full, "meta:"+full)
}

// BumpGlobal invalidates the global listing and all branch caches.
func (c *ContentService) BumpGlobal() {
	c.Cache.Bump("global")
}

// normalizeConfigPath normalizes a branch-relative path from gitage.config.*.
// The second result is false when the path is unsafe (absolute, traversal, hidden
// or internal segments); callers must then fall back to the default.
func normalizeConfigPath(p string) (string, bool) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.Trim(p, "/")
	if p == "." || p == "" {
		return "", true
	}
	if err := platform.ValidateRelPath(p, false); err != nil {
		return "", false
	}
	if platform.IsDeniedInternalPath(p) {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		if strings.HasPrefix(seg, ".") {
			return "", false
		}
	}
	return p, true
}

// buildPageConfig computes the resolved page config for a branch.
func buildPageConfig(branchDir string, cfg model.BranchConfig) model.PageConfig {
	dirName := "docs"
	if strings.TrimSpace(cfg.Path) != "" {
		if normalized, ok := normalizeConfigPath(cfg.Path); ok {
			dirName = normalized
		}
	}
	pc := model.PageConfig{
		Type:        cfg.Type,
		Path:        dirName,
		Branch:      cfg.Branch,
		Tag:         cfg.Tag,
		Ignore:      cfg.Ignore,
		ContentRoot: dirName,
	}
	if pc.Ignore == nil {
		pc.Ignore = []string{}
	}
	contentAbs := branchDir
	if dirName != "" {
		if safeAbs, err := platform.SafeJoin(branchDir, dirName); err == nil {
			contentAbs = safeAbs
		} else {
			pc.Path = "docs"
			pc.ContentRoot = "docs"
			dirName = "docs"
			contentAbs = filepath.Join(branchDir, "docs")
		}
	}
	indexSet := false
	if strings.TrimSpace(cfg.Index) != "" {
		if idx, ok := normalizeConfigPath(cfg.Index); ok && idx != "" {
			if safeIdx, err := platform.SafeJoin(contentAbs, idx); err == nil {
				pc.Index = idx
				pc.HasIndex = platform.FileExists(safeIdx)
				indexSet = true
			}
		}
	}
	if !indexSet {
		if cfg.Type == "markdown" {
			if platform.FileExists(filepath.Join(contentAbs, "index.md")) {
				pc.Index = "index.md"
				pc.HasIndex = true
			} else if platform.FileExists(filepath.Join(contentAbs, "readme.md")) {
				pc.Index = "readme.md"
				pc.HasIndex = true
			} else {
				pc.Index = "index.md"
				pc.HasIndex = false
			}
		} else {
			pc.Index = "index.html"
			pc.HasIndex = platform.FileExists(filepath.Join(contentAbs, "index.html"))
		}
	}
	return pc
}

type branchInfo struct {
	Owner       string
	Repo        string
	BranchKey   string
	Branch      string
	PurgeKey    string
	Dir         string
	ContentRoot string // branch-relative slash path ("" = branch root)
	ContentAbs  string
	Config      model.BranchConfig
	Page        model.PageConfig
	Push        map[string]any
	UpdatedAt   time.Time
	Readme      string
}

func (bi *branchInfo) fullName() string {
	return BranchFullName(bi.Owner, bi.Repo, bi.BranchKey)
}

func readPushPayload(dir string) (map[string]any, error) {
	data, err := os.ReadFile(filepath.Join(dir, "gitage.push.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("gitage.push.json 不存在")
		}
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("gitage.push.json 内容为空")
	}
	return obj, nil
}

func findReadme(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		if strings.HasPrefix(strings.ToLower(name), "readme") {
			return name
		}
	}
	return ""
}

func updatedAtFromPush(push map[string]any, fallback time.Time) time.Time {
	if repo, ok := push["repository"].(map[string]any); ok {
		for _, key := range []string{"updated_at", "pushed_at", "created_at"} {
			if s, ok := repo[key].(string); ok {
				if t := model.ParseTime(s); !t.IsZero() {
					return t
				}
			}
		}
	}
	if s, ok := push["head_commit"].(map[string]any); ok {
		if ts, ok := s["timestamp"].(string); ok {
			if t := model.ParseTime(ts); !t.IsZero() {
				return t
			}
		}
	}
	return fallback
}

// sanitizeRepoURL accepts only absolute http(s) URLs. Push payloads are
// repository-supplied, so other schemes (e.g. javascript:) are dropped before
// they reach branch/edit links rendered in the UI.
func sanitizeRepoURL(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return ""
	}
	return s
}

func repoURLFromPush(push map[string]any) string {
	if repo, ok := push["repository"].(map[string]any); ok {
		if s, ok := repo["html_url"].(string); ok {
			return sanitizeRepoURL(s)
		}
		if s, ok := repo["url"].(string); ok {
			return sanitizeRepoURL(s)
		}
	}
	return ""
}

// pushLooksGitLab reports whether a normalized push payload carries GitLab characteristics.
func pushLooksGitLab(push map[string]any) bool {
	if push == nil {
		return false
	}
	for _, key := range []string{"project", "object_kind"} {
		if _, ok := push[key]; ok {
			return true
		}
	}
	if repo, ok := push["repository"].(map[string]any); ok {
		for _, key := range []string{"path_with_namespace", "namespace", "web_url", "visibility"} {
			if _, ok := repo[key]; ok {
				return true
			}
		}
		// Legacy GitLab normalization copied web_url into website, matching html_url.
		if htmlURL, _ := repo["html_url"].(string); htmlURL != "" {
			if website, _ := repo["website"].(string); website != "" && strings.TrimRight(website, "/") == strings.TrimRight(htmlURL, "/") {
				return true
			}
		}
	}
	return false
}

// detectPushPlatform resolves the hosting platform for a deployed push payload.
// An explicit gitage_platform marker wins; otherwise infer from the repository URL
// and payload shape (legacy deployments predate the marker). When the platform
// cannot be determined reliably, "" is returned so callers avoid emitting wrong
// Gitea-specific URLs and let the UI fall back to repoUrl.
func detectPushPlatform(push map[string]any, repoURL string) string {
	if p, ok := push["gitage_platform"].(string); ok {
		p = strings.ToLower(strings.TrimSpace(p))
		if model.ValidPlatform(p) {
			return p
		}
	}
	if repoURL != "" {
		host := ""
		if u, err := url.Parse(repoURL); err == nil && u.Host != "" {
			host = strings.ToLower(u.Host)
		} else {
			host = strings.ToLower(repoURL)
		}
		if strings.Contains(host, "github.com") {
			return model.PlatformGitHub
		}
		if strings.Contains(host, "gitlab") {
			return model.PlatformGitLab
		}
		if strings.Contains(host, "gogs") {
			return model.PlatformGogs
		}
		if strings.Contains(host, "gitea") {
			return model.PlatformGitea
		}
	}
	if pushLooksGitLab(push) {
		return model.PlatformGitLab
	}
	return ""
}

// encodePathSegments percent-encodes each slash-separated segment while preserving '/'.
func encodePathSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// encodeBranchPath percent-encodes each slash-separated branch segment while preserving '/'.
func encodeBranchPath(branch string) string {
	return encodePathSegments(branch)
}

// repoURLFromBinding derives the repository browser URL from the binding's
// credential base URL and owner/repo. It is used when the stored push payload
// has no repository.html_url (for example manual deployments).
func repoURLFromBinding(baseURL, owner, repo string) string {
	base := sanitizeRepoURL(baseURL)
	if base == "" || owner == "" || repo == "" {
		return ""
	}
	return base + "/" + encodePathSegments(owner) + "/" + encodePathSegments(repo)
}

func branchURLFor(platformName, repoURL, branch string) string {
	if repoURL == "" {
		return ""
	}
	encoded := encodeBranchPath(branch)
	switch platformName {
	case model.PlatformGogs:
		return repoURL + "/src/" + encoded
	case model.PlatformGitLab:
		return repoURL + "/-/tree/" + encoded
	case model.PlatformGitHub:
		return repoURL + "/tree/" + encoded
	case model.PlatformGitea:
		return repoURL + "/src/branch/" + encoded
	default:
		return ""
	}
}

func editURLBaseFor(platformName, repoURL, branch, contentRoot string) string {
	if repoURL == "" {
		return ""
	}
	encoded := encodeBranchPath(branch)
	var base string
	switch platformName {
	case model.PlatformGitLab:
		base = repoURL + "/-/edit/" + encoded + "/"
	case model.PlatformGitHub:
		base = repoURL + "/edit/" + encoded + "/"
	case model.PlatformGitea, model.PlatformGogs:
		base = repoURL + "/_edit/" + encoded + "/"
	default:
		return ""
	}
	if contentRoot != "" {
		base += encodePathSegments(contentRoot) + "/"
	}
	return base
}

// loadBranch loads branch info from disk (no cache).
func (c *ContentService) loadBranch(owner, repo, branchKey string) (*branchInfo, error) {
	canonicalKey, branch, ok := model.NormalizeBranchKey(branchKey)
	if !ok {
		return nil, model.ValidationField("branch", "非法的分支标识")
	}
	if err := ValidateBranchParams(owner, repo, canonicalKey); err != nil {
		return nil, err
	}
	branchKey = canonicalKey
	dir := c.BranchDir(owner, repo, branchKey)
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return nil, model.ErrNotFound("项目分支不存在")
	}
	push, err := readPushPayload(dir)
	if err != nil {
		return nil, model.ErrNotFound("项目分支尚未完成部署")
	}
	// When gitage.config.* is absent (or unparseable), use the runtime
	// default content config template.
	cfg := c.Cfg.DefaultBranchConfig()
	if parsed, fileName, found, perr := ReadBranchConfigDir(dir); perr != nil {
		if c.Log != nil {
			c.Log.ForComponent(componentContent).Warn("分支内容配置解析失败，使用默认配置模板",
				"event", "content.config_parse_failed",
				"branch", owner+"/"+repo+"/"+branchKey,
				"file", fileName,
				"error", platform.ErrorString(perr),
			)
		}
	} else if found {
		cfg = parsed
	}
	page := buildPageConfig(dir, cfg)
	contentAbs := dir
	if page.ContentRoot != "" {
		if safeAbs, err := platform.SafeJoin(dir, page.ContentRoot); err == nil {
			contentAbs = safeAbs
		} else {
			page.ContentRoot = ""
			page.Path = ""
			contentAbs = dir
		}
	}
	updated := updatedAtFromPush(push, st.ModTime().UTC())
	return &branchInfo{
		Owner:       owner,
		Repo:        repo,
		BranchKey:   branchKey,
		Branch:      branch,
		Dir:         dir,
		ContentRoot: page.ContentRoot,
		ContentAbs:  contentAbs,
		Config:      cfg,
		Page:        page,
		Push:        push,
		UpdatedAt:   updated,
		Readme:      findReadme(dir),
	}, nil
}

// Overview returns the branch overview DTO.
func (c *ContentService) Overview(owner, repo, branchKey string) (*model.BranchOverview, error) {
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	return c.overviewFromInfo(bi), nil
}

func (c *ContentService) overviewFromInfo(bi *branchInfo) *model.BranchOverview {
	repoURL := repoURLFromPush(bi.Push)
	platformName := ""
	credentialBaseURL := ""
	// Prefer the real platform from the repository binding/credential; fall back
	// to the push marker/heuristics for legacy deployments without a binding.
	if c.Store != nil {
		if p, base, err := c.Store.BindingSourceForBranch(bi.Owner, bi.Repo, bi.BranchKey); err == nil {
			if model.ValidPlatform(p) {
				platformName = p
			}
			credentialBaseURL = base
		}
	}
	if platformName == "" {
		platformName = detectPushPlatform(bi.Push, repoURL)
	}
	if repoURL == "" {
		// Manual deployments and legacy payloads may lack repository.html_url;
		// derive it from the bound credential so source/edit links still work.
		repoURL = repoURLFromBinding(credentialBaseURL, bi.Owner, bi.Repo)
	}
	return &model.BranchOverview{
		Owner:       bi.Owner,
		Repo:        bi.Repo,
		Branch:      bi.Branch,
		BranchKey:   bi.BranchKey,
		Config:      bi.Config,
		Push:        bi.Push,
		PageConfig:  bi.Page,
		Readme:      bi.Readme,
		RepoURL:     repoURL,
		BranchURL:   branchURLFor(platformName, repoURL, bi.Branch),
		EditURLBase: editURLBaseFor(platformName, repoURL, bi.Branch, bi.ContentRoot),
		UpdatedAt:   bi.UpdatedAt,
	}
}

// ---- Listing / snapshot ----

type listingSnapshot struct {
	Projects []model.ProjectItem
	Users    map[string]bool
}

// isInternalName reports whether a top-level directory name under project_root
// belongs to Gitage internals (owner/repo/branch scanning).
func isInternalName(name string) bool {
	if name == "" {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "#pending#", ".staging", "data", "repos":
		return true
	}
	return false
}

// isHiddenContentEntry reports whether an entry inside a branch/content tree is
// hidden or internal. Unlike isInternalName it does not reserve ordinary names
// such as "data" or "repos", which are legitimate folders inside documentation.
func isHiddenContentEntry(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "#pending#", ".staging":
		return true
	}
	return false
}

func (c *ContentService) buildSnapshot() *listingSnapshot {
	snap := &listingSnapshot{Users: map[string]bool{}}
	root := c.Cfg.Paths.ProjectRoot
	owners, err := os.ReadDir(root)
	if err != nil {
		if c.Log != nil {
			c.Log.ForComponent(componentContent).Warn("扫描项目目录失败",
				"event", "content.scan_failed",
				"root", root,
				"error", platform.ErrorString(err),
			)
		}
		return snap
	}
	for _, oe := range owners {
		if !oe.IsDir() || isInternalName(oe.Name()) {
			continue
		}
		owner, ok := model.DecodePathSegment(oe.Name())
		if !ok || !model.IsValidOwnerPath(owner) || model.OwnerDirName(owner) != oe.Name() {
			continue
		}
		ownerDir := filepath.Join(root, oe.Name())
		repos, err := os.ReadDir(ownerDir)
		if err != nil {
			continue
		}
		anyBranch := false
		for _, re := range repos {
			if !re.IsDir() || isInternalName(re.Name()) {
				continue
			}
			repo := re.Name()
			repoDir := filepath.Join(ownerDir, repo)
			branches, err := os.ReadDir(repoDir)
			if err != nil {
				continue
			}
			for _, be := range branches {
				if !be.IsDir() || isInternalName(be.Name()) {
					continue
				}
				branchKey, branch, ok := model.NormalizeBranchKey(be.Name())
				if !ok || be.Name() != branchKey {
					continue
				}
				dir := filepath.Join(repoDir, be.Name())
				push, err := readPushPayload(dir)
				if err != nil {
					if c.Log != nil {
						c.Log.ForComponent(componentContent).Warn("跳过无法读取 gitage.push.json 的分支",
							"event", "content.push_parse_failed",
							"path", dir,
							"error", platform.ErrorString(err),
						)
					}
					continue
				}
				st, err := os.Stat(dir)
				if err != nil {
					continue
				}
				item := model.ProjectItem{
					Owner:     owner,
					Repo:      repo,
					Branch:    branch,
					BranchKey: branchKey,
					Push:      push,
					Readme:    findReadme(dir),
					UpdatedAt: updatedAtFromPush(push, st.ModTime().UTC()),
				}
				snap.Projects = append(snap.Projects, item)
				anyBranch = true
			}
		}
		if anyBranch {
			snap.Users[owner] = true
		}
	}
	return snap
}

func (c *ContentService) snapshot() *listingSnapshot {
	if v, ok := c.Cache.Get("listing"); ok {
		if s, ok := v.(*listingSnapshot); ok {
			return s
		}
	}
	snap := c.buildSnapshot()
	c.Cache.Set("listing", snap, "global")
	return snap
}

// RebuildIndex clears derived caches and re-scans.
func (c *ContentService) RebuildIndex() (projects, branches int, err error) {
	start := time.Now()
	c.Log.ForComponent(componentContent).Info("开始重建内容索引",
		"event", "content.rebuild_start",
	)
	c.Cache.Clear()
	c.Cache.Bump("global")
	snap := c.snapshot()
	projectsSet := map[string]bool{}
	for _, p := range snap.Projects {
		projectsSet[p.Owner+"/"+p.Repo] = true
	}
	projects, branches = len(projectsSet), len(snap.Projects)
	c.Log.ForComponent(componentContent).Info("内容索引重建完成",
		"event", "content.rebuild_complete",
		"projects", projects,
		"branches", branches,
		"durationMs", time.Since(start).Milliseconds(),
	)
	return projects, branches, nil
}

// ListProjects returns paginated project branch items (anonymous viewer).
func (c *ContentService) ListProjects(user, sortBy string, page, pageSize int) ([]model.ProjectItem, int, error) {
	return c.ListProjectsFor(nil, user, sortBy, page, pageSize)
}

// ListProjectsFor returns paginated project branch items visible to viewer.
func (c *ContentService) ListProjectsFor(viewer *model.User, user, sortBy string, page, pageSize int) ([]model.ProjectItem, int, error) {
	snap := c.snapshot()
	checker := c.visibilityChecker()
	items := make([]model.ProjectItem, 0, len(snap.Projects))
	for _, p := range snap.Projects {
		if user != "" && p.Owner != user {
			continue
		}
		if !checker.allows(viewer, p.Owner, p.Repo, p.BranchKey) {
			continue
		}
		items = append(items, p)
	}
	switch sortBy {
	case "name":
		sort.SliceStable(items, func(i, j int) bool {
			a := strings.ToLower(items[i].Owner + "/" + items[i].Repo + "/" + items[i].Branch)
			b := strings.ToLower(items[j].Owner + "/" + items[j].Repo + "/" + items[j].Branch)
			return a < b
		})
	default: // updatedAt
		sort.SliceStable(items, func(i, j int) bool {
			if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
				return items[i].UpdatedAt.After(items[j].UpdatedAt)
			}
			return strings.ToLower(items[i].Owner+"/"+items[i].Repo) < strings.ToLower(items[j].Owner+"/"+items[j].Repo)
		})
	}
	return paginate(items, page, pageSize)
}

func paginate[T any](items []T, page, pageSize int) ([]T, int, error) {
	total := len(items)
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	start := (page - 1) * pageSize
	if start >= total {
		return []T{}, total, nil
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return items[start:end], total, nil
}

// UserProjects returns project branch items for a user (404 if user has no projects).
func (c *ContentService) UserProjects(user string, page, pageSize int) ([]model.ProjectItem, int, error) {
	return c.UserProjectsFor(nil, user, page, pageSize)
}

// UserProjectsFor returns project branch items for a user visible to viewer.
func (c *ContentService) UserProjectsFor(viewer *model.User, user string, page, pageSize int) ([]model.ProjectItem, int, error) {
	snap := c.snapshot()
	checker := c.visibilityChecker()
	items := make([]model.ProjectItem, 0)
	for _, p := range snap.Projects {
		if p.Owner == user && checker.allows(viewer, p.Owner, p.Repo, p.BranchKey) {
			items = append(items, p)
		}
	}
	if len(items) == 0 && !snap.Users[user] {
		return nil, 0, model.ErrNotFound("用户不存在")
	}
	if len(items) == 0 {
		// User exists on disk but every branch is hidden from this viewer:
		// return an empty list instead of leaking existence via 404/403.
		return []model.ProjectItem{}, 0, nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
			return items[i].UpdatedAt.After(items[j].UpdatedAt)
		}
		return strings.ToLower(items[i].Repo+"/"+items[i].Branch) < strings.ToLower(items[j].Repo+"/"+items[j].Branch)
	})
	return paginate(items, page, pageSize)
}

// ---- Path validation helpers ----

var reservedArtifactNames = map[string]bool{
	"gitage.config.json": true,
	"gitage.config.yml":  true,
	"gitage.config.yaml": true,
	"gitage.config.toml": true,
	"gitage.push.json":   true,
}

// ValidateContentRelPath validates a path relative to the content root.
func ValidateContentRelPath(p string, allowEmpty bool) (string, error) {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "/") {
		return "", model.ValidationField("path", "路径不能是绝对路径")
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		if allowEmpty {
			return "", nil
		}
		return "", model.ValidationField("path", "路径不能为空")
	}
	if err := platform.ValidateRelPath(p, false); err != nil {
		return "", err
	}
	if platform.IsDeniedInternalPath(p) {
		return "", model.ValidationField("path", "禁止访问内部路径")
	}
	segments := strings.Split(p, "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, ".") {
			if i == 0 && seg == ".assets" {
				continue
			}
			return "", model.ValidationField("path", "禁止访问隐藏文件")
		}
		if reservedArtifactNames[seg] {
			return "", model.ValidationField("path", "禁止访问内部配置文件")
		}
	}
	return p, nil
}

func (c *ContentService) contentAbsFor(bi *branchInfo, rel string) (string, error) {
	rel, err := ValidateContentRelPath(rel, true)
	if err != nil {
		return "", err
	}
	full := bi.ContentRoot
	if rel != "" {
		if full != "" {
			full = full + "/" + rel
		} else {
			full = rel
		}
	}
	if full == "" {
		return bi.Dir, nil
	}
	return platform.SafeJoin(bi.Dir, full)
}

// ---- Tree ----

// Tree lists a directory relative to the content root.
func (c *ContentService) Tree(owner, repo, branchKey, relPath string) ([]model.TreeNode, error) {
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	rel, err := ValidateContentRelPath(relPath, true)
	if err != nil {
		return nil, err
	}
	full := bi.fullName()
	cacheKey := "tree|" + full + "|" + rel
	if v, ok := c.Cache.Get(cacheKey); ok {
		if nodes, ok := v.([]model.TreeNode); ok {
			return nodes, nil
		}
	}
	unlock := c.Locks.RLock(full)
	defer unlock()
	abs, err := c.contentAbsFor(bi, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return nil, model.ErrNotFound("目录不存在")
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	var dirs, files []model.TreeNode
	var filePaths []string
	for _, e := range entries {
		name := e.Name()
		if isHiddenContentEntry(name) || reservedArtifactNames[name] {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		// Skip symlinks for safety.
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, model.TreeNode{
				Name: name, Path: childRel, Type: "dir", PreviewType: model.PreviewDownload,
			})
			continue
		}
		ext := platform.ExtOf(name)
		pt := platform.PreviewTypeOf(ext)
		files = append(files, model.TreeNode{
			Name:        name,
			Path:        childRel,
			Type:        "file",
			Ext:         ext,
			Size:        info.Size(),
			IsImage:     platform.IsImageExt(ext),
			IsSvg:       platform.IsSvgExt(ext),
			PreviewType: pt,
		})
		filePaths = append(filePaths, childRel)
	}
	sort.SliceStable(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	sort.SliceStable(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
	nodes := append(dirs, files...)
	c.fillMeta(bi, nodes, filePaths)
	c.Cache.Set(cacheKey, nodes, "branch:"+full)
	return nodes, nil
}

// ---- Catalog ----

// Catalog builds the markdown catalog tree for the content root.
func (c *ContentService) Catalog(owner, repo, branchKey string) ([]model.CatalogNode, error) {
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	full := bi.fullName()
	cacheKey := "catalog|" + full
	if v, ok := c.Cache.Get(cacheKey); ok {
		if nodes, ok := v.([]model.CatalogNode); ok {
			return nodes, nil
		}
	}
	unlock := c.Locks.RLock(full)
	defer unlock()
	if !platform.DirExists(bi.ContentAbs) {
		return []model.CatalogNode{}, nil
	}
	counter := 0
	var filePaths []string
	rawNodes := c.buildCatalog(bi.ContentAbs, "", 0, &counter, &filePaths)
	nodes := c.materializeCatalog(rawNodes, c.resolveMeta(bi, filePaths))
	if nodes == nil {
		nodes = []model.CatalogNode{}
	}
	c.Cache.Set(cacheKey, nodes, "branch:"+full)
	return nodes, nil
}

const catalogMaxNodes = 20000

type rawCatalogNode struct {
	node     model.CatalogNode
	filePath string
	children []rawCatalogNode
}

// buildCatalog walks the content tree once, building node shells and collecting
// every catalog file's relative path so metadata can be resolved in a single batch.
func (c *ContentService) buildCatalog(dirAbs, relPrefix string, depth int, counter *int, allFilePaths *[]string) []rawCatalogNode {
	if depth > 32 || *counter > catalogMaxNodes {
		return nil
	}
	entries, err := os.ReadDir(dirAbs)
	if err != nil {
		return nil
	}
	type rawItem struct {
		name  string
		isDir bool
		ext   string
		rel   string
		abs   string
	}
	var dirEntries, fileEntries []rawItem
	for _, e := range entries {
		name := e.Name()
		if isHiddenContentEntry(name) || strings.HasSuffix(name, ".assets") || reservedArtifactNames[name] {
			continue
		}
		rel := name
		if relPrefix != "" {
			rel = relPrefix + "/" + name
		}
		abs := filepath.Join(dirAbs, name)
		if e.IsDir() {
			dirEntries = append(dirEntries, rawItem{name: name, isDir: true, rel: rel, abs: abs})
			continue
		}
		ext := platform.ExtOf(name)
		if !platform.CatalogIncluded(ext) {
			continue
		}
		fileEntries = append(fileEntries, rawItem{name: name, ext: ext, rel: rel, abs: abs})
	}
	sort.SliceStable(dirEntries, func(i, j int) bool { return strings.ToLower(dirEntries[i].name) < strings.ToLower(dirEntries[j].name) })
	sort.SliceStable(fileEntries, func(i, j int) bool {
		return strings.ToLower(fileEntries[i].name) < strings.ToLower(fileEntries[j].name)
	})
	var out []rawCatalogNode
	for _, d := range dirEntries {
		children := c.buildCatalog(d.abs, d.rel, depth+1, counter, allFilePaths)
		if len(children) == 0 {
			continue
		}
		*counter++
		out = append(out, rawCatalogNode{
			node:     model.CatalogNode{Type: "dir", Name: d.name},
			children: children,
		})
	}
	for _, f := range fileEntries {
		*counter++
		*allFilePaths = append(*allFilePaths, f.rel)
		out = append(out, rawCatalogNode{
			node:     model.CatalogNode{Type: "file", Name: f.name, Ext: f.ext, File: encodeURIPath(f.rel)},
			filePath: f.rel,
		})
	}
	return out
}

func (c *ContentService) materializeCatalog(items []rawCatalogNode, metas map[string]model.FileMeta) []model.CatalogNode {
	if len(items) == 0 {
		return nil
	}
	out := make([]model.CatalogNode, len(items))
	for i := range items {
		out[i] = items[i].node
		if items[i].node.Type == "dir" {
			out[i].Children = c.materializeCatalog(items[i].children, metas)
			continue
		}
		if m, ok := metas[items[i].filePath]; ok {
			out[i].Meta = m
		}
	}
	return out
}

// ---- File name search ----

// SearchItem is one file matched by filename search.
type SearchItem struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Dir         string `json:"dir"`
	Ext         string `json:"ext"`
	PreviewType string `json:"previewType"`
}

// SearchResult is the JSON response of filename search.
type SearchResult struct {
	Items     []SearchItem `json:"items"`
	Total     int          `json:"total"`
	Truncated bool         `json:"truncated"`
}

type contentFileEntry struct {
	path        string
	name        string
	dir         string
	ext         string
	previewType string
}

func skipSearchEntry(name string) bool {
	if name == "" || isHiddenContentEntry(name) || strings.HasSuffix(name, ".assets") || reservedArtifactNames[name] {
		return true
	}
	return false
}

// contentFiles returns all searchable files under the content root, cached per branch generation.
func (c *ContentService) contentFiles(bi *branchInfo) []contentFileEntry {
	full := bi.fullName()
	cacheKey := "searchfiles|" + full + "|" + bi.ContentRoot
	if v, ok := c.Cache.Get(cacheKey); ok {
		if files, ok := v.([]contentFileEntry); ok {
			return files
		}
	}
	unlock := c.Locks.RLock(full)
	defer unlock()
	files := make([]contentFileEntry, 0)
	if platform.DirExists(bi.ContentAbs) {
		_ = filepath.WalkDir(bi.ContentAbs, func(abs string, d os.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if abs == bi.ContentAbs {
				return nil
			}
			name := d.Name()
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if skipSearchEntry(name) {
					return filepath.SkipDir
				}
				return nil
			}
			if skipSearchEntry(name) {
				return nil
			}
			rel, err := filepath.Rel(bi.ContentAbs, abs)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			valid, err := ValidateContentRelPath(rel, false)
			if err != nil {
				return nil
			}
			ext := platform.ExtOf(valid)
			dir := path.Dir(valid)
			if dir == "." {
				dir = ""
			}
			files = append(files, contentFileEntry{
				path:        valid,
				name:        path.Base(valid),
				dir:         dir,
				ext:         ext,
				previewType: platform.PreviewTypeOf(ext),
			})
			return nil
		})
	}
	c.Cache.Set(cacheKey, files, "branch:"+full)
	return files
}

// SearchFiles matches files by name (case-insensitive substring) under the content root.
// When q contains "/", the relative path is matched instead of the base name.
func (c *ContentService) SearchFiles(owner, repo, branchKey, q string, limit int) (*SearchResult, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, model.ValidationField("q", "q 参数不能为空")
	}
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	files := c.contentFiles(bi)
	lowerQ := strings.ToLower(q)
	matchPath := strings.Contains(q, "/")
	type matchedFile struct {
		entry  contentFileEntry
		prefix bool
	}
	matches := make([]matchedFile, 0)
	for _, f := range files {
		haystack := strings.ToLower(f.name)
		if matchPath {
			haystack = strings.ToLower(f.path)
		}
		if !strings.Contains(haystack, lowerQ) {
			continue
		}
		matches = append(matches, matchedFile{entry: f, prefix: strings.HasPrefix(haystack, lowerQ)})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].prefix != matches[j].prefix {
			return matches[i].prefix
		}
		pi := strings.ToLower(matches[i].entry.path)
		pj := strings.ToLower(matches[j].entry.path)
		if pi != pj {
			return pi < pj
		}
		return matches[i].entry.path < matches[j].entry.path
	})
	total := len(matches)
	truncated := total > limit
	if len(matches) > limit {
		matches = matches[:limit]
	}
	items := make([]SearchItem, 0, len(matches))
	for _, m := range matches {
		items = append(items, SearchItem{
			Path:        m.entry.path,
			Name:        m.entry.name,
			Dir:         m.entry.dir,
			Ext:         m.entry.ext,
			PreviewType: m.entry.previewType,
		})
	}
	return &SearchResult{Items: items, Total: total, Truncated: truncated}, nil
}

// encodeURIPath mimics JS encodeURI for slash-separated relative paths: keeps '/', encodes spaces/unicode/#/?.
func encodeURIPath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = uriEncodeSegment(part)
	}
	return strings.Join(parts, "/")
}

func uriEncodeSegment(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isURIUnreserved(c) || strings.IndexByte(":@!$&'()*+,;=-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0xf])
		}
	}
	return b.String()
}

func isURIUnreserved(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// ---- File read ----

// FileContentResponse is the JSON response for GET .../file.
type FileContentResponse struct {
	Path        string         `json:"path"`
	Name        string         `json:"name"`
	Ext         string         `json:"ext"`
	Size        int64          `json:"size"`
	PreviewType string         `json:"previewType"`
	Meta        model.FileMeta `json:"meta"`
	Encoding    string         `json:"encoding,omitempty"`
	Content     string         `json:"content,omitempty"`
	RawURL      string         `json:"rawUrl,omitempty"`
}

const maxTextFileSize = 5 << 20

// ReadFile reads file metadata and (for text types) decoded content.
func (c *ContentService) ReadFile(owner, repo, branchKey, relPath string) (*FileContentResponse, error) {
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	rel, err := ValidateContentRelPath(relPath, false)
	if err != nil {
		return nil, err
	}
	unlock := c.Locks.RLock(bi.fullName())
	defer unlock()
	abs, err := c.contentAbsFor(bi, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		return nil, model.ErrNotFound("文件不存在")
	}
	ext := platform.ExtOf(rel)
	pt := platform.PreviewTypeOf(ext)
	resp := &FileContentResponse{
		Path:        rel,
		Name:        path.Base(rel),
		Ext:         ext,
		Size:        st.Size(),
		PreviewType: pt,
	}
	if platform.IsTextPreview(pt) {
		if st.Size() > maxTextFileSize {
			return nil, model.NewError(413, model.CodePayloadTooLarge, "文件过大，无法在线预览，请下载后查看")
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		text, enc := platform.DecodeText(data)
		resp.Content = text
		resp.Encoding = enc
		resp.Meta = c.resolveMeta(bi, []string{rel})[rel]
		return resp, nil
	}
	resp.RawURL = "/raw/" + model.EncodePathSegment(bi.Owner) + "/" + model.EncodePathSegment(bi.Repo) + "/" + bi.BranchKey + "/" + encodeURIPath(rel)
	resp.Meta = c.resolveMeta(bi, []string{rel})[rel]
	return resp, nil
}

// ---- Deploy status ----

// DeployStatus returns the current deploy state for a branch.
func (c *ContentService) DeployStatus(owner, repo, branchKey string) model.DeployStatus {
	if err := ValidateBranchParams(owner, repo, branchKey); err != nil {
		return model.DeployStatus{State: "idle"}
	}
	canonical, _, ok := model.NormalizeBranchKey(branchKey)
	if !ok {
		return model.DeployStatus{State: "idle"}
	}
	branchKey = canonical
	task, err := c.Store.GetActiveTask(owner, repo, branchKey)
	if err != nil || task == nil {
		st := model.DeployStatus{State: "idle"}
		// Include the most recent finished task so the UI can report success/failure
		// when an active deployment transitions to idle.
		if recent, _, lerr := c.Store.ListDeployTasks(store.TaskFilter{
			Owner:     owner,
			Repo:      repo,
			BranchKey: branchKey,
			Page:      1,
			PageSize:  1,
		}); lerr == nil && len(recent) > 0 {
			last := recent[0]
			if last.Status == model.TaskSuccess || last.Status == model.TaskFailed {
				st.LastTask = &last
			}
		}
		return st
	}
	state := "queued"
	if task.Status == model.TaskRunning {
		state = "running"
	}
	return model.DeployStatus{State: state, Task: task}
}

// BranchExists reports whether a branch artifact directory exists.
func (c *ContentService) BranchExists(owner, repo, branchKey string) bool {
	if ValidateBranchParams(owner, repo, branchKey) != nil {
		return false
	}
	canonical, _, ok := model.NormalizeBranchKey(branchKey)
	if !ok {
		return false
	}
	return platform.DirExists(c.BranchDir(owner, repo, canonical))
}

// ReadLock acquires the publish read lock for a branch and returns unlock.
func (c *ContentService) ReadLock(owner, repo, branchKey string) func() {
	return c.Locks.RLock(BranchFullName(owner, repo, branchKey))
}

// RawResolve describes the result of resolving a /raw request path.
type RawResolve struct {
	AbsPath     string
	IsDir       bool
	Rel         string // relative to content root ("" = root)
	ContentRoot string
}

// ResolveRaw resolves a legacy /raw request path. If branchRootFile is true the path is resolved at the branch root (readme exception).
func (c *ContentService) ResolveRaw(owner, repo, branchKey, rawPath string) (*RawResolve, error) {
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	p := strings.TrimPrefix(rawPath, "/")
	// readme exception: branch-root readme.* file
	lower := strings.ToLower(p)
	if !strings.Contains(p, "/") && (lower == "readme.md" || lower == "readme.markdown" || lower == "readme.txt" || lower == "readme.text") {
		abs, err := platform.SafeJoin(bi.Dir, p)
		if err != nil {
			return nil, model.ErrNotFound("文件不存在")
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			return nil, model.ErrNotFound("文件不存在")
		}
		return &RawResolve{AbsPath: abs, IsDir: false, Rel: "", ContentRoot: bi.ContentRoot}, nil
	}
	rel, err := ValidateContentRelPath(p, true)
	if err != nil {
		return nil, model.ErrNotFound("文件不存在")
	}
	abs, err := c.contentAbsFor(bi, rel)
	if err != nil {
		return nil, model.ErrNotFound("文件不存在")
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, model.ErrNotFound("文件不存在")
	}
	return &RawResolve{AbsPath: abs, IsDir: st.IsDir(), Rel: rel, ContentRoot: bi.ContentRoot}, nil
}

// HashFile computes a short content hash (used for tests/etag fallback).
func HashFile(abs string) (string, error) {
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8]), nil
}

var _ fs.FileInfo
