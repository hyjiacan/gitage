# Gitage 重写完整设计文档（Go + Gin / Vue 3）

> 配套：`ARCHITECTURE-SPINE.md`（不变量契约）、`../../requirements-spec.md`（AS-IS 需求基线）、`../../architecture-design.md`（初版映射草稿）。
> 日期：2026-12-17　状态：草案（供评审）

---

## 1. 目标与范围

- 用 **Go + Gin** 重写 Node.js 服务端；用 **Vue 3 + Vite + TypeScript + Element Plus** 实现前后端分离前端
- 保持旧 URL 形态兼容（`/projects/...` 页面路径、`/raw/...` 文件端点、`/hook/` webhook）
- 内容产物格式兼容：`projects/<owner>/<repo>/<branch>/`、`gitage.push.json`、`gitage.config.json`
- 全新配置（YAML）+ 元数据存储（SQLite）+ `gitage migrate` 迁移工具
- 认证：内置本地账密 + 可插拔 OIDC/OAuth2/LDAP；管理接口统一鉴权
- Git 平台凭据（PAT）管理：自动幂等写/更新/删除 Webhook、拉取配置、克隆认证
- 每仓库自动生成 Webhook Secret 并强校验
- 预览：Office/Visio/XMind/PPT/PPTX 交给 kkFileView；PDF/图片/SVG/Markdown/代码前端原生渲染
- 完全废弃 WET 模板引擎；缓存不兼容旧 `.cache/`，启动时从 `projects/` 重建
- 部署：SQLite 持久化任务队列 + 按仓库串行 + staging 原子发布

非目标：全文检索、多租户、仓库权限细粒度控制、TLS 终止实现、历史版本管理（仅保留当前版本）。

---

## 2. 系统架构（C4 简化）

### 2.1 Context

```mermaid
flowchart LR
  User["内网用户<br/>浏览器"] --> SPA["Vue 3 SPA"]
  GitHost["Git 平台<br/>Gitea/Gogs/GitLab/GitHub"] -->|"Webhook POST /hook/"| SRV["Gitage Go 服务"]
  Admin["管理员"] --> SPA
  SPA -->|"/api/v1, /raw/..."| SRV
  SPA -.->|"iframe onlinePreview"| KK["kkFileView 外部服务"]
  SRV -->|"Git 平台 API (PAT)"| GitHost
  SRV -->|"git CLI"| GitCmd["系统 git"]
  SRV -->|"SQLite"| DB[("data/gitage.db")]
  SRV -->|"读写产物/工作区"| FS[("projects/ repos/")]
  KK -.->|"GET /raw/..."| SRV
```

### 2.2 Container / 内部模块

```mermaid
flowchart TB
  subgraph Go["gitage 单二进制"]
    subgraph Handler["internal/handler"]
      H1["REST /api/v1"]
      H2["/raw/* 文件端点"]
      H3["/hook/ webhook 入口"]
      H4["SPA 静态资源 + history fallback"]
      MW["中间件: 请求日志/恢复/鉴权/CSRF/限流"]
    end
    subgraph Service["internal/service"]
      S1["auth"]
      S2["platform (凭据/平台 API/hook 注册)"]
      S3["webhook"]
      S4["deploy (队列/发布)"]
      S5["content (列表/目录树/文件/previewType)"]
      S6["admin/token"]
    end
    subgraph Store["internal/store"]
      ST1["SQLite repositories + migrations"]
      ST2["内存缓存/列表索引"]
    end
    subgraph Platform["internal/platform"]
      P1["git CLI 封装 (exec.Command)"]
      P2["文件系统/编码探测/复制忽略规则"]
      P3["Git 平台 HTTP 客户端"]
      P4["config (YAML+env+flag)"]
      P5["logging (slog+lumberjack)"]
    end
  end
  Embedded["web/dist (go:embed)"]
  Handler --> Service
  Service --> Store
  Service --> Platform
  Handler --- Embedded
```

**依赖方向（强制）**：`handler → service → store | platform | model`，`model` 仅依赖标准库；`handler` 不直接访问 `store/platform`。依赖通过 `cmd/gitage/main.go` 显式构造注入。

---

## 3. 目录与包结构

> 新实现在**仓库根目录**开发（分支 `rewrite-go-vue`）；旧 Node.js 实现整体移入 `legacy/` 并保持不动直至切换。
> Go 包**扁平**：`internal/{handler,service,store,platform,model}` 下不建子包；按域拆文件（如 `service/auth_local.go`、`service/deploy.go`、`platform/githost_gitea.go`）。依赖方向 `handler → service | model`，`service → store | platform | model`，`store | platform → model`。

```text
gitage/                       # 仓库根（新实现）
  legacy/                     # 旧 Node.js 实现（app/ web/ tools/ package.json ... 移入此处）
  cmd/gitage/
    main.go                   # 启动、配置、DI、HTTP server、优雅退出、worker
    migrate.go                # gitage migrate 子命令
    initadmin.go              # gitage init-admin 子命令
  internal/
    model/                    # 实体、DTO、错误码（仅标准库）
    handler/
      router.go               # 路由注册与优先级
      middleware.go           # 鉴权、CSRF、日志、恢复、请求大小限制、安全头
      api_*.go                # /api/v1 handlers（projects/content/admin/auth/meta）
      raw.go                  # 旧 /raw 兼容端点
      webhook.go              # /hook/ 入口
      spa.go                  # 静态资源 + fallback
    service/
      auth_local.go auth_oidc.go auth_ldap.go auth.go
      platform.go hooks.go webhook.go deploy.go content.go preview.go admin.go
    store/
      db.go migrations/ credentials.go bindings.go deploy_tasks.go
      users.go sessions.go cache.go
    platform/
      gitcli.go fs.go encoding.go ignore.go
      githost_gitea.go githost_gogs.go githost_gitlab.go githost_github.go
      config.go logging.go
  web/                        # Vue 3 + Vite + TS（多入口 MPA：public + admin 两个 HTML）
    index.html                # 普通用户入口：首页/列表/文档/目录浏览/文件预览/关于/公开错误页
    admin.html                # 管理入口：登录 + 管理后台（凭据、仓库绑定/Hook、部署任务、配置）
    embed.go                  # //go:embed all:dist
    src/
      entries/public.ts, entries/admin.ts   # 两套入口（各自 router/store，独立 bundle）
      api/                    # client.ts 与按域 API 封装
      stores/                 # auth, project, ui
      router/public.ts, router/admin.ts     # 公开页面沿用旧路径；管理统一 /manage/**
      views/                  # HomeView, ProjectsView, UserView, FileViewView,
                              # ManageView, AboutView, NotFoundView, LoginView
      components/             # CatalogTree, MarkdownView, FilePreview(kkFile/PDF/image),
                              # ExplorerList, LoginDialog, ...
  config.example.yaml
  Dockerfile
  docker-compose.yml          # gitage + 可选 kkFileView sidecar
  data/                       # 运行时 SQLite（gitignored）
```

