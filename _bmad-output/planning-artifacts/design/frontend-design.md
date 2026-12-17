# Gitage 前端设计（Vue 3 MPA + Element Plus）

> 配合 `ux/ux-gitage-2026-12-17/DESIGN.md`（视觉规范）与 `EXPERIENCE.md`（体验/行为规范）、`api-contract.md`。技术栈：Vue 3.5 + Vite + TypeScript + Pinia + Vue Router(history) + Element Plus + axios + markdown-it + highlight.js + mermaid + pdfjs-dist；全部依赖本地打包，无外网 CDN / 在线字体。

## 1. 构建与嵌入

- `web/package.json`（yarn），`vite.config.ts`：`build.rollupOptions.input = { index: 'index.html', admin: 'admin.html' }`，`outDir: 'dist'`，`assetsDir: 'assets'`，`base: '/'`。两入口独立 script module，Vite 自动拆共享 chunk；管理代码仅由 `admin.html` 入口引用，匿名入口不加载。
- `web/embed.go`：`package web` + `//go:embed all:dist` `var DistFS embed.FS`。
- 开发代理：`/api`、`/raw`、`/hook/`、`/healthz` → `http://127.0.0.1:1997`。
- 输出：`dist/index.html`、`dist/admin.html`、`dist/assets/*`。不产生 source map 进生产（可选）。

## 2. 目录结构

```
web/
  index.html, admin.html, vite.config.ts, tsconfig.json, package.json
  embed.go
  src/
    entries/public.ts, admin.ts
    api/client.ts, api/public.ts, api/auth.ts, api/me.ts, api/admin.ts
    types/api.ts
    router/public.ts, router/admin.ts
    stores/auth.ts, stores/meta.ts
    composables/useDeployStatus.ts, useFileMeta.ts, useTime.ts
    utils/time.ts, utils/path.ts, utils/kkfileview.ts, utils/markdown.ts
    components/AppHeader.vue, AppFooter.vue, PageContainer.vue, EmptyState.vue,
               LoadingBlock.vue, ErrorAlert.vue, RelativeTime.vue, UpdateBadge.vue,
               MarkdownView.vue, CatalogTree.vue, DocToc.vue, ExplorerTable.vue,
               PreviewDialog.vue, FilePreview.vue, PdfViewer.vue, KkFileViewFrame.vue,
               DeployBanner.vue, AdminLayout.vue, DataTable.vue, ConfirmButton.vue,
               CredentialForm.vue, RepositoryForm.vue
    views/public/HomeView.vue, ProjectsView.vue, UserView.vue, ProjectBranchView.vue,
                 AboutView.vue, NotFoundView.vue
    views/admin/LoginView.vue, MeProfileView.vue, MeCredentialsView.vue,
                MeRepositoriesView.vue, MeDeploysView.vue, SysUsersView.vue,
                SysCredentialsView.vue, SysRepositoriesView.vue, SysDeploysView.vue,
                SysConfigView.vue, SysAuditLogsView.vue
    styles/tokens.css, base.css, markdown.css, admin.css
```

## 3. 公开入口路由（history，`index.html`）

| 路径 | 视图 | 数据/行为 |
|---|---|---|
| `/` | HomeView | `GET /projects?sort=updatedAt&pageSize=16`；展示最近项目表/列表 + 「最近更新」聚合（各分支 `/recent-updates?limit=5` 合并取前 10，失败静默降级）；简洁站点说明，不放营销口号/大 hero。 |
| `/projects/` | ProjectsView | `GET /projects?user=&sort=&page=&pageSize=`；搜索框（按 owner/repo/branch 客户端过滤 + 服务端 user 过滤）、排序（更新时间/名称）、分页；列表行含仓库、分支、最近更新时间（RelativeTime）、readme 链接。 |
| `/projects/:user` | UserView | `GET /users/:user/projects`；404 时展示 NotFound 状态。 |
| `/projects/:user/:project/:branchKey/*` | ProjectBranchView | 核心页：`overview` → DeployBanner（轮询 deploy-status 5s，部署中/完成刷新）；`path` 为空→文档首页（index 文件）或 explorer；`path` 以 `/` 结尾或 tree 请求成功→Explorer；否则 `file?path=`→文档/文件视图。 |
| `/about` | AboutView | `GET /meta` + 静态依赖清单（版本、开源组件、构建信息）。 |
| `/:pathMatch(.*)*` | NotFoundView | 公开 404（不暴露内部信息）。 |

