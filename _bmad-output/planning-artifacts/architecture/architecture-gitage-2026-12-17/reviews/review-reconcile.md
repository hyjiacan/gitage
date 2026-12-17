# 输入对账评审 — 架构基座 vs 需求基线 / 完整设计 / 初版草稿

> 评审对象：`ARCHITECTURE-SPINE.md`（架构基座）、`DESIGN.md`（完整设计）
> 对照输入：`requirements-spec.md`（需求基线，重点 FR-1..FR-6 与 §5 决策 Q1–Q7）、`architecture-design.md`（初版草稿 Q1–Q7 落点）
> 评审方式：只读逐条对账（load-bearing 需求/约束 → spine AD / Deferred；spine ↔ DESIGN 一致性）
> 评审日期：2026-12-17
> 结论：**CONCERNS**（主链路覆盖良好，但存在若干矛盾/未决项与静默遗漏，需在实现前收敛）

---

## 1. 结论摘要

- **覆盖良好的核心项**：kkFileView 预览含 ppt/pptx（AD-8 + DESIGN §8.4/§9）、废弃 WET（AD-1/一致性约定/Design §10）、缓存启动重建（AD-4 + AD-5）、`projects/` 产物格式与 `gitage.push.json`/`gitage.config.json` 兼容（AD-4/AD-10）、全新 YAML 配置 + SQLite + `gitage migrate`（AD-9/AD-4）、本地账密 + OIDC/OAuth2/LDAP 认证（AD-7）、平台凭据加密与幂等写 Hook（AD-6）、每仓库 secret 强校验四平台（AD-6）。这些均能在 spine 找到明确 AD 或 Deferred，且 DESIGN 大体一致。
- **主要问题**：不是大面积静默丢弃，而是 **spine 不变量与 DESIGN 具体实现之间存在直接矛盾**（多级分支、部署串行粒度、原子发布步骤、token 语义、/raw 目录与部署中状态），以及 **若干 load-bearing 行为只存在于 DESIGN 甚至完全缺失**（webhook 事件头/事件过滤/删除 Hook、文件元数据与 repoUrl/editUrl、目录树纳入规则、旧路径/旧 API 的显式弃用清单、初始管理员引导）。
- 建议：保留现有 AD 编号与骨架，按 §4 逐项修订 spine（必要时补 AD-6/AD-8/AD-9/AD-11 条目、补 Deferred 的显式弃用清单），同步修正 DESIGN 中自相矛盾与错误细节。

---

## 2. Load-bearing 需求/约束覆盖矩阵

