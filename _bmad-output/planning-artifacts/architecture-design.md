# Gitage 架构设计文档（AS-IS → TO-BE：Go + Gin / Vue 3）

> 配套文档：`requirements-spec.md`（现状需求规格）。
> 目标约束（用户确认）：前后端分离（前端 Vue 3），后端 Go + Gin；已有实现中的自研模块优先用成熟框架/库替代。

---

## 1. AS-IS 现状架构

### 1.1 分层与模块

```
浏览器（服务端渲染 HTML + jQuery/Bootstrap/自研 JS + 本地静态库）
  │
  ▼
app/index.js ─ 配置加载 → 路由注册(pathmap) → http-handlers 注册 → server.start
  ├─ app/server.js        http.createServer：预读整个 body → HttpRequest → router → HttpResponse.flush
  ├─ app/router.js        自研路由：前缀/最长键优先、动态 :param、无扩展名 301、next 链
  ├─ app/http/            HttpRequest / HttpResponse / HttpClient / handlers 注册表
  ├─ app/routes/          index, user, project, hook, api, manage, static, misc, proxy
  ├─ app/misc/            deploy(Git 部署) / cache(文件 JSON 缓存) / logger / charsets / util
  ├─ app/manage/          storage(JSON 存储) / tokens(TokenManager)
  ├─ app/http-handlers/   文档转换 handler（word/excel/xmind 已注释；文本围栏等启用）
  ├─ app/libs/mammoth/    vendored docx→HTML（fork，含样式定制）
  ├─ app/wet/             自研 WET 模板引擎（htmlparser2 + new Function 执行 JS 表达式）
  └─ app/assets/mime.json MIME 表
web/templates/            服务端页面模板（WET 语法）
web/static/               前端静态脚本/样式/本地下载库
```

### 1.2 关键流程

**Webhook 部署流程**
1. `POST /hook/` 校验事件头与 delivery 头 → 解析 push/create
2. 以 `repository.html_url` 访问 Gitea API 读取远端 `gitage.config.json` → 校验 `branch`/`tag`
3. 写部署标记 → 后台异步执行 `deploy.checkout`：
   - `repos/<owner>/<repo>/<branch>` 中 clone 或 fetch/reset/checkout/pull（凭据拼入 URL）
   - 写 `gitage.push.json`
   - 删除旧 `projects/<owner>/<repo>/<branch>` 后用 xcopy/rsync 整体复制（忽略 `ignore` + `.git`）
   - 删除指定缓存键
4. 立即返回 `{"code":"OK"}`；部署进度通过 `#pending#` 标记影响页面 503

**页面/文件服务流程**
- `/projects/...`：读 `gitage.config.json`（进程内缓存）→ 部署中 503 → markdown 模式生成/读取 `catalog` 缓存并渲染 `file.html` 壳页面（前端再由 `/raw/...` 拉正文做 marked 渲染）→ 静态模式直接返回文件 → 文件不存在返回 200 explorer 页面
- `/raw/...`：目录 → index.html 或 explorer；文件 → `?download` 附件或经 http-handlers 缓存转换 → 文本编码探测后输出

### 1.3 现状数据流与数据模型

- 配置：根目录 `config`（KEY=VALUE）+ 固定常量（configFile/pushFile/cachePath/webRoot）
- 状态目录：`projects/`（产物）、`repos/`（工作副本 + `.ignore`）、`.cache/`（分类 JSON 缓存）、`logs/`、`storage/`（Token JSON）
- 页面上下文模型：`$project`（push 载荷）、`catalog` 树、`entities` 列表、`$config` 等（见需求文档 FR-2.8）

### 1.4 现状问题（设计输入）

- 自研路由/HTTP 封装/模板引擎缺陷多（详见需求文档 §4.3）
- 全部同步 IO、无流式、无 HTTP 缓存头、无并发控制/回滚
- 安全面：无鉴权、开放代理、路径边界、命令拼接、敏感默认值
- 文档转换链路实际处于半停用状态（kkFileView 缺 base64、word/excel/xmind 注释）

---

## 2. TO-BE 目标架构

### 2.1 总览

```
 Vue 3 SPA (Vite + TS + Pinia + Vue Router + UI 组件库)
   │  JSON API（/api/v1/...） + 文件下载/预览流
   ▼
 Gin 后端（Go）
   ├─ internal/api        HTTP handler / 路由 / 中间件（鉴权、CORS、限流、请求校验、统一错误）
   ├─ internal/service    业务服务：deploy、project、content、preview、token、admin、user
   ├─ internal/repo       存储访问：projectStore(产物目录)、repoStore(git 工作区)、cache(文件/内存)、store(JSON/DB)
   ├─ internal/infra      git 执行/封装、文档转换、编码探测、日志、配置、静态资源
   ├─ pkg（可选）         可复用工具
   └─ web/dist             Vue 构建产物（embed 或目录托管）+ SPA fallback
```