---

## 4. 数据模型（SQLite）

驱动：`modernc.org/sqlite`（纯 Go，无 CGO），单文件 `data/gitage.db`，开启 WAL、`foreign_keys=ON`、`busy_timeout`；DSN 通过 `_pragma` 参数配置。**单进程单写者假设**（一个 gitage 进程独占一个数据库文件，运维文档注明）。迁移 SQL 通过内嵌执行，启动自动迁移。

```mermaid
erDiagram
  PLATFORM_CREDENTIAL ||--o{ REPOSITORY_BINDING : has
  REPOSITORY_BINDING ||--o{ DEPLOY_TASK : receives
  ADMIN_USER ||--o{ SESSION : has
  ADMIN_USER ||--o{ API_TOKEN : owns
  AUTH_IDENTITY }o--|| ADMIN_USER : links
```

| 表 | 关键字段 | 说明 |
|---|---|---|
| `platform_credential` | `id TEXT PK`, `platform TEXT`, `base_url TEXT`, `auth_type TEXT (token|basic)`, `username TEXT`(basic 时必填), `secret_enc TEXT`, `name TEXT`, `owner_user_id TEXT FK`, `created_at`, `updated_at` | Git 平台访问凭据：`token` 为 PAT；`basic` 为账密（仅老平台/实例不支持 PAT 时显式选择）；密文以 `v1:<key_id>:<nonce>:<ciphertext>` AES-256-GCM（AAD=实体 id+字段）加密；唯一约束 `(platform, base_url, name)`；`owner_user_id` 记录创建者（用户自建归自己；管理员/系统创建为系统级） |
| `repository_binding` | `id TEXT PK`, `credential_id FK`, `owner`, `repo`, `branch TEXT`, `webhook_secret_enc TEXT`, `hook_url TEXT`, `webhook_id TEXT`, `enabled INT`, `owner_user_id TEXT FK`, `created_at`, `updated_at` | 唯一 `(credential_id, owner, repo)`；`branch` 为真实分支名（可为多级，路径用 `branchKey`）；`owner_user_id` 记录归属（用户自己加的算自己的，管理员创建为系统级）；保存平台侧 hook id |
| `deploy_task` | `id TEXT PK`, `repository_binding_id FK`, `delivery_id TEXT`, `event TEXT`, `ref TEXT`, `branch TEXT`, `commit_before`, `commit_after`, `status TEXT`, `error TEXT`(脱敏), `attempt INT`, `payload_json TEXT`(原始载荷), `created_at`, `started_at`, `finished_at` | `status ∈ queued,running,success,failed`；`(repository_binding_id, delivery_id)` 去重 |
| `admin_user` | `id TEXT PK`, `username UNIQUE`, `password_hash`, `display_name`, `role TEXT (admin|user)`, `enabled INT`, `created_at`, `updated_at` | 本地账号（argon2id/bcrypt）；角色 `admin`/`user`；不得有硬编码默认密码 |
| `auth_identity` | `id`, `user_id FK`, `provider TEXT (oidc/oauth2/ldap)`, `subject TEXT`, `email TEXT`, `display_name`, `raw_json` | 外部身份映射，唯一 `(provider, subject)` |
| `session` | `id_hash TEXT PK`, `user_id FK`, `expires_at`, `created_at`, `user_agent`, `ip` | 浏览器会话；只存 session id 哈希，登录时轮换 |
| `settings`（可选） | `key PK`, `value` | 运行时可调配置（如公开 URL 覆盖） |
| `audit_log` | `id TEXT PK`, `actor_user_id`, `action TEXT`, `target TEXT`, `result TEXT`, `ip TEXT`, `created_at` | 追加写审计日志：登录/登出、用户创建/禁用/重置密码/角色变更、凭据/仓库/Hook/部署操作、配置变更；管理员可查询/导出（脱敏） |
| `file_meta_index` | `repository_binding_id`, `branch_key`, `path`, `commit_hash`, `author`, `date`, `message`；以及分支级 `last_indexed_commit` | 仅 `file_info.mode=indexed` 时使用的派生索引，可从 git 历史重建；与内容真值分离 |

**真值边界**：项目/分支/文件列表、目录树、push 元数据一律来自 `projects/` 文件系统与 `gitage.push.json`；扫描排除 `.staging`、`#pending#`、`.git` 等内部项。数据库不存内容索引，启动及部署后重建内存索引；派生缓存带代数（generation），部署成功后递增受影响 `fullName` 与全局列表代数，读请求发现代数变化则丢弃并重算。

---

## 5. HTTP 路由与 API 设计

### 5.1 路由总览与优先级

优先级固定：`/api/v1/**` → `/hook/` → `/raw/**` → `/assets/**` → `/healthz` → 已知 SPA 页面路径（公开页 `/`、`/projects/**`、`/about` → `index.html`；管理页 `/manage/**` → `admin.html`，均 history fallback）→ SPA fallback（公开 `index.html`，200）。

| 路径 | 说明 |
|---|---|
| `POST /hook/` | Webhook 入口（路径保持兼容）；非 POST 返回 405 |
| `GET /raw/:user/:project/:branch/**` | 旧文件端点：匿名只读；服务根为 `projects/<owner>/<repo>/<branch>/<config.path||docs>`（`/readme.(md|markdown|txt|text)` 例外指向分支根）；目录：有 `index.html` 返回之，否则 302 到 SPA 浏览页 `/projects/<owner>/<repo>/<branch>/<相对目录>`；文件：原始字节流 + Range/ETag + `?download`；部署中（queued/running）返回 503 + `Retry-After` |
| `GET /projects/**` 等 | SPA 页面入口（Vue Router 复用旧页面路径） |
| `GET /assets/**` | 前端构建静态资源（长缓存 + 内容 hash 文件名） |
| `GET /healthz` | 健康检查（DB ping + 磁盘可写） |
| `/api/v1/**` | REST JSON API（见 5.2） |
| `/api/tokens/**`（旧） | 已废弃，返回 JSON 404（不落入 SPA HTML） |

