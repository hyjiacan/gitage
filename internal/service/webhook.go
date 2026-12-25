package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

// WebhookService verifies incoming webhooks, normalizes payloads, and enqueues deploy tasks.
type WebhookService struct {
	Store    *store.Store
	Platform *PlatformService
	Deploy   *DeployService
	Content  *ContentService
	Cfg      *platform.Config
	Log      *platform.Logger
}

func NewWebhookService(st *store.Store, ps *PlatformService, cfg *platform.Config, log *platform.Logger) *WebhookService {
	return &WebhookService{Store: st, Platform: ps, Cfg: cfg, Log: log}
}

// HookResult is the JSON returned to the git platform.
type HookResult struct {
	Status  int
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

func hookOK(msg string) HookResult {
	return HookResult{Status: http.StatusOK, Code: "OK", Message: msg}
}

func hookFail(status int, msg string) HookResult {
	return HookResult{Status: status, Code: "FAIL", Message: msg}
}

// Handle processes a webhook request.
func (w *WebhookService) Handle(ctx context.Context, headers http.Header, rawQuery string, body []byte, clientIP string) HookResult {
	log := w.Log.ForComponent(componentWebhook)
	requestID := reqIDFromContext(ctx)
	platformName, eventName := detectPlatformEvent(headers)
	if platformName == "" {
		log.Warn("Webhook 被拒绝：缺少事件头",
			"event", "webhook.rejected",
			"platform", "",
			"repo", "",
			"eventName", "",
			"deliveryId", "",
			"reason", "missing_event_header",
			"ip", clientIP,
			"requestId", requestID,
		)
		return hookFail(http.StatusBadRequest, "缺少事件头")
	}
	deliveryID := extractDeliveryID(platformName, headers)
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		log.Warn("Webhook 被拒绝：载荷不是合法 JSON 对象",
			"event", "webhook.rejected",
			"platform", platformName,
			"repo", "",
			"eventName", eventName,
			"deliveryId", deliveryID,
			"reason", "invalid_payload",
			"ip", clientIP,
			"requestId", requestID,
		)
		return hookFail(http.StatusBadRequest, "请求体不是合法的 JSON 对象")
	}
	owner, repo := extractRepo(payload)
	if owner == "" || repo == "" {
		log.Warn("Webhook 被拒绝：无法解析仓库信息",
			"event", "webhook.rejected",
			"platform", platformName,
			"repo", "",
			"eventName", eventName,
			"deliveryId", deliveryID,
			"reason", "invalid_payload",
			"ip", clientIP,
			"requestId", requestID,
		)
		return hookFail(http.StatusBadRequest, "无法从载荷中解析仓库信息")
	}
	repoFull := owner + "/" + repo
	// Event kind: push / tag / ignored
	kind, refName, ignoreReason := classifyEvent(platformName, eventName, payload)
	if kind == "" {
		log.Debug("Webhook 已忽略",
			"event", "webhook.ignored",
			"platform", platformName,
			"repo", repoFull,
			"eventName", eventName,
			"deliveryId", deliveryID,
			"reason", ignoreReason,
			"ip", clientIP,
			"requestId", requestID,
		)
		return hookOK("Ignore: " + ignoreReason)
	}
	query, _ := url.ParseQuery(rawQuery)
	bindings, err := w.Store.ListBindingsByRepo(owner, repo)
	if err != nil || len(bindings) == 0 {
		logFields := []any{
			"event", "webhook.rejected",
			"platform", platformName,
			"repo", repoFull,
			"eventName", eventName,
			"deliveryId", deliveryID,
			"reason", "unknown_repo",
			"ip", clientIP,
			"requestId", requestID,
		}
		if err != nil {
			logFields = append(logFields, "error", platform.ErrorString(err))
		}
		log.Warn("Webhook 被拒绝：未知仓库", logFields...)
		return hookFail(http.StatusUnauthorized, "未知仓库或签名无效")
	}
	// Verify signature for each candidate binding with matching platform credential.
	// Verification is enabled by default; hook.verify_signature: false skips it
	// for emergency recovery and logs a warning on every webhook that reaches this step.
	verifySignatureEnabled := w.Cfg == nil || w.Cfg.HookVerifySignature()
	if !verifySignatureEnabled {
		log.Warn("Webhook 验签已关闭，已跳过签名校验放行请求",
			"event", "webhook.signature_skipped",
			"platform", platformName,
			"repo", repoFull,
			"eventName", eventName,
			"deliveryId", deliveryID,
			"ip", clientIP,
			"requestId", requestID,
		)
	}
	var verified []model.RepositoryBinding
	for _, b := range bindings {
		cred, cerr := w.Store.GetCredential(b.CredentialID)
		if cerr != nil || cred == nil || cred.Platform != platformName {
			continue
		}
		if !verifySignatureEnabled {
			verified = append(verified, b)
			continue
		}
		secret, serr := w.Platform.BindingSecret(&b)
		if serr != nil || secret == "" {
			continue
		}
		if verifySignature(platformName, headers, query, body, secret) {
			verified = append(verified, b)
		}
	}
	if len(verified) == 0 {
		log.Warn("Webhook 被拒绝：签名校验失败",
			"event", "webhook.rejected",
			"platform", platformName,
			"repo", repoFull,
			"eventName", eventName,
			"deliveryId", deliveryID,
			"reason", "bad_signature",
			"ip", clientIP,
			"requestId", requestID,
		)
		return hookFail(http.StatusUnauthorized, "签名校验失败")
	}
	after, before := extractCommits(payload)
	ignoreMsg := ""
	for _, b := range verified {
		if !b.Enabled {
			ignoreMsg = "repository binding disabled"
			continue
		}
		if !b.AutoDeploy {
			ignoreMsg = "auto deploy disabled"
			continue
		}
		if cred, cerr := w.Store.GetCredential(b.CredentialID); cerr != nil || cred == nil || !cred.Enabled {
			ignoreMsg = "platform credential disabled"
			continue
		}
		// Branch/tag matching against binding.
		var branch, tag string
		switch kind {
		case "push":
			if b.Branch != refName {
				ignoreMsg = "branch not bound"
				continue
			}
			branch = refName
		case "tag":
			tag = refName
			branch = b.Branch
		}
		cfg := w.fetchConfig(ctx, &b, platformName, kind, payload, branch, tag, after)
		if cfg != nil {
			if cfg.Branch != "" && cfg.Branch != b.Branch {
				ignoreMsg = "config branch mismatch"
				continue
			}
		} else {
			cfg = &model.BranchConfig{}
		}
		if kind == "push" {
			if cfg.Tag {
				ignoreMsg = "config requires tag deployment"
				continue
			}
		} else if kind == "tag" {
			if !cfg.Tag {
				ignoreMsg = "tag deployment not enabled"
				continue
			}
		}
		ref := "refs/heads/" + branch
		taskEvent := model.EventPush
		if kind == "tag" {
			ref = "refs/tags/" + tag
			taskEvent = model.EventTag
		}
		normalized := normalizePayload(platformName, kind, payload, owner, repo, ref, before, after, tag)
		pushJSON, _ := json.Marshal(normalized)
		rawPayload := string(body)
		task := &model.DeployTask{
			ID:                  platform.NewID("task"),
			RepositoryBindingID: b.ID,
			DeliveryID:          deliveryID,
			Event:               taskEvent,
			Ref:                 ref,
			Branch:              b.Branch,
			CommitBefore:        before,
			CommitAfter:         after,
			Status:              model.TaskQueued,
			PayloadJSON:         rawPayload,
			PushJSON:            string(pushJSON),
		}
		if err := w.Store.CreateDeployTask(task); err != nil {
			if err == store.ErrDuplicateDelivery || store.IsUniqueErr(err) {
				log.Info("Webhook 重复投递，已忽略",
					"event", "webhook.duplicate",
					"platform", platformName,
					"repo", repoFull,
					"eventName", eventName,
					"deliveryId", deliveryID,
					"requestId", requestID,
				)
				return hookOK("Duplicate delivery")
			}
			log.Error("创建部署任务失败",
				"event", "webhook.enqueue_failed",
				"platform", platformName,
				"repo", repoFull,
				"eventName", eventName,
				"deliveryId", deliveryID,
				"requestId", requestID,
				"error", platform.ErrorString(err),
			)
			return hookFail(http.StatusInternalServerError, "创建部署任务失败")
		}
		writeAuditCtx(ctx, w.Store, "", "webhook", "deploy.enqueue", owner+"/"+repo+"@"+branch, "success", clientIP, "task="+task.ID+" event="+taskEvent)
		log.Info("Webhook 已入队部署任务",
			"event", "webhook.enqueued",
			"platform", platformName,
			"repo", repoFull,
			"eventName", eventName,
			"taskId", task.ID,
			"branch", branch,
			"tag", tag,
			"commit", after,
			"deliveryId", deliveryID,
			"ip", clientIP,
			"requestId", requestID,
		)
		if w.Deploy != nil {
			w.Deploy.Notify()
		}
		return hookOK("")
	}
	if ignoreMsg == "" {
		ignoreMsg = "no matching branch"
	}
	log.Info("Webhook 已忽略",
		"event", "webhook.ignored",
		"platform", platformName,
		"repo", repoFull,
		"eventName", eventName,
		"deliveryId", deliveryID,
		"reason", ignoreMsg,
		"ip", clientIP,
		"requestId", requestID,
	)
	return hookOK("Ignore: " + ignoreMsg)
}

