# Gitage 重写 Epics 与 Stories

> 依据：`requirements-spec.md` §7、`architecture/.../ARCHITECTURE-SPINE.md`、`design/*`、`ux/*`。每个 story 含验收标准（AC）与测试要求。

## Epic E1：后端基础与配置存储（FR-5）
- **E1-S1 项目骨架与配置加载**（P0，前置：无）  
  AC：`go.mod`、`cmd/gitage`、`internal/{model,handler,service,store,platform}` 扁平包存在且依赖方向符合 AD-3；YAML 配置 + `GITAGE_` 环境变量覆盖 + 默认值；`--config`/`--host`/`--port`。测试：config 单测（默认值、env 覆盖、相对路径解析）。
- **E1-S2 SQLite store 与迁移**（P0，依赖 E1-S1）  
  AC：`modernc.org/sqlite` 打开 WAL/foreign_keys/busy_timeout；内嵌迁移创建全部表/索引；CRUD（users/sessions/credentials/bindings/deploy_tasks/audit/settings/file_meta）；`store.Cache` 带 generation 与容量淘汰。测试：store 单测（CRUD、唯一冲突、去重、缓存代数）。
- **E1-S3 加密信封与日志**（P0，依赖 E1-S1）  
  AC：AES-256-GCM `v1:<key_id>:<nonce>:<ct>` + AAD；主密钥来源顺序与 fail-closed；slog + lumberjack + 日志脱敏；请求日志中间件。测试：crypto 单测（加解密、AAD 不匹配、无密钥错误、key_id）；脱敏单测。
- **E1-S4 文件系统安全与编码工具**（P0，依赖 E1-S1）  
  AC：段/分支校验、`branchKey` 编解码、`ResolveUnderRoot`（拒绝 `..`/绝对/反斜杠/NUL/保留名/symlink 逃逸）；`DecodeText`（BOM→UTF-8→GB18030）；doublestar ignore 匹配；安全复制树；Windows 重命名重试。测试：table-driven 单测覆盖全部拒绝矩阵与编码样本（GBK 字节、UTF-8 BOM、UTF-16LE）。

## Epic E2：内容服务与兼容端点（FR-2/FR-3/FR-5）
- **E2-S1 previewType/MIME 权威表**（P0，依赖 E1-S1）  
  AC：扩展名表覆盖 design §8.4 全部分类；office/pdf/image/svg/markdown/text/code/download 精确枚举。测试：单测表驱动。
- **E2-S2 项目索引与缓存**（P0，依赖 E1-S2/E2-S1）  
  AC：启动扫描 `projects/`，排除 `.staging`/`#pending#`/`.git`/隐藏；push 解析失败跳过并告警；分页列表/用户列表/overview/pageConfig；generation 失效。测试：单测 + 集成（样本目录）。
- **E2-S3 tree/catalog/file/file-meta/recent-updates 服务与 API**（P0，依赖 E2-S2）  
  AC：DTO 与契约一致；路径相对内容根；过滤/排序/encodeURI；文本解码；二进制元数据响应；file-meta 批量≤50 与三模式。测试：单测 + 集成 API 契约。
- **E2-S4 `/raw` 兼容端点**（P0，依赖 E2-S2/E1-S4）  
  AC：readme 特例、目录 index.html/302、Range/ETag/Last-Modified/条件 GET、download、charset 探测、主动内容 CSP sandbox/nosniff、部署中 503、越权 404。测试：httptest 集成覆盖。
- **E2-S5 SPA 路由与嵌入资源**（P0，依赖 E1-S1，前端构建后）  
  AC：`web/embed.go` `//go:embed all:dist`；路由优先级与 301 规则；`/api/tokens/*` JSON 404；`/assets/*` 长缓存；CSP/安全头；`/healthz`。测试：集成 httptest。