- 未知 `/api/v1/**` 返回 JSON 404 error；未知非页面路径返回 SPA 404 视图（HTTP 200）。
- 仅对 SPA 页面路径保留旧 301 行为：无尾斜杠且末段无扩展名 → 301 补 `/`（保留查询串）。
- 路径段校验：`owner`、`repo` 满足 `^[A-Za-z0-9][A-Za-z0-9._-]*$`；分支名支持多级（含 `/`），在路径与目录中使用可逆 `branchKey`：`~`→`~~`、`/`→`~`（`feature/x` → `feature~x`）；旧的单段分支目录（不含 `~`）保持原样兼容。其他在 Windows/Linux 文件系统非法或路径不安全的字符（`\ : * ? " < > |`、控制字符、结尾点/空格、`.`/`..`、结尾 `.lock`）在绑定/校验时拒绝，迁移工具报告异常。API JSON 返回真实 `branch` 与 `branchKey`，路径参数一律使用 `branchKey`。tag 部署写入绑定配置的 `branchKey` 目录，不产生独立 tag 目录。
- Gin 配置：关闭框架自带的 `RedirectTrailingSlash`/自动重定向，按上述优先级手工注册 `NoRoute`；JSON 解析启用 `DisallowUnknownFields`；MIME 表以项目内显式映射为准。

### 5.2 REST API 草案（`/api/v1`）

统一约定：标准 HTTP 状态码；错误体 `{"error":{"code":"NOT_FOUND","message":"...","details":{...}}}`；列表返回 `{"items":[],"total":0,"page":1,"pageSize":20}`；JSON camelCase；时间 RFC3339 UTC。

**公开读取（匿名）**
| Method | Path | 说明 |
|---|---|---|
| GET | `/api/v1/meta` | 站点信息（`name`, `description`, `kkFileViewUrl`, `enableFileInfo` 等前端所需配置） |
| GET | `/api/v1/projects?user=&page=&pageSize=&sort=updatedAt` | 项目/分支列表（聚合 `gitage.push.json` 信息 + `readme` 名） |
| GET | `/api/v1/users/:user/projects` | 某用户下的项目分支列表 |
| GET | `/api/v1/projects/:user/:project/:branch` | 分支概览：`config`（gitage.config.json 解析结果）、`push`（原样 push 载荷）、`pageConfig`（type/path/index） |
| GET | `/api/v1/projects/:user/:project/:branch/tree?path=/docs` | 目录树/explorer 列表（返回统一节点：`name,type(path dir/file),path,ext,size,isImage,isSvg,previewType,meta`） |
| GET | `/api/v1/projects/:user/:project/:branch/catalog` | markdown 模式目录树（对应旧 `catalog` 结构，字段兼容：`type:'dir'|file`, `name`, `children`, `ext`, `file`, `meta`） |
| GET | `/api/v1/projects/:user/:project/:branch/file?path=...` | 文件内容（文本/JSON 返回解码后 UTF-8 内容；`mode=raw` 返回流）；`download=1` 走附件 |
| GET | `/api/v1/projects/:user/:project/:branch/deploy-status` | 当前部署状态（替代 `#pending#`：`running|queued|idle` + 任务信息） |

**认证（登录会话）**
| Method | Path | 说明 |
|---|---|---|
| POST | `/api/v1/auth/login` / `POST /api/v1/auth/logout` / `GET /api/v1/auth/me` | 本地登录/登出/当前身份与角色 |
| GET | `/api/v1/auth/providers` | 可用的外部登录方式（OIDC/LDAP 入口） |

**个人工作台「我的管理」（需登录，普通用户/管理员均可用，仅自己的资源）**
| Method | Path | 说明 |
|---|---|---|
| GET/PATCH | `/api/v1/me/profile` | 个人资料（显示名/邮箱）；`PUT /api/v1/me/password` 修改本地密码；`GET/DELETE /api/v1/me/sessions` 会话查看/退出 |
| GET/POST | `/api/v1/me/credentials` | 我创建的 Git 平台凭据（脱敏）/新增 |
| PUT/DELETE | `/api/v1/me/credentials/:id`、`POST /api/v1/me/credentials/:id/test` | 更新/删除/测试自己的凭据（仅 owner 或管理员） |
| GET/POST | `/api/v1/me/repositories` | 我创建的仓库绑定列表/新增（用户自己加的算自己的） |
| DELETE | `/api/v1/me/repositories/:id` | 解绑自己的仓库（可选同时删除平台 Hook） |
| POST/DELETE | `/api/v1/me/repositories/:id/hook` | 为自己的仓库幂等注册/更新或删除 Webhook（生成 secret） |
| POST | `/api/v1/me/repositories/:id/deploy` | 手动触发自己仓库部署 |
| GET | `/api/v1/me/deploy-tasks`、`POST /api/v1/me/deploy-tasks/:id/retry` | 自己仓库的部署任务列表/重试 |
| GET | `/api/v1/me/repositories/:id/config` | 只读查看 `gitage.config.json`（不允许在线编辑） |

**系统管理「管理员对系统的管理」（需 `admin` 角色）**
| Method | Path | 说明 |
|---|---|---|
| GET/POST/PATCH/DELETE | `/api/v1/admin/users[/:id]`、`POST /api/v1/admin/users/:id/reset-password`、`POST /api/v1/admin/users/:id/toggle` | 用户管理：创建/编辑/禁用/重置密码/分配角色（user/admin）、查看外部身份绑定 |
| GET/POST/PUT/DELETE | `/api/v1/admin/credentials[/:id]`、`POST /api/v1/admin/credentials/:id/test` | 全部平台凭据管理与测试 |
| GET/POST/DELETE | `/api/v1/admin/repositories[/:id]`、`POST /api/v1/admin/repositories/:id/hook`、`DELETE .../hook`、`POST .../deploy` | 全部仓库绑定/Hook/手动部署 |
| GET | `/api/v1/admin/deploy-tasks?status=&page=`、`POST /api/v1/admin/deploy-tasks/:id/retry` | 全局部署任务列表/重试 |
| GET/PATCH | `/api/v1/admin/config` | 站点信息、预览、认证、部署等系统配置（敏感脱敏） |
| GET | `/api/v1/admin/audit-logs?action=&actor=&page=` | 审计日志查询/导出 |
| POST | `/api/v1/admin/cache/rebuild`、`GET /api/v1/admin/health` | 缓存/索引重建、系统健康状态 |

