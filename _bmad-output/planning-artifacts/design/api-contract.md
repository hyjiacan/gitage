# Gitage API 契约（/api/v1 + 兼容端点）

> 配套：`ARCHITECTURE-SPINE.md` AD-1/AD-10、`requirements-spec.md` §7、`system-design.md`。
> 约定：JSON camelCase；时间为 RFC3339 UTC；错误体固定 `{"error":{"code":"...","message":"...","details":{...}}}`；列表 `{"items":[],"total":0,"page":1,"pageSize":20}`；写请求 `Content-Type: application/json`，未知字段拒绝（400 `VALIDATION_ERROR`）；请求体上限 1 MiB（webhook 5 MiB，文件 API 文本读取 5 MiB）。所有 `/api/v1` 写请求（非 GET/HEAD/OPTIONS）必须携带 `X-Requested-With: XMLHttpRequest` 且 `Origin`（或 `Referer`）与 `PUBLIC_URL`（未配置时与请求 Host）同源，否则 403 `FORBIDDEN`。

## 1. 错误码注册表

| code | HTTP | 含义 |
|---|---|---|
| `UNAUTHORIZED` | 401 | 未登录/会话失效/Webhook 验签失败 |
| `FORBIDDEN` | 403 | 已登录但无权限/CSRF 校验失败 |
| `NOT_FOUND` | 404 | 资源或路由不存在 |
| `VALIDATION_ERROR` | 400 | 参数/请求体校验失败，`details` 可含字段错误 |
| `CONFLICT` | 409 | 唯一键冲突/重复资源 |
| `DEPLOYING` | 503 | 目标分支正在部署 |
| `PAYLOAD_TOO_LARGE` | 413 | 请求体/文件超限 |
| `RATE_LIMITED` | 429 | 登录限流 |
| `PRECONDITION_FAILED` | 412 | 前置条件不满足（如未初始化管理员/主密钥缺失） |
| `SERVICE_UNAVAILABLE` | 503 | 无管理员（登录不可用）等 |
| `INTERNAL` | 500 | 未预期错误（不暴露内部细节） |

## 2. 公开只读 API

### GET /api/v1/meta
响应：`{name, description, kkFileViewUrl, enableFileInfo, fileInfoMode, features:{authProviders:[...], previewOffice:bool}, version}`

### GET /api/v1/projects?user=&page=1&pageSize=20&sort=updatedAt
`sort ∈ updatedAt | name`。响应分页；`items[]` 为项目分支条目：
```json
{"owner":"u","repo":"p","branch":"feature/x","branchKey":"feature~x","push":{...},"readme":"readme.md","updatedAt":"2026-12-17T08:00:00Z"}
```
`readme`：分支根下第一个匹配 `^readme`（不区分大小写）的文件名，无则 `""`。

### GET /api/v1/users/:user/projects?page=&pageSize=
响应分页，`items[]` 同上；`:user` 非法或不存在返回空列表（不 404？—— 用户不存在返回 404 `NOT_FOUND`，与旧行为对齐由前端展示 404 页；无项目返回空 items）。

### GET /api/v1/projects/:user/:project/:branchKey
响应：`{owner, repo, branch, branchKey, config:{type,path,index,branch,tag,ignore}, push:{...}, pageConfig:{type,path,index,contentRoot,hasIndex}, readme, repoUrl, editUrlBase, updatedAt}`；分支不存在 404。

### GET /api/v1/projects/:user/:project/:branchKey/tree?path=
`path` 为相对内容根的斜杠路径（空=内容根）。响应：`{path, items: TreeNode[]}`；`TreeNode`：`{name, path, type:"dir"|"file", ext, size, isImage, isSvg, previewType, meta:{user,date,message}}`；`path` 相对内容根。路径非法 400，目录不存在 404。

### GET /api/v1/projects/:user/:project/:branchKey/catalog
响应：`{items: CatalogNode[]}`；目录 `{type:"dir", name, children, meta}`，文件 `{type:"file", name, ext, file, meta}`，`file` 为 `encodeURI(相对内容根路径)`。

### GET /api/v1/projects/:user/:project/:branchKey/file?path=
文本类（previewType ∈ markdown/text/code/json 等文本扩展名）返回：
`{path, name, ext, size, previewType, meta, encoding:"utf-8"|"gb18030"|"utf-16le"|"utf-16be", content:"..."}`；二进制类型返回 415 `VALIDATION_ERROR` 并提示使用 `/raw`（`previewType ∈ office/pdf/image/svg` 的元数据可返回 `{path,name,ext,size,previewType,meta,rawUrl}` 不带 content）。文件不存在 404；超 5 MiB 413。

### GET /api/v1/projects/:user/:project/:branchKey/file-meta?paths=a,b,c
`paths` 相对内容根，逗号分隔或重复参数，≤50；响应：`{items:[{path, meta:{user,date,message}}]}`；mode=off 时全部空 meta。

### GET /api/v1/projects/:user/:project/:branchKey/deploy-status
`{state:"idle"|"queued"|"running", task?:{id,status,createdAt,startedAt,error}}`