| # | 需求/约束（来源） | Spine 落点 | DESIGN 落点 | 判定 | 备注 |
|---|---|---|---|---|---|
| 1 | 旧 URL 兼容：`/projects/...` 页面、`/raw/...`（含 `?download`）、`/hook/`（Q1、FR-1.1、FR-2、FR-4.1、FR-5.5） | AD-1 | §5.1/§5.3/§10.1 | **部分** | 核心三类路径覆盖；但 `/raw` 目录无 `index.html` 未定、301 规则仅在 DESIGN、`/misc/about/` `/static/*` `/manage/` `/api/tokens/*` 等旧路径弃用未明示（见 F5/F10） |
| 2 | `/raw` 行为：匿名、`?download`、目录 index.html/explorer、文本编码、越权 404（FR-2.5、Q1、AD-11） | AD-1、AD-11 | §5.3 | **部分** | 目录回退、部署中 503、旧 http-handlers 转换改为原样字节均需明确（见 F5） |
| 3 | kkFileView 预览含 ppt/pptx/vsdx/xmind，未配置降级下载（Q2、FR-3.7、FR-6.6） | AD-8 | §8.4/§9/§11/§16 | **通过** | 与需求一致；编码细节与绝对 URL 需按部署实测 |
| 4 | 全新配置 + SQLite + 迁移工具（Q3、FR-6.4、FR-6.1、FR-6.2） | AD-9、AD-4、AD-5、AD-6 | §4/§11/§12 | **通过（有细节缺口）** | `webhook verification mode` 措辞与强校验冲突；迁移交互方式、旧键丢弃清单、`storage/tokens.json` 语义见 F3/F4/F9 |
| 5 | 本地账密 + OIDC/OAuth2/LDAP + 管理鉴权 401（Q4、FR-6.3） | AD-7、AD-2 | §6 | **部分** | Provider 抽象与鉴权边界覆盖；**“初始化管理员”引导**在 spine 无落点；管理页壳匿名 vs FR-6.3 表述需澄清（见 F9 附注） |
| 6 | 每仓库自动 secret + 四平台强校验（Q5、FR-6.2、FR-1.2/1.3/1.5） | AD-6 | §7.2/§7.3 | **部分** | secret 生成/加密/校验覆盖；但事件头识别、push/create 过滤、branch/tag 规则、/hook 非 POST 405 与响应契约未入 spine；DESIGN Gitea 签名格式错误（见 F3） |
| 7 | 平台凭据多平台/多实例 + 自动创建/更新/**删除** Hook + 手动触发 + 配置读取 + 克隆认证（FR-6.1、Q5） | AD-6 | §7.1/§7.2/§5.2 | **部分** | 创建/更新/配置读取/克隆认证覆盖；**删除 Hook** 在 spine 缺失；`repository_binding` 唯一键与多平台冲突、webhook 平台匹配歧义（见 F8） |
| 8 | 废弃 WET 与服务端模板（Q6、FR-5.6） | AD-1、一致性约定 | §1/§2.2/§10 | **通过** | 无 WET 残留；结构种子无模板目录 |
| 9 | 缓存不兼容 `.cache/`，内存缓存 + 启动从 `projects/` 重建（Q7、FR-6.5） | AD-4、AD-5 | §8.1/§8.5 | **通过（低风险）** | “按仓库/分支版本号失效”等价为 fullName 失效；可选磁盘持久化 spine 未承诺（可选，可接受）；Deferred 未说明 |
| 10 | `projects/` 产物格式与 `gitage.push.json`/`gitage.config.json` 兼容（Q7、FR-1.8、FR-3、FR-5.3） | AD-4、AD-5、AD-10 | §7.4/§8.2/§12 | **部分** | 布局与字段名兼容覆盖；`gitage.push.json` 写入内容（原始载荷 vs 规范化 JSON）未钉死；旧样本中残留 `.git`/`#pending#` 的扫描过滤见 F13 |
| 11 | 文件元数据 `ENABLE_FILE_INFO`（FR-1.12、FR-1.13、FR-2.8） | 仅 AD-4 笼统一词 “file metadata” | §7.5 有完整定义 | **缺失（spine 层）** | 数据来源（`repos/` + `git log -1`）、开关配置项、`repoUrl`/`editUrl` 派生在 spine 无 AD 归属（见 F6） |
| 12 | 目录树（catalog）/文件树（explorer）结构与过滤规则（FR-2.6、FR-2.7、FR-2.8、FR-3.8） | AD-4 仅提及 catalog；AD-10 通用约定 | §8.3/§8.4 | **部分** | 过滤/排序/字段规则只在 DESIGN；`.txt` 分类冲突、catalog 对代码文件纳入范围与旧版不一致、`previewable` 等字段替换（见 F7） |

---

## 3. 详细发现（按严重度）

### F1【高】多级分支支持与 URL/路径模型直接冲突（矛盾）

- **证据**：`DESIGN.md` §7.3 第 4 条：“解析 `ref`：兼容 `refs/heads/<branch>` 与多级分支（修复旧版 `split('/')[2]` 截断）”。
- **冲突**：
  - `AD-1` 路由语义固定为 `/raw/:user/:project/:branch/**`、`/projects/:user/:project/:branch/*`（3 段路径）；`AD-4` 分支身份为 `owner/repo/branch`，磁盘布局 `projects/<owner>/<repo>/<branch>/`。
  - 若 branch 含 `/`（如 `feature/x`），则目录变为 `projects/<owner>/<repo>/feature/x/`，URL 中 `:branch` 无法与后续文件路径消歧，`fullName` 三元组也无法从路径唯一解析。
  - 需求基线 FR-1.4 记录旧实现会截断嵌套分支，Q1–Q7 并未要求新增“多级分支端到端支持”。
- **建议**：二选一并写入 AD-1/AD-4：
  1. **明确不支持多级分支**（作为已知限制，webhook 对 `refs/heads/a/b` 返回忽略消息或显式拒绝），保持 `:branch` 单段模型；
  2. 若确需支持，定义分支名编码/转义或解析顺序（owner/repo 为前两段，branch 为剩余前缀匹配），并同步 `/raw`、SPA 路由、目录布局与 `fullName` 规则。不要只在 DESIGN 里“修复截断”而不改路由模型。

### F2【高】部署原子发布与串行粒度：AD-5 与 DESIGN §7.4 不一致

- **证据**：
  - `AD-5`：“at most one running task per `fullName`”；“atomically swaps it into `projects/<owner>/<repo>/<branch>`; on failure the previous directory remains intact”。
  - `DESIGN.md` §7.4：“同一 `owner/repo` 通过 in-process keyed mutex 串行（不同分支也串行）”；步骤 7：“目标存在则 rename 为 `projects/.staging/<task-id>.old` 再 rename staging → target；成功后删除 old；失败则恢复 old”。
- **问题**：
  1. **串行粒度矛盾**：AD-5 是 per `fullName`（包含分支），DESIGN 是 per `owner/repo`（跨分支串行）。二者对并发与吞吐的承诺不同，需统一（考虑到 `repos/<owner>/<repo>/<branch>` 每分支独立，per-fullName 更自然；若担心平台/配置共享再说明理由）。
  2. **非原子替换**：两次 rename 之间存在 target 不存在的窗口；若进程在该窗口崩溃，下一次启动时 target 缺失且 `.old` 滞留，违反 AD-5“原子替换、旧版保持在线”。此外并发读 `/raw` 可能 404。
  3. 跨平台 rename 语义（Windows 下 Go `os.Rename` 不能覆盖非空目录，且被打开文件/杀软占用会失败）与失败恢复路径需明确；DESIGN 未说明 `.old` 清理与同名冲突处理。
- **建议**：在 AD-5/ DESIGN §7.4 钉死一种实现：例如 staging 按版本目录构建 + 指针/软链切换，或保留“先构建到 `.staging`，再以目录重命名协议（含 `.old` 的崩溃恢复扫描与启动清理）+ 锁”并明确启动恢复规则；同时统一串行粒度描述。补充测试要求（崩溃点注入、并发读）。

### F3【高】Webhook 强校验与事件契约：spine 缺口 + DESIGN 细节错误

- **证据与缺口**：
  1. `AD-9` 要求配置包含 “**webhook verification mode**”；`DESIGN.md` §11 示例配置 `webhook.require_secret: true`。但 Q5 / FR-6.2 明确“**强校验、校验失败拒绝部署、无需兼容无签名旧 Hook**”。存在被理解为“可关闭验签”的配置口子，与已确认决策冲突。
  2. `AD-6` 仅说“按平台验签”，未写：四平台事件头识别（`x-gitea-event` / `x-gogs-event` / `x-gitlab-event` / `x-github-event`，FR-1.2）、仅处理 `push`/`create` 且其他事件 200 文本忽略（FR-1.3）、`ref` 解析与 `branch`/`tag` 配置过滤（FR-1.4/FR-1.5）、非 POST 返回 405、`/hook/` 响应体契约（FR-1.1/FR-1.6）。这些目前只散落在 DESIGN §7.3 或不完整。
  3. `DESIGN.md` §7.3 第 2 条写 “Gitea/GitHub：`X-Gitea-Signature` / `X-Hub-Signature-256` = `sha256=<hex>`” —— **Gitea 的 `X-Gitea-Signature` 是裸十六进制 HMAC-SHA256（无 `sha256=` 前缀）**，GitHub 才带 `sha256=` 前缀；按此实现会导致 Gitea 验签全失败。需求 Q5 只给出“Gitea/GitHub HMAC”，未规定前缀细节，属实现层需按平台实测修正。
  4. `AD-6` 的 Hook 注册只写“creates or updates”，**未覆盖 FR-6.1 的“删除 Webhook”**；`DESIGN.md` §5.2/§7.2 有删除接口但无设计约束（例如删除绑定 vs 删除平台 hook、失败时是否降级本地失效）。
  5. `DESIGN.md` §7.3 第 3 条要求按 `gitage.config.json` 的 `branch`/`tag` 过滤，但配置来源未定：§7.1 说“webhook 校验阶段可依赖载荷中的配置或 API 获取”，与 FR-1.5（部署前经平台 API 读取远端 config）及 FR-6.1（凭据用于拉取 config）不够一致。
- **建议**：AD-6 增补：强制验签不可关闭（如保留 mode 仅用于测试/开发须明文警示并默认强制）；事件头/事件过滤/响应语义与 405；Hook 删除语义；配置拉取时机与来源（优先平台 API，失败时的策略）。修正 DESIGN Gitea 签名格式并注明需对四平台真实请求做契约测试。

### F4【高】“token” 语义混淆：旧 tokens.json 是平台凭据，新 `admin/tokens` 是管理员 API Token

- **证据**：
  - 需求 FR-4.2/4.3：旧 `storage/tokens.json` 字段为 `{id, url, username, token, enabled}`，是**平台/Git 凭据**；FR-6.4、`AD-9`、`DESIGN.md` §12 均要求迁移为 `platform_credential`。
  - `AD-2`/`AD-7` 新增“Machine/API clients may use `Authorization: Bearer <admin-token>`”，`DESIGN.md` §4 建 `api_token` 表，§5.2 却写 “`GET/POST/PUT/DELETE /api/v1/admin/tokens` 管理员 API Token 管理（**替代旧 `/api/tokens/*`**）”。
- **问题**：
  1. 旧 `/api/tokens/*` 管理的是平台凭据，新 `/api/v1/admin/credentials` 才是其对应物；把 `admin/tokens` 说成“替代旧 `/api/tokens/*`”会误导迁移与用户预期，也与 §12 迁移映射矛盾。
  2. “管理员 Bearer Token”在 FR-1..FR-6 与 Q1–Q7 中**没有提出**，属于设计新增能力（AI 附加范围）。需在 spine 显式记录为新增决策，或从 AD-2/AD-7 移除并仅保留会话 Cookie。
  3. 旧 `/api/tokens/*` 的弃用在 Q1–Q7 中无明文；`AD-1` 只规定未匹配 `/api/v1/**` 返回 JSON 404，**旧 `/api/tokens/*` 会掉入 SPA fallback 返回 `index.html`（200 HTML）**，语义错误。
- **建议**：重命名或说明为两套概念（`platform_credential` vs `admin_api_token`）；在 AD-1 将 `/api/**` 未匹配统一返回 JSON 404（可选对已废弃旧端点返回 410 Gone）；在需求/架构层明确旧 `/api/tokens/*`、`/proxy` 等弃用清单；确认管理员 Bearer Token 是否保留为正式范围（若保留，AD-7 写明哈希存储、作用域与撤销）。

### F5【中高】`/raw` 行为未决项与旧行为偏差未声明

- **证据**：
  1. `AD-1`：“directory request serves `index.html` if present, raw bytes for kkFileView”。**未定义目录存在但无 `index.html` 的行为**。旧行为 FR-2.5 是返回 explorer 页面。
  2. `DESIGN.md` §5.3 留有明显的未决自问自答：“`path` 为空或目录时：存在 `index.html` 返回该文件，否则返回 JSON? **不可**——前端文件浏览页改用 API；但旧 `/raw/.../dir` 访问应返回 SPA 页面或 404？决策：`/raw/` 目录请求返回 302 到对应 SPA 浏览页…”。（另：302 与旧 explorer HTML 不同，且带 `?download` 的目录请求行为未定义。）
  3. 部署中 `/raw` 行为：`DESIGN.md` §7.4 末句“`/raw` 视情况返回 503 文本/JSON”，未决；旧行为 FR-1.10/FR-2.4 为 503。新设计原子发布期间旧产物仍在线，应明确是“持续服务旧版、不返回 503”还是保留 503（若保留需明确部署锁语义）。
  4. 旧 `/raw` 对部分文件会经 http-handlers 转换（FR-2.5/FR-3.5，如文本包代码围栏、Office MIME 占位）；新 AD-1 说 “keeps its legacy semantics … raw bytes”，实际是**行为变更**（Q2 让前端原生渲染，可接受），但未标注“有意变更”。
- **建议**：在 AD-1 补充目录回退规则（推荐：存在 `index.html` 返回、否则 404 JSON/或保留 302 到 SPA 页，二选一并写死）；删除 DESIGN 中的自问句；明确部署中 `/raw` 与 SPA 页面统一读旧版（利用原子发布）且不再返回 503，或明确保留 503；在 AD-1/Deferred 记录 `/raw` 不再做 handler 内容转换的有意变更。

### F6【中】文件元数据（ENABLE_FILE_INFO）与 repoUrl/editUrl 在 spine 缺失

- **证据**：需求 FR-1.12（`git log -1 --format=fuller -- <file>` 生成 `{user, date, message}`，默认关闭返回 `{}`）、FR-1.13（`getRepoUrl` 通过 `git remote get-url origin` 供源码/编辑链接）、FR-2.8（`editUrl`、`repoUrl`）。`DESIGN.md` §7.5 有完整方案（`git -C repos/... log -1`、内存缓存 key = fullName+relpath+HEAD、部署失效），但：
  - `AD-4` 仅将“file metadata”列为运行时派生数据，未规定来源是 `repos/` 工作区 + `git log`（跨 `service/content → platform/git` 依赖），也未说 `ENABLE_FILE_INFO` 开关；
  - `AD-9` 的“Required settings”清单未包含 `enable_file_info`；
  - `repoUrl`/`editUrl` 派生（依赖 push 载荷或 git remote）在 spine 无落点，DESIGN §5.2 的 API 字段也未显式给出（只在 §10.2 提“编辑链接”）。
- **建议**：在 AD-4 或新增条目中写明：文件元数据为可选派生能力，源为保留的 `repos/<owner>/<repo>/<branch>` 工作区 `git log -1`（或从 push 载荷 `commits` 中取，需明确取哪条路径），默认关闭并随配置项控制；缓存随 fullName/HEAD 失效；`repoUrl`/`editUrl` 的派生规则与 API 字段归属。把 `enable_file_info` 加入 AD-9 必需配置项列表。

### F7【中】目录树（catalog）/文件树（explorer）规则未入 spine，且 DESIGN 内部不一致

- **证据**：
  - FR-2.6：catalog 过滤 `.` 开头、`.assets` 结尾、跳过两个 gitage 文件，**仅保留 md/txt 或 handler 可匹配文件**；旧 handler 列表（FR-3.5）包含 `.sql/.java/.cs/.cpp/.mm/.h/.c/.js/.css/.log/.json`（作为代码/文本），因此旧 catalog 实际会纳入代码文件。
  - `DESIGN.md` §8.3 写 “仅纳入 md/markdown/txt/text 与可预览类型（Office/PDF/图片等）”，**未列代码文件**，与旧行为及 §8.4 的 `code` previewType 不自洽。
  - `DESIGN.md` §8.3 explorer 节点 `{name,type,path,ext,size,isImage,isSvg,previewType,meta}` 未保留 FR-2.7 的 `previewable`，并新增“过滤隐藏项”（旧 FR-2.7 只要求隐藏 config/push）；因前端重写可接受，但需声明为有意变更。
  - FR-2.7 排序规则（目录在前、文件按名称小写升序）、FR-2.6 节点结构（目录 `{type:'dir',name,children,meta}`、文件 `{name,ext,file,meta}`）只在 DESIGN 出现，`AD-4` 仅一词带过。
- **建议**：AD-4 或 AD-10 增加一条内容派生规则：catalog 纳入集合 = `previewType ∈ {markdown, code, office, pdf, image, svg}`（不含 `download`），排除规则与排序规则对齐 FR-2.6/2.7；明确 `previewable`→`previewType` 是 API 变更（前端已重写）并同步 DESIGN §8.3 纳入代码文件；DOX 中对“隐藏文件直读/展示”策略（DESIGN §5.3 的“需按安全规则允许/拒绝”）给出明确规则。

### F8【中】`repository_binding` 唯一性与多平台/多实例、webhook 匹配歧义

- **证据**：FR-6.1 要求“支持多平台/多实例”；`DESIGN.md` §4 表备注：“唯一 `(owner, repo)`（单平台内；若多平台同仓库可带 platform）”——**未决**。`AD-6` 要求 webhook 入站“matched to a repository binding”，但不同平台可能同 `owner/repo`（如 GitHub 与 Gitea 同名仓库），仅按 `owner/repo` 匹配会命中错误绑定的 secret/凭据。
- **建议**：`repository_binding` 唯一键定为 `(platform, base_url/credential 实例, owner, repo)`（或 `(credential_id, owner, repo)`），入站匹配必须同时使用事件头平台 + 载荷中的 host/url 字段；在 AD-6 明确“平台+实例+owner/repo”四要素匹配，以及与 `platform_credential` 的关联约束。

### F9【中】迁移工具、初始管理员与旧配置键的细节缺口

- **证据/缺口**：
  1. FR-6.3 要求“**初始化管理员** + 密码哈希”；`AD-7` 未提初始管理员引导方式。`DESIGN.md` §6.1 提供三种方式（环境变量/CLI/随机密码打印一次），§11 配置仅有 `initial_admin: admin`；需在 spine 固定一种安全默认（建议：无管理员时由 `gitage init-admin` 或一次性引导环境变量创建，禁止默认弱密码；首次登录强制改密可选）。
  2. `DESIGN.md` §12 迁移第 2 步“用户确认后加密写入 SQLite（或输出到临时导入文件由管理页确认）”，与 CLI 非交互/可脚本化（`--dry-run`、幂等、汇总报告；`AD-9` 要求幂等与 summary）之间存在交互模式歧义；需要明确默认非交互 + `--yes`/`--dry-run` 行为。
  3. 旧配置键映射未覆盖 `DEBUG`（FR-5.1）的处理；`PROJECT_ROOT_URL` 在 §12 明确丢弃，但 `AD-9` 未列丢弃项；`ENABLE_FILE_INFO`、`KK_FILE_VIEW` 在 DESIGN 有映射但 spine AD-9 的 required settings 未列 `enable_file_info`。
  4. **管理页壳匿名 vs 鉴权表述**：FR-6.3 写“管理后台页面与 `/api/v1` 写接口统一鉴权，未登录 401”；`AD-7` 写“Read access to SPA pages ... is anonymous”。实际应为“SPA 壳匿名加载、管理数据 API 401、前端跳登录”。建议 AD-7 显式澄清，避免实现者误以为可泄露管理页面数据或把壳页 401（破坏 SPA 路由刷新）。
  5. `AD-9` 迁移 `projects/` 仅“validate”，`AD-5` 说“`gitage migrate` or first-run scan builds the listing index”；需统一：迁移是否需要写索引（既然索引纯内存且启动重建，迁移只需校验并报告即可，建议明确）。
- **建议**：在 AD-7/AD-9 补齐上述固定语义。

### F10【中】旧路径/旧 API 的弃用与替换未显式记录

- **证据**：
  - `AD-1` 只约定 `/api/v1/**`、`/raw/**`、`/projects/**`、`/hook/`、`/assets/**` 与 SPA fallback。
  - 需求中存在但新设计未保留或改名的旧入口：`/static/*`（FR-5.4，新版 `/assets/**`）、`/misc/about/`（FR-5.5，DESIGN 用 `/about`）、`/proxy`（FR-4.8，移除）、`/api/tokens/*`（FR-4.2–4.6，移到 `/api/v1/admin/...`）、`/manage/`（DESIGN 路由用 `/manage`，无尾斜杠）。Q1 仅承诺 `/projects/...` 与 `/raw/...` 兼容，因此这些属于**可接受的有意弃用**，但 must be recorded in Deferred/AD 而非静默消失。
  - FR-3.8 依赖 `/proxy` 获取“用户头像/全名（OpenProject 风格 JSON）”；`DESIGN.md` §14 只说“用户信息由后端平台 API 获取”，但 §5.2 API 草案无对应端点，也未说明用哪份平台凭据、OpenProject 风格 JSON 从哪里来（旧 `/proxy` 目标）。
  - FR-3.1/3.2/3.3/3.8 的前端交互细节（markdown 相对图片 `/projects`→`/raw` 重写、TOC h1..h7 锚点 `encodeURI(text)`、12 小时更新标红、当前文件定位、图片缩略图栏/SVG 加载缓存、文件弹窗预览）多数只在 DESIGN §10 部分提及，未完全落到验收细节（可作为 Deferred 给前端实现，但需列出以免丢项）。
  - 旧 301 规则（无尾斜杠末段无扩展名补 `/`，旧实现丢查询串）：仅 `DESIGN.md` §5.1 写了“保留查询串”，`AD-1` 未提；`/hook` 无尾斜杠 301→`/hook/`、非 POST 405（FR-1.1）两处均未写。
  - `AD-11` 未明确拒绝 `.git` 访问；旧 `projects.tar` 样本中确有残留 `.git`（FR-4.3/§4.3），若 `projects/` 下存在 `.git` 目录，AD-11“only projects artifacts are served”仍可能将其暴露。`DESIGN.md` §5.3/§14 有禁止访问 `.git`，但应提升到 AD-11 不变量；同时 `AD-4` 应说明列表扫描跳过 `.staging`、`#pending#`、隐藏内部目录（DESIGN §8.1 有，spine 无）。
- **建议**：新增 Deferred 条目「旧路径/旧 API 弃用清单」：`/static/*`→`/assets/**`、`/misc/about/`→`/about`、`/proxy` 移除及用户头像/全名替代端点（或明确不实现）、`/api/tokens/*` 移除、`/manage/` 路由尾斜杠策略；AD-1 增补 301 与 `/hook` 405 规则；AD-11 增补 `.git`/隐藏文件/内部目录拒绝。

### F11【低】spine 与 DESIGN 数据模型漂移

- **证据**：
  - Spine ER（`Core entities`）：`ADMIN_USER` 带 `auth_provider`，只有 `SESSION`；**缺 `AUTH_IDENTITY`、`API_TOKEN`**（DESIGN §4 有，且 AD-4/AD-7 文字也提到 auth identities、admin tokens）。
  - Spine `DEPLOY_TASK` 字段 `repository_id, ref, commit_after, status, error, created_at, finished_at`；DESIGN 为 `repository_binding_id, ref, event, branch, commit_before, commit_after, status, error, attempt, payload_json, created_at, started_at, finished_at`。其中 `attempt`（`AD-5` 提到重试）与 `payload_json`（写 `gitage.push.json` 必需）在 spine ER 缺失。
  - Spine `REPOSITORY` 实体含 `platform` 字段；DESIGN `repository_binding` 表无 `platform`（依赖凭据），且表名不同（REPOSITORY vs repository_binding / `repository` in architecture-design）。概念一致但命名需统一。
  - `ADMIN_USER`：spine 有 `auth_provider`（暗示单身份），DESIGN 无此列、改用 `auth_identity` 多身份映射 + `role`/`enabled`；本地+外部同账号合并策略只在 DESIGN，建议在 AD-7 说明由 `auth_identity` 绑定到 `admin_user`、允许/拒绝自动建号的配置项。
- **建议**：同步 spine ER 与 DESIGN 表结构（至少补 AUTH_IDENTITY、API_TOKEN、DEPLOY_TASK 必需字段），并在 AD-7 写明多 Provider 身份映射规则。

### F12【低】追溯性（binds / Capability Map / Deferred）

- **证据**：
  - 多个 AD 的 Binds 粗粒度写 `FR-6`（如 AD-4、AD-10），未细分到 FR-6.5；`Capability → Architecture Map` 的 FR-6 行只列 AD-5/6/7/9，**漏了 AD-4**（缓存重建 FR-6.5 出处）与 AD-8（预览 FR-6.6 在 FR-3 行有，但 FR-6 行无）。
  - Deferred 中 “Whether `/api/v1` exposes read endpoints for admin listings vs future public API (interface can be added without changing invariants)” 与 `DESIGN.md` §5.2 已经定义公开读接口（`/api/v1/projects`、tree、catalog、file）和需鉴权的管理列表接口（`/api/v1/admin/...`）**直接矛盾/过时**；应改为确认项（公开读匿名、管理读需 admin）或删除。
  - `AD-9` 提到 standalone “webhook verification mode” 与 Q5 的冲突（见 F3）。
- **建议**：修正 Capability Map 与 Deferred 过时条目；Binds 精确到子编号便于 CI/流程校验。

### F13【低】DESIGN 其他细节问题（不影响 spine，但需修正）

- `DESIGN.md` §8.4：`.txt` 同时出现在 `markdown`（`md, markdown, txt, text`）和 `code`（`txt, sql, ...`）两行 → 分类不确定；建议固定规则（例如 `md/markdown` → markdown；`txt/text` → markdown 或 code 二选一，代码扩展名 → code），并用内容启发式仅作为可选增强而非歧义来源。
- `DESIGN.md` §5.2 把 `POST /api/v1/auth/login`、`/logout`、`/me`、`/providers` 列在“管理（需登录或 Bearer）”表中，实际 login/providers 必须匿名可访问，应单独分组避免中间件实现误拦。
- `DESIGN.md` §5.2 注“旧 `/api/tokens/*` 不再保留（Q3 决定…）” —— Q3 只决定配置/存储格式，不涉及旧 HTTP API 是否保留；此为 DESIGN 自行推论，需在决策层确认（同 F4）。
- `DESIGN.md` §4 `repository_binding` 唯一 `(owner, repo)` 备注含“若多平台同仓库可带 platform” 未决（同 F8）。
- `DESIGN.md` §7.1 “读取仓库 `gitage.config.json` 内容（webhook 校验阶段可依赖载荷中的配置或 API 获取）” 表述含糊（同 F3）。
- `DESIGN.md` §11 示例 `initial_admin: admin` 非密码，尚可；`preview.kkfileview_url` 沿用内网示例地址不是凭据，但应注明仅为示例；`auth.oidc.client_secret`、`ldap.bind_password` 写在 YAML，需说明文件权限与日志脱敏（AD-12 已覆盖日志，配置静态保护可提）。
- `DESIGN.md` §13 日志文件名/格式与旧 `logs/YYYY-MM/YYYY-MM-DD.log` 不同，属有意变更（FR-5.2 不在 §5.2 改进清单但 §4.2 性能问题相关），可在 Deferred 或 AD-12 注明。
- `DESIGN.md` §7.4 步骤 4 “payload 格式化 JSON，与旧格式一致” 与需求 FR-1.8 “写入 Webhook 原始载荷”：需明确是原始请求体字节还是解析后重新序列化（字段名/顺序/数字精度），以及是否保留 `x-*` 之外的字段；`AD-10` 说“Stored `gitage.push.json` payloads are returned verbatim without renaming fields”可补一句写入侧同样保持旧字段。
- `AD-10` 说“unknown fields are rejected for write endpoints”，DESIGN 未提；实现时对齐即可（低风险）。

---

## 4. 建议的最小修订清单（按优先级）

1. **AD-1 / AD-4**：钉死分支名模型（单段限制或转义方案），同步 `/raw`、SPA 路由与目录布局（F1）。
2. **AD-5 / DESIGN §7.4**：统一串行粒度（fullName vs owner/repo），将“两次 rename”改为具备崩溃恢复的原子发布协议，并说明 Windows 行为与启动清理（F2）。
3. **AD-6 / DESIGN §7.3**：强制验签不可关闭（修正 `webhook verification mode` 措辞）；补事件头识别、事件过滤、branch/tag 规则、`/hook` 405/响应契约、Hook 删除；修正 Gitea 签名格式；明确平台+实例+owner/repo 匹配（F3、F8）。
4. **AD-2/AD-7/AD-9 + DESIGN §5.2/§12**：拆清 `platform_credential` 与 `admin_api_token` 语义，记录管理员 Bearer Token 为新增范围（或移除）；明确旧 `/api/tokens/*`、`/proxy`、`/static/*`、`/misc/about/` 弃用清单与替代（F4、F10）。
5. **AD-1 / AD-11**：补 `/raw` 目录无 index.html 回退、部署中 `/raw` 行为、`.git`/隐藏/内部目录拒绝、旧 `/raw` handler 转换移除的有意变更声明；删除 DESIGN §5.3 未决自问（F5、F10）。
6. **AD-4 / AD-9**：补文件元数据来源与 `enable_file_info` 配置项、`repoUrl`/`editUrl` 派生、catalog/explorer 纳入与排序规则（F6、F7）。
7. **AD-7 / AD-9**：补初始管理员引导；明确迁移非交互/dry-run/幂等；统一 auth_identity 多身份映射与列表扫描过滤 `.staging`/`#pending#`（F9、F11、F13）。
8. **清理文档漂移**：spine ER 补 AUTH_IDENTITY/API_TOKEN/DEPLOY_TASK 字段；修正 Capability Map Binds；删除/改写 Deferred 过时条目；修正 DESIGN `.txt` 双重分类与 auth 公共端点分组（F11、F12、F13）。

---

## 5. 已核对无矛盾/无需动作的点（补充确认）

- Q2 / FR-6.6 / FR-3.7：kkFileView 明确覆盖 `doc/docx/xls/xlsx/ppt/pptx/vsdx/xmind`，PDF/图片/SVG/Markdown/代码原生渲染，未配置降级下载；AD-8 与 DESIGN §8.4/§9 一致。
- Q6 / FR-5.6：WET 与 `web/templates` 完全废弃，spine 一致性约定与 Stack/结构种子无 WET 依赖；不再存在服务端渲染页面。
- Q7 / FR-6.5：`.cache/` 不读写、启动从 `projects/` 重建索引、部署后按 fullName 失效，AD-4/AD-5 与 DESIGN §8.1/§8.5 一致（可选磁盘持久化未承诺，属可接受裁剪）。
- Q3 / FR-6.4：YAML 单配置 + env 覆盖 + CLI 参数、旧 `config` 不在运行时读取、`storage/tokens.json` 迁移为平台凭据、`.cache/` 忽略、迁移幂等与汇总，AD-9/AD-4/AD-6 一致。
- Q4 / FR-6.3：本地账密哈希 + OIDC/OAuth2/LDAP 可插拔 Provider、会话 Cookie（HttpOnly/SameSite=Lax）+ CSRF 头/Bearer、写接口 401/403，AD-2/AD-7 与 DESIGN §6 一致。
- Q5 / FR-6.2：每仓库随机 secret 加密存储、自动写 Hook 幂等（先列后匹配 URL）、四平台验签规则（Gitea/GitHub HMAC、GitLab `X-Gitlab-Token`、Gogs URL secret）、失败拒绝且不入队，AD-6 主干一致（细节见 F3）。
- FR-6.1：平台凭据（多平台/多实例、base_url、加密、脱敏、不写日志）、用于 Hook 注册/配置读取/克隆认证、无硬编码 Git 默认凭据，AD-6/AD-9 一致（删除 Hook 与唯一键见 F3/F8）。
