# Gitage（Go + Gin / Vue 3 重写版）

Gitage 是基于 Git 的内网静态站点与文档站点服务：通过 Webhook 自动检出仓库并部署静态内容，提供文档阅读、目录浏览、文件预览、Git 平台凭据/仓库绑定/Webhook 管理与部署任务观测。

本仓库为完整重写实现（原 `rewrite-go-vue` 分支，当前分支 `master`）：

- 后端：Go + Gin + SQLite（`modernc.org/sqlite`，纯 Go 单文件），系统 `git` CLI 执行部署
- 前端：Vue 3 + Vite + TypeScript + Pinia + Vue Router + Element Plus，Vite 多页应用（`index.html` 公开入口 + `admin.html` 管理入口），构建产物经 `web/embed.go` 嵌入二进制

设计与过程产物见 `_bmad-output/`：

- 需求：`_bmad-output/planning-artifacts/requirements-spec.md`
- 架构：`_bmad-output/planning-artifacts/architecture/architecture-gitage-2026-12-17/ARCHITECTURE-SPINE.md`、`DESIGN.md`
- 详细设计：`_bmad-output/planning-artifacts/design/`
- UX：`_bmad-output/planning-artifacts/ux/ux-gitage-2026-12-17/DESIGN.md`、`EXPERIENCE.md`
- Epics/Stories：`_bmad-output/planning-artifacts/epics.md`
- 各阶段评审与测试方案：`_bmad-output/planning-artifacts/**/reviews/`、`_bmad-output/implementation-artifacts/`

## 功能特性

- **URL 兼容**：保留 `/projects/<owner>/<repo>/<branchKey>/...` 页面路径、`/raw/<owner>/<repo>/<branchKey>/*` 文件端点、`/hook/` Webhook 入口；新 API 位于 `/api/v1`；旧 `/api/tokens/*` 返回 JSON 404
- **路径段编码**：`owner`/`repo`/`branchKey` 统一采用 RFC 3986 percent-encoding（UTF-8、十六进制大写）作为 URL 路径段的规范形式：`branchKey` 即编码后的分支名（`feature/x` → `feature%2Fx`），GitLab 子组 owner 编码为单段（`group/sub` → `group%2Fsub`）；服务端按转义路径匹配并只解码一次，前端不重复编码
- **GitLab 子组**：支持嵌套命名空间 owner（如 `group/sub`），凭据仓库/分支列表、仓库绑定、Webhook 验签与部署、公开内容页、`/raw`、索引/搜索/文件元信息与平台 API 全链路可用
- **内容格式兼容**：`projects/<owner>/<repo>/<branchKey>/` + `gitage.push.json`（Gitea 兼容结构）+ 分支内容配置 `gitage.config.{json,yml,yaml,toml}`（`type/path/index/branch/tag/ignore`，按 json → yml → yaml → toml 优先级取最高者）；磁盘 owner 目录为编码后的单段名（子组 `group%2Fsub`）
- **多级分支**：`branchKey` 为分支名的 percent-encoding（如 `feature/x` → `feature%2Fx`）；API 同时返回解码后的 `branch` 与编码后的 `branchKey`
- **部署流水线**：Webhook 默认强验签（每仓库自动生成 Secret，支持 Gitea/Gogs/GitLab/GitHub；可用 `hook.verify_signature` 运行期开关应急跳过，见配置说明）→ SQLite 持久化队列（同 `owner/repo` 串行、跨仓并发、重启恢复）→ staging 构建 + per-fullName 读写锁原子发布（失败保留旧版）
- **认证与权限**：本地账密（argon2id 哈希，首次管理员通过初始化页面创建，无默认密码）+ 可插拔 OIDC/OAuth2/LDAP；角色 `admin`/`user`/`auditor`（只读审计员），并与角色独立的「可信用户」平台功能授权（管理员创建用户默认可信、自助注册默认不可信）；自助注册可配置审批；可配置密码策略、会话有效期、登录/注册限流与每用户凭据/绑定配额；HttpOnly Session Cookie + CSRF（`X-Requested-With` + `Origin/Referer`）；无管理员 Bearer Token；全部管理写操作写入审计日志
- **Git 平台凭据**：多平台/多实例 PAT（`token`，默认）或显式 `basic`；AES-256-GCM（`v1:<key_id>:<nonce>:<ciphertext>` + AAD）加密存储，接口脱敏，日志脱敏；凭据仅经 `GIT_ASKPASS` 环境变量注入 git，不出现在 argv/URL/`.git/config`/日志；克隆地址由凭据 `base_url` 推导，不信任载荷 `clone_url`
- **Hook 自动管理**：按凭据变更、新增绑定、服务启动与手动注册/更新幂等对齐平台 Webhook（`hook.auto_sync` 运行期开关）；更新绑定仅保存本地配置，Hook 名称变更需重新注册 Hook 同步远端；保留手动注册/更新/删除
- **内容服务**：首页/项目/用户列表、文档页（markdown-it + highlight.js + mermaid + TOC + 目录树）、目录浏览（排序/筛选/更新高亮）、文件预览分流（Office/Visio/XMind/PPT → kkFileView；PDF → pdfjs-dist；图片/SVG/文本/代码前端原生）；仓库可见性 `public|logged_in|restricted|admin_only`（所有者可维护授权用户），匿名访问开关、下载开关（默认禁止显式下载）、维护模式与站点公告、时区统一展示口径；首次使用引导 Onboarding（公开站点与管理后台可跳过、可重新打开）
- **系统管理配置体系**：站点/内容/部署/Hook/通知/平台功能/审计保留/时区/公开地址等运行期配置持久化到 SQLite `settings` 表，管理端 `GET/PATCH /api/v1/admin/config` 读写校验并写审计；`server.public_url` 运行期可改并即时影响回调/Webhook 地址；支持在线会话查看与强制下线、仓库归属转移、凭据强制禁用与部署失败通知 Webhook
- **文件元信息**：`file_info.mode: off | lazy | indexed`（默认 `indexed`）；部署后用单次 `git log --name-status` 增量更新 SQLite 派生索引，首次后台限量初始化，未覆盖回退 lazy；界面展示最近修改相对/绝对时间与提交摘要，24h/7d 高亮
- **迁移工具**：`gitage migrate` 导入旧 `config`、`storage/tokens.json`（加密、不打印明文）、校验 `projects/` 并报告异常，忽略旧 `.cache/`
- **运维**：结构化日志（stdout + 轮转文件 + 独立访问日志）、`/healthz`、优雅退出、Dockerfile / docker-compose（含可选 kkFileView sidecar）