### ProjectBranchView 子模式
- **文档阅读模式**（目录首页或 `.md/.markdown/.txt` 等 markdown/text 文件）：三栏（左目录树 CatalogTree，中 MarkdownView，右 DocToc 浮动），顶部面包屑 + 分支/提交信息 + 编辑链接（由 overview.repoUrl/editUrlBase + 当前路径构造）+ 下载（`/raw/...#download`）+ 操作（源码视图、最近更新抽屉）。`txt` 若内容命中 `^#{1,6}\s` 或 `^\s*[-*]\s` 启发式按 Markdown 渲染，否则 `<pre>`。
- **目录浏览模式**：ExplorerTable 表格/网格切换；列：名称（目录/文件图标 SVG）、类型、大小、最后修改（RelativeTime + 绝对时间 tooltip）、提交摘要、操作（预览/下载）；排序：名称/修改时间（升/降）；筛选：全部/最近 24 小时/最近 7 天；可见行（首屏+滚动）由 `useFileMeta` 按 50 条分批请求 `file-meta`；图片/SVG 显示缩略图（`/raw`）；点击文件：markdown→文档模式，office/pdf/image/svg→PreviewDialog 或独立预览，其他→PreviewDialog；部署中显示 DeployBanner 且操作禁用提示。
- **文件预览模式**：顶部文件信息 + 返回目录 + 下载；内容由 FilePreview 按 previewType 渲染。
- 空目录/缺失文件：EmptyState 提示返回目录，不白屏。

### FilePreview 分流（单一权威来自 API previewType）
- `markdown`：MarkdownView（markdown-it `html:false`、`linkify:true`、highlight.js；relative img/link 重写为 `/raw/<u>/<p>/<branchKey>/<resolved>`（链接到 md 则 `/projects/...`）；mermaid 代码块以 `securityLevel:'strict'` 渲染后插入）。TOC 从渲染后标题 h1–h3 生成（锚点 `encodeURI(text)`）。
- `text`：`<pre class="file-text">`（等宽、可换行）；命中 markdown 启发式时用 MarkdownView。
- `code`：highlight.js 高亮块 + 行号可选 + 复制按钮。
- `pdf`：PdfViewer（pdfjs-dist 动态导入，worker 从本地 `?url`；加载 `/raw/...#view=FitH`；失败回退 `<iframe src="/raw/..." title="PDF 预览">` 提示下载）。
- `image`：`<img :src="rawUrl" :alt="name">`（点击放大 dialog）；`svg`：`<img>` 展示（不内联 SVG）。
- `office`：`kkFileViewUrl` 非空 → `KkFileViewFrame`：`src = kkBase.replace(/\/$/,'') + '/onlinePreview?url=' + encodeURIComponent(standardBase64(absoluteRawUrl))`，`<iframe sandbox="allow-scripts allow-forms allow-popups allow-downloads" referrerpolicy="no-referrer">`（不含 allow-same-origin）；为空 → 降级 download 提示卡。
- `download`：下载按钮 + 文件类型说明。
- HTML 文件（若需预览）：sandbox iframe 无 allow-same-origin。

## 4. 管理入口路由（`admin.html`）

| 路径 | 视图 | 权限 |
|---|---|---|
| `/manage/login` | LoginView | 匿名；本地账密表单 + 启用中的外部 provider 按钮（跳 `/api/v1/auth/login/:provider`）；无管理员时显示未初始化提示。 |
| `/manage` | 重定向 `/manage/profile` | 登录 |
| `/manage/profile` | MeProfileView | 登录：显示资料编辑、修改密码、外部身份绑定列表（只读）、我的会话列表（当前标记、逐条退出/全部退出）。 |
| `/manage/credentials` | MeCredentialsView | 登录：我的凭据 CRUD + 测试连接；表单从 CredentialForm 复用；secret 输入类型 password，不显示已存值。 |
| `/manage/repositories` | MeRepositoriesView | 登录：我的仓库绑定（新增：选凭据、owner、repo、branch，可勾选保存后立即注册 Hook）；行操作：注册/更新 Hook（展示 hookUrl、webhookId、一次性 secret 提示并确认已配置到平台）、删除 Hook、查看 `gitage.config.json` 只读对话框、手动部署、解绑（可选删平台 Hook）。 |
| `/manage/deploys` | MeDeploysView | 登录：我的部署任务分页/状态筛选/自动刷新开关、失败重试、错误详情。 |
| `/manage/system/users` | SysUsersView | admin：用户分页搜索、创建、编辑（显示名/邮箱/角色/启用）、重置密码、禁用/启用、查看外部身份。 |
| `/manage/system/credentials` | SysCredentialsView | admin：全部凭据（含归属用户），CRUD/测试/删除。 |
| `/manage/system/repositories` | SysRepositoriesView | admin：全部仓库绑定与操作（同个人页）。 |
| `/manage/system/deploys` | SysDeploysView | admin：全局任务筛选（状态/owner/repo）与重试。 |
| `/manage/system/config` | SysConfigView | admin：运行期可改项（site.name/description、kkfileview_url）表单 PATCH；只读展示路径、认证配置（脱敏）、部署并发、file_info、主密钥状态（已配置/未配置）；健康状态（`/admin/health`）；缓存重建按钮。 |
| `/manage/system/audit-logs` | SysAuditLogsView | admin：筛选（action/actor/result）+ 分页 + 导出 JSON。 |