### GET /api/v1/projects/:user/:project/:branchKey/recent-updates?limit=50
`{items:[{path,name,meta:{user,date,message}}]}` 按时间降序。

### 认证
- `GET /api/v1/auth/providers` → `{providers:[{name:"local"|"oidc"|"oauth2"|"ldap", enabled:bool, loginUrl?:string}]}`
- `POST /api/v1/auth/login` body `{username,password}` → `{user:User}` + `Set-Cookie: gitage_session=...; HttpOnly; SameSite=Lax; Path=/[; Secure]`。无管理员 503 `SERVICE_UNAVAILABLE`；错误凭据 401；限流 429。
- `POST /api/v1/auth/logout` → 204（匿名幂等）；清除 cookie，删除会话。
- `GET /api/v1/auth/me` → `{user:User}`（未登录 401）。
- `POST /api/v1/auth/login/:provider`（ldap）body `{username,password}`；`GET /api/v1/auth/login/:provider`（oidc/oauth2）302 跳转；`GET /api/v1/auth/callback/:provider` 回调建立会话后 302 `/manage`。
- `User`：`{id, username, displayName, email, role:"admin"|"user", enabled, createdAt, updatedAt, identities?:[{provider,subject,email,displayName}]}`

## 3. 个人工作台 `/api/v1/me/**`（需登录）

| Method | Path | 说明 |
|---|---|---|
| GET | `/me/profile` | `{user}` 含 identities |
| PATCH | `/me/profile` | body `{displayName?, email?}` |
| PUT | `/me/password` | body `{currentPassword, newPassword}`（≥8） |
| GET | `/me/sessions` | `{items:[{id, current:bool, createdAt, expiresAt, userAgent, ip}]}` |
| DELETE | `/me/sessions/:id` | 删除自己的指定会话（`id` 为会话 id 哈希前 16 位不透明串） |
| POST | `/me/credentials` | body `{platform, baseUrl, authType:"token"|"basic", username?, name, secret}` → Credential（脱敏） |
| GET | `/me/credentials` | 自己创建的凭据列表（脱敏） |
| PUT | `/me/credentials/:id` | 更新 `{baseUrl?, authType?, username?, name?, secret?}` |
| DELETE | `/me/credentials/:id` | 删除（存在绑定则 409） |
| POST | `/me/credentials/:id/test` | 调平台 API 验证 → `{ok:bool, message, username?}` |
| GET | `/me/repositories` | 自己创建的仓库绑定列表（含 credentialName、hook 状态、branch/branchKey） |
| POST | `/me/repositories` | body `{credentialId, owner, repo, branch}` → binding；可带 `registerHook:true` |
| PUT | `/me/repositories/:id` | 更新 `{branch?, enabled?, credentialId?}` |
| DELETE | `/me/repositories/:id?deleteHook=true` | 解绑；`deleteHook=true` 先删平台 Hook（失败 502/错误返回，不删除 DB） |
| POST | `/me/repositories/:id/hook` | 生成/复用 secret 并幂等注册/更新平台 Hook → binding（hookUrl、webhookId、secretLast4 或一次性 `webhookSecret` 仅创建/轮换响应返回） |
| DELETE | `/me/repositories/:id/hook` | 删除平台 Hook（存在时），清空 webhookId |
| POST | `/me/repositories/:id/deploy` | 创建手动部署任务 → `{task}` |
| GET | `/me/repositories/:id/config` | 只读 `{config, raw}`（从已部署分支或平台拉取） |
| GET | `/me/deploy-tasks?status=&page=&pageSize=` | 自己仓库的任务分页 |
| POST | `/me/deploy-tasks/:id/retry` | 失败任务重试 → `{task}` |

`Credential`（脱敏）：`{id, platform, baseUrl, authType, username, name, secretMasked, secretLast4, ownerUserId, createdAt, updatedAt}`；`secretMasked` 固定 `"••••••••"` 加尾 4 位（如 `"••••••••ab12"`）。创建响应可额外返回 `webhookSecret`（仅 hook 注册/轮换时一次）。

`Binding`：`{id, credentialId, credentialName, platform, owner, repo, branch, branchKey, hookUrl, webhookId, hookRegistered, enabled, ownerUserId, createdAt, updatedAt}`。

`DeployTask`：`{id, bindingId, owner, repo, branch, branchKey, deliveryId, event, ref, commitBefore, commitAfter, status, error, attempt, createdAt, startedAt, finishedAt}`（列表不含大字段 payload）。

## 4. 系统管理 `/api/v1/admin/**`（需 admin）