## 目录结构

```text
.
├── cmd/gitage/              # 入口：默认启动服务（无 serve 子命令）/ init-admin / migrate / version / __askpass
├── internal/
│   ├── handler/             # Gin 路由、中间件（CSRF/鉴权/日志）、/raw、/hook/、REST API、SPA fallback
│   ├── service/             # auth（含外部登录）、platform、webhook、deploy、content、admin、maintenance、notify、logging
│   ├── store/               # SQLite 迁移与仓储、带 generation 的 LRU 缓存
│   ├── platform/            # config、日志、加密信封、文件系统安全、编码、git CLI、平台 API 客户端
│   └── model/               # 实体、DTO、错误码、branchKey（仅依赖标准库）
├── web/                     # Vue 3 + Vite 前端（index.html / admin.html 两入口）
│   ├── src/entries/         # public.ts、admin.ts
│   ├── src/views/public|admin, components, api, router, stores, utils, styles
│   ├── dist/                # 前端构建产物（go:embed 嵌入；可用 pnpm build 重新生成）
│   └── embed.go             # //go:embed all:dist
├── build.sh / build.ps1     # 构建脚本：前端构建 + Windows/Linux 交叉编译到 dist/（支持 VERSION、SKIP_WEB）
├── dist/                    # 构建脚本产物（git 忽略）
├── config.example.yaml
├── Dockerfile / docker-compose.yml
└── _bmad-output/            # BMAD 各阶段产物、评审记录、测试方案与结果
```

## 构建与运行

### 前置要求

- Go 1.26+（`go.mod` 要求 1.26.0；本地验证 1.26.3）
- Node.js 22+、pnpm（锁文件 `web/pnpm-lock.yaml`、`e2e/pnpm-lock.yaml`，lockfileVersion 9.0；`web/`、`e2e/` 同时仍保留历史 `yarn.lock`，Dockerfile 的前端构建阶段目前仍使用 yarn）
- 系统 `git`（运行时依赖，>=2.30）

### 1. 构建前端

```bash
cd web
pnpm install
pnpm type-check
pnpm build
```

