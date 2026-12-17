# 实现对齐与偏差记录（Implementation Alignment）

- 日期：2026-12-17
- 范围：`rewrite-go-vue` 分支 Go + Gin / Vue 3 实现相对 `ARCHITECTURE-SPINE.md`、`DESIGN.md`、`design/*` 的最终落地差异与原因说明。

## 1. 路径与路由语义
1. **`/raw` 与内容 API 路径基准**：`/raw/:user/:project/:branchKey/*` 及 `/api/v1/.../tree|file|file-meta|catalog` 的相对路径均以**内容根**（`gitage.config.json` 的 `path`，默认 `docs`）为基准；`/readme.(md|markdown|txt|text)` 特例仍从分支根解析。`Content.ReadFile` 返回的 `rawUrl` 不含内容根前缀。前端 `buildRawUrl` 与 Markdown 相对资源改写与此一致。
   - 原因：与旧版 `/raw` 服务根（`conf.root`）和文档页面 URL 语义保持一致，避免路径重复（见阶段 4 审查 F-01）。
2. **`/raw/<内容根目录>` 无 index.html 的 302 目标**：内容根（相对目录为空）重定向到 `/projects/:u/:p/:b/?view=dir`；子目录重定向到 `/projects/:u/:p/:b/<rel>/`。前端 `?view=dir` 强制进入目录浏览视图，即使内容根存在 `index.md`。
3. **旧 301 行为范围**：仅对 `/projects`、`/projects/**` 中无尾斜杠且末段无 `.` 的路径保留 301（保留查询串）；`/manage/**`、`/about` 等新路径直接返回对应 SPA 入口，避免管理后台每次导航多一次重定向。
4. **`/hook`**：`/hook` 301 到 `/hook/`；`/hook/` 仅 POST，其他方法 405 JSON `{"code":"FAIL",...}`。
5. **`/raw` 根**：`GET /raw` 返回 404 纯文本。

## 2. 数据模型（SQLite）
1. `repository_binding` 唯一键 `(credential_id, owner, repo, branch)`，新增 `branch_key` 列；同一仓库支持多分支绑定。
2. `deploy_task` 新增 `push_json` 列（归一化 Gitea 兼容载荷）；`payload_json` 保存原始载荷；`delivery_id` 非空时按 `(binding_id, delivery_id)` 唯一去重。
3. `file_meta_index` / `file_index_state` 以 `(owner, repo, branch_key)` 为键（不依赖 binding 生命周期）。
4. `admin_user` 增加 `email` 列；`audit_log` 增加 `actor_username`、`detail` 列；`session` 仅存 SHA-256 哈希。
5. `repository_binding` 的 `owner` 字段在 API JSON 中返回（设计 ER 图未列出，但前端与审查发现需要；为 API 必需字段）。

## 3. 部署与元信息
1. **`.old` 目录位置**：发布备份目录位于 `projects/.staging/.old/<owner>/<repo>/<branchKey>`（嵌套路径，避免名称分隔符歧义）；启动恢复扫描并还原 target 缺失的 `.old`，清理其他孤儿 staging。
2. **`ignore` 匹配**：斜杠规范化 doublestar glob；无 `/` 且非根锚定（不以 `/` 开头）的模式同时匹配任意路径段（与旧 rsync 行为一致）；根锚定模式仅匹配相对路径；`.git` 恒排除；根级 `gitage.config.json`/`gitage.push.json` 恒包含。
3. **Git 认证**：`GIT_ASKPASS` 指向当前 `gitage` 可执行文件并设置 `GITAGE_ASKPASS=1`（`main()` 最前处理：读取 `GITAGE_GIT_USERNAME/PASSWORD` 按提示回答）；在 `go test` 环境（可执行文件为 `*.test`）下改用 `<dataDir>/askpass/askpass.cmd|sh` 静态脚本；命令使用 `-c credential.helper=`、净化环境并设置 `GIT_TERMINAL_PROMPT=0`、`GIT_ASKPASS_REQUIRE=force`。凭据不出现在 argv/URL/.git/config/日志。
4. **clone URL 推导**：由凭据 `base_url` 推导（GitHub `api.github.com`→`github.com`；去掉尾部 `/api/v1`、`/api/v4`、`/api/v3`）；支持 `file://` 本地镜像（用于本地/测试/离线镜像部署）。
5. **分支/标签规则**：配置 `branch` 显式非空时须与绑定分支一致；为空时绑定分支为 `master` 则默认 master，否则不强制；`tag:true` 仅接受标签事件（Gitea/Gogs/GitHub `create`+`ref_type=tag`，GitLab `Tag Push Hook`），部署到绑定分支目录；GitHub/Gitea/Gogs 的 tag 推送（push 事件）按忽略处理，避免重复部署。
6. **元信息**：lazy 模式使用受限并发（4）逐路径 `git log -1`；indexed 模式使用单进程 `git log --name-status --no-renames --format=%x1e...` 解析，增量失败时清空该分支索引并回退有限初始扫描；解析/执行失败记录 warning 不阻塞部署；未覆盖路径回退 lazy。
7. **缓存**：`store.Cache` 为带代际 generation 的 LRU；`BumpBranch` 递增 `global`、`branch:<fullName>`、`meta:<fullName>`；indexed 索引更新额外递增 `meta:<fullName>`。
8. **手动部署**：合成/沿用已部署 `gitage.push.json` 并更新 `pushed_at/updated_at` 为当前时间，任务 `event=manual`。