### 2.2 后端分层与模块映射

| 现有 Node 模块 | Go 对应包/组件 | 说明 |
|---|---|---|
| `app/index.js`, `app/config.js` | `cmd/gitage/main.go`, `internal/config` | 配置加载（兼容 `config` 文件，可支持环境变量覆盖）、初始化目录 |
| `app/server.js`, `app/router.js`, `app/http/*` | Gin + 标准库 `net/http` | 路由、参数绑定、中间件、流式响应、Range/条件请求、优雅退出 |
| `app/routes/hook.js` | `internal/api/webhook` + `internal/service/deploy` | 事件头识别、签名校验（新增可选 secret）、异步部署队列 |
| `app/misc/deploy.js` | `internal/service/deploy`, `internal/infra/git` | 使用 `exec.Command` 参数数组或 `go-git`；并发锁（按仓库 key）、原子发布（临时目录+rename）、失败保留旧版本 |
| `app/routes/project.js`, `user.js`, `index.js` | `internal/api/project`, `internal/service/content` | 改为 JSON API + 文件流接口；目录树/文件元信息服务化 |
| `app/http-handlers/*`, `app/libs/mammoth` | `internal/service/preview` + 转换器接口 | Excel→excelize，Word→[决策]，XMind→前端/透传，文本编码→x/text；预览缓存可换 LRU/磁盘 |
| `app/misc/cache.js` | `internal/repo/cache` | 内存 LRU（`ristretto`/`freecache`）+ 磁盘持久化（可选），按仓库名版本号失效 |
| `app/misc/logger.js` | `log/slog` 或 `zap` | 结构化日志 + 文件轮转（`lumberjack`） |
| `app/misc/charsets.js`, `util.js` 编码部分 | `golang.org/x/text` + `chardet` | BOM/UTF-16/UTF-8/GBK 探测，默认 GB2312 兜底兼容 |
| `app/manage/storage.js`, `tokens.js` | `internal/repo/store` + `internal/service/token` | 兼容 `storage/tokens.json` 读写；后续可换 SQLite（`modernc.org/sqlite`）+ `sqlc`/`gorm` |
| `app/routes/api.js`, `manage.js` | `internal/api/tokens`, `internal/api/admin` | 统一 JSON 请求/响应、鉴权中间件（管理员 session/JWT 或 API Token） |
| `app/routes/proxy.js` | 删除或改造为受控代理 | 不再暴露开放的 `/proxy`；用户信息由后端调用 Git 平台 API 并缓存 |
| `app/routes/static.js` | Gin `StaticFS` / 嵌入式 FS | 托管 Vue 产物与资源，正确 Path 校验与缓存头 |
| `app/wet/*`, `web/templates/*` | **退役** | 前后端分离后页面由 Vue 渲染；如需保留少量服务端页面（如错误页）可用 `html/template` |
| `web/static/scripts/*`, `web/static/lib/*` | **替换** | Vue 3 + Vite 生态库（见 §2.4），旧静态资源随迁移清理 |

### 2.3 前端（Vue 3）分层

- 技术栈：Vue 3 + Vite + TypeScript + Vue Router + Pinia；UI 组件库（Element Plus / Naive UI / Vuetify 任选，建议轻量、可离线打包）
- 路由对应现有页面：首页、项目列表、用户页、项目文档页、explorer/文件页、管理首页、Token 管理页、关于页
- 关键页面与库：
  - Markdown 文档页：`markdown-it` + `shiki`（或 highlight.js）+ `mermaid` + 文件夹树组件 + TOC（`markdown-it-anchor` / `markdown-it-toc-done-right`）
  - PDF：`pdfjs-dist` 或 `vue-pdf-embed`
  - Office/XMind：优先沿用/升级 kkFileView iframe；或引入 `docx-preview`、`exceljs`/`luckysheet`、`xmind-viewer` 等，具体待格式路线决策
  - 代码展示：`shiki` 或 highlight.js（含行号）
  - 时间显示：`dayjs` + `dayjs/plugin/relativeTime`（替代 timeago.js）
  - HTTP：`axios` 或 `ofetch`
- 前端路由与现有 URL：可采用 `history` 模式映射现有页面路径，或 `/app` + API `/api/v1`；由“是否保持旧 URL 兼容”决策确定
- 文件访问：统一走 `/api/v1/projects/{user}/{project}/{branch}/file?path=...`（JSON 元信息/内容）与下载端点（`Content-Disposition`、Range、ETag）