func detectPlatformEvent(h http.Header) (platformName, eventName string) {
	if v := h.Get("X-Gitea-Event"); v != "" {
		return model.PlatformGitea, v
	}
	if v := h.Get("X-Gogs-Event"); v != "" {
		return model.PlatformGogs, v
	}
	if v := h.Get("X-Gitlab-Event"); v != "" {
		return model.PlatformGitLab, v
	}
	if v := h.Get("X-GitHub-Event"); v != "" {
		return model.PlatformGitHub, v
	}
	return "", ""
}

func extractDeliveryID(platformName string, h http.Header) string {
	switch platformName {
	case model.PlatformGitea:
		return h.Get("X-Gitea-Delivery")
	case model.PlatformGogs:
		return h.Get("X-Gogs-Delivery")
	case model.PlatformGitLab:
		if v := h.Get("X-Gitlab-Event-UUID"); v != "" {
			return v
		}
		return h.Get("X-Gitlab-Delivery")
	case model.PlatformGitHub:
		return h.Get("X-GitHub-Delivery")
	}
	return ""
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if m == nil {
			return ""
		}
		if v, ok := m[k]; ok {
			switch t := v.(type) {
			case string:
				if t != "" {
					return t
				}
			case float64:
				return fmt.Sprintf("%.0f", t)
			}
		}
	}
	return ""
}