> 旧的 `/manage/` 页面由 Vue 接管；旧 `/api/tokens/*` 不再保留（Q3 决定全新格式/API；如迁移期需要可加临时兼容层）。

### 5.3 `/raw` 兼容端点行为

- 路径解析：`/raw/:user/:project/:branchKey/<path>`；服务根为 `<branchKey>/<gitage.config.json 的 path，缺省 docs>`；`/readme.(md|markdown|txt|text)` 例外指向分支根。
- 目录请求：存在 `<dir>/index.html` 直接返回该文件；否则 302 到 SPA 浏览页 `/projects/<user>/<project>/<branch>/<相对目录>`。
- 文件请求：**精确原始字节流**（不做转码），支持 `Range`、`ETag`、`Last-Modified`、条件 GET；`?download` 设置 `Content-Disposition: attachment; filename*=UTF-8''...`；文本 MIME 的 `charset` 参数反映探测到的原始编码（不转码）。
- 部署窗口：该 `fullName` 存在 `queued/running` 部署任务时返回 503 + `Retry-After`；SPA 通过 deploy-status API 显示部署中横幅。
- 安全：路径经 AD-11 校验；拒绝 `.git`、`.staging`、`#pending#`、`data/`；除 `.assets/**` 可直读（列表仍隐藏）外拒绝其他点文件；HTML/SVG/XML 等主动内容附加 `X-Content-Type-Options: nosniff` 与 `Content-Security-Policy: sandbox; default-src 'none'`。
- JSON 读接口 `/api/v1/.../file` 与 `/raw` 共用同一套路径解析/校验函数；前者返回解码后的 UTF-8 文本（无 Range）。

### 5.4 固定 DTO 形状（前后端共用）

- 仓库标识：API 路径总是三段 `:user/:project/:branchKey`（`branchKey` 为分支名的可逆转义，见 5.1）；JSON 中不使用拼接的 `fullName`。
- 项目/分支条目：`owner, repo, branch（真实分支名）, branchKey, push（归一化后的旧 Gitea 风格载荷原样对象）, readme, updatedAt`
- Tree 节点：`name, path（相对分支根的斜杠路径）, type（dir|file）, ext, size, isImage, isSvg, previewType, meta`
- Catalog 节点：目录 `{type:"dir", name, children, meta}`；文件 `{type:"file", name, ext, file（URI 编码相对路径）, meta}`
- `meta`：`{user, date, message}`（未启用时为空字符串）
- 部署状态：`{state:"idle"|"queued"|"running", task?:{id,status,createdAt,startedAt,error}}`
- `/api/v1/meta`：至少 `name, description, kkFileViewUrl, enableFileInfo, features`
- 错误码注册表（示例）：`UNAUTHORIZED, FORBIDDEN, NOT_FOUND, VALIDATION_ERROR, CONFLICT, DEPLOYING, INTERNAL`

---

## 6. 认证与鉴权设计

### 6.0 访问控制矩阵

- 匿名只读：SPA 页面、`/raw/**`、`/api/v1` 白名单（meta、projects/users 列表、branch 概览、tree/catalog、file 读取、deploy-status、auth providers/login/callback）。
- 其余 `/api/v1/**` 默认拒绝：未认证 401，已认证无权限 403。
- 角色：`user`（普通用户）可访问 `/api/v1/me/**`，只能操作 `owner_user_id = 自己` 的凭据/仓库/Hook/部署任务，可查看 `gitage.config.json`（只读）、管理个人资料/密码/外部身份绑定/会话；`admin` 额外访问 `/api/v1/admin/**`（全部用户、全部凭据/仓库/Hook/部署任务、系统配置、审计日志、缓存重建/健康检查）。
- 归属规则：用户自己创建的凭据与仓库绑定归属该用户（用户自己加的算自己的）；管理员创建的系统级资源可被管理员管理；管理员可管理全部资源。
- 审计：登录/登出、用户创建/禁用/重置密码/角色变更、凭据/仓库/Hook/部署操作、配置变更均追加写入 `audit_log`。
- 管理员引导：不设硬编码密码；`gitage init-admin` 子命令或容器首次启动的一次性 bootstrap 环境变量创建；无管理员时登录端点返回 503。

### 6.1 认证 Provider 抽象

```go
type Provider interface {
    Name() string
    BeginLogin(ctx, req) (redirectURL string, state Token, err error) // 外部 OIDC/OAuth2
    HandleCallback(ctx, state Token, req) (*Identity, error)
    Authenticate(ctx, username, password string) (*Identity, error)   // local/LDAP
}
```

- `local`：`admin_user` 表 + argon2id/bcrypt 密码哈希；登录限流。
- `oidc` / `oauth2`：`golang.org/x/oauth2` + `github.com/coreos/go-oidc/v3`；校验 state、nonce、PKCE、ID Token 的签名/issuer/audience/expiry；回调 `/api/v1/auth/callback/:provider`；映射 `auth_identity`（唯一 `provider+subject`），仅对配置的允许邮箱域自动建号，禁止按邮箱自动绑定已有管理员。
- `ldap`：`github.com/go-ldap/ldap/v3`；过滤器转义，强制 StartTLS 或 `ldaps://`；Bind 校验后映射 `auth_identity`。
- 可同时启用多个；登录页展示本地表单与外部登录按钮。

### 6.2 会话与 CSRF

- 浏览器登录成功后创建 `session` 记录（仅存随机 session id 的哈希），登录时轮换；下发 `HttpOnly; SameSite=Lax; Path=/` cookie（名 `gitage_session`，`Secure` 可配置但生产默认开启），默认有效期 7 天，滑动续期。
- 写操作中间件**同时**校验：已认证 + `Origin`（或 `Referer`）与 `PUBLIC_URL` 一致 + 请求头 `X-Requested-With: XMLHttpRequest`；任一不满足返回 403。
- 机器访问：不支持管理员 Bearer/API Token（自动化不在范围内）；仅浏览器会话登录。
- 权限模型：当前统一 `admin` 角色；预留 `role` 字段扩展。
- CORS 默认关闭（同源 SPA）；如启用需显式配置允许来源。

---

## 7. Webhook、平台凭据与部署设计

### 7.1 平台凭据（PAT / 显式账密）

旧实现使用全局固定的 `GIT_USERNAME/GIT_PASSWORD`（默认 `teamcity/123asd`）拼进 URL 拉取与读取配置。新设计**移除全局固定管理员账密**，改为按仓库绑定到「平台凭据」：