### 2.4 成熟库替代映射表

| 领域 | 现有实现 | Go / Vue 成熟方案 | 理由/备注 |
|---|---|---|---|
| Web 框架/路由 | 自研 router + http 封装 | **Gin**（`github.com/gin-gonic/gin`）+ 标准库 | 用户既定；生态中间件成熟 |
| 模板引擎 | 自研 WET（new Function） | 前后端分离后**退役**；如必须保留则 `goja` + 兼容层或 `html/template` | 避免维护 JS 表达式求值/安全沙箱 |
| Git 操作 | 拼接 shell 命令 | 首选 `git` CLI 的 `exec.Command` 参数数组（兼容所有协议、行为一致）；或 `go-git`（纯 Go 但浅克隆/部分行为仍有差异） | 部署逻辑需增量与凭据处理；建议封装 Git 接口便于切换 |
| 文件复制/忽略 | xcopy / rsync | Go 标准库 `io/fs` 自实现（`filepath.WalkDir` + 忽略规则，`doublestar` 匹配） | 消除平台差异与外部命令 |
| 配置 | 自研 KEY=VALUE 解析 | `viper`（或自研轻量解析以严格兼容旧 `config`），支持 `config.toml/yaml`、env、flag | 保持旧键兼容 |
| 缓存 | 文件 JSON 缓存 | `ristretto`/`freecache` 内存 + 可选 `badger`/SQLite 持久化；版本号失效 | 消除无 TTL/非原子写问题 |
| 日志 | 自研同步文件日志 | `log/slog` + `lumberjack`（轮转），或 `zap` | 结构化、异步、轮转 |
| 编码检测 | iconv-lite + 自研启发式 | `golang.org/x/text`（GBK/GB18030/UTF-16）+ `saintfish/chardet` | 保留 GB2312 兜底行为兼容 |
| 持久化（Token/部署记录） | 自研 JSON storage | 先兼容 JSON 文件；中长期可上 SQLite（`modernc.org/sqlite`）+ `sqlc` | 多进程/并发友好 |
| 鉴权 | 无 | `golang-jwt/jwt` 或服务端 session（`gin-contrib/sessions`）；管理 API Token | 满足安全管理需求 |
| HTTP 客户端 | 自研 HttpClient | 标准库 `net/http` + `resty`（可选），显式超时/重试/响应大小限制 | 修复 SSRF/无超时问题 |
| Markdown 渲染 | 前端 marked | 前端 `markdown-it`（插件丰富）或保留 marked | Vue 生态主流 |
| 代码高亮 | highlight.js v9 | `shiki`（推荐，精确高亮）或 `highlight.js` 新版本 | |
| Mermaid | mermaid v10 | `mermaid` 新版本，按需懒加载 | |
| PDF 预览 | pdfobject v2 | `pdfjs-dist` / `vue-pdf-embed` | |
| Excel 解析 | SheetJS (`xlsx`) | 后端 `excelize/v2`；前端 Excel 预览可换 `luckysheet`/`exceljs` | 停用功能是否恢复待定 |
| Word 解析 | mammoth fork → HTML | 路线待定：① Go 库/自研 docx 解析（`archive/zip`+`encoding/xml`）；② LibreOffice headless 转换；③ 继续外部 kkFileView | 现有 mammoth 样式定制较深，需评估保真度 |
| XMind | 后端透传 + 前端 xmind-viewer(G6) | 保留 xmind-viewer（补全依赖）或交给 kkFileView | 当前处于孤儿状态 |
| EMF 转换 | `tools/emf2png.exe`（废弃） | LibreOffice/Inkscape 或外部服务；不保留 Windows exe | |
| 压缩 | jszip | 标准库 `archive/zip` | |
| 时间/前端工具 | jQuery + timeago + 自研脚本 | Vue 3 组件化 + `dayjs` + `axios` | |
| 静态资源/构建 | 手工下载 CDN 库 + webpack 4 | Vite 构建、依赖通过 npm/yarn 管理（内网源） | 去除 `download.js` 与离线库目录 |

### 2.5 建议新增/调整的对外契约

