package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// UserOption is a lightweight user entry for authorization pickers.
type UserOption struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// BindingVisibilityView describes a binding's visibility and authorized users.
type BindingVisibilityView struct {
	BindingID  string       `json:"bindingId"`
	Visibility string       `json:"visibility"`
	Users      []UserOption `json:"users"`
}

// ListUserOptions searches active users (authenticated actor required).
func (s *PlatformService) ListUserOptions(_ *model.User, q string) ([]UserOption, error) {
	users, err := s.Store.ListUserOptions(strings.TrimSpace(q), 30)
	if err != nil {
		return nil, err
	}
	out := make([]UserOption, 0, len(users))
	for _, u := range users {
		out = append(out, UserOption{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName})
	}
	return out, nil
}

// canReadBinding reports whether actor may read binding governance data.
func canReadBinding(actor *model.User, b *model.RepositoryBinding) bool {
	if actor == nil {
		return false
	}
	if actor.Role == model.RoleAdmin || actor.Role == model.RoleAuditor {
		return true
	}
	return b.OwnerUserID != "" && b.OwnerUserID == actor.ID
}

// GetBindingVisibility returns visibility and authorized users for a binding.
func (s *PlatformService) GetBindingVisibility(actor *model.User, id string) (*BindingVisibilityView, error) {
	b, err := s.Store.GetBinding(id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, model.ErrNotFound("仓库绑定不存在")
	}
	if !canReadBinding(actor, b) {
		return nil, model.ErrForbidden("无权查看该仓库可见性")
	}
	users, err := s.Store.ListBindingVisibilityUsers(b.ID)
	if err != nil {
		return nil, err
	}
	opts := make([]UserOption, 0, len(users))
	for _, u := range users {
		opts = append(opts, UserOption{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName})
	}
	return &BindingVisibilityView{BindingID: b.ID, Visibility: b.Visibility, Users: opts}, nil
}

// SetBindingVisibility updates a binding's visibility and (for restricted) its
// authorized user list. Binding owners and admins may call it; other users are
// rejected with 403.
func (s *PlatformService) SetBindingVisibility(actor *model.User, ip, id, visibility string, userIDs []string, usernames []string, replaceUsers bool) (*BindingVisibilityView, error) {
	if actor == nil {
		return nil, model.ErrUnauthorized("")
	}
	if actor.Role == model.RoleAuditor {
		return nil, model.ErrForbidden("只读审计员无权修改仓库可见性")
	}
	if actor.Role != model.RoleAdmin && !actor.Trusted {
		if err := s.ensurePlatformAccess(actor); err != nil {
			return nil, err
		}
	}
	b, err := s.Store.GetBinding(id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, model.ErrNotFound("仓库绑定不存在")
	}
	canManage := actor.Role == model.RoleAdmin || (b.OwnerUserID != "" && b.OwnerUserID == actor.ID)
	if !canManage {
		return nil, model.ErrForbidden("只有仓库所有者或管理员可以修改该仓库可见性")
	}
	visibility = strings.TrimSpace(visibility)
	if visibility == "" {
		visibility = b.Visibility
	}
	if !model.ValidVisibility(visibility) {
		return nil, model.ValidationField("visibility", "visibility 允许 public|logged_in|restricted|admin_only")
	}
	var finalUserIDs []string
	if visibility == model.VisibilityRestricted && replaceUsers {
		seen := map[string]bool{}
		for _, rawID := range userIDs {
			uid := strings.TrimSpace(rawID)
			if uid == "" || seen[uid] {
				continue
			}
			u, uerr := s.Store.GetUser(uid)
			if uerr != nil {
				return nil, uerr
			}
			if u == nil {
				return nil, model.ValidationField("userIds", "用户不存在: "+uid)
			}
			seen[uid] = true
			finalUserIDs = append(finalUserIDs, uid)
		}
		for _, rawName := range usernames {
			name := strings.TrimSpace(rawName)
			if name == "" {
				continue
			}
			u, uerr := s.Store.GetUserByUsername(name)
			if uerr != nil {
				return nil, uerr
			}
			if u == nil {
				return nil, model.ValidationField("usernames", "用户不存在: "+name)
			}
			if !seen[u.ID] {
				seen[u.ID] = true
				finalUserIDs = append(finalUserIDs, u.ID)
			}
		}
		sort.Strings(finalUserIDs)
	}
	b.Visibility = visibility
	if err := s.Store.UpdateBinding(b); err != nil {
		return nil, err
	}
	if visibility != model.VisibilityRestricted {
		if err := s.Store.SetBindingVisibilityUsers(b.ID, nil); err != nil {
			return nil, err
		}
	} else if replaceUsers {
		if err := s.Store.SetBindingVisibilityUsers(b.ID, finalUserIDs); err != nil {
			return nil, err
		}
	}
	view, err := s.GetBindingVisibility(actor, b.ID)
	if err != nil {
		return nil, err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "repository.visibility", b.ID, "success", ip,
		fmt.Sprintf("visibility=%s users=%d", visibility, len(view.Users)))
	return view, nil
}