## 4. 认证与平台
1. 默认 `security.cookie_secure` 代码默认 `true`；`config.example.yaml` 为 true，内网 HTTP/测试显式 false。
2. CSRF：所有 `/api/` 非安全方法强制 `X-Requested-With: XMLHttpRequest` + `Origin`（或 `Referer`）同源（`PUBLIC_URL` 为空时回退请求 Host）；包含登录/登出。
3. 无管理员时本地登录与 LDAP 登录返回 503 `SERVICE_UNAVAILABLE`。
4. 外部 Provider（OIDC/OAuth2/LDAP）通过唯一显式接口 `service.ExternalProvider` 实现；OIDC 初始化失败仅告警禁用，不阻断启动；OAuth2 采用 state + PKCE，userinfo 字段名可配；LDAP 强制 `ldaps://` 或 StartTLS，使用 `ldap.EscapeFilter`。
5. 额外实现：`GITAGE_BOOTSTRAP_ADMIN_USERNAME/PASSWORD` 首次启动引导（仅无任何用户时）；`GET /api/v1/me/repositories/:id`、`DELETE /api/v1/me/identities/:id`、`GET /api/v1/admin/audit-logs/export`。
6. 运行时配置覆盖：`site.name`、`site.description`、`preview.kkfileview_url` 可通过 `PATCH /api/v1/admin/config` 修改并持久化到 `settings` 表，启动时 `LoadRuntimeOverrides` 应用。
7. 凭据视图额外返回 `ownerUsername`（管理员列表显示归属）；`/me/credentials` 与 `/admin/credentials` 共用处理器，归属校验在服务层。
8. `TestCredential` 返回 `{ok,message,username?}`，平台错误作为业务结果（HTTP 200 `ok:false`）返回；Hook 注册失败（平台 API 错误）返回 502 `INTERNAL` 并写入审计 failure。

## 5. 前端与构建
1. **TypeScript 版本**：使用 `typescript@5.9.3`（而非 spine 表中 7.0.2）。原因：`vue-tsc@3.4.3` 依赖 `typescript/lib/tsc` 子路径，TypeScript 7.0.2 导出表不包含该路径导致 `yarn type-check` 直接崩溃（`ERR_PACKAGE_PATH_NOT_EXPORTED`）。其余版本按内网源实际解析：Vue 3.5.47、Vite 8.4.4、Vue Router 5.7.2、Pinia 4.1.1、Element Plus 2.x、markdown-it 15.x、highlight.js 11.x、mermaid 13.x、pdfjs-dist 6.x。
2. **PDF 渲染**：使用 `pdfjs-dist/legacy/build/pdf.mjs` 与 `pdf.worker.min.mjs`。原因：E2E 在系统 Chrome 实测发现 pdfjs-dist 6 主构建使用 `Promise.try`，旧版浏览器报 `Promise.try is not a function` 导致 PDF 无法加载；legacy 构建包含兼容 polyfill。
3. **离线字体**：不加载在线字体，使用系统字体回退栈（`system-ui/IBM Plex Sans/Segoe UI/微软雅黑`、等宽 `JetBrains Mono/Consolas`）。
4. **多入口**：`index.html`（公开）与 `admin.html`（管理）独立入口/路由；管理代码仅在 admin chunk 中，公开入口构建不引用 admin 视图。
5. **目录浏览入口**：分支栏提供「目录浏览 / 文档首页」链接（`?view=dir`），解决内容根存在 `index.md` 时无法从 UI 进入根目录浏览的问题。
6. `web/dist` 构建产物随仓库提交，以便离线环境直接 `go build` 嵌入；`yarn build` 可重新生成。`favicon.svg` 由 `web/public` 复制进 `dist` 根目录并由 Go 静态路由提供。

## 6. 测试与验证工具
1. 后端单元 + 集成测试位于各包 `*_test.go`，使用真实 SQLite 临时库、`httptest` 伪平台/伪 kkFileView、本地 `file://` git 仓库（无需网络）运行；`go test ./... -count=1` 全绿。
2. E2E 使用 Playwright（`@playwright/test`）+ 系统已安装 Chrome（`channel: 'chrome'`，headless），严格禁用截图/视频/trace；通过 DOM 文本、可访问树定位、属性/解码值、canvas 宽度、页面 URL、控制台与网络请求文本进行验证；测试数据与运行目录在 `e2e/.run`（gitignored）。