- **Webhook**：保留 `POST /hook/<platform>` 或兼容 `/hook/`（按头识别）；新增可选签名/Token 校验配置；响应保持 `{code, message}` JSON；部署异步化并可选提供状态查询 API
- **配置**：兼容现有 `config` 键；新增 `WEBHOOK_SECRET`、`AUTH_*`、`PREVIEW_*` 等
- **数据目录**：保留 `projects/repos/storage` 结构便于平滑迁移；缓存可重建（`projects/` 下产物与 `gitage.push.json` 保持格式兼容）；部署发布改为“临时目录 → 原子替换”
- **API 版本化**：`/api/v1/*` 提供项目/文件/目录/搜索/管理/Token 等 JSON 接口；文件内容端点支持 Stream、Range、ETag、缓存头、下载参数
- **安全基线**：路径统一使用 `filepath.Rel`/根约束校验；Git 凭据从配置/环境注入且不写日志；管理接口统一鉴权；请求体大小限制；部署命令参数化

---

## 3. 模块与数据流重设计要点

### 3.1 部署子系统

- Webhook 接入：校验 → 解析事件 → 读取/缓存远端配置 → 提交到有界并发任务队列（按 `owner/repo` 串行，仓库间并行）
- Git 工作区：`repos/<owner>/<repo>/<branch>`；使用参数化 `git` 命令，支持凭据注入方式（HTTP header/credential helper 或 URL）
- 发布会话：在 `projects/.staging/<owner>/<repo>/<branch>-<id>` 构建完整产物 → 成功后原子替换目标目录（旧目录保留用于回滚窗口）→ 清理缓存/更新部署记录 → 写 `#pending#` 或改为状态存储（页面/API 查询）
- 文件过滤：统一 Go 实现忽略规则，不再依赖 `.ignore` 文本/xcopy/rsync
- 文件元信息：`ENABLE_FILE_INFO` 时批量/按需调用 `git log`

### 3.2 内容服务子系统

- 项目元数据索引：启动/部署变化时扫描 `projects/`（或部署时写入索引存储）生成用户/项目/分支列表与 `readme` 信息
- 目录树（catalog）与 explorer：由 JSON API 返回同结构数据，前端渲染
- 文件服务：
  - 读取：路径安全校验 → 内容处理器管道（文本编码转换、预览转换、代码围栏策略可前置到前端） → 响应（支持流式、Range、ETag、If-Modified-Since、Content-Disposition）
  - 预览转换缓存：按 `(repo, branch, filePath, hash)` 键缓存，部署自动失效；LRU + 磁盘
- 历史 `file.html` 壳页职责全部转移前端：Vue 直接调用 API 获取文件正文/元数据并渲染

### 3.3 认证与管理

- 管理端（Token CRUD、系统信息）接入登录鉴权（建议简单账号密码 + JWT/session；或可配置管理员令牌）
- Token 数据后续可迁移到数据库并对接 Git 拉取/Webhook 鉴权；保留旧 `storage/tokens.json` 导入导出

### 3.4 前端页面清单（初步）

- `/` 首页（项目卡片 + 最近更新）
- `/projects` 项目列表
- `/projects/:user` 用户页
- `/projects/:user/:project/:branch/*` 文档/文件浏览页（Markdown 渲染、目录树、TOC、下载、编辑链接、PDF/Office 预览）
- `/manage`、`/manage/tokens`
- `/about`
- 404/500/503 通用状态页

---

## 4. 迁移策略建议（渐进、可验证）

1. **阶段 0：基线与决策**（本阶段输出）—— 确认兼容清单（需求文档 §5）、预览路线（kkFileView vs 自研 vs 外部）、鉴权方案、URL 兼容策略
2. **阶段 1：Go 骨架 + 核心只读服务**—— Gin 服务、配置/日志/缓存、项目列表/目录树/文件流 API、Vue 前台（文档浏览主链路）；与旧 Node 服务并行运行，灰度切流/代理对比
3. **阶段 2：Webhook 与部署**—— 参数化 git、原子发布、并发队列、签名校验；双写/影子部署验证
4. **阶段 3：预览与管理**—— Excel/Word/XMind/PDF 预览方案落地、kkFileView 修复或替换、Token/管理 API 鉴权
5. **阶段 4：切换与清理**—— Vue SPA 全量接管页面、移除 WET 引擎与旧静态资源、旧数据目录迁移脚本与回滚预案

**验证建议**：保留旧 Node 服务作为黄金对照（同一份 `projects/` 数据），对读 API（目录树、文件编码/内容、列表排序）做快照对比；对 webhook 部署做同仓双跑比对。

---

## 5. 已确认决策（Q1–Q7）及其架构落点