- 管理页录入：平台类型、平台 base_url、名称、认证方式 `auth_type`：
  - `token`（默认推荐）：个人访问 Token（PAT），同时用于平台 API、写 Hook、克隆认证（Gitea/GitLab/GitHub 均支持 Token 作为 HTTP 密码）。
  - `basic`：用户名 + 密码（加密存储），仅用于不支持 PAT 克隆的老平台/实例（如部分 Gogs 版本），由管理员显式选择，不做任何内置默认值。
- 保存前调平台 API 验证（如 Gitea `GET /api/v1/user`、GitLab `GET /api/v4/user`、GitHub `GET /user`、Gogs `GET /api/v1/user`）。
- 加密：主密钥来自 `GITAGE_MASTER_KEY` 或 `security.master_key`（存在任一加密数据时**缺失即启动失败 fail-closed**）；AES-256-GCM，密文封装 `v1:<key_id>:<nonce>:<ciphertext>`，AAD 绑定实体 id 与字段名；预留 `key_id` 供后续轮换。
- 用途：
  1. 写/更新/删除 Webhook（需要 repo hooks 权限的 Token/账号）
  2. 读取仓库 `gitage.config.json`（校验 webhook 时按 ref 通过平台 API 读取，或回退到绑定缓存的最后有效配置）
  3. **克隆/拉取认证**：按仓库绑定的凭据（`token` 或 `basic`）决定克隆使用的身份；**只通过 `GIT_ASKPASS` 与受控环境变量注入**（脚本从环境变量读取凭据，按用户名/Token 应答），绝不写入 argv、URL、`.git/config`、日志或错误信息；clone URL 由凭据 `base_url` + `owner/repo` 推导，**禁止信任 webhook 载荷中的 `clone_url`**；凭据与目标仓库必须同源（base_url 主机一致）。
  4. 可选：查询分支/commit 信息

### 7.2 Webhook 自动注册

- 回调 URL：`<PUBLIC_URL>/hook/`
- 每平台 API（字段按平台实际接口）：
  - Gitea `POST /api/v1/repos/{owner}/{repo}/hooks`（body type=gitea, config.url/secret/content_type=json, events=["push","create"]）
  - Gogs `POST /api/v1/repos/{owner}/{repo}/hooks`（secret 在 config 中；Gogs 校验能力弱，降级为 URL secret query `?secret=`，具体能力按部署版本实测）
  - GitLab `POST /api/v4/projects/{id}/hooks`（`token` 字段即 secret；`push_events=true`、`tag_push_events=true`）
  - GitHub `POST /repos/{owner}/{repo}/hooks`（必须带 `name:"web"`；config.url/secret/content_type=json，events=["push","create"]，需 `admin:repo_hook`；Enterprise API base 含 `/api/v3`）
- 幂等：先 `GET .../hooks` 列出，按 `config.url == hook_url` 匹配：存在则更新并记录 `webhook_id`，不存在则创建。删除仓库绑定时可选择同时删除平台 hook。secret 轮换：生成新 secret → 更新平台 hook → 提交数据库，失败返回错误供重试。

### 7.3 Webhook 入口与验签

1. 仅接受 POST（否则 405）；识别事件头：`x-gitea-event` / `x-gogs-event` / `x-gitlab-event` / `x-github-event`；提取 owner/repo 定位 `repository_binding`。
2. **强校验（不可配置关闭）**，对**原始请求体**计算并常量时间比较：
   - Gitea：`X-Gitea-Signature` 为**裸 hex** HMAC-SHA256(body, webhook_secret)（不带 `sha256=` 前缀）
   - GitHub：`X-Hub-Signature-256` 为 `sha256=<hex>` HMAC-SHA256
   - GitLab：`X-Gitlab-Token` 直接常量时间比较
   - Gogs：query `secret` 常量时间比较（请求日志对 query 中 `secret` 脱敏）
   - 验签失败/未知仓库 401/403，不入队；请求体大小上限；格式错误 400。
3. 事件归一化与过滤：Gitea/Gogs `push`/`create`；GitLab `Push Hook`/`Tag Push Hook`（无 create）；GitHub `push`/`create`（`ref_type=tag`）。用 `X-*-Delivery` 记录在 `deploy_task.delivery_id` 用于幂等去重。
4. 按仓库 `gitage.config.json`（经平台凭据按推送 ref 获取/缓存）过滤：`branch`（默认 master）与 `tag`（需 create/tag 事件）规则。
5. 解析 `ref`：支持 `refs/heads/<branch>` / `refs/tags/<tag>`；分支名必须为单段安全名（分支含 `/` 在绑定时拒绝）。
6. 入队 `deploy_task`（含归一化后的 Gitea 兼容载荷）并立即返回 `200 {"code":"OK","message":"..."}`；不支持事件返回 200 + `{"code":"OK","message":"Ignore: ..."}`。

### 7.4 部署任务队列与 Worker

- 任务状态机：`queued → running → success | failed`；`failed → queued`（手动重试，attempt+1）。
- 调度：全局并发上限 `deploy.max_concurrent`；同一 `owner/repo` 内按 FIFO 串行（跨分支也串行，避免工作区竞争）；不同仓库并发。
- 启动恢复：进程启动将 `running` 任务重置为 `queued` 并继续执行；对 `projects/` 中 `.staging`、`.old` 做恢复（目标缺失且有 `.old` 则还原，清理孤儿 staging）。
- 执行步骤：
  1. 读取绑定与凭据，准备 git 认证环境（`GIT_ASKPASS` + 环境变量）
  2. 工作区 `repos/<owner>/<repo>/<branch>`：不存在则 `git clone --branch <branch> --single-branch <url> <dir>`；存在则 `git remote set-url` / `git fetch origin <branch> --prune` / `git reset --hard origin/<branch>` / `git checkout -B <branch> -f` / `git clean -fd`（全部 `exec.Command` 参数数组，`cmd.Dir`，净化环境）
  3. `git rev-parse HEAD` 记录 commit
  4. 写归一化后的 `gitage.push.json` 到工作区（Gitea 兼容格式；原始载荷保留在 `deploy_task.payload_json`）
  5. 读取工作区 `gitage.config.json` 得 `ignore`：以斜杠规范化相对路径做 doublestar glob 匹配（文件或目录均匹配）；`.git` 恒排除；`gitage.config.json` 与 `gitage.push.json` 不可被排除
  6. 在 `projects/.staging/<task-id>/` 以 Go 复制工作区树并应用 ignore 规则
  7. 发布：按 `fullName` 加 in-process 读写锁，写锁内 `target → target.old` 重命名、`staging → target` 重命名、删除 `.old`；失败则恢复 `.old`；读请求持读锁，避免观测到半切换/404；Windows 句柄占用时短重试
  8. 递增 `fullName` 与全局列表代数使缓存失效；任务记 `success`（记录 commit/耗时）；失败记 `failed`（脱敏错误），旧产物保持在线