// TransferBinding reassigns a repository binding to another user (admin only).
func (s *PlatformService) TransferBinding(actor *model.User, ip, id, userID, username string) (*model.RepositoryBinding, error) {
	if actor == nil || actor.Role != model.RoleAdmin {
		return nil, model.ErrForbidden("需要管理员权限")
	}
	b, err := s.Store.GetBinding(id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, model.ErrNotFound("仓库绑定不存在")
	}
	var target *model.User
	userID = strings.TrimSpace(userID)
	username = strings.TrimSpace(username)
	if userID != "" {
		target, err = s.Store.GetUser(userID)
	} else if username != "" {
		target, err = s.Store.GetUserByUsername(username)
	} else {
		return nil, model.ValidationField("username", "必须指定目标用户")
	}
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, model.ValidationField("username", "目标用户不存在")
	}
	if target.PendingApproval || !target.Enabled {
		return nil, model.ValidationField("username", "目标用户未启用，无法接收仓库绑定")
	}
	if _, err := s.Store.TransferBindingOwner(b.ID, target.ID); err != nil {
		return nil, err
	}
	writeAudit(s.Store, actor.ID, actor.Username, "repository.transfer", b.ID, "success", ip,
		"to="+target.Username+" ("+target.ID+")")
	return s.Store.GetBinding(b.ID)
}

// SetCredentialEnabled force-enables or disables a credential (admin only).
// Disabled credentials cannot be used to deploy, register hooks, or create bindings.
func (s *PlatformService) SetCredentialEnabled(actor *model.User, ip, id string, enabled bool) (*model.CredentialView, error) {
	if actor == nil || actor.Role != model.RoleAdmin {
		return nil, model.ErrForbidden("需要管理员权限")
	}
	c, err := s.Store.GetCredential(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, model.ErrNotFound("凭据不存在")
	}
	if _, err := s.Store.SetCredentialEnabled(c.ID, enabled); err != nil {
		return nil, err
	}
	action := "credential.disable"
	if enabled {
		action = "credential.enable"
	}
	writeAudit(s.Store, actor.ID, actor.Username, action, c.ID, "success", ip, c.Platform+" "+c.Name)
	// Auto-sync hooks for all bindings under this credential.
	s.scheduleAutoSyncForCredential(c.ID, actor, ip)
	ownerName := ""
	if owner, _ := s.Store.GetUser(c.OwnerUserID); owner != nil {
		ownerName = owner.Username
	}
	c.Enabled = enabled
	return s.credentialView(c, ownerName), nil
}

// ---- Hook auto-sync ----

// HookSyncSummary reports the result of a SyncAllHooks run.
type HookSyncSummary struct {
	Synced   int `json:"synced"`
	Deleted  int `json:"deleted"`
	Failed   int `json:"failed"`
	Skipped  int `json:"skipped"`
	Disabled bool `json:"disabled"`
}

func (s *PlatformService) scheduleAutoSyncBinding(bindingID string, actor *model.User, ip string) {
	if s == nil || s.Cfg == nil || !s.Cfg.HookAutoSync() {
		return
	}
	var actorID, actorName string
	if actor != nil {
		actorID, actorName = actor.ID, actor.Username
	}
	go func() {
		if err := s.syncBindingHookByID(bindingID, actorID, actorName, ip); err != nil && s.Log != nil {
			s.Log.ForComponent(componentPlatform).Warn("自动同步平台 Hook 失败",
				"event", "platform.hook_sync_failed",
				"bindingId", bindingID,
				"actorId", actorID,
				"actor", actorName,
				"ip", ip,
				"error", platform.ErrorString(err),
			)
		}
	}()
}

func (s *PlatformService) scheduleAutoSyncForCredential(credentialID string, actor *model.User, ip string) {
	if s == nil || s.Cfg == nil || !s.Cfg.HookAutoSync() {
		return
	}
	var actorID, actorName string
	if actor != nil {
		actorID, actorName = actor.ID, actor.Username
	}
	go func() {
		bindings, err := s.Store.ListBindings("", "", "")
		if err != nil {
			if s.Log != nil {
				s.Log.ForComponent(componentPlatform).Warn("自动同步平台 Hook 失败：读取仓库绑定失败",
					"event", "platform.hook_sync_failed",
					"credentialId", credentialID,
					"error", platform.ErrorString(err),
				)
			}
			return
		}
		for _, b := range bindings {
			if b.CredentialID != credentialID {
				continue
			}
			if err := s.syncBindingHookByID(b.ID, actorID, actorName, ip); err != nil && s.Log != nil {
				s.Log.ForComponent(componentPlatform).Warn("自动同步平台 Hook 失败",
					"event", "platform.hook_sync_failed",
					"bindingId", b.ID,
					"repo", b.Owner+"/"+b.Repo,
					"actorId", actorID,
					"actor", actorName,
					"ip", ip,
					"error", platform.ErrorString(err),
				)
			}
		}
	}()
}