| 编号 | 决策 | 架构落点 |
|---|---|---|
| Q1 | **旧 URL 原样兼容**（`/projects/...` 页面路径、`/raw/...` 文件端点含 `?download`） | Vue Router `history` 模式沿用旧页面路径；后端保留 `/raw/...` 兼容端点（内部转调新文件服务），新 JSON API 走 `/api/v1`；`/projects/...` 页面由 Go 返回 SPA 入口（非 API 请求） |
| Q2 | **Office 预览统一走 kkFileView**（doc/docx/xls/xlsx/ppt/pptx/vsdx/xmind），PDF/图片/SVG/Markdown/代码文本前端原生渲染 | 前端保留 kkFileView iframe 集成（base64 URL 编码修复），后端提供 `/raw` 原始流；`KK_FILE_VIEW` 为配置项，未配置时降级下载；不引入 docx-preview/exceljs 等 Office 渲染库 |
| Q3 | **全新配置/存储格式 + 迁移工具** | 新配置（YAML/TOML + env + flag）；平台凭据/Token/部署记录可用 SQLite（`modernc.org/sqlite`）；提供 `gitage migrate` 子命令导入旧 `config`/`tokens.json` |
| Q4 | **本地账密 + 外部 OIDC/OAuth2/LDAP 可插拔认证** | `internal/auth` 抽象 Provider 接口（local/oidc/ldap）；JWT/session 中间件保护 `/manage/*` 页面与 `/api/v1` 写接口 |
| Q5 | **每仓库自动生成 Webhook Secret + 强校验** | 与平台凭据绑定；自动写 Hook 时带上 secret 并安全保存；校验中间件按平台规则（Gitea/GitHub HMAC、GitLab token 头、Gogs URL secret）；支持 Gitea/Gogs/GitLab/GitHub |
| Q6 | **完全废弃 WET 与服务端模板** | 删除 `app/wet`、`web/templates` 与移植计划；Go 仅托管 Vue 构建产物与必要静态页 |
| Q7 | **`.cache/` 不兼容，启动重建** | 内存 LRU + 可选持久化；索引在启动/部署后从 `projects/` 重建；`projects/<owner>/<repo>/<branch>` 及 `gitage.push.json`、`gitage.config.json` 保持格式兼容 |

### 5.1 新增子系统：Git 平台凭据与 Hook 自动注册

- 数据模型（新存储）：
  - `platform_credential`: `id, platform(gitea/gogs/gitlab/github), base_url, token(加密), name, created_at, updated_at`
  - `repository`: `id, platform_credential_id, owner, repo, hook_secret(加密/随机), public_url 绑定, webhook_id(平台侧 hook id), status`
- 流程：
  - 管理页录入平台凭据 → 测试连通（`GET /user` 或 `/api/v1/version`）
  - 为仓库启用集成 → 生成随机 secret → 调用平台 API 创建 Hook（先列出已有 hooks 匹配 `PUBLIC_URL/hook/` 做幂等）→ 保存 `webhook_id` → 后续可更新/删除
  - Hook 载荷到达 → 按平台取签名/token → 用对应仓库 secret 校验 → 入部署队列
  - 平台凭据同时用于读取仓库配置（若 webhook 载荷未带配置）、克隆认证（凭据注入 git remote/credential helper）
- 安全：Token/Secret 使用主密钥（配置或密钥文件）AES-GCM 加密存储；API 返回脱敏；日志过滤

### 5.2 预览子系统（kkFileView 为主）

- 前端：Office/Visio/XMind/PPT 等 `useKkFileView(url)`（修复 base64 编码，不依赖缺失脚本）；PDF 用 PDFObject/pdfjs；图片/SVG/文本/Markdown 原生渲染
- 后端：`/raw/...` 保持匿名可读（kkFileView 需抓取）或带签名临时 URL（可配置）；`KK_FILE_VIEW` 注入前端配置接口
- 类目判定（Office 后缀列表、PDF、图片、文本）由后端 API 返回 `previewType` 字段，前端按类型分流

### 5.3 配置与存储新格式（初步）

```yaml
server:
  host: 0.0.0.0
  port: 1997
  public_url: http://gitage.example.com
paths:
  project_root: projects
  checkout_root: repos
  log_dir: logs
log:
  level: info
preview:
  kkfileview_url: http://...
auth:
  mode: local | oidc | ldap   # 可叠加
  local: { admin: ..., ... }
storage:
  driver: sqlite   # sqlite | json
  dsn: data/gitage.db
webhook:
  require_secret: true
```

迁移工具 `gitage migrate`：读取旧 `config` 键值映射到新配置（不复制敏感默认值）、导入旧 `storage/tokens.json` 为平台凭据（字段对齐 `url/username/token` → `base_url/token`，`username` 保留备注）、校验 `projects/` 目录与 `gitage.push.json`；旧 `.cache/` 忽略。
