# 架构基座评审（Good-Spine Rubric）

- 评审对象：`ARCHITECTURE-SPINE.md`（2026-12-17 draft）
- 对照材料：同目录 `DESIGN.md`、`_bmad-output/planning-artifacts/requirements-spec.md`、`.memlog.md`、现有 Node 代码（`app/routes/hook.js`、`app/routes/project.js`、`app/misc/deploy.js`）
- 评审方式：只读静态评审；**无外网 / 未做 Web 校验**，栈版本仅按文档自述与本地工具链陈述（go1.26.3）判断，不核验上游仓库最新版本。
- 结论：**需要修订后通过（Request Changes / Conditional Pass）**。骨架方向、范式、12 条 AD 的覆盖面基本正确，但存在若干会令前后端 / 运维 / 迁移三路独立构建产生实质分叉的未决边界，其中 8 条 high、1 条 critical 级问题建议在进入实现前写入 AD 或 Deferred 显式声明。

---

## 一、Good-Spine Checklist 逐项结论

| # | 检查项 | 结论 | 说明 |
| --- | --- | --- | --- |
| 1 | 是否固定了下一层独立构建会分叉的真实分歧点且无遗漏 | **部分通过（有 High 遗漏）** | 范式、包方向、URL 归属、真值边界、队列/原子发布、预览分流、鉴权、配置、API 约定整体到位；但 `ignore` 匹配语义、多级分支的路径/URL 表达、`/raw` 目录无 index 行为、首管理员引导、外部身份授权映射、kkFileView URL 编码、Webhook 事件过滤/配置 `branch/tag` 规则、`.staging`/`#pending#` 清理等仍悬空（见 F-01..F-12） |
| 2 | 每个 AD 的 Rule 是否可执行、是否真的防止其 Prevents 所述分歧 | **部分通过** | AD-3/4/5/9/10/11 存在规则与自身 DESIGN/实现边界不一致或不可判定项（如 AD-3 扁平包 vs DESIGN 子包、AD-5 "atomically swaps" 在 Windows 上不可一步完成、AD-10 引用 AD-12 编号错误、AD-9 "webhook verification mode" 与 Q5 冲突）；逐条见第三节 |
| 3 | Deferred 中是否藏着本应固定的关键分叉点 | **不通过（Medium）** | Deferred 中 "admin listings read endpoints" 与 FR-6.1 管理页必需接口矛盾；webhook 投递去重/幂等、Node→Go 切换窗口、分支含 `/` 的布局、旧数据 `#pending#`/`.git` 处置、登录限流 / 代理信任等既未在 AD 固定也未进 Deferred |
| 4 | 命名技术是否给出合理版本/栈（离线环境标注风险） | **基本通过（含 Medium 缺项）** | 栈总体合理，Go 1.26 本地已核验；但大量 "v1.x / latest at scaffold" 与 "highlight.js or shiki" 未定；缺 `golang.org/x/text`（GB18030/GBK 必需）与 `doublestar`（ignore glob 必需）等关键依赖；**离线环境下 Vite 7 / pdfjs 5 / modernc sqlite / gin 等版本未经 Web 校验，存在版本漂移与 API 变更风险** |
| 5 | 是否覆盖全部结构维度 | **基本覆盖，局部缺项** | 前后端结构（AD-1/2/3/10）、数据/真值边界（AD-4/5）、安全/认证（AD-2/6/7/11）、部署与运营包络（AD-9/12 + Deferred）、可观测性（AD-12 + Deferred 指标/tracing）、迁移（AD-9）均已覆盖。缺：构建/发布产物契约未升格为 AD（`web/dist` + `go:embed` + `/assets/**` 仅散落文档/Seed）、可观测性缺请求/部署任务关联 ID、运维缺备份/切换与发布版本信息约定、迁移缺切换窗口与回滚 |
| 6 | 是否与已确认决策（requirements-spec §5 Q1–Q7）一致、无矛盾 | **总体一致，1 处 High 矛盾** | Q1/Q2/Q3/Q4/Q6/Q7 基本一致；**Q5（强校验、无需兼容无签名旧 Hook）与 AD-9 "webhook verification mode" + DESIGN `webhook.require_secret` 开关存在潜在矛盾**（允许关闭验签即违反已确认决策），必须收敛 |

---

## 二、Findings（按严重级别）

> 严重级别：critical = 不修会破坏已确认决策或导致数据/在线版本丢失；high = 独立构建大概率分叉或产生安全/正确性缺口；medium = 需要实现者临场决策、易不一致；low = 文档一致性/可读性问题。

### Critical

#### F-01 [critical] AD-9 "webhook verification mode" 与 Q5、AD-6 冲突
- **位置**：AD-9 Rule（"Required settings include ... webhook verification mode"）；DESIGN §11 `webhook.require_secret: true`。
- **问题**：Q5 已确认"每仓库自动生成 Webhook Secret…入库按平台规则强校验…**无需兼容无签名旧 Hook**"，AD-6 也规定严格验签。AD-9 又把"webhook verification mode"列为配置项，DESIGN 给出 `require_secret` 布尔开关，等于允许运维把强制验签降级/关闭，独立构建者可能实现出可绕过验签的模式，直接违反已确认决策。
- **修法**：删除 AD-9 中的 "webhook verification mode"，改为固定要求 `PUBLIC_URL` 等配置项；如确需过渡开关，只能在 AD-6 中明确"仅允许按平台算法选择，不得关闭验签；未知/缺失 secret 一律 401/403"，并同步删除 DESIGN 的 `require_secret` 或将其标注为 deprecated/不可关。补一条 AD-6 断言：未配置 secret 的仓库绑定拒绝入队。

### High

#### F-02 [high] AD-5 原子发布在 Windows 上不可一步完成，且崩溃窗口/残留未定义
- **位置**：AD-5 Rule "atomically swaps it into `projects/<owner>/<repo>/<branch>`"；对照 DESIGN §7.4 步骤 7（target→`.old`，staging→target，删 `.old`）。
- **问题**：
  1. Windows 上 `os.Rename` 不能覆盖已存在的非空目录，"一步原子 swap"不成立；真正流程必然是两步/三步 rename，中间存在 target 缺失窗口。
  2. 进程在两次 rename 之间崩溃时，旧产物留在 `.staging/<task>.old` 而 target 缺失；AD-5 只说"启动时 running→queued 恢复"，未定义 `.staging` 的恢复/回滚与清理策略。
  3. 残留 `.staging` 目录若不清理，会占用磁盘并被 AD-4 启动扫描误当 owner 目录（与 F-07 关联）。
