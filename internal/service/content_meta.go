package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// MetaItem is one file-meta API item.
type MetaItem struct {
	Path string         `json:"path"`
	Meta model.FileMeta `json:"meta"`
}

// RecentItem is one recent-updates API item.
type RecentItem struct {
	Path string         `json:"path"`
	Name string         `json:"name"`
	Meta model.FileMeta `json:"meta"`
}

func emptyMeta() model.FileMeta { return model.FileMeta{} }

// resolveMeta returns metadata for tree/catalog rendering without blocking on git.
// - off: empty
// - indexed: SQLite index lookup
// - lazy: in-memory cache only (frontend calls file-meta in batches)
func (c *ContentService) resolveMeta(bi *branchInfo, relPaths []string) map[string]model.FileMeta {
	out := make(map[string]model.FileMeta, len(relPaths))
	for _, p := range relPaths {
		out[p] = emptyMeta()
	}
	mode := c.Cfg.FileInfo.Mode
	if mode == model.FileInfoOff || len(relPaths) == 0 {
		return out
	}
	if mode == model.FileInfoIndexed {
		if idx, err := c.Store.GetFileMetaMap(bi.Owner, bi.Repo, bi.BranchKey, relPaths); err == nil {
			for p, m := range idx {
				out[p] = m
			}
		}
		for _, p := range relPaths {
			if out[p].Date == "" {
				if m, ok := c.cachedLazyMeta(bi, p); ok {
					out[p] = m
				}
			}
		}
		return out
	}
	// lazy
	for _, p := range relPaths {
		if m, ok := c.cachedLazyMeta(bi, p); ok {
			out[p] = m
		}
	}
	return out
}

func (c *ContentService) metaGenKey(bi *branchInfo) string {
	return "meta:" + bi.fullName()
}

func (c *ContentService) lazyCacheKey(bi *branchInfo, rel string) string {
	return "filemeta|" + bi.fullName() + "|" + rel
}

func (c *ContentService) cachedLazyMeta(bi *branchInfo, rel string) (model.FileMeta, bool) {
	if v, ok := c.Cache.Get(c.lazyCacheKey(bi, rel)); ok {
		if m, ok := v.(model.FileMeta); ok {
			return m, true
		}
	}
	return emptyMeta(), false
}

func (c *ContentService) worktreeDir(owner, repo, branchKey string) string {
	return BranchDirPath(c.Cfg.Paths.CheckoutRoot, owner, repo, branchKey)
}