| Method | Path | 说明 |
|---|---|---|
| GET | `/admin/users?page=&pageSize=&q=` | 用户分页（含 identities） |
| POST | `/admin/users` | body `{username, password, displayName, email, role}` |
| GET | `/admin/users/:id` | 用户详情 |
| PATCH | `/admin/users/:id` | body `{displayName?, email?, role?, enabled?}` |
| DELETE | `/admin/users/:id` | 删除（不能删除自己/最后一个管理员） |
| POST | `/admin/users/:id/reset-password` | body `{newPassword}` |
| POST | `/admin/users/:id/toggle` | 禁用/启用（不能禁用自己/最后一个管理员） |
| GET/POST/PUT/DELETE | `/admin/credentials[/:id]`、`POST /admin/credentials/:id/test` | 全部凭据管理（同 /me 语义，无 owner 限制） |
| GET/POST/PUT/DELETE | `/admin/repositories[/:id]`、`POST/DELETE /admin/repositories/:id/hook`、`POST /admin/repositories/:id/deploy`、`GET /admin/repositories/:id/config`、`DELETE ?deleteHook=true` | 全部仓库绑定管理（同 /me 语义） |
| GET | `/admin/deploy-tasks?status=&owner=&repo=&page=&pageSize=` | 全局任务分页 |
| POST | `/admin/deploy-tasks/:id/retry` | 重试失败任务 |
| GET | `/admin/config` | 系统配置视图（只读路径/密钥状态/站点/预览/认证/部署/文件元信息；敏感字段脱敏） |
| PATCH | `/admin/config` | 可运行期修改的运行时设置（`site.name`, `site.description`, `preview.kkfileview_url` 写入 `settings` 表覆盖）；其余 400 |
| GET | `/admin/audit-logs?action=&actor=&result=&page=&pageSize=` | 审计日志分页（含 actorUsername） |
| GET | `/admin/audit-logs/export` | 导出 JSON（同筛选，上限 10000） |
| GET | `/admin/health` | `{status:"ok", database:{ok,path}, paths:{...writable}, deploy:{running,queued,maxConcurrent}, fileInfo:{mode,indexedBranches}, version, uptimeSeconds}` |
| POST | `/admin/cache/rebuild` | 重建内存索引与元信息索引 → `{ok, projects, branches, elapsedMs}` |

## 5. Webhook 兼容端点

`POST /hook/`（非 POST 405）
- 验签/解析成功入队：`200 {"code":"OK"}`；忽略事件：`200 {"code":"OK","message":"Ignore: <reason>"}`；重复投递：`200 {"code":"OK","message":"Duplicate delivery"}`。
- 失败：`400/401/413` JSON `{"code":"FAIL","message":"..."}`（验签失败 401，不暴露细节）。

## 6. `/raw` 兼容端点

`GET|HEAD /raw/:user/:project/:branchKey/*`（另 `/raw/:user/:project/:branchKey` 根路径同样处理）
- 部署中：`503` + `Retry-After: 5`，文本 `项目正在部署，请稍等片刻`。
- 目录且存在 `<dir>/index.html`：返回该文件（text/html）。
- 目录无 index.html：`302 Location: /projects/<u>/<p>/<branchKey>/<相对内容根路径>`。
- 文件：原始字节；`Content-Type` 按显式 MIME 表；文本附加 `; charset=<探测编码>`；`ETag`（`"<size>-<mtime unix nano hex>"`）、`Last-Modified`、支持 `If-None-Match`/`If-Modified-Since`/单区间 `Range`（206/416）；`?download` 追加 `Content-Disposition: attachment; filename*=UTF-8''<urlencoded>`。
- 主动内容（html/xhtml/svg/xml）：`Content-Security-Policy: sandbox; default-src 'none'`。
- 不存在/越权/非法路径：404 纯文本（越权与不存在统一 404，不泄漏）。
- `/readme.(md|markdown|txt|text)` 特例：从分支根解析，其余从内容根解析。

## 7. 静态与 SPA 路由

优先级：`/api/v1/**` → `/hook/` → `/raw/**` → `/assets/**` → `/healthz` → SPA 页面 → SPA fallback。
- `/api/v1/**` 未匹配 JSON 404；`/api/tokens/**` JSON 404（`NOT_FOUND`）。
- `/assets/*` 从嵌入 dist 提供（`Cache-Control: public, max-age=31536000, immutable`）。
- 公开入口页面：`/`、`/projects`、`/projects/**`、`/about` → `index.html`；管理入口：`/manage`、`/manage/**` → `admin.html`；均无缓存 HTML + CSP。
- 页面路径无尾斜杠且末段不含 `.` → 301 补 `/`（保留查询串）。
- 其他 GET/HEAD → `index.html` 200（SPA 404 视图）；其余方法 404。
- 安全头（全站）：`X-Content-Type-Options: nosniff`；HTML 响应：`Referrer-Policy: same-origin`、`X-Frame-Options: DENY`、`Content-Security-Policy`（见 system-design §安全）。

## 8. 健康检查

`GET /healthz` → `200 {"status":"ok"}` 或 `503 {"status":"degraded","error":"..."}`（DB ping 失败/目录不可写）。

> 实现补充（2026-12-17）：`/raw` 与内容 API 的相对路径以内容根为基准；内容根目录无 `index.html` 的 `/raw` 302 目标为 `/projects/:u/:p/:b/?view=dir`；`repository_binding` 响应包含 `owner`；凭据视图包含 `ownerUsername`。完整差异见 `_bmad-output/implementation-artifacts/deviations.md`。