func mapField(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return nil
}

func extractRepo(payload map[string]any) (owner, repo string) {
	repoObj := mapField(payload, "repository")
	if repoObj == nil {
		repoObj = mapField(payload, "project")
	}
	if repoObj == nil {
		return "", ""
	}
	if full := strField(repoObj, "full_name"); full != "" {
		// Use the last slash so nested GitLab namespaces (group/sub/repo) keep
		// the full subgroup path as owner.
		if idx := strings.LastIndex(full, "/"); idx > 0 {
			return full[:idx], full[idx+1:]
		}
	}
	if pathWithNS := strField(repoObj, "path_with_namespace"); pathWithNS != "" {
		last := strings.LastIndex(pathWithNS, "/")
		if last > 0 {
			return pathWithNS[:last], pathWithNS[last+1:]
		}
	}
	name := strField(repoObj, "name")
	ownerObj := mapField(repoObj, "owner")
	namespace := mapField(payload, "project")
	o := ""
	if ownerObj != nil {
		o = strField(ownerObj, "login", "username", "name")
	}
	if o == "" && namespace != nil {
		if ns := mapField(namespace, "namespace"); ns != nil {
			o = strField(ns, "full_path", "path", "name")
		}
	}
	if o == "" && strings.Contains(name, "/") {
		idx := strings.LastIndex(name, "/")
		return name[:idx], name[idx+1:]
	}
	return o, name
}