产物输出到 `web/dist/`（已随仓库提供构建结果，可跳过此步直接构建 Go）。

### 2. 构建二进制

```bash
go build -o gitage ./cmd/gitage
# 或使用钉入前端产物的完整构建
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o gitage-linux ./cmd/gitage
```

> 手工 `go build` 未注入版本号，`gitage version` 输出 `gitage dev`。

### 3. 构建脚本与版本注入

仓库提供 `build.sh`（POSIX sh）与 `build.ps1`（PowerShell），一次完成前端构建与后端交叉编译：

```bash
./build.sh
# 或 Windows: .\build.ps1
```

- 前端：调用 `pnpm run build` 生成 `web/dist/`；设置 `SKIP_WEB=1` 可跳过前端构建、复用现有 `web/dist/`。
- 目标平台：`windows/amd64` 与 `linux/amd64`，产物输出到 `dist/gitage-windows-amd64.exe`、`dist/gitage-linux-amd64`（`dist/` 已被 git 忽略）。
- 版本注入：默认取当天日期 `yy.MM.DD`（如 `26.12.26`），可用环境变量 `VERSION` 覆盖；通过 `-ldflags "-X main.Version=$VERSION"` 注入 `cmd/gitage` 的 `main.Version`，`gitage version` 输出 `gitage <version>`。

### 4. 准备配置文件并启动

```bash
cp config.example.yaml config.yaml
# 编辑 config.yaml：所有配置均在此文件中可见（server.public_url、security.master_key、内容/部署/通知等）
./gitage --config config.yaml
# 可选参数: --host / --port
```

> 服务子命令即默认行为，请直接运行 `gitage [--config ...]`；没有 `serve` 子命令（传入 `serve` 会被当作非 flag 参数，导致其后的 `--config` 等参数被忽略）。

访问：

- 公开站点：`http://localhost:1997/`
- 管理后台：`http://localhost:1997/manage`（首次启动会进入**初始化页面**，由你设置初始管理员的用户名和密码；创建后该页面自动关闭。普通用户可管理自己的凭据/仓库绑定/Hook/部署任务，管理员可访问「系统管理」）

健康检查：`GET /healthz`。

> 配置只来自 `config.yaml`，不再通过环境变量覆盖；运行期配置可在管理后台「系统设置」修改并持久化到 SQLite（`hook.verify_signature` 例外：系统设置页暂未提供该控件，仅可经 `config.yaml` 或 `PATCH /api/v1/admin/config` 修改）。

> **Webhook 验签开关（应急）**：`hook.verify_signature`（默认 `true`，运行期键同名）控制是否校验 Webhook 签名。仅在应急排障（例如 Webhook Secret 不一致导致 `reason=bad_signature`）时通过 `config.yaml` 或 `PATCH /api/v1/admin/config`（`{"hook.verify_signature": false}`）显式关闭；系统设置页暂未提供该开关控件。关闭后所有合法仓库的 Webhook 将跳过签名校验放行，每次放行记录 `event=webhook.signature_skipped` WARN 日志（含 platform/repo/eventName/deliveryId/requestId），存在被伪造请求触发部署的风险，排障完成后请立即恢复为 `true`。关闭后仍需存在该 `owner/repo` 的仓库绑定且绑定凭据的平台与请求平台匹配，未知仓库（无绑定）仍返回 401（`reason=unknown_repo`）；服务启动时若该开关为 `false`，会额外记录一次 `event=webhook.signature_verification_disabled` WARN 启动告警。

### 仓库分支内容配置（`gitage.config.*`）

每个仓库分支（部署 worktree / 已部署目录）根目录可放置一份内容配置，支持 JSON / YAML / TOML 三种格式，字段语义一致。同时存在多个候选文件时按以下固定优先级取最高者：

1. `gitage.config.json`
2. `gitage.config.yml`
3. `gitage.config.yaml`
4. `gitage.config.toml`

字段：`type`（`""`/`static` 或 `markdown`）、`path`（内容根目录，默认 `docs`）、`index`（首页文件）、`branch`（部署分支约束）、`tag`（`true` 时仅标签部署）、`ignore`（部署构建时排除的 glob 列表）。`path`/`index` 必须为分支内相对路径（禁止绝对路径、`..`、隐藏段）。配置文件上限 1 MiB；解析失败（含字段类型不匹配）时回退到 `content.default_*` 默认模板并记录日志，不阻断部署或浏览；未知字段会被忽略。