- 部署状态查询：查 `deploy_task` 中该仓库/分支是否有 `queued/running` 任务（不创建 `#pending#`）；SPA 显示“正在部署”横幅，`/raw` 返回 503。

### 7.5 文件元信息（`file_info.mode: off | lazy | indexed`）

目标：**清晰地向用户展示哪些文件最近更新**，同时不因大仓库逐文件调用 `git log` 拖垮资源。

- `off`：`meta` 恒为空字段（`{user:"", date:"", message:""}`），不调用 git。
- `indexed`（默认）：部署成功后用**单次** `git log --name-status -z --format=... <last_indexed_commit>..HEAD` 流式解析更新 SQLite 派生索引表 `file_meta_index(repo_binding_id/branch_key, path, commit, author, date, message)`，并记录 `last_indexed_commit`；首次启用/首次部署在后台任务中限量初始化（可配置仅扫描 `config.path` 目录、最多 N 条提交或时间范围，未覆盖项自动回退 `lazy`），带进度状态，不阻塞部署与页面；目录列表直接 join 索引返回 meta，可即时排序/高亮。
- `lazy`（回退/按需）：目录列表/树不预计算 meta；前端对当前**可见行/打开的文件**自动分批调用 `GET /api/v1/projects/:user/:project/:branchKey/file-meta?paths=a&b&...`（每批 ≤50，随滚动/分页触发，无需逐一点击）；后端对不在缓存中的路径通过受限并发的 `git log -1 --format=... -- <path>` 计算，缓存 key = `fullName + HEAD commit + path`（内存 LRU），代数或 commit 变化失效；缺失/失败返回空 meta 不阻塞页面。
- 统一字段：`meta = {user, date, message}`；时间 RFC3339 + 时区正确转换；解析失败/未启用返回空字符串。批处理使用 `--no-renames`/流式解析单进程，避免逐文件起进程；重命名按修改处理。
- **界面呈现要求（清晰展示最近更新）**：目录浏览/explorer 与文档目录树显示最后修改时间（相对时间如“2 小时前”+ 悬停显示绝对时间）与提交信息摘要；对近期更新文件做醒目高亮（如 24 小时内/7 天内不同标记）；提供按更新时间排序/筛选；项目首页/文档页提供“最近更新”视图（列出最近变更文件及提交）；元信息加载中显示占位，不阻塞文件列表展示。
- 配置示例：`file_info: { mode: indexed, initial_scan_days: 365, initial_scan_max_commits: 1000 }`（替代旧 `ENABLE_FILE_INFO` 布尔项，迁移时映射）。

---

## 8. 内容服务与缓存

### 8.1 列表与索引

- 启动时扫描 `projects/`：`owner/project/branch` 目录 + 读取 `gitage.push.json`（跳过 `.staging`、`#pending#` 等内部目录），生成内存索引：
  - `users`、`projects`（分支级条目：push 数据 + `branch` + `readme` 文件名）
  - 排序规则：首页按 `repository.updated_at` 降序取 16；列表按名称/更新时间可配
- 部署成功后仅重建受影响 `fullName` 并刷新项目列表缓存（或简单全量重建，数据量小）。
- 读取 push JSON 失败时记录警告并跳过该分支（不 500 整个列表，修复旧版缺文件导致整页 500）。

### 8.2 页面配置与首页推断

- `gitage.config.json` 解析：`type, path, index, branch, tag, ignore`（字段兼容）；进程内 LRU 缓存按 `fullName + config mtime/hash` 失效。
- `pageConfig`：
  - `root = projects/<owner>/<repo>/<branch>/<path || docs>`
  - `index`：显式指定原样；markdown 默认 `index.md`，不存在则 `readme.md`；否则 `index.html`
- 首页/文档页默认跳转：旧 `/projects/<u>/<p>/<bKey>/` 页面由 Vue 显示文档页；前端拿到 `pageConfig` 后请求对应 index 文件并渲染。
- 目录浏览（explorer）由 Vue 重新设计：面包屑、列表/网格切换、名称/时间排序、图片/SVG 缩略图、文件预览弹窗、`?download` 下载、部署中提示；数据来自 `/api/v1/projects/<u>/<p>/<bKey>/tree?path=...`。旧 `/raw/<u>/<p>/<bKey>/<dir>` 无 `index.html` 时 302 到对应 Vue 页面。

### 8.3 目录树（catalog）与 explorer

- `catalog`（markdown 侧边栏）：递归 `root` 目录，过滤规则与旧版一致：跳过 `.` 开头、`.assets` 结尾、`gitage.config.json`、`gitage.push.json`；仅纳入 md/markdown/txt/text 与可预览类型（Office/PDF/图片等）；节点结构保持旧字段兼容（`type:'dir'`, `name`, `children`, `meta`；文件 `name`, `ext`, `file`(URL encode 相对路径), `meta`）。
- `tree`（explorer）：任意目录；排序目录在前、文件按名称小写升序；过滤 config/push 文件与隐藏项；节点字段：`name, type('dir'|'file'), path, ext, size, isImage, isSvg, previewType, meta`。

### 8.4 previewType 判定（单一权威表，枚举固定）

| 类型 | 规则（扩展名） | 前端渲染方式 |
|---|---|---|
| `office` | doc, docx, xls, xlsx, ppt, pptx, vsdx, xmind 等 | kkFileView iframe（sandbox，无 allow-same-origin）；未配置 KK_FILE_VIEW 时降级 download |
| `pdf` | pdf | pdf.js（`pdfjs-dist`）直接读 `/raw/...` |
| `image` | jpg, jpeg, png, gif, bmp, webp 等 | 原生 `<img>` |
| `svg` | svg | 原生 `<img>` / 受控内嵌 |
| `markdown` | md, markdown | markdown-it + highlight/shiki + mermaid + TOC（`html:false` 或 DOMPurify） |
| `text` | txt, text | 若内容命中旧版 Markdown 启发式则按 Markdown 渲染，否则 `<pre>` |
| `code` | sql, java, cs, cpp, mm, h, c, js, ts, css, log, json 等 | 代码高亮块（前端直接渲染，替代旧后端围栏 hack） |
| `download` | 其他 | 提示 + 下载链接 |

