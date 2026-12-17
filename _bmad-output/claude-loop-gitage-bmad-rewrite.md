# 任务：Gitage Node.js → Go + Gin / Vue 3 重写（完整 BMAD 工作流）

## 目标与背景

在仓库 `D:\gitage`（当前分支 `next`，Node.js v0.7.2 旧实现）上，用一个 claude-loop 托管任务完成完整重写生命周期：需求 → 设计 → epics/stories → 开发 → 单元测试 → 集成测试 → e2e 测试，每个阶段严格执行“编写/创建 → 评审 → 修订（→ 执行 → 修复 → 回归）”。

已有基线（必须继承、不要重新推翻已确认决策）：
- `_bmad-output/planning-artifacts/requirements-spec.md`：现状需求规格（AS-IS，FR-1..FR-6，已确认决策 Q1–Q8）
- `_bmad-output/planning-artifacts/architecture-design.md`：初版设计草稿
- `_bmad-output/planning-artifacts/architecture/architecture-gitage-2026-12-17/ARCHITECTURE-SPINE.md`：架构基座（status: final，AD-1..AD-13，含 5 路评审结论）
- `_bmad-output/planning-artifacts/architecture/architecture-gitage-2026-12-17/DESIGN.md`：完整设计文档
- 评审记录：`_bmad-output/planning-artifacts/architecture/architecture-gitage-2026-12-17/reviews/`

已确认关键决策（不得违背）：
1. 旧 URL 兼容：`/projects/...` 页面路径与 `/raw/...` 文件端点保持；新 API 在 `/api/v1`；旧 `/api/tokens/*` 废弃返回 JSON 404
2. 预览：Office/Visio/XMind/PPT/PPTX 统一走外部 kkFileView（标准 Base64 + encodeURIComponent，sandbox iframe）；PDF/图片/SVG/Markdown/文本/代码前端原生渲染
3. 全新 YAML 配置 + SQLite（modernc.org/sqlite，单文件）+ `gitage migrate` 迁移工具（可导入旧 config、storage/tokens.json；忽略旧 .cache）
4. 认证：本地用户名/密码（argon2id/bcrypt，`gitage init-admin`，无默认密码）+ 可插拔 OIDC/OAuth2/LDAP；仅浏览器 HttpOnly session cookie + CSRF（Origin/Referer + X-Requested-With）；无管理员 Bearer Token
5. Webhook：每仓库自动生成 secret、写 Hook 时一并配置、入库强校验不可关闭；四平台 Gitea/Gogs/GitLab/GitHub（Gitea 裸 hex HMAC，GitHub `sha256=` HMAC，GitLab `X-Gitlab-Token`，Gogs query secret）；载荷归一化为旧 Gitea 兼容格式写入 `gitage.push.json`
6. Git 平台凭据：多平台 PAT（auth_type=token，默认）或显式 basic（老平台）；AES-256-GCM 加密（主密钥 fail-closed、AAD、v1 envelope）；用于自动幂等写/更新/删除 Hook、读仓库配置、克隆认证；凭据只经 GIT_ASKPASS/环境变量注入，禁止 argv/URL/.git/config/日志；禁止信任载荷 `clone_url`
7. Git 操作仅用系统 git CLI（exec.Command 参数数组），不做端口抽象；部署队列：SQLite 持久化 deploy_task，按 owner/repo FIFO 串行、跨仓并发、重启恢复、staging + per-fullName 读写锁原子发布、失败保留旧版
8. 完全废弃 WET 模板引擎与服务端模板；前端 Vue 3 + Vite + TypeScript + Pinia + Vue Router(history) + Element Plus；`web/embed.go` 用 `//go:embed all:dist`
9. 缓存不兼容旧 `.cache`，内存缓存带代数 generation，启动从 `projects/` 重建；内容真值 `projects/<owner>/<repo>/<branchKey>` + `gitage.push.json` + `gitage.config.json`
10. 多级分支支持：`branchKey` 可逆转义（`~`→`~~`、`/`→`~`，如 `feature/x` → `feature~x`）；API 返回真实 `branch` + `branchKey`
11. `/raw/<目录>` 无 `index.html` 时 302 到重新设计的 Vue 目录浏览页；Vue 页面通过 `/api/v1/.../tree` 取数据
12. 目录布局：新实现位于仓库根目录；旧 Node.js 实现整体移入 `legacy/`（保持不动，直到切换）；新分支 `rewrite-go-vue`
13. 范围：支持可选 kkFileView sidecar 的 docker-compose；不做内置 HTTPS（外部反代终止）；仅结构化日志 + /healthz（无 metrics 导出）；不做全文检索
14. 包结构扁平：`cmd/gitage`、`internal/{handler,service,store,platform,model}`，无子包；依赖方向 handler → service | model，service → store | platform | model，store|platform → model
15. 环境约束：离线环境无外网；使用 yarn（禁止 npm）、内网 Go proxy / npm registry；禁止 WebSearch；禁止读取截图；不要重复启动开发服务器
16. 前端为 Vite 多页应用（MPA），**两个 HTML 入口**：普通用户入口 `index.html`（首页、列表、文档/目录浏览、文件预览、关于、公开错误页）与管理入口 `admin.html`（登录 + 管理后台，路径 `/manage/**`），两个入口独立 router/store/bundle；Go 路由按路径分别返回对应入口并做 history fallback
17. 管理分两层（角色 `admin`/`user`）：
   - 公共用户页面顶部提供「管理」入口链接跳管理入口；未登录显示登录，普通用户进「我的管理」，管理员可访问「我的管理」与「系统管理」
   - 普通用户「我的管理」：个人资料/修改密码/外部身份绑定/会话；自行添加并管理自己的 Git 平台凭据与仓库绑定（用户自己加的算自己的，`owner_user_id` 归属）；自己的 Hook 注册/更新/删除、手动部署、部署任务查看/重试；`gitage.config.json` 只读展示
   - 管理员「系统管理」：用户管理（创建/编辑/禁用/角色分配/重置密码/外部身份查看）、全部凭据/仓库绑定/Hook/部署任务、系统配置（站点/预览/认证/部署/路径只读/主密钥状态）、审计日志、健康状态与缓存重建
   - API 分 `/api/v1/me/**`（自己的资源）与 `/api/v1/admin/**`（系统级，需 admin）；所有登录与管理写操作写入 `audit_log` 审计表