YAML 示例（`gitage.config.yaml`）：

```yaml
type: markdown
path: docs
index: index.md
branch: master
tag: false
ignore:
  - "*.tmp"
  - drafts
```

TOML 示例（`gitage.config.toml`）：

```toml
type = "markdown"
path = "docs"
index = "index.md"
branch = "master"
tag = false
ignore = ["*.tmp", "drafts"]
```

JSON 示例（旧格式，完全兼容）：

```json
{ "type": "markdown", "path": "docs", "index": "index.html", "tag": true, "branch": "master", "ignore": ["*.tmp"] }
```

> 仅内容配置支持多格式；部署元数据 `gitage.push.json`、主配置 `config.yaml` 与旧版迁移输入仍分别保持 JSON / YAML / JSON 不变。

### Docker

```bash
cp config.example.yaml config.yaml   # 按需修改 config.yaml
# 构建并启动 gitage（另可 --profile preview 启动 kkFileView sidecar）
docker compose up -d --build
# 首次访问 http://localhost:1997/manage 在初始化页面创建管理员
```

> compose 将 `./config.yaml` 挂载到容器 `/app/config.yaml` 并以 `--config /app/config.yaml` 启动；生产请务必在 `config.yaml` 中设置 `security.master_key` 与 `server.public_url`。
>
> Dockerfile 的前端构建阶段目前仍使用 yarn（`COPY web/package.json web/yarn.lock`、`yarn install` / `yarn build`）；本地开发、构建脚本（`build.sh`/`build.ps1` 调用 `pnpm run build`）与仓库跟踪的锁文件（`pnpm-lock.yaml`）以 pnpm 为准。

## 开发

```bash
# 后端热重启由你惯用的方式执行；直接运行：
go run ./cmd/gitage --config config.yaml

# 前端开发服务器（代理 /api、/raw、/hook、/healthz 到 127.0.0.1:1997）
cd web && pnpm dev
```

> 注意：同一时间只运行一个开发服务器实例。

## 日志

日志使用 `slog.TextHandler`（仅文本格式），分为四类且互不混用：应用日志（stdout + `logs/gitage.log`）、访问日志（默认 `logs/access.log`，可通过 `log.access.separate_file: false` 合并到主日志）、审计日志（SQLite `audit_log`）与部署任务记录（SQLite `deploy_task`）。

配置项（详见 `config.example.yaml` 的 `log` 段，均向后兼容）：

- `log.level`：`debug|info|warn|error`，默认 `info`；同时支持管理后台「系统设置」运行期修改（`log.level`，通过 `slog.LevelVar` 即时生效）。
- `log.file`：是否写入 `logs/gitage.log`（默认 `true`，stdout 始终输出）。
- `log.source`：是否附加源码位置（默认 `false`）。
- `log.access`：`enabled`（默认 `true`）、`separate_file`（默认 `true`）、`skip_health`/`skip_static`（默认 `true`，将 `/healthz` 与前端静态资源访问日志降级为 debug）。
- `log.rotation`：`max_size_mb`（默认 50）、`max_backups`（默认 5）、`max_age_days`（默认 30）、`compress`（默认 `true`），同时作用于主日志与访问日志。

事件命名与常用字段约定：

- 每个日志行带 `event`（如 `http.request`、`http.error`、`http.panic`、`auth.login.success`、`webhook.rejected`、`deploy.task.failed`、`git.exec`、`platform.api.failed`、`audit.write_failed`）与 `component`（`http`/`auth`/`webhook`/`deploy`/`content`/`platform`/`git`/`maintenance`/`store`/`audit`）字段，便于按模块与事件过滤。
- 请求关联：每个 HTTP 响应带 `X-Request-Id`（接受合法入站值或自动生成），访问日志、HTTP 错误、Webhook 日志与审计 `detail`（`req=<requestId>`）都会携带同一 `requestId`。
- 异常日志上下文：统一带 `requestId`、`error`（脱敏后的完整错误链，保留 cause）、`stage`/`durationMs`、`repo=owner/repo`、`branch`、`taskId`、`deliveryId`、`platform`、`ip`、`userId` 等定位字段。
- 脱敏：所有日志字段经统一兜底脱敏（敏感 key 值替换为 `***`，`error`/`message`/`path`/`url` 等自由文本调用 `RedactString`），URL userinfo、敏感 query 参数（`token`/`password`/`secret`/`code`/`state`/`signature` 等）与认证 Header 均不会落盘；不记录密码、Cookie、Authorization、Webhook Secret、OAuth code/state 或请求体原文。
- 运维查看：管理后台「系统状态」展示当前日志配置（访问日志开关/独立文件、轮转参数、写入失败计数），管理员可通过 `GET /api/v1/admin/logs/tail?file=main|access&lines=200` 只读查看最近日志尾部（最多 1000 行）。