func syncActor(actorID, actorName string) *model.User {
	if actorID == "" && actorName == "" {
		return nil
	}
	if actorName == "" {
		actorName = "system"
	}
	return &model.User{ID: actorID, Username: actorName, Enabled: true}
}

// syncBindingHookByID idempotently aligns the platform hook of one binding:
// creates/updates when the binding and its credential are enabled and public_url
// is configured; deletes and clears metadata otherwise. Failures are audited and
// returned without blocking callers.
func (s *PlatformService) syncBindingHookByID(bindingID, actorID, actorName, ip string) error {
	actor := syncActor(actorID, actorName)
	auditID, auditName := actorOf(actor)
	if auditName == "" {
		auditName = "system"
	}
	b, err := s.Store.GetBinding(bindingID)
	if err != nil || b == nil {
		return err
	}
	cred, err := s.Store.GetCredential(b.CredentialID)
	if err != nil {
		return err
	}
	if cred == nil {
		return nil
	}
	shouldExist := b.Enabled && cred.Enabled && s.Cfg.PublicURL() != ""
	if shouldExist {
		if !s.Box.Enabled() {
			writeAudit(s.Store, auditID, auditName, "hook.sync", b.ID, "failure", ip, "master key missing")
			return model.ErrMasterKeyNeeded
		}
		if _, _, err := s.registerHookCore(b, actor, ip, ""); err != nil {
			writeAudit(s.Store, auditID, auditName, "hook.sync", b.ID, "failure", ip, platform.RedactString(err.Error()))
			return err
		}
		return nil
	}
	if b.WebhookID == "" {
		return nil
	}
	if err := s.deletePlatformHook(b); err != nil {
		writeAudit(s.Store, auditID, auditName, "hook.sync", b.ID, "failure", ip, "delete: "+platform.RedactString(err.Error()))
		return err
	}
	b.WebhookID = ""
	b.HookURL = ""
	if err := s.Store.UpdateBinding(b); err != nil {
		return err
	}
	writeAudit(s.Store, auditID, auditName, "hook.delete", b.ID, "success", ip, "auto-sync")
	return nil
}

// SyncAllHooks aligns all platform hooks according to the hook.auto_sync switch.
// It is safe to call at startup and repeatedly (idempotent).
func (s *PlatformService) SyncAllHooks(ctx context.Context, actor *model.User, ip string) HookSyncSummary {
	summary := HookSyncSummary{}
	if !s.Cfg.HookAutoSync() {
		summary.Disabled = true
		return summary
	}
	if s.Cfg.PublicURL() == "" {
		summary.Skipped++
		if s.Log != nil {
			s.Log.ForComponent(componentPlatform).Info("未配置 server.public_url，跳过 Webhook 自动维护",
				"event", "platform.hook_sync_skipped",
				"requestId", reqIDFromContext(ctx),
			)
		}
		return summary
	}
	actorID, actorName := actorOf(actor)
	if actorName == "" {
		actorName = "system"
	}
	bindings, err := s.Store.ListBindings("", "", "")
	if err != nil {
		summary.Failed++
		if s.Log != nil {
			s.Log.ForComponent(componentPlatform).Error("自动维护平台 Hook 失败：读取仓库绑定失败",
				"event", "platform.hook_sync_failed",
				"requestId", reqIDFromContext(ctx),
				"error", platform.ErrorString(err),
			)
		}
		return summary
	}
	for _, b := range bindings {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		hadHook := b.WebhookID != ""
		cred, cerr := s.Store.GetCredential(b.CredentialID)
		shouldExist := cerr == nil && cred != nil && cred.Enabled && b.Enabled
		if err := s.syncBindingHookByID(b.ID, actorID, actorName, ip); err != nil {
			summary.Failed++
			if s.Log != nil {
				s.Log.ForComponent(componentPlatform).Warn("自动维护平台 Hook 失败",
					"event", "platform.hook_sync_failed",
					"bindingId", b.ID,
					"repo", b.Owner+"/"+b.Repo,
					"requestId", reqIDFromContext(ctx),
					"error", platform.ErrorString(err),
				)
			}
			continue
		}
		if shouldExist {
			summary.Synced++
		} else if hadHook {
			summary.Deleted++
		}
	}
	return summary
}