- **修法**：AD-5 明确写入具体 swap 协议（如 `target → .staging/<id>.old`，再 `staging → target`，成功后删 `.old`；第二步失败则 rename 回滚；每步 fsync 可选）、启动时扫描 `.staging`：存在 `.old` 且 target 缺失则恢复，其余过期 staging/tmp 清理；并声明"发布瞬间极小窗口读取返回 503/重试"或"读路径先解析到旧目录"，二选一并固定。

#### F-03 [high] 分支名含 `/` 时，`projects/<owner>/<repo>/<branch>` 布局、URL 路由与 `fullName` 无法自洽
- **位置**：AD-4（layout + "Branch identity is the triple `owner/repo/branch` (named `fullName`)"）、AD-5（worktree/staging 路径）、AD-1（`/projects/:user/:project/:branch/**`、`/raw/:user/:project/:branch/**`）；DESIGN §7.3 第 4 点明确要"兼容多级分支（修复旧版 split('/')[2] 截断）"。
- **问题**：若分支名为 `feature/foo`：
  - 文件布局 `projects/o/r/feature/foo/` 与 `projects/o/r/<branch 无斜杠>/...` 无法在扫描时区分；
  - REST 路径 `/api/v1/projects/:user/:project/:branch/...` 与 `/raw/...` 的段数不固定，`:branch` 捕获边界歧义；
  - `fullName = owner/repo/branch` 作为 cache key/唯一标识仍可字符串表达，但拼路径与 URL 必须统一编码；
  - 旧版实际截断为 `feature`，旧产物目录只有一段，迁移数据与新行为如何共存未定义。
- **修法**：AD-4 必须固定一种方案并全链一致，二选一：(a) 明确不支持含 `/` 的分支——Webhook 拒绝入队并在错误信息说明（与旧版截断保持行为兼容）；或 (b) 固定分支目录与 URL 的编码规则（如分支目录用 `url.PathEscape`/百分号编码，路由用 `:branch` 通配捕获 + 解码，禁止 `.`/`..`/控制字符），并补写"旧数据均为截断后的单段分支"的迁移兼容说明。

#### F-04 [high] AD-4 与 DESIGN 的包结构/依赖方向互相矛盾
- **位置**：AD-3 Rule（扁平包 `internal/handler|service|store|platform|model`；允许导入仅 `handler → service`、`service → store | platform | model`、`store | platform → model`）；DESIGN §3（`internal/service/auth/`、`internal/service/platform/`、`internal/platform/config/`、`internal/platform/logging/`、`internal/platform/githost/`、`internal/store/migrations/`）；Structural Seed（`service/`、`platform/` 为单层目录）。
- **问题**：
  1. "flat packages" 与 DESIGN 的子包目录树直接冲突；若按 DESIGN 分子包，AD-3 的允许导入边不覆盖子包边界（例如 `service/platform` 是否能 import `internal/platform`、`service/deploy` 能否 import `service/platform`），循环依赖风险重新出现。
  2. AD-3 未允许 `handler → model`，但 DESIGN 与 Seed 明确 `model` 承载"requests, entities, errors"且 handler 需绑定请求 DTO、映射错误码；按字面规则 handler 无法使用共享类型，实现者只能违规或重复定义 → 分歧。
  3. `model → standard library only` 与 `store | platform → model` 组合下，model 不能引用配置/日志类型，边界可行但需明确 model 不含行为。
- **修法**：二选一并落表：(a) 真扁平：所有 Go 文件直接位于五个包，DESIGN 目录树改为文件前缀组织（如 `service_auth.go`），删除子包路径；或 (b) 保留子包：AD-3 写出完整包清单与精确允许边（`handler → service/* | model`；`service/* → store | platform | platform/* | model`；`platform/config` 等叶子仅依赖 model/标准库），并禁止 `service/*` 之间的任意互引（除显式列出的边）。同时显式补 `handler → model`，明确 `main.go` 的 wiring 例外。

#### F-05 [high] AD-5 的 `ignore` 规则只有"in Go 应用"，匹配语义未固定
- **位置**：AD-5 Rule "applying `ignore` rules (plus `.git`) in Go"；AD-4 保留 `gitage.config.json` 格式；对照 requirements FR-1.8/1.9（旧版 rsync `--exclude-from` 相对路径清单 / xcopy `/EXCLUDE` 绝对路径）与 DESIGN §7.4 步骤 6（`doublestar` 风格）。
- **问题**：旧版 `ignore` 数组元素（如 `node_modules`、`.assets`、`docs/foo.md`、通配符）在 rsync 与 xcopy 下语义并不完全一致；Go 端自实现时若对"目录名/相对路径/glob/大小写/前导斜杠/目录递归排除"任一项选择不同，就会导致同一仓库在旧 Node 与 Go 部署出不同产物，破坏 AD-4 "产物格式/真值兼容"。同时未规定 `gitage.config.json`、`gitage.push.json` 是否强制保留（旧版 `ignore` 可含任意项，AD-4 又声称产物必须含这两个文件）。
- **修法**：在 AD-5 固定：ignore 条目按"相对仓库根、`/` 分隔的路径/目录前缀"解释；支持 `**`/`*`/`?` 的 glob 语义（栈表补 `github.com/bmatcuk/doublestar` 并锁定），大小写按平台小写比较或明确区分；目录命中即递归排除；`.git` 恒定排除；`gitage.config.json`、`gitage.push.json` 为保留文件，`ignore` 不得将其排除（或明确若被排除则部署报错）。把匹配规则写成可测清单。

#### F-06 [high] AD-1 `/raw` 目录行为与 AD-11 文本解码/原始字节冲突；旧路径 301/方法/SPA 路由集合未闭合
- **位置**：AD-1 Rule；AD-11 Rule；DESIGN §5.1/§5.3（含遗留自问自答 "返回 JSON? **不可**…决策：302"）；旧代码 `app/routes/project.js:486-518`（目录无 index.html 时渲染 explorer 页面，不重定向）。
- **问题**：
  1. AD-1 只说目录请求"serves `index.html` if present"，**没有定义无 `index.html` 时返回什么**；旧行为是 server-side explorer 页面（已随 Q6 废弃），DESIGN 拍脑袋写 302 到 SPA 浏览页，但未升格为 AD，且 302 目标与查询串保留与否未定。两条独立构建（后端 raw handler / 前端路由）会分叉。
  2. AD-1 说 `/raw` "raw bytes for kkFileView"，AD-11 又说文本文件必须 BOM/UTF-8/GB18030 解码后转 UTF-8 输出；"原始字节"与"解码文本"边界未定义（Office/PDF 二进制原样，文本解码后输出；`?download` 是否也解码——旧代码下载同样按 text/mime 解码）。
  3. AD-1 未写旧 301 补尾斜杠规则（DESIGN 声称保留并保留查询串；旧版清空查询串），也未定义 `/projects` 及 `/projects/:user/:project/:branch` 的尾斜杠规范化；`/hook`（无尾斜杠）与 `GET /hook/` 的状态（旧版 301/405，新规则下可能落入 SPA fallback 返回 200 HTML）未定。
  4. "`/projects/**` and `/projects/:user` are SPA entry paths" 未列出 `/manage/**`、`/about`、`NotFound` 以及旧 `/manage`/`/manage/tokens/` 尾斜杠路径；`/static/*` 旧路径处置未说明。