### 测试

```bash
# Go 单元测试 + 集成测试（httptest + 真实 SQLite + 本地 git 仓库）
go test ./... -count=1

# 前端类型检查与构建
cd web && pnpm type-check && pnpm build

# E2E（Playwright，使用系统已安装的 Chrome：channel: 'chrome'，无 Edge 回退）
cd e2e && pnpm install && pnpm test
```

测试方案、用例清单与执行结果见 `_bmad-output/implementation-artifacts/`。

## API 摘要

- 公开只读：`GET /api/v1/meta`、`/api/v1/projects`、`/api/v1/users/:user/projects`、`/api/v1/projects/:user/:project/:branchKey`（概览）、`/tree`、`/catalog`、`/file`、`/file-meta`、`/deploy-status`、`/recent-updates`、`/search`；登录用户另可调用 `GET /api/v1/users/search?q=`（授权选择器用户搜索）
- 认证与初始化：`GET /api/v1/auth/providers`、`GET /api/v1/setup/status`、`POST /api/v1/setup/init`（仅首次初始化可用）、`POST /api/v1/auth/register`、`POST /auth/login`、`POST /auth/logout`、`GET /auth/me`、`/auth/login/:provider`（GET/POST）、`/auth/callback/:provider`
- 我的管理（需登录）：`/api/v1/me/profile`（GET/PATCH）、`/me/password`（PUT）、`/me/sessions`（含 `DELETE /me/sessions/:id`）、`DELETE /me/identities/:id`、`/me/credentials`（含 `/:id/test`、`/:id/repos`、`/:id/branches`）、`/me/repositories`（含 `/:id/hook`、`/:id/deploy`、`/:id/config`、`/:id/visibility` GET/PUT）、`/me/deploy-tasks`（含 `POST /me/deploy-tasks/:id/retry`）
- 系统管理（需 admin）：`/api/v1/admin/users`（含 `/:id/approve`、`/:id/sessions`、`/:id/reset-password`、`/:id/toggle`）、`/admin/sessions`（GET/DELETE `/admin/sessions/:id`）、`/admin/credentials`（含 `/:id/toggle`）、`/admin/repositories`（含 `/:id/transfer`）、`/admin/deploy-tasks`、`/admin/config`、`/admin/audit-logs`（含 `/export`）、`/admin/health`、`/admin/logs/tail`、`/admin/cache/rebuild`
- 兼容端点：`POST /hook/`、`GET|HEAD /raw/:user/:project/:branchKey/*`（`?download` 需开启 `content.allow_download`，否则 403；`Range`、`ETag`、目录 302）
- 配置项说明见 `config.example.yaml`；运行期配置项（设置键与默认值）可通过 `GET/PATCH /api/v1/admin/config` 查看与修改，大部分也在管理后台「系统设置」页面提供控件；`hook.verify_signature`（Webhook 验签应急开关）目前仅可通过 `config.yaml` 或 `PATCH /api/v1/admin/config` 修改，系统设置页暂未提供控件

### 仓库绑定 Hook 名称（`hookName`）