- 守卫：`beforeEach` 调 `GET /auth/me`（store 缓存）；未登录 → `/manage/login?redirect=...`；非 admin 访问 `/manage/system/**` → `/manage/profile` 并提示无权限。
- 布局 `AdminLayout`：左侧分组导航「我的管理」/「系统管理（admin）」+ 顶部用户名、退出、返回站点链接；移动端折叠抽屉。
- Store `auth`：`user`, `loaded`, `fetchMe`, `logout`；不持久化到 localStorage。

## 5. API 客户端与错误处理

- axios 实例 `baseURL: '/api/v1'`，`withCredentials` 同源默认，请求拦截加 `X-Requested-With: XMLHttpRequest`（所有写请求；GET 亦可加）。
- 响应错误：读取 `error.code/message/details`，401（非登录接口）在管理入口触发跳转登录；网络/5xx 统一 `ElMessage` 或 ErrorAlert；表单校验错误显示在字段下方。
- 类型定义 `types/api.ts` 与 `api-contract.md` 对齐；各 api 模块返回 typed 数据。

## 6. 状态与交互规范

- 加载：列表/表格使用骨架或 Element Plus loading；按钮异步时禁用并显示 loading；空列表 EmptyState；错误 ErrorAlert + 重试按钮。
- 时间：存 UTC；`RelativeTime` 组件显示「刚刚/N 分钟前/N 小时前/N 天前/YYYY-MM-DD」+ `title` 绝对时间（本地时区完整格式）；超过 30 天显示日期。
- 最近更新：`UpdateBadge`：24h 内「24h 内」强色（琥珀/蓝底文字，非仅颜色：带文字标签），7 天内「7 天内」轻标记；explorer 支持按修改时间排序与 24h/7d 筛选。
- 元信息分批：`useFileMeta(branchKey, paths)`：对空 meta 的可见路径每批 ≤50 请求；滚动加载新行时增量请求；失败静默（显示 `—`）。
- 部署横幅：`useDeployStatus` 轮询 `/deploy-status`；queued/running 显示「正在部署…」横幅（信息色、非模态）；变 idle 且原为部署中时触发页面数据刷新事件。
- 无 emoji 图标；统一使用内联 SVG 线条图标组件（Lucide 风格 20/24 viewBox，stroke-width 1.75）或 Element Plus 图标；不引入外网字体。
- 响应式断点：≥1200 三栏文档；768–1199 隐藏右 TOC 改为折叠；<768 单栏，目录树抽屉，表格横向滚动或卡片化。
- 可访问性：语义标签、表单 label、按钮 aria-label、可见焦点环、跳过导航链接、对话框焦点陷阱（Element Plus 自带）、颜色对比 AA、`prefers-reduced-motion` 禁用非必要过渡。

## 7. 去 AI 味与视觉约束（落实 taste-skill + ui-ux-pro-max）
- 禁止：渐变背景/渐变按钮、超大圆角卡片、emoji、营销口号式标题（如“一站式…”“赋能…”）、无意义 hero、紫色/薰衣草主色、滚动淡入动画、阴影堆叠。
- 采用：编辑式克制风格——白/浅纸底 `#FAFAF8`，墨色文字 `#18181B`，主强调 `#1F4E4A`（深青）用于主要按钮与链接，辅助边框 `#E4E4E0`，更新强调 `#B45309`（琥珀）；等宽字体用于代码/路径/时间戳（系统栈 `ui-monospace, "JetBrains Mono", "Cascadia Code", Consolas, monospace`），正文系统无衬线栈（`system-ui, "IBM Plex Sans", "Segoe UI", "Microsoft YaHei", sans-serif`）；圆角小（2–4px，按钮/输入/卡片统一）；间距 4px 基准（4/8/12/16/24/32）；信息密度偏高，表格行高 40px；标题层级清晰（页面标题 24–28px/600，区块 18px/600，正文 14–15px/1.6）；Markdown 内容行宽 ≤ 78ch。
- 文案：朴素、具体、动词开头；错误信息说明原因与下一步；不使用“强大/极致/一键搞定”等空话。