## Epic E3：认证与授权（FR-4）
- **E3-S1 本地账号、会话与 init-admin**（P0，依赖 E1-S2/E1-S3）  
  AC：argon2id 哈希/校验；`gitage init-admin`（无默认密码，≥8）；无管理员登录 503；登录/登出/me；HttpOnly cookie、会话哈希存储、登录轮换、滑动续期；登录限流；审计写入。测试：单测 + 集成（cookie 属性、限流、CSRF）。
- **E3-S2 CSRF、鉴权中间件与角色**（P0，依赖 E3-S1）  
  AC：写方法校验 X-Requested-With + Origin/Referer；`/me/**` 登录；`/admin/**` admin；归属校验；匿名白名单。测试：集成（401/403 矩阵）。
- **E3-S3 外部认证 Provider**（P1，依赖 E3-S1）  
  AC：`auth.Provider` 接口；OIDC（state/nonce/PKCE/ID Token 校验）、OAuth2、LDAP（转义、ldaps/StartTLS）；providers 列表、登录/回调路由；allowed_email_domains 自动建号规则；禁止按邮箱自动绑定已有账号。测试：配置校验与映射单测；可 mock 的 provider 单测。

## Epic E4：平台凭据、仓库绑定与 Hook（FR-4/FR-6）
- **E4-S1 平台 API 客户端**（P0，依赖 E1-S3）  
  AC：Gitea/Gogs/GitLab/GitHub 测试连接、列/建/改/删 Hook、读取文件。测试：httptest 模拟四平台校验请求路径/头/体（含 Gogs secret query、GitLab project 转义、GitHub name:"web"）。
- **E4-S2 凭据与绑定服务 + `/me` `/admin` API**（P0，依赖 E4-S1/E3-S2）  
  AC：凭据 CRUD 脱敏、加密入库、测试连接；绑定 CRUD、唯一键冲突 409、归属过滤、分支校验；Hook 幂等注册/更新/删除（一次性 secret 响应）；只读 config；审计。测试：集成（/me 与 /admin 权限与行为）。
- **E4-S3 手动部署与任务管理 API**（P0，依赖 E4-S2）  
  AC：`POST .../deploy` 创建 manual 任务；任务分页/筛选；重试失败任务；审计。测试：集成。

## Epic E5：Webhook 与部署流水线（FR-1）
- **E5-S1 Webhook 验签/事件过滤/归一化**（P0，依赖 E4-S1）  
  AC：四平台事件头、强验签、错误 401、不支持事件 200 Ignore、重复 delivery 去重、branch/tag 规则、GitLab/GitHub 归一化为 Gitea 兼容载荷、忽略 `clone_url`。测试：单测表驱动 + 集成 webhook 路由。
- **E5-S2 部署 worker 与原子发布**（P0，依赖 E5-S1/E2-S2）  
  AC：持久化队列、同仓串行跨仓并发、重启恢复、git CLI 参数数组与 askpass 环境、staging 复制 ignore、per-fullName 锁原子发布、失败保留旧版、启动恢复 `.old`/清理 staging、脱敏错误。测试：单测（ignore/发布/命名）+ 集成（本地 file:// git 仓库部署成功/失败/重启恢复/并发）。
- **E5-S3 元信息索引与 lazy 计算**（P0，依赖 E5-S2）  
  AC：off/lazy/indexed 三模式；部署后增量索引（单 git 进程）；首次后台限量 backfill；未覆盖回退 lazy；缓存 key/fullName+HEAD；解析失败降级。测试：单测（真实临时 git 仓库）+ 集成 file-meta。
- **E5-S4 迁移工具 `gitage migrate`**（P0，依赖 E1-S2/E4-S1）  
  AC：旧 config 映射/丢弃警告；tokens.json 加密导入不打印明文；幂等；projects 校验报告；忽略 `.cache`；`--dry-run`。测试：单测/集成（临时 legacy 目录）。