- **修法**：在 AD-1 增补：无 index 的目录请求 → 302 到对应 SPA `/projects/.../<dir>/`（保留查询串）或 404，选一固定；`path` 中 `index.html` 存在时仍直接返回文件；`/raw` 文本类按 AD-11 解码后输出 UTF-8（`?download` 同），二进制原样流；固定尾斜杠规范化规则（301 保留查询串，适用范围列明）；明确 `/hook` 非规范路径 301→`/hook/`、`/hook/` 非 POST 返回 405（纯文本或 JSON 二选一并写明）；枚举 SPA 入口路径（`/`、`/projects/**`、`/manage/**`、`/about`、fallback 404）；声明旧 `/static/*` 与 `/proxy` 已移除（见 F-15）。

#### F-07 [high] AD-4 真值边界遗漏 `.staging`/`#pending#`/旧 `.git` 排除与 `settings` 表归属
- **位置**：AD-4 Rule（"Content truth is the filesystem layout `projects/<owner>/<repo>/<branch>/`"；SQLite 只存枚举的运营元数据；"`projects/#pending#` is not used"）；AD-5（staging 放在 `projects/.staging/`）；DESIGN §4（多出 `settings` 可选表）、§8.1（扫描跳过 `.staging`、`#pending#`）、§16（旧数据混有 `#pending#`、旧 `.git`）。
- **问题**：
  1. `.staging` 位于 `projects/` 之下的第一层，AD-4 未声明启动扫描/列表索引必须跳过 `.staging` 与 `#pending#`、跳过非法/隐藏 owner 目录；按字面"从 `projects/` 重建"会把 `.staging` 当用户、把旧 `#pending#` 当用户（旧版正是此 bug，requirements §4.1 第 8 条）。
  2. 旧 `projects/` 产物可能含残留 `.git`（requirements §4.3）；AD-11 仅禁止直接服务 `repos/` worktree，未规定扫描/服务/迁移遇到产物内 `.git` 如何处理（应不对外可读，且不应进入 catalog/explorer）。
  3. AD-4 把 SQLite 内容限定为封闭枚举，但 DESIGN 有 `settings` 可选表，且 ER 图与文本不一致（ER 缺 `AUTH_IDENTITY`、`API_TOKEN`，文本提了 auth identities/admin tokens）——独立构建者对"能否新增表、配置运行时值放哪"会分叉。
  4. AD-4 "startup rebuilds all derived caches from projects/" 与 AD-5 "`gitage migrate` or first-run scan builds the listing index" 对"索引是否持久/是否仅内存"表述不一；且 AD-5 只说按 `fullName` 失效，未覆盖列表级/首页级索引缓存失效。
- **修法**：AD-4 写明：扫描/列表根只接受 `projects/<owner>/<repo>/<branch>` 且跳过 `.staging`、`#pending#`、以 `.` 开头的目录与缺 `gitage.push.json` 的目录；旧残留 `#pending#` 仅在迁移时报告/忽略，不服务；产物内 `.git` 永不对外可读且不出现在目录树；明确是否允许 `settings` 表（建议保留为运行时覆盖配置并列入 AD-4 的 SQLite 允许集合）；统一"索引为进程内重建、无持久索引"表述（如允许可选快照须声明其非真值）；明确发布成功后同时失效 `fullName` 级与全局列表/首页索引。

#### F-08 [high] AD-7 / AD-2 认证授权关键边界缺失：首管理员、外部身份授权映射、公开读 API 清单、CSRF 机制二义
- **位置**：AD-2 Rule（"`X-Requested-With` header (or equivalent CSRF token)"；"Both resolve to the same admin principal"）；AD-7 Rule（"All `/api/v1` endpoints that mutate state or expose admin data ... require an authenticated admin principal"；"optional external providers ... local auth is always available as fallback"）；DESIGN §5.2 有公开读 `/api/v1/*` 与 `GET /api/v1/auth/providers`、`POST /api/v1/auth/login`。
- **问题**：
  1. **首管理员引导未固定**：无初始化账号的 provisioning 契约（CLI 子命令 / 环境变量 / 首启随机密码仅打印一次？是否已有默认口令？），后端与运维/容器启动会分叉；Q4 "初始化管理员"由 DESIGN 暗示但 AD-7 完全未提。
  2. **外部身份授权映射未固定**：OIDC/OAuth2/LDAP 用户登录成功后是否自动建本地用户、默认角色是什么、邮箱域白名单、无权限时 403 如何触发（当前只有 admin 角色，"insufficient permission 403"几乎永远不会发生）。未固定则"能否被外部 IdP 的任何人拿到管理权限"是安全分叉。
  3. **公开读 API 分类不闭合**：AD-7 只正向要求"mutate state or expose admin data"需鉴权，未明确列出公开读集合（`GET /api/v1/meta`、`/projects`、`/users/:user/projects`、`/projects/:u/:p/:b` 及 `/tree`、`/catalog`、`/file`、`/deploy-status`）以及 `auth/login`/`auth/providers`/`healthz` 匿名；AD-10 把端点清单 Deferred，易导致某端读接口被误加鉴权或 admin 读接口被误公开。注意 `/api/v1/projects/.../file` 与 `/raw` 同权匿名，需明确。
  4. **CSRF 规则二义且不完整**：`X-Requested-With` "or equivalent CSRF token"让前后端可能各选一套；未说明 Bearer 认证请求是否豁免 CSRF、Cookie 写请求是否校验 Origin/Referer、登录/登出接口自身是否受 CSRF 保护（login CSRF）、Cookie 的 `Secure`/名称/有效期/续期。