func classifyEvent(platformName, eventName string, payload map[string]any) (kind, refName, ignoreReason string) {
	ref := strField(payload, "ref")
	refType := strField(payload, "ref_type")
	switch platformName {
	case model.PlatformGitea, model.PlatformGogs:
		switch eventName {
		case "push":
			if strings.HasPrefix(ref, "refs/tags/") {
				return "", "", "tag push ignored"
			}
			if !strings.HasPrefix(ref, "refs/heads/") {
				return "", "", "unsupported ref"
			}
			return "push", strings.TrimPrefix(ref, "refs/heads/"), ""
		case "create":
			if refType != "tag" {
				return "", "", "create event is not a tag"
			}
			name := strings.TrimPrefix(ref, "refs/tags/")
			return "tag", name, ""
		default:
			return "", "", "event " + eventName + " ignored"
		}
	case model.PlatformGitLab:
		switch eventName {
		case "Push Hook":
			if !strings.HasPrefix(ref, "refs/heads/") {
				return "", "", "unsupported ref"
			}
			return "push", strings.TrimPrefix(ref, "refs/heads/"), ""
		case "Tag Push Hook":
			return "tag", strings.TrimPrefix(ref, "refs/tags/"), ""
		default:
			return "", "", "event " + eventName + " ignored"
		}
	case model.PlatformGitHub:
		switch eventName {
		case "push":
			if strings.HasPrefix(ref, "refs/tags/") {
				return "", "", "tag push ignored"
			}
			if !strings.HasPrefix(ref, "refs/heads/") {
				return "", "", "unsupported ref"
			}
			return "push", strings.TrimPrefix(ref, "refs/heads/"), ""
		case "create":
			if refType != "tag" {
				return "", "", "create event is not a tag"
			}
			return "tag", ref, ""
		default:
			return "", "", "event " + eventName + " ignored"
		}
	}
	return "", "", "unsupported platform"
}

func verifySignature(platformName string, h http.Header, query url.Values, body []byte, secret string) bool {
	switch platformName {
	case model.PlatformGitea:
		sig := strings.ToLower(strings.TrimSpace(h.Get("X-Gitea-Signature")))
		if sig == "" {
			return false
		}
		expected := hmacHex(body, secret)
		return subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) == 1
	case model.PlatformGitHub:
		sig := strings.ToLower(strings.TrimSpace(h.Get("X-Hub-Signature-256")))
		if !strings.HasPrefix(sig, "sha256=") {
			return false
		}
		expected := hmacHex(body, secret)
		return subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(sig, "sha256=")), []byte(expected)) == 1
	case model.PlatformGitLab:
		token := h.Get("X-Gitlab-Token")
		if token == "" {
			return false
		}
		return subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
	case model.PlatformGogs:
		provided := query.Get("secret")
		if provided != "" {
			return subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) == 1
		}
		sig := h.Get("X-Gogs-Signature")
		if sig != "" {
			expected := hmacHex(body, secret)
			return subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(expected)) == 1
		}
		return false
	}
	return false
}

func hmacHex(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func extractCommits(payload map[string]any) (after, before string) {
	before = strField(payload, "before")
	after = strField(payload, "after", "checkout_sha", "sha")
	if after == "" {
		if hc := mapField(payload, "head_commit"); hc != nil {
			after = strField(hc, "id")
		}
	}
	return after, before
}

// fetchConfig loads gitage.config.* via platform API at the pushed ref (trying
// candidates in priority order), falling back to deployed config on disk, then
// the default template.
func (w *WebhookService) fetchConfig(ctx context.Context, b *model.RepositoryBinding, platformName, kind string, payload map[string]any, branch, tag, after string) *model.BranchConfig {
	ref := after
	if kind == "tag" {
		ref = tag
	}
	if ref == "" {
		ref = branch
	}
	client, err := w.Platform.HostClientForBinding(b)
	if err == nil && client != nil && ref != "" {
		apiCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		data, fileName, found, ferr := fetchBranchConfigFromHost(apiCtx, client, b.Owner, b.Repo, ref)
		cancel()
		if ferr != nil {
			if w.Log != nil {
				w.Log.ForComponent(componentWebhook).Warn("从平台 API 读取分支内容配置失败，回退到已部署配置",
					"event", "webhook.config_fetch_failed",
					"branch", b.Owner+"/"+b.Repo+"/"+b.BranchKey,
					"ref", ref,
					"error", platform.ErrorString(ferr),
				)
			}
		} else if found {
			if cfg, perr := ParseBranchConfigNamed(fileName, data); perr == nil {
				return &cfg
			} else if w.Log != nil {
				w.Log.ForComponent(componentWebhook).Warn("平台 API 返回的分支内容配置解析失败，回退到已部署配置",
					"event", "webhook.config_parse_failed",
					"branch", b.Owner+"/"+b.Repo+"/"+b.BranchKey,
					"ref", ref,
					"file", fileName,
					"error", platform.ErrorString(perr),
				)
			}
		}
	}
	// Fallback: deployed config on disk.
	if cfg, fileName, found, derr := ReadBranchConfigDir(BranchDirPath(w.Cfg.Paths.ProjectRoot, b.Owner, b.Repo, b.BranchKey)); derr == nil && found {
		return &cfg
	} else if derr != nil && w.Log != nil {
		w.Log.ForComponent(componentWebhook).Warn("已部署分支内容配置解析失败，使用默认配置模板",
			"event", "webhook.config_parse_failed",
			"branch", b.Owner+"/"+b.Repo+"/"+b.BranchKey,
			"file", fileName,
			"error", platform.ErrorString(derr),
		)
	}
	// Default config template from runtime settings: leave Branch empty so the
	// binding's branch governs deployment.
	cfg := w.Cfg.DefaultBranchConfig()
	cfg.Branch = ""
	return &cfg
}

func toSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return []any{}
}

