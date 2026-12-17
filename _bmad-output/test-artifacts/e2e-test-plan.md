# 阶段 7：E2E 测试方案与用例设计

- 日期：2026-12-17
- 工具选择：**Playwright Test（`@playwright/test` 1.66.0）**，使用系统已安装的 Chrome（`channel: 'chrome'`，headless 模式）；不安装/下载浏览器。
- 红线遵守：`screenshot: 'off'`、`video: 'off'`、`trace: 'off'`；全程不调用截图 API、不读取任何图片；所有界面验证基于 DOM 文本、可访问定位、属性/解码值、`evaluate` 的数值状态（如 `naturalWidth`、canvas 宽度、页面宽度）、URL 与浏览器控制台/网络事件文本。
- 运行方式：`cd e2e && yarn install && yarn test`（`pretest` 自动执行 `node support/prepare.mjs`：重建 `e2e/.run` 夹具、`go build -o .run/gitage[.exe] ./cmd/gitage`（嵌入当前 `web/dist`）、`init-admin`）。
- 服务编排：`support/services.mjs` 启动 mock Git 平台（127.0.0.1:18198，支持 `/api/v1/user` 与 hooks 列表/创建/更新/删除、contents 读取）、mock kkFileView（127.0.0.1:18199）、gitage 服务（127.0.0.1:18197；配置：`file_info.mode: lazy`、`kkfileview_url: http://127.0.0.1:18199`、`public_url: http://127.0.0.1:18197`、`cookie_secure: false`）；`global-setup` 等待健康检查，`global-teardown` 终止进程。

## 1. 测试数据
- `projects/teamcity/docs/master`（markdown 文档站点：index.md / guide.md / sub/page.md / 中文 文件.md / notes.txt / code.js / page.html / image.png / report.pdf / spec.docx / data.xlsx；部署产物已按 ignore 语义移除 `ignored.tmp`）；`gitage.push.json` 为归一化 Gitea 载荷（提交信息 `fix typo in guide`）。
- `repos/teamcity/docs/master` 为对应 git worktree：初始提交（10 天前）`initial docs import`，第二提交（3 小时前）`fix typo in guide`，用于验证 lazy 元信息的相对时间、提交摘要、24h 高亮与筛选。
- `projects/teamcity/docs/feature~x`（多级分支 `feature/x`）。
- 本地镜像 `mirror/demo/app.git`（裸仓库，master 含 `gitage.config.json` + `docs/index.md`），用于通过管理后台创建凭据与仓库绑定并执行真实手动部署。

## 2. 用例清单