- **修法**：AD-7 锁定：(a) 首管理员仅通过 `gitage init-admin` CLI 或 `GITAGE_INITIAL_ADMIN_*` 环境变量引导，禁止默认口令/自动公开口令；(b) 外部身份默认只映射到预建/白名单用户或显式配置的默认角色，未授权返回 403，自动建号开关默认关；(c) 用一张权限矩阵固定匿名/登录/管理员三类端点（可按路由组声明），列出匿名集合；(d) AD-2 删掉 "or equivalent"，固定单一 CSRF 方案（推荐 `X-Requested-With` + 同源 `Origin/Referer` 校验；Bearer 豁免；登录接口做 Origin 校验），补 Cookie 属性与生命周期。

#### F-09 [high] AD-6 Webhook 验签/注册存在可执行性缺口，且 Gogs URL secret 与 AD-12 日志冲突
- **位置**：AD-6 Rule；AD-12 Rule（"Request logs include method, path (without secrets)"）；DESIGN §7.2/§7.3（Gogs URL secret query）；requirements FR-1.2/1.3/1.5/6.2。
- **问题**：
  1. **事件过滤与配置规则缺失**：Q5/FR-6.2 只固定验签；FR-1.3（仅 `push`/`create`，其余返回 200 忽略）、FR-1.4（`ref` 解析）、FR-1.5（部署前读取 `gitage.config.json`，按 `branch` 默认 master 不匹配则忽略、`tag: true` 仅 `create`+tag 且 tag 名匹配）**没有任何 AD 承接**。若按 AD-5 "每个接受的 webhook 就入队"，则配置 branch 不匹配/非 push 事件会产生无效 deploy task，而任务状态机没有 `ignored/skipped` 状态；若放到 worker 里判定，`create` 事件载荷与 branch/tag 语义、以及读取配置用 PAT（AD-6）还是载荷，均未固定。这是 Webhook 层与 Deploy 层的真实分叉。
  2. **401/403 二义**：`invalid or unknown requests are rejected with 401/403` 未给出判定表（未知仓库绑定、缺签名头、签名错误、未知平台头、不支持的 event 应分别返回什么），平台重试策略与测试断言无法确定；也未固定常量时间比较（DESIGN 提了，AD 未写）。
  3. **Gogs URL secret 泄漏**：Gogs 通过 `?secret=` 传 secret，而 AD-12 只说日志包含 `path (without secrets)`，未明确 query 整体剔除/脱敏；反向代理访问日志也需提示。同时 Gogs hook 注册的 URL 究竟是否带 `?secret=`（`hook_url` 是 `<PUBLIC_URL>/hook/` 还是含 query）未固定，若带则 secret 入库/展示/日志风险。
  4. **写 Hook 的 secret 轮换原子性**：AD-6 说"generates a random secret and idempotently creates or updates the platform hook"；若更新已有 hook 时重生成 secret，远端更新成功而本地入库失败（或反之），会出现验签必败、所有部署静默拒绝；"match by URL" 在 `PUBLIC_URL` 变化时会重复创建 hook。未固定 secret 复用/轮换策略、先落库还是先远端、失败补偿、以及 `PUBLIC_URL` 为空的拒绝行为。
  5. **Webhook 响应契约**：AD-1 只规定路径；返回状态码/体（是否保持旧 `{"code":"OK"}`、验签失败 401/403、不支持事件 200/202）未在 AD 中固定，AD-10 又只约束 `/api/v1`。
- **修法**：AD-6 增补：(a) Webhook 入口事件管线：识别平台→匹配绑定→验签（常量时间）→解析 ref（固定分支/tag 规则）→事件与 `gitage.config.json` 的 `branch/tag` 过滤（明确在入队前完成，被忽略事件不入队、返回 200 文案，固定是否仍用 PAT 读取配置及失败策略）→入队；若需保留可观测性，deploy_task 增加 `ignored` 终态或独立记录；(b) 固定 401/403/400 映射表与不支持事件响应体；(c) Gogs：明确 hook URL 携带 secret 的方式，且 AD-12 规定请求日志剔除 query 或对 `secret` 参数脱敏；(d) Hook 注册：secret 默认持久化并复用，轮换显式动作；远端调用与 DB 更新顺序 + 失败回滚/可重试状态；`PUBLIC_URL` 未配置时拒绝注册；(e) 增加请求体大小上限入 AD-6/AD-11。