## Epic E6：前端公开入口（FR-2/FR-3/FR-6）
- **E6-S1 前端工程与两入口构建**（P0，依赖 无）  
  AC：Vite MPA（index.html + admin.html）构建至 `web/dist`，独立入口；axios 客户端（CSRF 头/错误处理）；基础样式 token 与布局（AppHeader/Footer/PageContainer）；路由与 404。测试：`yarn type-check` + `yarn build`。
- **E6-S2 首页/项目列表/用户页/关于**（P0，依赖 E6-S1/E2-S3）  
  AC：首页 Top16 + 最近更新聚合（限流 4 并发 2s 超时降级）；项目列表搜索/排序/分页；用户页；关于页；管理入口链接。测试：E2E。
- **E6-S3 文档阅读页与目录树**（P0，依赖 E6-S1/E2-S3）  
  AC：Markdown 渲染（html:false、highlight、mermaid strict、相对路径改写、TOC）；CatalogTree 与最近更新时间/高亮；编辑/下载链接；empty/error 状态。测试：E2E + 组件逻辑单测（可选）。
- **E6-S4 目录浏览、文件预览与元信息分批**（P0，依赖 E6-S1/E2-S3）  
  AC：Explorer 表格/网格、面包屑、排序/筛选、更新徽标、分批 file-meta（≤50）、相对/绝对时间；FilePreview 全部分流（office→kkFileView sandbox URL 编码/降级 download、pdfjs、image/svg、markdown/text/code、download、html 沙箱）；部署横幅与轮询。测试：E2E（含 kkFileView URL base64 校验、未配置降级）。

## Epic E7：前端管理入口（FR-4/FR-6）
- **E7-S1 登录与路由守卫 + 布局**（P0，依赖 E6-S1/E3-S2）  
  AC：LoginView（本地+外部 providers、无管理员提示）；auth store；`/manage/**` 守卫；AdminLayout（我的管理/系统管理）；401 跳转；退出。测试：E2E。
- **E7-S2 我的管理：个人资料/凭据/仓库与 Hook/部署**（P0，依赖 E7-S1/E4-S2/E4-S3）  
  AC：资料编辑/改密/会话/身份；凭据 CRUD+测试；仓库与 Hook 注册/删除/只读 config/手动部署；部署任务列表/重试。测试：E2E。
- **E7-S3 系统管理：用户/全部资源/配置/审计**（P0，依赖 E7-S1/E4-S2/E4-S3）  
  AC：用户管理；全部凭据/仓库/部署；系统配置只读+运行期修改+健康+缓存重建；审计日志查询/导出。测试：E2E。

## Epic E8：运维包络与文档（FR-5/FR-6）
- **E8-S1 Dockerfile/docker-compose/config.example.yaml/README**（P1，依赖 E1/E5）  
  AC：多阶段构建；可选 kkFileView sidecar；示例配置注释；README 含构建/运行/迁移/init-admin/开发说明。测试：静态检查（文件存在/语法）；如环境可运行 docker 则构建验证（离线可能跳过并记录）。
- **E8-S2 单元测试体系（阶段 5）**（P0，依赖 E1–E5）  
  AC：测试方案文档 + 用例覆盖矩阵；`go test ./...` 全绿；前端 `yarn type-check`。
- **E8-S3 集成测试体系（阶段 6）**（P0，依赖 E5–E7）  
  AC：集成测试方案与实现；覆盖 Webhook→队列→发布、迁移、API 契约、认证/CSRF、凭据/Hook、路径安全、`/raw`、编码、SPA 入口；全绿。
- **E8-S4 E2E 测试体系（阶段 7）**（P0，依赖 E6/E7/E8-S1）  
  AC：E2E 方案与用例；启动真实二进制 + 种子数据；使用 Playwright 或 chrome-devtools MCP（禁止截图）；全部场景通过并记录文字观察证据与控制台/网络检查。

## 依赖总览
E1 → E2/E3/E4 → E5 → E6 → E7 → E8（E6 可与 E2 并行；E4 与 E3 可并行）。