| 编号 | 场景 | 关键断言（文字/DOM 证据） |
|---|---|---|
| E2E-01 | 首页 | 标题 `首页 · Gitage`；`h1` 为站点名；「最近项目」列出 `teamcity/docs` 与描述；「最近更新」聚合展示 `guide.md` / `fix typo in guide` |
| E2E-02 | 项目列表/筛选/空态 | `/projects/` 标题、2 行分支（含 `feature/x`）；按 user 过滤 `teamcity` 保留 2 行；过滤 `nobody` 显示空态「没有匹配的项目」 |
| E2E-03 | 用户页 | `/projects/teamcity` 标题 `用户：teamcity` 且 2 行；不存在用户显示「用户不存在」 |
| E2E-04 | 文档阅读页 | 分支栏显示仓库/分支/提交信息；Markdown 渲染 h1「项目文档」、表格、hljs 代码块；相对图片改写为 `/raw/teamcity/docs/master/image.png` 且 `naturalWidth>0`；Mermaid 渲染为 SVG；TOC 含「快速开始」「功能特性」；目录树点击 `guide.md` 后 URL 与 h1「使用指南」更新，编辑链接为 Git 平台 `_edit/master/docs/guide.md`，下载链接带 `?download=1` |
| E2E-05 | 多级分支 | `/projects/teamcity/docs/feature~x/` 分支栏显示 `feature/x`，渲染「特性分支文档」 |
| E2E-06 | 目录浏览与元信息 | 从文档页点击「目录浏览」进入 `?view=dir`；子目录在前；显示 `guide.md`/`index.md`/`中文 文件.md`，隐藏 `ignored.tmp`/`gitage.config.json`；`guide.md` 行显示 `fix typo in guide`、`24h 内` 徽标、相对时间；`index.md` 显示 `initial docs import` 且无 24h 徽标；24h 筛选隐藏 `index.md` 保留 `guide.md` 与目录；排序切换（按更新时间/降序）与网格视图可用 |
| E2E-07 | 文件预览分流 | 图片：`img.preview-image` 可见且 `naturalWidth>0`；`spec.docx`/`data.xlsx`：`iframe.kk-frame` 可见，`src` 以 `http://127.0.0.1:18199/onlinePreview?url=` 开头，`url` 参数解码为 `http://127.0.0.1:18197/raw/teamcity/docs/master/spec.docx` 的**标准 Base64**；`sandbox` 含 `allow-scripts` 且不含 `allow-same-origin`；PDF：工具栏「第 1 / 1 页」，canvas 宽度 >100；`code.js`：`code.hljs` 显示并可定位 `.hljs-keyword`；`notes.txt`：`pre.file-text` 纯文本；`page.html`：仅代码视图、无 iframe |
| E2E-08 | 管理登录与 CSRF 流程 | 未登录访问 `/manage` 跳 `/manage/login?redirect=...`；错误密码提示「用户名或密码错误」；正确登录进入 `/manage/profile`，侧栏显示 admin/管理员/系统管理 |
| E2E-09 | 我的凭据 | 创建 mock 平台凭据（base_url=http://127.0.0.1:18198、token）→ 列表脱敏 `••••••••oken`；「测试」成功消息「连接成功（账号 mockuser）」；创建本地镜像凭据（file:// URL） |
| E2E-10 | 我的仓库与 Hook | 绑定 `mockorg/mockrepo` 并勾选注册 Hook → 一次性 Secret 对话框显示 64 位 hex secret 与 `/hook/` 回调地址；保存后行显示「已注册」「ID: 101」；「查看配置」显示来自 Git 平台 API 的 `"type": "markdown"`；绑定 `demo/app`（不注册 Hook）→ 行显示「未注册」 |
| E2E-11 | 手动部署与发布链路 | 点击「手动部署」→ 提示已创建任务；我的部署任务刷新至状态「成功」、类型「手动」；公开页 `/projects/demo/app/master/` 渲染 h1「演示应用」与「来自本地镜像仓库」；首页出现 `demo/app` 链接 |
| E2E-12 | 用户管理 | 新增用户 `e2euser`（普通用户），列表可见；编辑显示名为 `E2E User Edited` 并保存成功提示 |
| E2E-13 | 系统配置与缓存重建 | 安全与认证区显示「已配置」；健康状态显示 `ok`；修改站点名称为 `Gitage E2E 站点` 保存 → 首页 h1 生效；重建缓存与元信息索引提示成功 |
| E2E-14 | 审计日志与登出 | 审计表包含 `auth.login`、`user.create`、`deploy.success`、`credential.create`；按 `auth.login` 筛选首行匹配；退出登录返回 `/manage/login` |
| E2E-15 | 移动端响应式与错误页 | 390×844 下文档页 h1 可见、`documentElement.scrollWidth - innerWidth <= 1`、菜单按钮出现并可展开导航；`/no-such-page-here` 显示 404「页面不存在」与「返回首页」；旧 `/api/tokens/` 返回 JSON 404 `NOT_FOUND` |
| E2E-16 | 控制台错误门禁 | 每个用例收集 `pageerror` 与 `console.error`；仅测试 1 有意访问不存在用户页允许一条 404 资源日志、测试 3 错误密码允许一条 401 资源日志，其余必须为空 |

## 3. 文本化观察证据约定
- 不使用 `take-screenshot` / `take_screenshot` / 图片读取；所有断言结果写入 Playwright 文本日志 `test-artifacts/logs/e2e-test.log`。
- 失败时 Playwright 的 `error-context.md`（文本页面快照）仅用于定位，不包含图片；成功运行后清理 `test-results/`。
- 视觉回归不通过像素比对，而以结构/文本存在性、可访问名称、URL/属性、渲染后 DOM 状态（SVG、canvas 尺寸、`naturalWidth`、页面无水平溢出）作为替代证据，并在结果文档中逐项记录。