- 创建绑定（`POST /api/v1/me/repositories`、`POST /api/v1/admin/repositories`）可选传 `hookName`；trim 后为空视为未指定，使用自动默认名。
- 更新绑定（`PUT .../repositories/:id`）的 `hookName` 为三态语义：**缺省/不传 = 不改**；**trim 后为空字符串 = 清除自定义名称、恢复自动默认名**；**非空 = 设置为指定名称**。`trim` 前含换行/制表符等控制字符、或 trim 后超过 100 个 rune 时返回 400 校验错误。
- 自动默认名公式：`gitage-<owner>/<repo>-<branch>`，保留 ASCII 字母数字及 `/`、`.`、`-`、`_`，其余字符替换为 `-`（纯 ASCII、稳定可复现）。有效名称超过 100 rune 时取前 91 个 rune + `-` + 完整名称 SHA-256 的前 8 位小写十六进制。
- 绑定响应与列表返回 `hookName`（原值；未设置时该字段在 JSON 中省略——即不返回空串，表示使用自动默认名）和只读字段 `hookNameEffective`（后端算好的有效名称）。
- 保存绑定（`UpdateBinding`）只写数据库、不修改平台远端；Hook 注册/更新时始终把当前有效名称写入 Gitea/Gogs 的 `name` 字段（GitLab 无 name 字段、GitHub 固定 `web` 不变），Hook 复用仍按 URL 归一化匹配而非名称。已注册过 Webhook 的绑定修改名称后，需重新注册 Hook（管理界面会提示）以同步远端名称。

### 路径参数编码约定

- `:user`（owner）与 `:branch`（branchKey）在 URL 中均使用 RFC 3986 percent-encoding（十六进制大写）：`owner=group/sub` → `group%2Fsub`，分支 `feature/x` → `feature%2Fx`；`repo` 同样按段编码。示例：`GET /api/v1/projects/group%2Fsub/docs/feature%2Fx/tree`。
- 每个路径段只编码一次；服务端对 `%2F` 按单段处理并严格解码一次，非法 `%` 序列、双重编码、`..`/`\`/NUL 等输入会被拒绝。
- 反向代理需透传原始转义路径（例如 nginx 不重写 `%2F`），否则子组 owner/多级分支会丢失层级。

完整契约与错误码见 `_bmad-output/planning-artifacts/design/api-contract.md`。

## 迁移（从旧 Node.js 版本）

```bash
./gitage migrate --legacy-root /path/to/old-gitage --config config.yaml --dry-run
./gitage migrate --legacy-root /path/to/old-gitage --config config.yaml
# 可选: --platform gitea|gogs|gitlab|github 强制指定旧 token 平台；--json 输出 JSON 报告
```

迁移工具会：

- 把旧 `config` 映射为 YAML 配置建议（丢弃 `GIT_USERNAME`/`GIT_PASSWORD`/`PROJECT_ROOT_URL`，`--import-git-basic` 仅生成待确认草案）
- 把旧 `storage/tokens.json` 中的 Token 加密导入为平台凭据（幂等，不打印明文）
- 校验 `projects/` 并报告 `#pending#`、内嵌 `.git`、多级分支等异常
- 忽略旧 `.cache/`

迁移完成后请清理旧 `storage/tokens.json` 明文文件；新实现直接读取 `projects/` 目录内容（可通过 `paths.project_root` 指向旧目录，或迁移后复制/移动）。

## 与旧 Node.js 实现的差异

- 完全废弃 WET 模板引擎与服务端页面渲染，全部页面由 Vue 3 渲染
- 旧 `/manage/`、`/api/tokens/*`、`/proxy`、`/static/*`、`/misc/about/` 不再保留旧实现：管理页面由 `/manage/**` 新前端接管，`/api/tokens/*` 返回 JSON 404，`/proxy` 因 SSRF 风险移除
- 全局固定 Git 账密改为按仓库凭据（AES-256-GCM 加密）；Webhook 从可选变为默认强制验签（`hook.verify_signature: true`，仅应急可显式关闭）
- 旧 `#pending#` 标记文件不再创建，改用 `deploy_task` 队列与部署状态 API；部署中 `/raw` 返回 503
- `/raw` 不再对文本转码或包装代码围栏，直接输出磁盘原始字节（仅 `Content-Type` charset 反映探测编码）；Office 等文档不再由后端转换（mammoth/xlsx/emf2png 移除），统一走 kkFileView 或下载
- 文件元信息由 `ENABLE_FILE_INFO` 布尔项升级为 `file_info.mode: off | lazy | indexed`（SQLite 派生索引）
- 目录树/目录浏览/文件路径相对**内容根**（`gitage.config.*` 的 `path`，默认 `docs`）；`/raw` 路径同理（`/readme.*` 特例仍从分支根解析）
- `/projects/...` 旧式无尾斜杠 301 规则仅对 `/projects` 路径保留，并保留查询串；`/manage/**`、`/about` 等新路径直接渲染
- 缓存不再读写 `.cache/`，改为带 generation 的内存缓存 + SQLite 派生索引

## License

见 `LICENSE`。