func strSlice(v any) []string {
	out := []string{}
	for _, item := range toSlice(v) {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// normalizePayload converts platform payloads to the legacy Gitea-compatible push shape.
func normalizePayload(platformName, kind string, payload map[string]any, owner, repo, ref, before, after, tag string) map[string]any {
	if platformName == model.PlatformGitea || platformName == model.PlatformGogs {
		// Already Gitea compatible; return shallow copy.
		out := make(map[string]any, len(payload))
		for k, v := range payload {
			out[k] = v
		}
		out["gitage_platform"] = platformName
		if _, ok := out["repository"]; !ok {
			out["repository"] = map[string]any{"full_name": owner + "/" + repo, "name": repo, "owner": map[string]any{"login": owner, "username": owner}}
		}
		if _, ok := out["commits"]; !ok {
			out["commits"] = []any{}
		}
		return out
	}
	commitsIn := toSlice(payload["commits"])
	commits := make([]any, 0, len(commitsIn))
	var lastCommit map[string]any
	for _, c := range commitsIn {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		authorObj := mapField(cm, "author")
		if authorObj == nil {
			authorObj = map[string]any{}
		}
		username := strField(authorObj, "username", "name", "login")
		entry := map[string]any{
			"id":      strField(cm, "id", "sha"),
			"message": strField(cm, "message"),
			"url":     strField(cm, "url"),
			"author": map[string]any{
				"name":     strField(authorObj, "name"),
				"email":    strField(authorObj, "email"),
				"username": username,
			},
			"committer": map[string]any{
				"name":     strField(authorObj, "name"),
				"email":    strField(authorObj, "email"),
				"username": username,
			},
			"timestamp": strField(cm, "timestamp"),
			"added":     strSlice(cm["added"]),
			"removed":   strSlice(cm["removed"]),
			"modified":  strSlice(cm["modified"]),
		}
		if u := strField(cm, "url"); u == "" {
			entry["url"] = strField(mapField(payload, "project"), "web_url") + "/commit/" + strField(cm, "id", "sha")
		}
		commits = append(commits, entry)
		lastCommit = entry
	}
	var repoObj map[string]any
	if platformName == model.PlatformGitLab {
		project := mapField(payload, "project")
		if project == nil {
			project = mapField(payload, "repository")
		}
		ns := mapField(project, "namespace")
		ownerName := strField(ns, "full_path", "path", "name")
		if ownerName == "" {
			ownerName = owner
		}
		webURL := strField(project, "web_url", "html_url")
		repoObj = map[string]any{
			"id":             project["id"],
			"name":           strField(project, "name"),
			"full_name":      firstNonEmpty(strField(project, "path_with_namespace"), owner+"/"+repo),
			"description":    strField(project, "description"),
			"html_url":       webURL,
			"clone_url":      strField(project, "git_http_url", "http_url", "git_ssh_url"),
			"ssh_url":        strField(project, "git_ssh_url"),
			"website":        strField(project, "web_url"),
			"private":        project["visibility"] != "public",
			"fork":           false,
			"created_at":     nowRFC3339(),
			"updated_at":     nowRFC3339(),
			"pushed_at":      nowRFC3339(),
			"default_branch": strField(project, "default_branch"),
			"owner": map[string]any{
				"login":      ownerName,
				"username":   ownerName,
				"full_name":  ownerName,
				"avatar_url": "",
			},
		}
		pusherName := firstNonEmpty(strField(payload, "user_username"), strField(payload, "user_name"))
		pusher := map[string]any{
			"login":     pusherName,
			"username":  pusherName,
			"full_name": firstNonEmpty(strField(payload, "user_name"), pusherName),
			"email":     strField(payload, "user_email"),
		}
		if kind == "tag" && len(commits) > 0 {
			lastCommit, _ = commits[len(commits)-1].(map[string]any)
		}
		out := map[string]any{
			"ref":             ref,
			"before":          before,
			"after":           after,
			"compare_url":     webURL + "/compare/" + before + "..." + after,
			"commits":         commits,
			"head_commit":     lastCommit,
			"repository":      repoObj,
			"pusher":          pusher,
			"sender":          pusher,
			"forced":          false,
			"gitage_platform": model.PlatformGitLab,
		}
		if kind == "tag" {
			out["ref"] = "refs/tags/" + tag
			if hc := mapField(payload, "head_commit"); hc != nil {
				// not present in GitLab; fine
			}
		}
		return out
	}
	// GitHub
	gr := mapField(payload, "repository")
	if gr == nil {
		gr = map[string]any{}
	}
	gOwner := mapField(gr, "owner")
	if gOwner == nil {
		gOwner = map[string]any{}
	}
	ownerLogin := firstNonEmpty(strField(gOwner, "login"), owner)
	htmlURL := strField(gr, "html_url")
	repoObj = map[string]any{
		"id":             gr["id"],
		"name":           firstNonEmpty(strField(gr, "name"), repo),
		"full_name":      firstNonEmpty(strField(gr, "full_name"), owner+"/"+repo),
		"description":    strField(gr, "description"),
		"html_url":       htmlURL,
		"clone_url":      strField(gr, "clone_url"),
		"ssh_url":        strField(gr, "ssh_url"),
		"website":        strField(gr, "homepage"),
		"private":        gr["private"] == true,
		"fork":           gr["fork"] == true,
		"created_at":     firstNonEmpty(strField(gr, "created_at"), nowRFC3339()),
		"updated_at":     firstNonEmpty(strField(gr, "updated_at", "pushed_at"), nowRFC3339()),
		"pushed_at":      firstNonEmpty(strField(gr, "pushed_at"), nowRFC3339()),
		"default_branch": strField(gr, "default_branch"),
		"owner": map[string]any{
			"login":      ownerLogin,
			"username":   ownerLogin,
			"full_name":  ownerLogin,
			"avatar_url": strField(gOwner, "avatar_url"),
		},
	}
	gPusher := mapField(payload, "pusher")
	pname := ""
	pemail := ""
	if gPusher != nil {
		pname = strField(gPusher, "name")
		pemail = strField(gPusher, "email")
	}
	pusher := map[string]any{
		"login":     pname,
		"username":  pname,
		"full_name": pname,
		"email":     pemail,
	}
	sender := mapField(payload, "sender")
	senderObj := map[string]any{
		"login":      firstNonEmpty(strField(sender, "login"), pname),
		"username":   firstNonEmpty(strField(sender, "login"), pname),
		"full_name":  firstNonEmpty(strField(sender, "login"), pname),
		"avatar_url": strField(sender, "avatar_url"),
	}
	var headCommit map[string]any
	if hc := mapField(payload, "head_commit"); hc != nil {
		authorObj := mapField(hc, "author")
		username := strField(authorObj, "username", "name")
		headCommit = map[string]any{
			"id":      strField(hc, "id"),
			"message": strField(hc, "message"),
			"url":     strField(hc, "url"),
			"author": map[string]any{
				"name":     strField(authorObj, "name"),
				"email":    strField(authorObj, "email"),
				"username": username,
			},
			"timestamp": firstNonEmpty(strField(hc, "timestamp"), nowRFC3339()),
			"added":     strSlice(hc["added"]),
			"removed":   strSlice(hc["removed"]),
			"modified":  strSlice(hc["modified"]),
		}
	}
	out := map[string]any{
		"ref":             ref,
		"before":          before,
		"after":           after,
		"compare_url":     firstNonEmpty(strField(payload, "compare"), htmlURL+"/compare/"+before+"..."+after),
		"commits":         commits,
		"head_commit":     headCommit,
		"repository":      repoObj,
		"pusher":          pusher,
		"sender":          senderObj,
		"forced":          payload["forced"] == true,
		"gitage_platform": model.PlatformGitHub,
	}
	if kind == "tag" {
		out["ref"] = "refs/tags/" + tag
		out["commits"] = []any{}
		out["head_commit"] = nil
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