18. 文件元信息（最后修改日期/提交日志）采用混合模式 `file_info.mode: off | lazy | indexed`（默认 `indexed`）：`off` 不计算；`lazy` 按需批量接口查询可见/打开文件并缓存；`indexed` 在部署时用单次 `git log --name-status` 增量更新 SQLite 派生索引（首次后台限量初始化，未覆盖回退 lazy）；禁止逐文件起 git 进程做全量扫描，不阻塞部署与页面。界面必须清晰展示最近更新：目录/explorer/文档目录树显示最后修改时间（相对时间+绝对时间提示）与提交信息摘要，近期更新（如 24h/7d 内）醒目高亮，提供按更新时间排序/筛选与项目级“最近更新”视图，可见行自动分批加载元信息

## 工作流程要求（必须逐步留痕，逐阶段门禁）

每个阶段都必须有“产物 + 评审 + 修订”闭环，并把评审发现与修订记录写入 `_bmad-output/` 对应目录（如 `implementation-artifacts/`、`planning-artifacts/`），评审不通过不得进入下一阶段。使用已安装的 BMAD skills（如 `bmad-spec`、`bmad-prd`、`bmad-architecture`、`bmad-review`、`bmad-create-epics-and-stories`、`bmad-sprint-planning`、`bmad-build`、`bmad-code-review`、`bmad-qa-generate-e2e-tests`、`bmad-testarch-*` 等）及其评审子代理/评审 lens。每阶段将结论、未决项和证据写入文件。

### 阶段 1：需求
- 编写：基于现有 `requirements-spec.md` 与已确认决策，整理/补全可交付的需求文档（更新或产出 `_bmad-output/planning-artifacts/requirements-spec.md` 或规范 SPEC），需覆盖 FR-1..FR-6、非功能需求、兼容契约、验收标准、边界条件；补全已确认决策 Q1–Q8 与后续补充决策
- 评审：执行需求评审（使用 bmad-review 或独立评审子代理），输出评审报告到 `_bmad-output/planning-artifacts/reviews/`
- 修订：逐条处理评审发现，记录处理结果，直到无阻塞问题

### 阶段 2：设计
- 编写：基于 `ARCHITECTURE-SPINE.md`（final）与 `DESIGN.md` 产出可实施的设计文档/补充（API OpenAPI 契约、数据模型/SQLite schema、错误码、前端路由/组件设计、部署/迁移/认证/平台凭据/Hook/预览/测试设计等）
- **界面/UX 设计（必须充分利用 BMAD 与 ui-ux-pro-max 相关 skill）**：
  - 使用 `bmad-ux` 技能产出/更新 UX 设计文档（产品外观 DESIGN.md 与体验/行为 EXPERIENCE.md 的对应产物，明确信息架构、页面布局、交互流程、状态与异常反馈、响应式与可访问性要求）
  - 使用 `ui-ux-pro-max` 技能获取 UI/UX 设计智能（风格、配色、字体搭配、组件与页面结构建议，覆盖首页、项目列表、用户页、文档阅读页、目录浏览页、文件预览、管理后台、登录页、错误页等全部页面），必要时结合 `frontend-design`（可用时）落实为 Vue 3 + Element Plus 的实现规范
  - **必须使用 `taste-skill:taste-skill` 技能对页面设计进行去“AI 味”处理**：审视并纠正模板化/刻板化排版、配色与文案（例如千篇一律的渐变/圆角卡片/emoji/口号式标题/空洞文案），形成清晰可执行的设计规范并在前端实现中落实；在界面评审与 E2E 阶段复验
  - 设计需兼容已定技术栈（Vue 3 + Vite + TypeScript + Element Plus + markdown-it/highlight.js 或 shiki + mermaid）与离线环境（不使用外网 CDN 资源；如需 CDN 资源按全局规范走内网地址）
  - 界面设计同样必须经过“编写 → 评审 → 修订”闭环，评审发现与修订记录落盘，作为后续 epics/stories 与前端实现的依据