Catalog 纳入规则与旧版一致：`md/markdown/txt/text` 以及上述可预览类型（office/pdf/image/svg），排除点号开头项、`.assets`、`gitage.config.json`、`gitage.push.json`；explorer 排序：目录在前，其余按名称不区分大小写升序。

### 8.5 缓存策略

- 内存缓存：`ristretto`/`sync.Map` 均可（建议 `ristretto` 或自建 LRU 泛型），键含 `fullName`；条目：项目列表快照、pageConfig、catalog、目录树、文件元信息、git log meta、文件 ETag。
- 无效化：部署 `success` 后清除该 `fullName` 前缀所有键；手动刷新接口可选。
- 不持久化到 `.cache/`；启动时重建列表索引。

---

## 9. 预览子系统

- 前端 `FilePreview` 组件按 API 返回的 `previewType` 分流。
- kkFileView 调用（兼容旧实现）：`<kkBase>/onlinePreview?url=<encodeURIComponent(standardBase64(fullRawUrl))>` —— **标准 Base64（非 URL-safe）后再 `encodeURIComponent`**，内置 `btoa`/`TextEncoder`，不依赖缺失脚本；`fullRawUrl` 指向 `/raw/...`；iframe 加 `sandbox` 且不含 `allow-same-origin`；上限/编码需用真实 Office 文件验收。
- 前端从 `/api/v1/meta` 获取 `kkFileViewUrl`；为空时 Office 降级为下载。
- 后端不转换 Office；PDF/图片/SVG 走 `/raw` 流（原始字节）；文本内容走 API 解码或 `/raw` 原始字节。
- 文本解码（API 读接口）：BOM → 严格 UTF-8 校验 → GB18030/GBK fallback（`golang.org/x/text/encoding/simplifiedchinese` + 可选 `chardet` 辅助）。`/raw` 不转码。
- 浏览器安全：Markdown 渲染 `html:false` 或 DOMPurify 清洗；mermaid 输出插入前清洗；Vue 中禁止对不可信内容使用 `v-html`；HTML 文件预览在沙箱 iframe 中进行；全站 `X-Content-Type-Options: nosniff`，管理页/SPA CSP `default-src 'self'`、`frame-ancestors 'none'`。

---

## 10. 前端设计（Vue 3）

### 10.1 两个入口与路由（history 模式，兼容旧路径）

**普通用户入口 `index.html`（Vite 入口 `src/entries/public.ts`，`router/public.ts`）**
| 路径 | 视图 | 说明 |
|---|---|---|
| `/` | HomeView | 最近项目（Top16） |
| `/projects/` | ProjectsView | 全部项目/分支列表 |
| `/projects/:user` | UserView | 用户项目页 |
| `/projects/:user/:project/:branchKey/*` | FileViewView | 文档/文件浏览（默认 index 或指定路径；目录浏览页重新设计） |
| `/about` | AboutView | 依赖与版本信息 |
| `/:pathMatch(.*)*` | NotFoundView | 404（公开错误页） |

**管理入口 `admin.html`（Vite 入口 `src/entries/admin.ts`，`router/admin.ts`）**；公开页顶部提供「管理」链接跳转到此入口。
| 路径 | 视图 | 说明 |
|---|---|---|
| `/manage`、`/manage/profile`、`/manage/credentials`、`/manage/repositories`、`/manage/deploys` | 「我的管理」个人工作台（普通用户/管理员，需登录） | 资料/密码/会话、我的凭据、我的仓库/Hook、我的部署任务；`gitage.config.json` 只读展示 |
| `/manage/system/users`、`/manage/system/credentials`、`/manage/system/repositories`、`/manage/system/deploys`、`/manage/system/config`、`/manage/system/audit-logs` | 「系统管理」（仅 `admin` 角色） | 用户管理、全部凭据/仓库/Hook/部署任务、系统配置、审计日志、健康/缓存重建 |
| `/manage/login` | LoginView | 本地账密 + OIDC/OAuth2/LDAP 登录入口 |

构建产物：`web/dist/index.html` 与 `web/dist/admin.html`（独立入口/chunk，匿名入口不加载管理代码）；Go 服务按上述路由分别返回对应入口。`vite.config` 需声明两个 HTML 入口（multi-page build）。

### 10.2 页面组件与依赖

- Markdown：`markdown-it` + `markdown-it-anchor` + TOC 生成 + `highlight.js`/`shiki` + `mermaid`；图片相对路径解析沿用旧规则（`/projects` 路径段的相对资源映射到 `/raw/...`，推荐直接用 `/raw` 绝对路径或配置 base）。
- 文档页布局：左侧目录树（catalog，`el-tree`），顶部项目/pusher/更新时间信息（`dayjs.fromNow` + 12 小时标红），内容区，TOC 浮动，编辑链接，下载按钮。
- 文件浏览（explorer）：目录列表（表格/卡片），图片/SVG 预览弹窗，文件弹窗预览（复用 FilePreview）。
- 管理页：登录表单、凭据 CRUD + 测试连接、仓库绑定 + 一键写 Hook（状态/secret 脱敏展示）、部署任务列表/重试、Token 管理。
- API 客户端：统一 `axios` 实例，`baseURL=/api/v1`，错误统一处理（401 跳登录、error envelope 展示），不在前端持久化敏感 token。
- 构建：Vite 输出 `web/dist`，Go `go:embed` 嵌入；开发模式 Vite dev server 代理 `/api`、`/raw`、`/hook`。

---

## 11. 配置示例（config.example.yaml）

```yaml
server:
  host: 0.0.0.0
  port: 1997
  public_url: http://gitage.example.com   # 用于生成 webhook 回调地址
paths:
  project_root: projects
  checkout_root: repos
  log_dir: logs
  data_dir: data
database:
  path: data/gitage.db
log:
  level: info
  file: true
preview:
  kkfileview_url: http://172.16.51.186:8012   # 为空时 Office 降级为下载
security:
  master_key: ""            # 必填（或用 GITAGE_MASTER_KEY）；存在加密凭据/secret 时缺失即启动失败
  cookie_secure: true
  session_ttl_hours: 168
auth:
  local:
    enabled: true             # 管理员由 `gitage init-admin` 创建，无硬编码默认密码
  oidc:
    enabled: false
    issuer_url: ""
    client_id: ""
    client_secret: ""
    allowed_email_domains: []
  oauth2:
    enabled: false
  ldap:
    enabled: false
    url: ""                   # 必须 ldaps:// 或配合 start_tls
    start_tls: true
    bind_dn: ""
    bind_password: ""
    base_dn: ""
    user_filter: "(uid=%s)"
    allowed_email_domains: []
deploy:
  max_concurrent: 3
file_info:
  mode: indexed              # off | lazy | indexed（默认 indexed，兼顾清晰展示最近更新与大仓资源）
  initial_scan_days: 365
  initial_scan_max_commits: 1000
```