#### F-10 [high] AD-11 文件安全规则未覆盖符号链接/绝对路径/`.git` 拒绝/响应头细节
- **位置**：AD-11 Rule；DESIGN §5.3/§14；requirements §4.1 第 5 条。
- **问题**：
  1. 仅用 `filepath.Rel` 判断"无 `..`"不足以防符号链接逃逸（`projects/` 产物或恶意仓库可含指向 `/etc` 的 symlink）；也未说明是否跟随 symlink、是否用 `EvalSymlinks` 后再次校验、是否禁止复制 symlink 进产物。
  2. 未要求先拒绝绝对路径/Windows 卷名/UNC 路径（`filepath.Join(root, "/etc/passwd")` 在 Go 中依赖实现；URL 解码后的 `%2f`、`%5c`、双重解码、`\` 分隔符、NUL、Windows 保留名/大小写不敏感碰撞）。
  3. "Git worktree paths are never served directly" 不等于禁止产物中残留的 `.git` 目录被 `/raw` 读取（旧 `projects.tar` 确实有残留 `.git`）；隐藏文件策略（`.assets`、`.` 开头文件）直读允许与否未定义。
  4. `Content-Disposition` 的 filename 编码/头注入（换行、路径分隔符、RFC 5987 `filename*`）未规定；`ETag` 生成来源（mtime+size 还是内容 hash）、`Range`/`If-Range` 与"文本解码后再输出"的字节范围关系、`HEAD` 支持、304 响应头未定义；AD-11 说"stream from disk with Content-Length"同时又允许动态解码转码，两者在转码文本上不能同时满足预知长度，需固定（建议：转码文本缓冲后响应或按 UTF-8 字节流输出并省略/后置 Content-Length，或对文本仅做 charset 头声明并禁止 Range）。
- **修法**：AD-11 明确：进入根路径前拒绝绝对/卷/UNC/含 NUL/反斜杠，统一 `/` 切分并只解码一次；`filepath.Rel` 后拒绝 `..`，并解析 symlink（禁止产物含 symlink 或 `EvalSymlinks` 后二次校验根约束）；任何 `.git` 路径段一律 404，隐藏文件直读策略固定（建议：除 `.`/`..` 外允许，但 `.git` 与 `gitage.config.json`/`gitage.push.json` 是否可直读需明确——旧版可直读 raw）；`Content-Disposition` 用 RFC 5987 且过滤控制字符；固定 ETag 算法、Range 仅对未转码二进制/已转码字节生效、文本响应策略（建议文本解码后整文件返回，二进制流式支持 Range/ETag）。并修正 AD-10 中 "validated by AD-12" 的引用错误（应为 AD-11）。

### Medium

#### F-11 [medium] AD-8 预览分类规则不可判定：扩展名映射缺失、txt 歧义、"similar Office containers"、kkFileView URL 编码未固定
- **位置**：AD-8 Rule；DESIGN §8.4/§9；Q2；FR-3.5/3.7。
- **问题**：
  1. `office` 包含 "doc/docx/xls/xlsx/ppt/pptx/vsdx/xmind **and similar Office containers**" 是非封闭集合，后端 `previewType` 与前端渲染分支独立实现时必然对边界扩展名（如 `docm`、`xlsm`、`odt`、`rtf`）判断不一致。
  2. `.txt/.text` 在 AD-8 中同时可归 `markdown` 与 `code`；DESIGN §8.4 写 "markdown 按内容/Markdown 启发式"、`code` 又列 `txt`；旧版 `.txt` 走代码围栏。无单一映射表无法判定。
  3. kkFileView 只写 "built-in base64 URL encoding on the frontend"，未固定编码变换（`URL-safe base64(encodeURI(fullRawUrl))` vs 原始 base64 vs 带/不带 padding，是否对 `?download` 处理），而这是与外部 kkFileView 的协议契约；DESIGN §9 只是推测"与 kkFileView 约定编码格式对齐"。
  4. "previewType 由后端计算"但依赖 `KK_FILE_VIEW` 配置；未说明前端是否也根据 `/api/v1/meta` 二次覆盖，以及配置变更后缓存中的 previewType 是否失效。
  5. 前端 Markdown 渲染未固定安全选项（`markdown-it` 默认允许原始 HTML → 仓库内文档可注入脚本成为存储型 XSS；是否 `html:false`/sanitize、`svg` 是否内联）；前端依赖 "highlight.js **or** shiki" 未定；Stack 缺少 `pdfjs-dist` 与 `vue-pdf-embed` 二选一结论。
- **修法**：AD-8 附一张**唯一**的扩展名→`previewType` 判定表（后端为唯一真值，前端不重算）；明确 `.txt` 归类（建议按配置/内容启发式默认 `code`，md/markdown 才 `markdown`，或直接列明）；固定 kkFileView URL 变换公式与参数（并与 E2E 对真实 kkFileView 验证）；明确 `KK_FILE_VIEW` 变更后 previewType 缓存策略（如启动加载，配置热更新后清缓存或纳入缓存键）；固定 Markdown 渲染的 HTML 策略（默认关闭 raw HTML 或 sanitize）与高亮库选型（二选一写进 Stack）；注明 PDF 库选型。

#### F-12 [medium] AD-10 API 约定存在编号错误、分页一刀切与错误体适用面不清
- **位置**：AD-10 Rule；DESIGN §5.2；AD-1。
- **问题**：
  1. "All list/detail file/path APIs operate on slash-separated relative paths validated by **AD-12**" —— AD-12 是日志/生命周期，应为 **AD-11**（引用错误，独立实现者按字面找不到规则）。
  2. "List endpoints return `items,total,page,pageSize`" 一刀切：`/api/v1/projects/:.../catalog`、`/tree` 是树/目录节点列表，`/api/v1/auth/providers`、`/meta` 非分页；未定义哪些端点分页、默认/最大 `pageSize`、`sort` 白名单、越界 `page` 处理；按字面 catalog 也要包 `items/total/page/pageSize`，与 DESIGN §5.2 `catalog` 字段兼容要求（旧结构）冲突。
  3. 错误体适用范围：AD-10 开头说"Errors always return JSON with `error` object"，但 AD-1 的 `/hook/`、`/raw` 404、SPA fallback 不属 `/api/v1` 或不返回 JSON envelope；需明确 `/api/v1` 范围内生效，并固定 `/raw` 404/403 与 `/hook/` 错误格式（与 F-06/F-09 联动）。
  4. 成功响应"return resource or list object directly"与 DESIGN 的 `deploy-status` 等对象一致；但未说明 HTTP 状态码语义（创建 201、删除 204 还是 200、异步触发 202 还是 200；检索 tasks 的过滤参数）。`unknown fields rejected` 未说明是否统一借助 Gin binding 实现及错误 `code`。
- **修法**：修正 AD-12→AD-11；将分页约定限定为"分页集合端点"，明确树/目录/固定枚举端点豁免并写明其响应形态；补默认 `pageSize` 与上限、`page` 越界行为、错误码到 HTTP status 的基础映射表；显式声明错误 envelope 仅适用于 `/api/v1`，并指明 `/raw`、`/hook/`、SPA fallback 各自错误格式；补写迁移期对旧 `/api/tokens/*` 的处置（DESIGN 提到临时兼容层可选，应改为明确"不保留"或列入 Deferred）。

#### F-13 [medium] AD-9 配置/迁移规则可执行性不足：交换键名、密钥前置条件、旧凭据映射、迁移细节
- **位置**：AD-9 Rule；DESIGN §11/§12；requirements FR-5.1/§3.1/FR-6.4。
- **问题**：
  1. AD-9 只说"Required settings include ..."，未给出新 YAML 的规范键名；DESIGN §11 的 `preview.kkfileview_url`、`security.master_key`、`auth.*` 等键名未在 AD 中固定，且与旧 `KK_FILE_VIEW`、AD-8 的 `KK_FILE_VIEW` 命名混用（AD 侧写 `KK_FILE_VIEW`，配置写 `kkfileview_url`），前后端/运维读取会不一致。
  2. 环境变量覆盖范围与优先级未定：AD-9 说"environment-variable overrides and CLI flags for host/port"，DESIGN §11 说全部字段 `GITAGE_` 前缀可覆盖；需固定 `flag > env > YAML > default` 及是否支持全字段覆盖。
  3. 主密钥（AES-GCM master key）缺失时的行为未固定（启动失败？仅禁用凭据写？），以及密钥轮换/丢失恢复语义；AD-6 说主密钥来自 config/env，AD-9 未列 `security.master_key` 必填性与校验。
  4. 迁移映射：旧 `GIT_USERNAME/GIT_PASSWORD`（默认硬编码账号）在 AD-9 中未提，DESIGN 只说"提示导入为平台凭据或忽略"；`storage/tokens.json` 迁移到"platform credentials/notes"——"notes"含义不明，且旧 token 无平台类型字段，自动推断可能错误（platform enum 必填）；`--dry-run`、是否需要用户交互确认、幂等性键（`(platform, base_url, name)` 还是 token 哈希）、迁移写 YAML 还是只写 SQLite、是否要求服务停止（离线执行）均未固定。
  5. 旧 `projects/` 中 `#pending#`、`repos/` 中 `.ignore/`、旧 `.git`、缺失 `gitage.config.json`/`push.json` 的目录，迁移报告/拒绝/跳过规则未定（与 F-07 联动）。
- **修法**：在 AD-9 写完整配置键清单（或明确以 `config.example.yaml` + 一处 schema 为真值并锁定键名，统一 `preview.kkfileview_url` 与 `KK_FILE_VIEW` 的引用）；固定覆盖优先级与支持范围；主密钥缺失策略（建议除只读/迁移外启动失败，或要求 `GITAGE_MASTER_KEY` 必填）与轮换/备份约束；迁移四步补全：`GIT_USERNAME/PASSWORD` → 提示删除或转换为平台凭据草案（需显式平台类型），tokens.json → 按 base_url 推断后要求确认的平台凭据草案，`--dry-run` + 幂等键 + 重复执行跳过规则，服务停止/只读旧目录要求；`#pending#`/`.ignore/`/残留 `.git` 的忽略与报告规则。

#### F-14 [medium] AD-4 `gitage.push.json`/`gitage.config.json` 在流水线中的保留与 `ENABLE_FILE_INFO` 契约未闭合
- **位置**：AD-4、AD-5、AD-9；DESIGN §7.5；FR-1.8/1.12。
- **问题**：AD-5 将 `gitage.push.json` 写入 worktree 后按 `ignore` 复制；若 `ignore` 命中保留文件（F-05）会破坏 AD-4 的真值格式。另 `ENABLE_FILE_INFO`（旧配置项，按文件 `git log -1` 生成 `{user,date,message}` 并缓存）在 AD-9 配置/迁移与 AD-4 "file metadata derived runtime" 中无明确规则：从 `repos/` worktree 读取（DESIGN §7.5）还是从产物读取、字段/时间格式、默认关闭、缓存失效键（fullName+relpath+HEAD）、`repos/` 被清理后降级行为均未定；不固定则 API 返回字段与前端渲染各自发挥。
- **修法**：AD-4/AD-5 写明保留文件不可被 `ignore` 排除；AD-4 或 AD-9 增补 `ENABLE_FILE_INFO` 的配置键、默认值、数据来源（worktree HEAD）、字段名/格式（兼容旧 `{user,date,message}`）与不可用降级；迁移工具映射该旧配置项（DESIGN §12 第 1 步已有，应升格进 AD-9）。

#### F-15 [medium] Deferred 中藏有关键分叉点与自相矛盾项
- **位置**：Deferred 第 4 条（"Whether `/api/v1` exposes read endpoints for admin listings vs future public API"）、第 1 条（端点/开关 schema 整体推迟）。
- **问题**：
  1. "admin listings read endpoints"并非可选：FR-6.1/FR-4 的管理页必须能列出凭据（脱敏）、仓库绑定、部署任务、Token，这些读接口必须存在且受 AD-7 保护；把它列入"是否暴露"与需求矛盾，可能让实现者省略管理读接口或误公开。真正可推迟的是"未来面向第三方的公共 API"。
  2. 端点级 schema 推迟本身合理（AD-10 已固定约定），但下列跨层契约不应随端点 schema 一起推迟：分页例外、公开/管理端点划分、错误码到 HTTP 状态、Webhook 响应体、Token 前缀/鉴权头格式（DESIGN 写 `gitage_pat_`，AD 未提）。
  3. 未在 AD 或 Deferred 声明的真实分叉：Webhook 重复投递去重（旧版无 delivery 去重；新队列是否按 `x-*-delivery` 幂等、任务去重键）、多实例部署假设（in-process worker + 内存缓存意味着**单实例**；多副本会重复消费任务/缓存不一致，必须声明为约束或进 Deferred）、Node→Go 切换窗口（旧 Node 与新 Go 同时写 `projects/` 会破坏原子发布假设）、登录限流/代理信任（`X-Forwarded-For` 信任策略）。
- **修法**：改写 Deferred 第 4 条为"未来公共只读 API（当前管理读接口为必需且受保护）"；将 Webhook 去重、单实例/多实例约束、切换窗口与回滚、登录限流与代理头信任、旧 `/api/tokens/*` 兼容策略逐条移入 AD（若属于不变量）或 Deferred 明确排除；把 `GITAGE_WEB_DIR`、`/assets` 布局等构建契约确认归属（见 F-17）。

#### F-16 [medium] AD-12 生命周期/可观测性规则存在歧义与非确定性
- **位置**：AD-12 Rule；DESIGN §7.4/§13/§14。
- **问题**：
  1. "deploy worker shutdown waits for the current task step **or** leaves the task in a resumable state per AD-5"——或然句不可判定：关闭时是停止领取新任务、等待当前任务完成/超时、还是直接退出依赖下次启动 `running→queued`？超时多久？当前任务步骤中途被取消后 worktree 状态（半 fetch）是否可安全重跑？
  2. `GET /healthz` 未说明是否匿名可访问、返回体内容（DESIGN 提到 DB ping + 磁盘可写，若匿名暴露磁盘状态/版本应评估）；未规定存活/就绪区分及启动期（worker 恢复期间）返回 200 还是 503。
  3. 日志：未要求请求 ID/correlation ID 与 deploy task id 关联，排障时无法跨请求/任务追踪；未规定"请求日志 path without secrets"对 query 的处理（Gogs `?secret=` 见 F-09）；未固定文件轮转大小/保留份数/日志目录不存在时创建/失败降级；未要求生产环境禁用 Gin debug 模式与堆栈泄露（AD-10 提未暴露内部错误，AD-12 未写）。
  4. 无失败告警/重试策略说明（AD-5 仅手动重试）；`GET /api/v1/admin/deploy-tasks` 之外的运维可见性（任务耗时、commit）未提。
- **修法**：AD-12 固定：SIGTERM 后 ① 停止接新任务与入队 ② 给 worker 固定 grace（如 30s）等待当前任务完成 ③ 超时则中断并保持 `running`，下次启动按 AD-5 重置 queued，说明 worktree 重跑幂等；`/healthz` 匿名、仅返回 `{status:"ok"}`（详细健康放管理端）；日志加 request ID 与 task ID，日志行不记录 query 或将 `secret`/`token` 参数脱敏；固定轮转默认值与环境变量；生产环境关闭 Gin debug。

#### F-17 [medium] 栈与依赖缺项、版本未锁定（附离线未校验风险）
- **位置**：Stack 表；AD-5/AD-8/AD-11；DESIGN §3/§9。
- **问题**：
  1. **缺失依赖**：AD-11 的 GB18030/GBK 解码需要 `golang.org/x/text`（`encoding/simplifiedchinese`），Stack 表未列；AD-5 的 glob/`**` ignore 匹配需要 `doublestar`（DESIGN 提到但 Stack 未列）；Markdown 的 `markdown-it-anchor`、HTTP 客户端/axios、日期库等前端依赖未列；密码哈希 `bcrypt/argon2` 依赖 `golang.org/x/crypto` 已列。
  2. **未决选型**：`highlight.js or shiki`（两套实现体积/行为不同）、`pdfjs-dist` vs DESIGN §8.4 提到的 `vue-pdf-embed`、`ristretto`/`sync.Map`/自建 LRU 未定（虽属实现细节，但缓存库选型影响依赖与内存策略）。
  3. **版本不可复现**：`Gin v1.x latest at scaffold`、`SQLite modernc v1.x latest`、`Vite latest 7.x`、`pdfjs latest 5.x`、auth libs latest 等均非确定版本；对独立构建（前端/后端分别构建）而言，“latest at scaffold”不同时间点会得到不同主版本。Go 1.26 有本地 `go1.26.3` 验证，其余 **离线环境无法 Web 校验**，存在版本不存在、主版本 API 变更或兼容性风险（例如 Vite 7、pdfjs 5、Pinia 3、Element Plus 2 与 Vue 3.5 的组合）。
- **修法**：Stack 表补齐 `golang.org/x/text`、`doublestar`、Markdown 插件、axios、dayjs 等；把 "or" 二选一；将依赖权威来源明确为 `go.mod`/`yarn.lock`，表中写死已选主版本（如 `gin v1.10.x` 自本地审阅后锁定），并注明"版本号在离线环境未与上游校验，scaffold 时须用本地缓存/锁文件确认可下载"；建议在 AD 或 Consistency 声明"Go 与 Node 构建各自锁定 lockfile"。

#### F-18 [medium] 部署与运营包络未由 AD 固定构建集成契约
- **位置**：Design Paradigm（"embedded Vue 3 SPA"）；Structural Seed（`web/`、`Dockerfile`、`docker-compose.yml`、`data/`）；AD-1（`/assets/**`）；Deferred 第 7 条（TLS/反代）；DESIGN §10.2/§13。
- **问题**：`web/dist` 输出目录、`go:embed` 路径、`GITAGE_WEB_DIR` 外置覆盖、assets 带内容 hash 且长缓存、SPA `index.html` 不缓存、Vite dev proxy（`/api`、`/raw`、`/hook`）、单二进制构建顺序（前端构建先于 Go 构建）仅散落在 DESIGN 或 Seed，没有 AD 约束；五层构建中前后端独立构建时，资源路径/嵌入方式/无前端构建产物的 Go build 行为会分叉。Deferred 仅推迟 TLS/反代与 kkFileView 拓扑，可接受，但应补"信任反代头"前提（影响 `PUBLIC_URL`/Cookie Secure/客户端 IP）。
- **修法**：新增或并入 AD-9/AD-12 的构建与运行契约（可命名为发布包络）：前端产物固定输出 `web/dist` 并以 `go:embed` 嵌入，支持 `GITAGE_WEB_DIR` 覆盖；`/assets/**` 内容 hash 长缓存、`index.html` no-cache；无嵌入时启动失败并给出明确错误（或允许仅 API 模式）；Vite dev proxy 列表与生产一致；并在 Deferred 的 TLS/反代条目注明需固定可信代理头与 `PUBLIC_URL` 生成规则。

### Low

#### F-19 [low] 一致性小项与文档错误
- **位置与问题**：
  1. AD-10 引用 "validated by AD-12" 应为 AD-11（已列于 F-12，单列提醒）。
  2. 核心 ER 图（§Core entities）缺 `AUTH_IDENTITY`、`API_TOKEN`、`SETTINGS`，与 AD-4 文本、DESIGN §4 ER 不一致；`DEPLOY_TASK` 缺 `payload_json`/`attempt`/`started_at`，`REPOSITORY` 缺唯一约束说明。
  3. Binds 追溯小错：AD-5 绑定 `FR-6.1`（凭据）却实际描述队列/发布与缓存失效（FR-6.5 更相关）；AD-11 绑定 `FR-5.3`（缓存）而内容为编码/文件响应（FR-3.3/§3.3 更相关）；AD-12 绑定 FR-5.3 同样偏差；AD-4 未绑 `FR-6.5`。
  4. AD-9 "platform credentials/notes" 中 "notes" 表述不明（疑为"备注/草稿"笔误）。
  5. AD-1/AD-11 未提及旧 `/proxy` 移除（requirements §5.2 已确认去除开放代理、SSRF 收敛；DESIGN §14 明确移除，但骨架无任何 AD 或 Deferred 声明；按 AD-1 fallback，`GET /proxy` 会返回 SPA HTML，需明确这是有意移除，并说明 frontend 头像/用户信息改由后端平台 API 获取的替代接口）。
  6. AD-8 "does not depend on emf2png, mammoth, xlsx, docserver" 与 Q6 的 WET 废弃一致，但未明确旧 `/misc/about/` 及 `depends.js` 依赖清单页面的去留（Vue About 页替代，DESIGN 有 `/about`；AD-1 未列 `/misc/about/`）。
- **修法**：逐一修正引用、ER 字段、Binds 编号与笔误；在 AD-1 明确移除 `/proxy`、`/static/*`、`/misc/about/` 并说明替代；同步 ER 图与 AD-4/DESIGN 字段集合。

---

## 三、AD-1..AD-12 逐条可判定性审查

| AD | 可执行性 | 是否防住 Prevents | 主要边界问题 |
| --- | --- | --- | --- |
| AD-1 | 部分 | 大部分 | `/raw` 无 index 目录未定、raw 字节 vs 文本解码、301 尾斜杠与查询串、`/hook` 无斜杠及非 POST、SPA 路径集合不全、`/proxy` `/static` 未声明、多级分支路径歧义（F-03/F-06/F-19） |
| AD-2 | 部分 | 大部分 | CSRF 机制 "or" 二义、Cookie 属性/有效期未定、登录/登出 CSRF、Bearer CSRF 豁免、首管理员/外部身份（F-08） |
| AD-3 | 否（与 DESIGN 冲突） | 否 | 扁平包 vs DESIGN 子包、未允许 `handler → model`、子包允许边未定义（F-04） |
| AD-4 | 部分 | 部分 | SQLite 枚举 vs `settings` 表、`.staging`/`#pending#`/残留 `.git` 扫描排除、列表缓存失效、多级分支路径、保留文件被 ignore 风险（F-03/F-07/F-14） |
| AD-5 | 部分 | 部分 | "atomic swap" Windows 不可一步完成 + 崩溃恢复、并发键 `fullName`（branch）vs DESIGN owner/repo、ignore 匹配语义、tag/event 过滤缺失、staging 清理、重试/去重（F-02/F-05/F-09） |
| AD-6 | 部分 | 部分 | 事件/配置过滤缺失、401 vs 403 二义、常量时间未写、Gogs secret 日志、Hook secret 轮换原子性、`PUBLIC_URL` 空、Webhook 响应契约（F-09） |
| AD-7 | 部分 | 部分 | 首管理员引导、外部身份授权映射、公开读 API 清单、403 触发条件、登录限流、`/healthz`（F-08/F-16） |
| AD-8 | 部分 | 大部分 | 扩展名→previewType 非封闭、"similar Office"、txt 歧义、kkFileView URL 编码公式未定、Markdown XSS 策略、高亮库未选（F-11） |
| AD-9 | 部分 | 是（但 Q5 有矛盾） | `webhook verification mode` 违背 Q5、配置键名/优先级未定、master key 缺失行为、tokens 迁移平台推断、`GIT_USERNAME/PASSWORD`、dry-run/幂等键/停服（F-01/F-13） |
| AD-10 | 部分 | 大部分 | 错误引用 AD-12→AD-11、分页一刀切与 tree/catalog 冲突、错误体适用面、状态码/201/204/202、pageSize 界限（F-12） |
| AD-11 | 部分 | 基本 | 符号链接、绝对/卷路径、`.git`/隐藏文件直读、Content-Disposition 注入、ETag/Range 与转码文本、Content-Length 矛盾（F-10） |
| AD-12 | 部分 | 部分 | 关闭或然句、healthz 匿名语义、Gogs query 脱敏、request/task 关联 ID、轮转策略、fail 告警（F-16） |

---

## 四、Deferred 审查结论

1. **可推迟且合理**：端点精确 schema（在 AD-10 约定与权限矩阵固定后）；SQLite 列细节（在 AD-4 表集合/真值边界固定后）；UI 视觉与组件拆分；指标/tracing exporter（在 slog/healthz/关联 ID 固定后）；kkFileView 拓扑（在 kkFileView URL 编码契约固定后）；TLS/反代细节（在可信代理头与 PUBLIC_URL 规则注明后）；全文检索。
2. **藏在 Deferred 的本应固定分叉点**：
   - 第 4 条 "admin listings read endpoints 是否暴露" 混淆了"必需的管理读接口"与"未来公共 API"，与 FR-6.1 管理页需求冲突，应改写（F-15）；
   - Webhook 投递去重/幂等、单实例假设（in-process worker + 内存缓存不可横向扩展）、Node→Go 切流窗口、旧 `/api/tokens/*` 是否保留、登录限流与代理信任、旧 `projects/` 里 `#pending#`/`.git` 处置——既不在 AD 也不在 Deferred，应显式固定或显式排除；
   - `GITAGE_WEB_DIR` / `web/dist` / `/assets` 构建集成契约未升格为 AD（F-18）。
3. **建议补入 Deferred 的项**：失败部署是否未来自动重试/告警策略；大仓库浅克隆优化；全文检索之外的排序/搜索扩展；多实例部署（明确当前不支持）。

---

## 五、已确认决策（requirements-spec §5）一致性矩阵

| 决策 | 骨架实现 | 结论 |
| --- | --- | --- |
| Q1 URL 兼容 | AD-1 保留 `/projects/...` 页面路径与 `/raw/...` 语义；但目录无 index、301、多级分支、`/proxy` 移除等边界未闭合 | **部分一致**（F-03/F-06/F-19） |
| Q2 文档预览 | AD-8 覆盖 Office→kkFileView（含 ppt/pptx）、PDF/图片/SVG/Markdown/代码原生、KK 未配置降级下载、前端内置 base64；但映射表/URL 编码/XSS 未固定 | **部分一致**（F-11） |
| Q3 配置与存储 | AD-9 新 YAML + SQLite + `gitage migrate`，旧 config 不运行时读取，忽略 `.cache/`；迁移与配置细节不全 | **一致但有缺口**（F-13） |
| Q4 管理鉴权 | AD-2/AD-7 本地账密哈希 + OIDC/OAuth2/LDAP Provider + 写接口鉴权 + 401/403；首管理员与外部身份授权、CSRF 未闭合 | **部分一致**（F-08） |
| Q5 Webhook 强校验 | AD-6 每仓库 secret、四平台严格验签、自动幂等注册；**但 AD-9 "webhook verification mode" 与 `require_secret` 开关可能允许关闭，违背"无需兼容无签名旧 Hook"**；事件/配置过滤与 Gogs secret 日志未处理 | **矛盾（critical）**（F-01/F-09） |
| Q6 废弃 WET | 范式与 Consistency 明确全部 Vue 3、后端仅 API/文件流；旧模板与 `/proxy` 处置需显式声明 | **一致**（小项 F-19） |
| Q7 缓存与目录 | AD-4 内存缓存启动重建、不读写 `.cache/`、`projects/` 与两 JSON 为真值；`.staging`/`#pending#` 排除与索引持久性表述需收口 | **基本一致**（F-07） |

---

## 六、修复优先级建议

1. **先改 critical + 高优先**：F-01（删验签开关）、F-02（swap 协议与恢复）、F-03（多级分支布局/URL）、F-04（包结构收敛）、F-05（ignore 语义）、F-06（`/raw` 与路由边界）、F-07（真值排除与表集合）、F-08（认证授权矩阵/首管理员/CSRF）、F-09（Webhook 管线、错误码、Gogs、Hook 原子性）、F-10（路径/文件安全）。
2. **再补 medium**：F-11（预览映射表）、F-12（AD-10 修正）、F-13（配置/迁移细节）、F-14（保留文件与 file info）、F-15（Deferred 改写与单实例/去重/切流）、F-16（生命周期与可观测性）、F-17（依赖与版本锁定，注明离线未校验）、F-18（构建包络）。
3. **最后清理 low**（F-19）：引用、ER 图、Binds 编号、笔误、旧路由移除声明。
4. 修订后建议做一次"跨文档对拍"：逐条核对 `ARCHITECTURE-SPINE.md` 的 AD 与 `DESIGN.md` 的目录树/§4 表/§5 API/§7 部署/§11 配置/§12 迁移是否一致，尤其是本节列出的冲突点。
