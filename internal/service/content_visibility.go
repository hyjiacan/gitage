package service

import (
	"os"
	"path/filepath"
	"strings"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// visBinding is the access-relevant projection of a repository binding.
type visBinding struct {
	id          string
	visibility  string
	ownerUserID string
	allowed     map[string]bool
}

// visibilityChecker evaluates repository visibility rules for content access.
type visibilityChecker struct {
	byBranch map[string][]visBinding
}

// visibilityChecker loads all bindings and restricted user lists once.
func (c *ContentService) visibilityChecker() *visibilityChecker {
	vc := &visibilityChecker{byBranch: map[string][]visBinding{}}
	if c.Store == nil {
		return vc
	}
	bindings, err := c.Store.ListBindings("", "", "")
	if err != nil {
		// Fail closed is too aggressive for infrastructure errors on legacy
		// content; treat as "no binding" (public legacy) but log.
		if c.Log != nil {
			c.Log.ForComponent(componentContent).Warn("读取仓库可见性配置失败，按公开兼容处理",
				"event", "content.visibility_load_failed",
				"error", platform.ErrorString(err),
			)
		}
		return vc
	}
	for _, b := range bindings {
		vb := visBinding{id: b.ID, visibility: b.Visibility, ownerUserID: b.OwnerUserID}
		if vb.visibility == "" || !model.ValidVisibility(vb.visibility) {
			vb.visibility = model.VisibilityPublic
		}
		if vb.visibility == model.VisibilityRestricted {
			vb.allowed = map[string]bool{}
			if users, uerr := c.Store.ListBindingVisibilityUsers(b.ID); uerr == nil {
				for _, u := range users {
					vb.allowed[u.ID] = true
				}
			}
		}
		key := BranchFullName(b.Owner, b.Repo, b.BranchKey)
		vc.byBranch[key] = append(vc.byBranch[key], vb)
	}
	return vc
}

// allows reports whether viewer may access the published content of a branch.
// Admin always allowed; a branch with no binding falls back to public (legacy
// compatibility); with multiple bindings any permissive binding grants access.
func (vc *visibilityChecker) allows(viewer *model.User, owner, repo, branchKey string) bool {
	if viewer != nil && viewer.Role == model.RoleAdmin {
		return true
	}
	bindings := vc.byBranch[BranchFullName(owner, repo, branchKey)]
	if len(bindings) == 0 {
		return true
	}
	for _, b := range bindings {
		switch b.visibility {
		case model.VisibilityPublic:
			return true
		case model.VisibilityLoggedIn:
			if viewer != nil {
				return true
			}
		case model.VisibilityRestricted:
			if viewer != nil && ((b.ownerUserID != "" && viewer.ID == b.ownerUserID) || b.allowed[viewer.ID]) {
				return true
			}
		case model.VisibilityAdminOnly:
			// Only admins, handled above.
		}
	}
	return false
}

// BranchAccess reports whether viewer may access a branch's published content.
func (c *ContentService) BranchAccess(viewer *model.User, owner, repo, branchKey string) bool {
	return c.visibilityChecker().allows(viewer, owner, repo, branchKey)
}

// BranchManageable reports whether viewer owns or administers (as admin) a
// binding for the branch, i.e. may change its visibility.
func (c *ContentService) BranchManageable(viewer *model.User, owner, repo, branchKey string) bool {
	if viewer == nil || c.Store == nil {
		return false
	}
	if viewer.Role == model.RoleAdmin {
		return true
	}
	if viewer.Role == model.RoleAuditor || !viewer.Trusted {
		return false
	}
	bindings, err := c.Store.ListBindingsByRepo(owner, repo)
	if err != nil {
		return false
	}
	wantKey := model.CanonicalBranchKey(branchKey)
	for _, b := range bindings {
		if model.CanonicalBranchKey(b.BranchKey) == wantKey && b.OwnerUserID != "" && b.OwnerUserID == viewer.ID {
			return true
		}
	}
	return false
}

// isSafeIndexedContentPath reports whether a content-root-relative path is
// allowed to appear in listings/indexes: no hidden segments (including .assets),
// no reserved artifact names, no traversal or internal paths.
func isSafeIndexedContentPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		if strings.HasPrefix(seg, ".") {
			return false
		}
		if reservedArtifactNames[seg] {
			return false
		}
	}
	valid, err := ValidateContentRelPath(rel, false)
	return err == nil && valid == rel
}

// isVisibleContentFile reports whether rel (relative to the content root)
// resolves to an existing regular file inside the content root through no
// symlink, and satisfies the hidden/artifact path rules.
func (c *ContentService) isVisibleContentFile(bi *branchInfo, rel string) bool {
	rel = filepath.ToSlash(strings.TrimSpace(rel))
	if !isSafeIndexedContentPath(rel) {
		return false
	}
	abs, err := c.contentAbsFor(bi, rel)
	if err != nil {
		return false
	}
	info, err := os.Lstat(abs)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	rootReal, err := filepath.EvalSymlinks(bi.ContentAbs)
	if err != nil {
		return false
	}
	targetReal, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	relReal, err := filepath.Rel(rootReal, targetReal)
	if err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) || filepath.IsAbs(relReal) {
		return false
	}
	return true
}