- 评审：架构/设计评审（含一致性、安全、对抗性、现实校验 lens）以及 UI/UX 设计评审，输出评审报告
- 修订：处理评审发现并更新设计文档（含界面设计规范）；确保与 spine AD-1..AD-13 一致

### 阶段 3：Epics / Stories
- 创建：使用 BMAD 方法产出 epics 与 stories（含验收标准 AC、依赖、优先级、测试要求）到 `_bmad-output/planning-artifacts/` 或 `implementation-artifacts/`；生成 sprint 计划/状态文件
- 评审：对 epics/stories 做评审（完整性、可测性、与需求/设计追溯）
- 修订：处理评审发现并更新

### 阶段 4：开发
- 编码：在新分支 `rewrite-go-vue` 上工作（确认/创建分支），将旧 Node.js 代码移入 `legacy/`（不修改其内容），在仓库根搭建 Go + Gin 后端与 Vue 3 前端；按 stories 实现全部功能；实现过程中保持文档与决策一致
- 审查：每个 story/批次完成后做代码审查（bmad-code-review / 独立审查子代理），输出审查报告到 `_bmad-output/implementation-artifacts/reviews/`
- 修复：修复审查发现并复验；保留审查与修复记录

### 阶段 5：单元测试
- 编写方案和用例：输出单元测试方案与用例设计文档（覆盖面、边界、用例清单、对应代码模块/AC），并实现测试代码
- 评审：评审测试方案与用例（覆盖度、断言质量、边界）
- 修订：按评审意见修订
- 执行：运行 `go test ./...`（必要时前端的 Vitest 等），记录结果与日志
- 修复：修复失败项与缺陷
- 回归：回归重跑全部单元测试直到通过，留下最终通过证据

### 阶段 6：集成测试
- 编写方案和用例：输出集成测试方案与用例（Webhook→部署队列→原子发布、SQLite 迁移、API 契约、认证/CSRF、平台凭据/Hook、文件编码/路径安全、`/raw` 兼容与 302、编码转换等），并实现测试
- 评审：评审方案与用例
- 修订：按评审意见修订
- 执行：运行集成测试并记录结果
- 修复：修复缺陷
- 回归：重跑直到全绿，留下证据

### 阶段 7：E2E 测试
- 编写方案和用例：输出 E2E 测试方案与用例（Playwright 或可用 E2E 框架），覆盖首页/项目列表/用户页/文档页 Markdown 渲染/目录浏览/文件预览/kkFileView 分流/管理登录/凭据与仓库绑定/部署状态/错误页等用户流程；启动必要服务（注意不要重复启动开发服务器）并准备测试数据
- 界面验证工具二选一或组合均可：Playwright 自动化回归，或通过 **chrome-devtools MCP** 工具（list_pages / new_page / navigate_page / take_snapshot / click / fill / evaluate_script / list_console_messages / list_network_requests / wait_for 等）驱动浏览器检查页面渲染、交互流程、控制台错误与网络请求；选择哪种由执行者根据稳定性/成本自行决定，但必须在报告记录所用方式与文字观察证据。**无论用哪种工具，严格禁止调用 take-screenshot / take_screenshot，禁止读取或发送任何截图/图片给 AI（全局 CLAUDE.md 红线）**，只能通过无障碍树/快照文本、DOM 取值、控制台/网络文本描述验证界面
- 评审：评审 E2E 方案与用例
- 修订：修订
- 执行：执行 E2E 并记录结果
- 修复：修复缺陷
- 回归：回归执行直到通过，留下最终证据

## 收尾与验证门禁

- 所有阶段产物、评审报告、修订记录均落盘在 `_bmad-output/`（或任务约定的输出目录），并在最终报告 `work_report.md` 中汇总每一阶段的通过证据（命令、结果摘要、路径）
- 最终必须执行并通过：Go 构建/测试、前端类型检查与构建（yarn）、集成测试、E2E 测试；若某项因环境确实无法执行，必须在报告中明确说明原因与替代验证，不得伪造结果
- 遇到的阻塞仅限真正需要用户拍板的事项写入 pending；其余问题自行按已确认决策与文档处理
- 交付摘要需列出：实现范围、目录结构、运行方式、测试覆盖与结果、遗留项/风险、与原 Node 行为的差异

## 第一步

读取上述基线文档与评审记录，确认 git 当前状态；规划并创建 `rewrite-go-vue` 分支、将旧实现移入 `legacy/`（如果分支尚未创建），然后从阶段 1（需求）开始按顺序推进，每阶段完成评审与修订后再进入下一阶段。