环境变量覆盖规则：`GITAGE_` + 路径大写（如 `GITAGE_SERVER_PORT`、`GITAGE_SECURITY_MASTER_KEY`）。
Webhook 验签不可关闭，配置中不存在 `webhook.require_secret` 之类的宽松开关。

---

## 12. 迁移工具（`gitage migrate`）

用法：`gitage migrate --legacy-root <旧安装目录> --config <new-config.yaml> [--dry-run]`

> 新实现位于仓库根目录，新分支 `rewrite-go-vue`（旧 Node.js 代码移入 `legacy/`）；`web/embed.go` 使用 `//go:embed all:dist` 嵌入前端构建产物（可外置目录覆盖）。

步骤：
1. 解析旧 `config`（KEY=VALUE）：映射 HOST/PORT → `server`，PROJECT_ROOT_PATH/PROJECT_CHECKOUT_PATH/LOG_PATH → `paths`，LOG_LEVEL → `log.level`，KK_FILE_VIEW → `preview.kkfileview_url`，ENABLE_FILE_INFO → `deploy.enable_file_info`；`GIT_USERNAME/GIT_PASSWORD` 不作为新配置默认值写入——可选（需操作者确认）与 `PROJECT_ROOT_URL` 一样丢弃，或转换为一个 `auth_type=basic` 的平台凭据草案（加密入库，不打印明文）；`PROJECT_ROOT_URL` 丢弃。
2. 读取旧 `storage/tokens.json` → 为每条 `{url, username, token}` 生成平台凭据草案（平台类型按 url/host 推断或要求指定）；经主密钥加密写入 SQLite；过程与报告中**绝不打印明文 token**；提示迁移后清理旧明文文件。
3. 校验 `projects/` 目录结构：存在 `gitage.push.json`/`gitage.config.json`；报告异常项（`#pending#`、目录内嵌 `.git`、含 `/` 的多级分支名等），跳过内部目录；输出统计报告。
4. 旧 `.cache/` 忽略（不迁移）；纯文本旧配置不复制到新位置。
5. 幂等：重复执行跳过已存在凭据/账号。

---

## 13. 部署与运行（运维包络）

- **单二进制**：`go build ./cmd/gitage` 产出；前端 `yarn build` 产物嵌入（可用 `GITAGE_WEB_DIR` 覆盖外置目录）。
- **运行时依赖**：系统 `git`（>=2.30）；外部 kkFileView（可选，未配置则 Office 仅下载）。
- **进程管理**：systemd 或 Docker；提供 `Dockerfile`（多阶段构建：node 构建前端 → go 构建 → 精简运行镜像含 git）与 `docker-compose.yml`（gitage + 可选 kkFileView）。
- **健康检查**：`GET /healthz`。
- **优雅退出**：HTTP shutdown + deploy worker 等待当前步骤（未完成任务保持可恢复状态）。
- **日志**：stdout + `logs/gitage.log`（lumberjack 轮转），结构化 JSON 可选；敏感信息过滤。
- **备份**：备份 `projects/`、`repos/`（可重建）、`data/gitage.db`、`config.yaml`。

---

## 14. 安全清单

- 路径：所有路径相对根校验（`filepath.Rel` + 拒绝 `..`），禁止访问 `repos/`、`.git`、`data/`
- Webhook：强验签（每仓库 secret）、常量时间比较、事件/分支过滤、载荷大小限制
- 凭据：AES-GCM 加密存储、主密钥可来自环境变量、接口脱敏、日志脱敏
- Git：`exec.Command` 参数数组 + 净化环境；Token 只经 `GIT_ASKPASS`/环境变量注入，绝不写入 argv、URL、`.git/config`、日志或错误
- 浏览器面：`nosniff`、SPA CSP（`default-src 'self'`、`frame-ancestors 'none'`）、`/raw` 主动内容 `CSP: sandbox`、Markdown `html:false`/DOMPurify、iframe sandbox、禁止未净化 `v-html`
- 主密钥：存在加密凭据时 fail-closed；无硬编码默认密码/默认 Git 凭据；管理员经 `init-admin` 创建
- 管理接口：登录会话/CSRF；登录限流；密码 bcrypt/argon2id；无管理员 Bearer Token
- HTTP：请求体大小限制、超时（ReadHeader/Read/Write/Idle）、安全响应头（X-Content-Type-Options、CSP 可选）、移除开放 `/proxy`（用户信息由后端平台 API 获取）
- 错误：生产环境不暴露堆栈/内部路径

---

## 15. 测试与验收策略

- 后端单元测试：path 安全、编码探测、ignore 匹配、previewType、webhook 验签、部署状态机、迁移工具
- 集成测试：SQLite 迁移、webhook→队列→staging 原子发布（含失败保留旧版本、重启恢复）、API 契约（httptest）
- 前端：组件测试 + 关键页面 E2E（Playwright）覆盖首页/列表/文档页/文件预览/登录/管理
- 兼容性验收：用旧 `projects.tar`/`cache.tar` 样本目录验证列表、目录树、文件读取、编码与 URL；对比旧 Node 服务输出（页面数据/文件流）
- 性能：大目录树与文件流的延迟/内存；并发部署

---

## 16. 风险与注意事项

| 风险 | 缓解 |
|---|---|
| 旧数据目录内混有 `#pending#`、旧 `.git` 等非标准内容 | 索引扫描过滤内部目录；迁移报告提示 |
| kkFileView 编码/部署版本差异 | 按实际部署验证 URL 编码格式；提供降级下载 |
| Git 凭据注入方式因平台而异（Token vs 账密） | 平台适配器分别处理；测试 Gitea/GitLab/GitHub/Gogs |
| LDAP/OIDC 集成依赖客户环境 | Provider 可独立开关；本地账密兜底 |
| 大仓库 clone/fetch 耗时 | 并发限制、可选后续加 `--depth`；任务状态可观测 |
| 旧 URL 路径中文件带扩展名/目录无斜杠 301 | SPA router 与后端 fallback 规则对齐；E2E 覆盖 |
| 配置主密钥丢失导致凭据不可解密 | 文档明确备份要求；提供重新录入路径 |