// lazyMeta computes metadata for a single path via a bounded git log invocation (lazy mode / fallback).
func (c *ContentService) lazyMeta(bi *branchInfo, rel string) model.FileMeta {
	if m, ok := c.cachedLazyMeta(bi, rel); ok {
		return m
	}
	worktree := c.worktreeDir(bi.Owner, bi.Repo, bi.BranchKey)
	if !platform.DirExists(filepath.Join(worktree, ".git")) {
		m := emptyMeta()
		c.Cache.Set(c.lazyCacheKey(bi, rel), m, c.metaGenKey(bi))
		return m
	}
	gitPath := rel
	if bi.ContentRoot != "" {
		gitPath = bi.ContentRoot + "/" + rel
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	unlock := c.LockWorktree(bi.Owner, bi.Repo, bi.BranchKey)
	out, err := c.Git.Run(ctx, worktree, nil, "log", "-1", "--format=%an%x1f%aI%x1f%s", "--no-renames", "--", gitPath)
	unlock()
	m := emptyMeta()
	if err == nil {
		m = parseMetaLine(strings.TrimSpace(strings.SplitN(out, "\n", 2)[0]))
	}
	c.Cache.Set(c.lazyCacheKey(bi, rel), m, c.metaGenKey(bi))
	return m
}

func parseMetaLine(line string) model.FileMeta {
	if line == "" {
		return emptyMeta()
	}
	parts := strings.SplitN(line, "\x1f", 3)
	if len(parts) < 3 {
		return emptyMeta()
	}
	date := parts[1]
	if t := model.ParseTime(parts[1]); !t.IsZero() {
		date = model.TimeToString(t)
	}
	return model.FileMeta{User: parts[0], Date: date, Message: parts[2]}
}

// lazyMetaBatch computes metadata concurrently with bounded workers.
func (c *ContentService) lazyMetaBatch(bi *branchInfo, paths []string) map[string]model.FileMeta {
	out := make(map[string]model.FileMeta, len(paths))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, p := range paths {
		p := p
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			m := c.lazyMeta(bi, p)
			mu.Lock()
			out[p] = m
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// FileMeta returns metadata for up to 50 paths relative to the content root.
func (c *ContentService) FileMeta(owner, repo, branchKey string, rawPaths []string) ([]MetaItem, error) {
	if len(rawPaths) == 0 {
		return []MetaItem{}, nil
	}
	if len(rawPaths) > 50 {
		return nil, model.ValidationField("paths", "每批最多 50 个路径")
	}
	bi, err := c.loadBranch(owner, repo, branchKey)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var paths []string
	for _, p := range rawPaths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		valid, err := ValidateContentRelPath(p, false)
		if err != nil {
			return nil, err
		}
		if seen[valid] {
			continue
		}
		seen[valid] = true
		paths = append(paths, valid)
	}
	items := make([]MetaItem, len(paths))
	for i, p := range paths {
		items[i] = MetaItem{Path: p, Meta: emptyMeta()}
	}
	mode := c.Cfg.FileInfo.Mode
	if mode == model.FileInfoOff || len(paths) == 0 {
		return items, nil
	}
	if mode == model.FileInfoIndexed {
		idx, err := c.Store.GetFileMetaMap(bi.Owner, bi.Repo, bi.BranchKey, paths)
		if err != nil {
			return nil, err
		}
		var missing []string
		for i := range items {
			if m, ok := idx[items[i].Path]; ok && m.Date != "" {
				items[i].Meta = m
			} else {
				missing = append(missing, items[i].Path)
			}
		}
		if len(missing) > 0 {
			computed := c.lazyMetaBatch(bi, missing)
			for i := range items {
				if items[i].Meta.Date == "" {
					if m, ok := computed[items[i].Path]; ok {
						items[i].Meta = m
					}
				}
			}
		}
		return items, nil
	}
	// lazy
	var missing []string
	for i := range items {
		if m, ok := c.cachedLazyMeta(bi, items[i].Path); ok {
			items[i].Meta = m
		} else {
			missing = append(missing, items[i].Path)
		}
	}
	if len(missing) > 0 {
		computed := c.lazyMetaBatch(bi, missing)
		for _, p := range missing {
			if m, ok := computed[p]; ok {
				for i := range items {
					if items[i].Path == p {
						items[i].Meta = m
					}
				}
			}
		}
	}
	return items, nil
}

// ---- Indexed mode: git log scanning ----

type gitMetaEvent struct {
	path   string
	status string
	commit string
	author string
	date   string
	msg    string
}

// parseGitLogNameStatus parses output of:
// git log --name-status --no-renames --format=%x1e%H%x1f%an%x1f%aI%x1f%s
func parseGitLogNameStatus(output string) []gitMetaEvent {
	var events []gitMetaEvent
	records := strings.Split(output, "\x1e")
	for _, rec := range records {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		lines := strings.Split(rec, "\n")
		header := strings.TrimRight(lines[0], "\r")
		hparts := strings.SplitN(header, "\x1f", 4)
		if len(hparts) < 4 {
			continue
		}
		hash, author, dateRaw, msg := hparts[0], hparts[1], hparts[2], hparts[3]
		if t := model.ParseTime(strings.TrimSpace(dateRaw)); !t.IsZero() {
			dateRaw = model.TimeToString(t)
		}
		for _, line := range lines[1:] {
			line = strings.TrimRight(line, "\r")
			if line == "" {
				continue
			}
			tab := strings.IndexByte(line, '\t')
			if tab <= 0 {
				continue
			}
			status := strings.TrimSpace(line[:tab])
			p := strings.TrimSpace(line[tab+1:])
			if p == "" {
				continue
			}
			if len(status) > 1 {
				status = status[:1]
			}
			events = append(events, gitMetaEvent{path: p, status: status, commit: hash, author: author, date: dateRaw, msg: msg})
		}
	}
	return events
}

// IndexBranch incrementally updates the SQLite metadata index for a branch using a single git log process.
func (c *ContentService) IndexBranch(ctx context.Context, owner, repo, branchKey string) (err error) {
	start := time.Now()
	if canonical, _, ok := model.NormalizeBranchKey(branchKey); ok {
		branchKey = canonical
	}
	branchLabel := owner + "/" + repo + "/" + branchKey
	log := c.Log.ForComponent(componentContent)
	log.Debug("开始更新分支元信息索引",
		"event", "content.index_start",
		"branch", branchLabel,
		"durationMs", int64(0),
	)
	defer func() {
		if err != nil {
			log.Warn("增量索引失败",
				"event", "content.index_failed",
				"branch", branchLabel,
				"durationMs", time.Since(start).Milliseconds(),
				"error", platform.ErrorString(err),
			)
		}
	}()
	worktree := c.worktreeDir(owner, repo, branchKey)
	unlock := c.LockWorktree(owner, repo, branchKey)
	defer unlock()
	if !platform.DirExists(filepath.Join(worktree, ".git")) {
		return nil
	}
	headOut, err := c.Git.Run(ctx, worktree, nil, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	head := strings.TrimSpace(headOut)
	if head == "" {
		return nil
	}
	state, err := c.Store.GetIndexState(owner, repo, branchKey)
	if err != nil {
		return err
	}
	last := ""
	if state != nil {
		last = state.LastIndexedCommit
	}
	if last == head && state != nil {
		return nil
	}
	// Determine content root: prefer deployed projects config, fallback worktree config.
	contentRoot := ""
	if bi, err := c.loadBranch(owner, repo, branchKey); err == nil {
		contentRoot = bi.ContentRoot
	} else if raw, err := os.ReadFile(filepath.Join(worktree, "gitage.config.json")); err == nil {
		if cfg, perr := ParseBranchConfig(raw); perr == nil {
			contentRoot = buildPageConfig(worktree, cfg).ContentRoot
		}
	} else {
		contentRoot = "docs"
	}
	maxCommits := c.Cfg.FileInfo.InitialScanMaxCommits
	if maxCommits <= 0 {
		maxCommits = 1000
	}
	days := c.Cfg.FileInfo.InitialScanDays
	if days <= 0 {
		days = 365
	}
	runLog := func(incremental bool) (string, error) {
		args := []string{"log", "--name-status", "--no-renames", "--format=%x1e%H%x1f%an%x1f%aI%x1f%s"}
		if incremental && last != "" {
			args = append(args, last+"..HEAD")
		} else {
			args = append(args, "-n", strconv.Itoa(maxCommits), "--since", fmt.Sprintf("%d days ago", days))
		}
		lctx, cancel := context.WithTimeout(ctx, 120*time.Second)
		defer cancel()
		return c.Git.Run(lctx, worktree, nil, args...)
	}
	incremental := last != ""
	out, err := runLog(incremental)
	if err != nil && incremental {
		// History rewritten or commit unknown: rebuild this branch index from scratch (bounded).
		if c.Log != nil {
			c.Log.ForComponent(componentContent).Warn("增量索引失败，重建分支元信息索引",
				"event", "content.index_rebuild",
				"branch", branchLabel,
				"error", platform.ErrorString(err),
			)
		}
		_ = c.Store.ClearFileMetaForBranch(owner, repo, branchKey)
		out, err = runLog(false)
	}
	if err != nil {
		return err
	}
	events := parseGitLogNameStatus(out)
	prefix := ""
	if contentRoot != "" {
		prefix = contentRoot + "/"
	}
	// Process newest-first: first event per path wins; D marks deletion.
	seen := map[string]bool{}
	var records []store.FileMetaRecord
	var deleted []string
	for _, ev := range events {
		p := strings.TrimPrefix(strings.TrimPrefix(ev.path, "./"), "/")
		if prefix != "" {
			if !strings.HasPrefix(p, prefix) {
				continue
			}
			p = strings.TrimPrefix(p, prefix)
		}
		if p == "" || strings.HasPrefix(p, "../") {
			continue
		}
		// Never index hidden files, internal artifacts or unsafe paths so recent
		// updates can never leak them.
		if !isSafeIndexedContentPath(p) {
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		if ev.status == "D" {
			deleted = append(deleted, p)
			continue
		}
		records = append(records, store.FileMetaRecord{Path: p, CommitHash: ev.commit, Author: ev.author, Date: ev.date, Message: ev.msg})
	}
	if err := c.Store.UpsertFileMeta(owner, repo, branchKey, records); err != nil {
		return err
	}
	if err := c.Store.DeleteFileMetaPaths(owner, repo, branchKey, deleted); err != nil {
		return err
	}
	if err := c.Store.SetIndexState(store.IndexState{Owner: owner, Repo: repo, BranchKey: branchKey, LastIndexedCommit: head, Status: "ready"}); err != nil {
		return err
	}
	c.Cache.Bump(c.metaGenKey(&branchInfo{Owner: owner, Repo: repo, BranchKey: branchKey}))
	log.Info("分支元信息索引完成",
		"event", "content.index_complete",
		"branch", branchLabel,
		"records", len(records),
		"deleted", len(deleted),
		"incremental", incremental,
		"durationMs", time.Since(start).Milliseconds(),
	)
	return nil
}

// BackfillIndexed runs the bounded initial metadata backfill for branches that have a worktree.
func (c *ContentService) BackfillIndexed(ctx context.Context) {
	if c.Cfg.FileInfo.Mode != model.FileInfoIndexed {
		return
	}
	start := time.Now()
	log := c.Log.ForComponent(componentContent)
	snap := c.snapshot()
	indexed, failed := 0, 0
	log.Info("开始后台元信息索引回填",
		"event", "content.backfill_start",
		"branches", len(snap.Projects),
	)
	for _, p := range snap.Projects {
		if ctx.Err() != nil {
			break
		}
		if !platform.DirExists(filepath.Join(c.worktreeDir(p.Owner, p.Repo, p.BranchKey), ".git")) {
			continue
		}
		if err := c.IndexBranch(ctx, p.Owner, p.Repo, p.BranchKey); err != nil {
			failed++
			if c.Log != nil {
				log.Warn("后台索引分支失败",
					"event", "content.index_failed",
					"branch", p.Owner+"/"+p.Repo+"/"+p.BranchKey,
					"error", platform.ErrorString(err),
				)
			}
		} else {
			indexed++
		}
	}
	log.Info("后台元信息索引回填完成",
		"event", "content.backfill_complete",
		"indexed", indexed,
		"failed", failed,
		"durationMs", time.Since(start).Milliseconds(),
	)
}

// ClearFileMetaAndRebuild clears derived metadata and invalidates caches.
func (c *ContentService) ClearFileMetaAndRebuild() error {
	if err := c.Store.ClearFileMeta(); err != nil {
		return err
	}
	// Bump all meta generations lazily by clearing cache entirely.
	c.Cache.Clear()
	c.Cache.Bump("global")
	return nil
}

// RecentUpdates returns recently modified visible files for a branch.
// Hidden files, internal artifacts (.assets, gitage config/push files), unsafe
// paths, symlinks, directories and deleted entries are filtered BEFORE the
// result limit is applied.
func (c *ContentService) RecentUpdates(owner, repo, branchKey string, limit int) ([]RecentItem, error) {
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
	if c.Cfg.FileInfo.Mode == model.FileInfoOff {
		return []RecentItem{}, nil
	}
	unlock := c.Locks.RLock(bi.fullName())
	defer unlock()
	// Fetch a large candidate window, then filter before applying the limit.
	records, err := c.Store.ListRecentFileMeta(bi.Owner, bi.Repo, bi.BranchKey, 2000)
	if err != nil {
		return nil, err
	}
	items := make([]RecentItem, 0, limit)
	seen := map[string]bool{}
	for _, r := range records {
		if seen[r.Path] || !c.isVisibleContentFile(bi, r.Path) {
			continue
		}
		seen[r.Path] = true
		items = append(items, RecentItem{
			Path: r.Path,
			Name: filepath.Base(r.Path),
			Meta: model.FileMeta{User: r.Author, Date: r.Date, Message: r.Message},
		})
		if len(items) >= limit {
			break
		}
	}
	if len(items) == 0 {
		// Fallback when the index is empty (e.g. first start before the
		// background backfill completes): a single bounded git log instead of
		// per-file lazy git calls, and never wait behind a busy worktree.
		items = c.recentFromGitLog(bi, limit)
	}
	if items == nil {
		items = []RecentItem{}
	}
	return items, nil
}

// recentFromGitLog returns recent visible content files using one bounded
// git log invocation. It is a best-effort fallback: when the worktree is busy
// (deploy/index running) it returns nil immediately rather than blocking.
func (c *ContentService) recentFromGitLog(bi *branchInfo, limit int) []RecentItem {
	worktree := c.worktreeDir(bi.Owner, bi.Repo, bi.BranchKey)
	if !platform.DirExists(filepath.Join(worktree, ".git")) {
		return nil
	}
	unlock, ok := c.tryLockWorktree(bi.Owner, bi.Repo, bi.BranchKey)
	if !ok {
		return nil
	}
	defer unlock()
	const fallbackMaxCommits = 200
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := []string{"log", "--name-status", "--no-renames", "--format=%x1e%H%x1f%an%x1f%aI%x1f%s", "-n", strconv.Itoa(fallbackMaxCommits)}
	if bi.ContentRoot != "" {
		args = append(args, "--", bi.ContentRoot)
	}
	out, err := c.Git.Run(ctx, worktree, nil, args...)
	if err != nil {
		return nil
	}
	events := parseGitLogNameStatus(out)
	prefix := ""
	if bi.ContentRoot != "" {
		prefix = bi.ContentRoot + "/"
	}
	seen := map[string]bool{}
	items := make([]RecentItem, 0, limit)
	for _, ev := range events {
		if ev.status == "D" {
			continue
		}
		p := strings.TrimPrefix(strings.TrimPrefix(ev.path, "./"), "/")
		if prefix != "" {
			if !strings.HasPrefix(p, prefix) {
				continue
			}
			p = strings.TrimPrefix(p, prefix)
		}
		if seen[p] || !c.isVisibleContentFile(bi, p) {
			continue
		}
		seen[p] = true
		items = append(items, RecentItem{
			Path: p,
			Name: filepath.Base(p),
			Meta: model.FileMeta{User: ev.author, Date: ev.date, Message: ev.msg},
		})
		if len(items) >= limit {
			break
		}
	}
	return items
}

// fillMeta fills TreeNode metadata using the configured file_info mode without blocking on git.
func (c *ContentService) fillMeta(bi *branchInfo, nodes []model.TreeNode, filePaths []string) {
	if len(filePaths) == 0 {
		return
	}
	metas := c.resolveMeta(bi, filePaths)
	for i := range nodes {
		if nodes[i].Type != "file" {
			continue
		}
		if m, ok := metas[nodes[i].Path]; ok {
			nodes[i].Meta = m
		}
	}
}
