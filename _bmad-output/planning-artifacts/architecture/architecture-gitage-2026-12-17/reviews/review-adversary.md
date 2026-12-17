# Adversarial Review — Gitage Rewrite Architecture Spine

- Reviewer: finalize reviewer 2 (adversarial / integration-gap hunting)
- Inputs: `ARCHITECTURE-SPINE.md` (AD-1..AD-12), `DESIGN.md` (辅助), `requirements-spec.md` (AS-IS 基线，用于核对"保留旧语义"是否可判定)
- Date: 2026-12-17
- Method: 对每一组可并行独立构建的下游单元，假设它们**逐条严格遵守全部 AD**，检查是否仍会产出互不兼容的实现。每项包含：构造的两个构建单元 → 双方各自合规的做法 → 冲突点 → 建议新增/收紧的 AD。

## Verdict

**NOT READY（需补充修订后再冻结）**

Spine 的 AD 在"大方向"（模块边界、路由归属、内容真值、队列+原子发布、预览分流、鉴权模型）上是成立的，但多个 AD 停留在"选型/口号"粒度，缺少**跨单元共享的可判定契约**：实体 DTO 形状、分支身份与 URL 编码、`/raw` 与 `/api` 文件语义、锁粒度与状态机细节、缓存版本与失效时点、SPA/后端/301 优先级、错误码与响应包络适用范围。这些恰好是两个独立构建单元各自"合理实现"后最易产生不兼容的地方。以下共 26 项：critical 7、high 9、medium 7、low 3。

---

## Critical

### C-1 分支身份 `fullName` 与含 `/` 分支、tag 部署目录、URL 编码未定义
- **构建单元 A**：`service/deploy` + `platform/git`（写 `projects/<owner>/<repo>/<branch>/`，按 AD-5 "worktree at `repos/<owner>/<repo>/<branch>`"）
- **构建单元 B**：`handler/raw` + `handler/content` + Vue Router（按 AD-1 `/raw/:user/:project/:branch/**`、`/api/v1/projects/:user/:project/:branch/...`、`/projects/:user/:project/:branch/*`）
- **双方都合规的做法**：
  - A 认为 `branch` 是 git ref 名，可为 `feature/x`、`release/2026.1`，于是 creates `projects/u/r/feature/x/`、`repos/u/r/feature/x/`；AD-5/AD-4 未禁止。
  - B 按 AD-1 直接把 `:branch` 作为 Gin 单段参数 / Vue Router 单段参数，并按 `/` 分隔 `owner/repo/branch` 做"三重身份"（AD-4 "Branch identity is the triple owner/repo/branch (named `fullName`)"）。对于 `feature/x`，Gin `:branch` 只匹配到 `feature`，剩余 `/x/...` 被当作文件路径；`fullName` 字符串 `u/r/feature/x` 与 `owner/repo/branch` 三元组无法无歧义互转。
  - 同理 tag 事件（`gitage.config.json` `tag:true`，FR-1.5）部署到哪个目录 A 与 B 可各自决定：A 用 tag 名，B 用配置里的 `branch` 名，或 A 写到 `refs/tags/v1` 路径。
  - `fullName` 在 API（AD-4 "named `fullName` in APIs"）是单一字符串还是 `{owner,repo,branch}`；大小写按 webhook payload、binding 还是磁盘目录原名，未规定。
- **不兼容结果**：嵌套分支与 tag 部署后，`/raw`、API、SPA 路由无法定位产物；大小写不一致导致同一仓库生成两个目录或 404。
- **建议 AD（新增 AD-13 / 收紧 AD-4、AD-1、AD-5）**：
  1. 规定 `fullName` 的规范编码（如 `owner/repo/branch` 中 branch 原样含 `/`，或采用 `owner/repo@branch`），并规定 API 中分支参数必须**传输编码**（branch 作为单个 query/path 段用 `url.PathEscape`，`/` → `%2F`，Gin 需 `UseRawPath`/通配或改用 query 参数），前端与后端共用同一编码函数定义。
  2. 禁止 canonical identity 里包含未转义的 `/`；磁盘布局明确为 `projects/<owner>/<repo>/<branch-as-escaped-segment>` 或规定 branch 用可逆转义目录名（不能直接用 `feature/x` 嵌套，否则 `owner/repo/branch` 与目录深度歧义，且 `projects/u/r/a/b` 可能是 branch=`a/b` 或 branch=`a` 下子目录）。
  3. tag 部署目标明确：`tag:true` 的 `create` 事件部署到 `branch` 字段指定的固定分支目录（旧行为），还是 tag 专属目录；`ref`/`dirName` 字段进入 `deploy_task` 与 API。
  4. 身份比较规则明确大小写不敏感平台（GitHub/Gitea/Gogs 默认）与敏感平台（GitLab）如何归一，磁盘目录用归一后的值。

### C-2 `/api/v1` 资源 DTO 形状无契约，前端与后端必然不一致
- **构建单元 A**：Go `internal/model` + `handler/api_*`（产出 JSON）
- **构建单元 B**：`web/src/api/*` + Pinia stores + 页面组件（消费 JSON）
- **双方都合规的做法**：AD-10 只规定包络（`items/total/page/pageSize`、camelCase、RFC3339、ID 字符串、错误 envelope）和"push payload 原样返回"，**未定义任何具体 DTO**（Deferred 明确"exact endpoint list and request/response schemas ... owned by API implementation and OpenAPI file at build time"）。A 可产出 `{items:[{fullName, owner, repo, branch, push:{repository:{...}}, readme}], ...}`；B 按旧页面需求（FR-2.1/2.8）假设 `{user, project, branch, $project, commits, updatedAt}` 或 `{owner, repo, branch, push, pageConfig, repoUrl}`。两者都符合 AD-10。
- **典型冲突点**：
  - 列表项中"分支级条目"字段名：`user` vs `owner`、`project` vs `repo`；`push` vs `project` vs `meta`；`fullName` 在顶层还是嵌套。
  - `push` 的"原样"（AD-10）与 AD-4 的 `fullName` camelCase 命名冲突：旧 payload 里是 `repository.full_name`，前端读 `fullName` 还是 `repository.full_name`？
  - `/tree` 节点字段（`path` 是否带前导 `/`、`ext` 是否带点、`meta` 形状）、`/catalog` 节点是否保留旧 `file` 字段（FR-2.6 说是 `encodeURI 相对路径`，与 AD-10 "slash-separated relative paths" 是否同一编码未定）。
  - `/projects/:u/:p/:b` 里 `config`/`push`/`pageConfig` 各自的子字段名与是否 null/省略（AD-10 说"optional details"，未说响应字段可否省略）。
  - `deploy-status`、`auth/me`、`/meta` 的字段集合只在 DESIGN 出现，不在 AD；前端与后端可各取 `kkFileViewUrl` / `kkfileviewUrl`、`enableFileInfo` / `enable_file_info`。
- **不兼容结果**：各自单测通过，联调全部页面空白/`undefined`；OpenAPI "build time owned" 意味着两边在不同时刻各自写，永远滞后。
- **建议 AD（收紧 AD-10，新增 "API schema ownership" 规则）**：
  1. 明确 `internal/model` 是**唯一 DTO 真值**，OpenAPI/前端类型由它生成或与之做契约测试（`httptest` golden JSON + 前端 type-check 对齐）；具体 endpoint 可 Deferred，但**共享子结构（ListPage、ProjectBranchSummary、PushPayload、PageConfig、TreeNode、CatalogNode、ErrorEnvelope、DeployTask、RepositoryBinding、Credential）的字段名、类型、可空性、是否省略**必须在 spine 中以表格冻结，或明确首个交付物是这些模型的 JSON Schema/Go struct 且先于两侧实现。
  2. 规定 push payload 的返回策略：`push` 子对象逐字保留旧字段（snake_case 嵌套原样），**额外派生字段**（如 `fullName`, `readme`, `commits`）只能出现在包装层且命名统一；禁止把派生字段塞进 `push` 内。
  3. 规定路径字段编码：API 中 `path` 一律 slash 分隔、无前导 `/`、URL 解码后的逻辑路径；需要 URL 拼装的字段（如 catalog `file`）明确编码方式与基准（相对 branch 根还是 `path` 根）。
  4. 规定响应不得使用 snake_case，且 omitempty 使用白名单化（字段总是出现或明确 null）。

### C-3 `/raw` 与 `/api/.../file` 的文件响应语义互相冲突（转码/原始字节/Range/ETag/目录/404）
- **构建单元 A**：`handler/raw.go`（旧兼容端点，AD-1、AD-11、AD-8）
- **构建单元 B**：`handler/content` 的 `GET .../file`（AD-10、AD-11、DESIGN 5.2）
- **双方都合规的做法**：
  - A 按 AD-1/AD-11 认为 `/raw` "keeps its legacy semantics ... raw bytes for kkFileView"，所以**原样返回磁盘字节**，不转码；同时 AD-11 又说 "Text files are decoded using BOM detection ... converted to UTF-8 with proper Content-Type charset"，A 可以解读为对所有文本响应（含 `/raw`）转码 —— 旧 FR-2.5 确实是"文本类解码后输出"。
  - B 按 AD-10/DESIGN 实现 `/api/.../file`：文本返回 UTF-8 JSON/纯文本、`mode=raw` 返回流；但 AD-10 未定义该模式，AD-11 未说明 `mode=raw` 是否也走 BOM/GB18030 转码。
  - 若 `/raw` 对 GBK 文本转码，则：(a) kkFileView / PDF / 二进制下载拿到的不是原始字节；(b) `Range` 字节区间与转码后 Content-Length 不对应，AD-11 同时要求 `Range` 与转码，二者对非 UTF-8 文件**无法同时满足**；(c) `?download`（AD-1）语义应为原始文件，转码后下载内容被篡改。
  - ETag 生成未定：A 可用 `mtime+size`，B 用内容 hash 或 commit；同一文件两端点返回值不同，AD-11 未要求一致。强弱 ETag、304 响应头集合、`If-Range`、HEAD 未定。
  - `Content-Disposition` 仅 `/raw?download` 提了 `filename*=UTF-8''`（DESIGN），API `download=1` 与 `/raw` 是否相同未定。
  - 目录请求：AD-1 说"directory request serves `index.html` if present"；没有 `index.html` 时，AD-1 的 SPA fallback 会把 `/raw/.../dir` 返回 200 `index.html`（SPA），DESIGN 5.3 说 302 到 SPA 浏览页且同段自问"返回 SPA 页面或 404？决策："未定；旧 FR-2.5 返回 explorer 页面（200）。A、B 各可任选。
  - 文件不存在/越权：旧行为是 HTML 404 页；新 AD-10 错误 envelope 仅约束 `/api/v1`；`/raw` 返回 HTML、JSON 还是空体未定。
  - `.git` 永远不可访问（DESIGN），但 `gitage.config.json`/`gitage.push.json`、`.` 开头文件、`.assets` 目录在 `/raw` 是否可直读未写进 AD（DESIGN 写"允许/拒绝"仍未决）。
- **不兼容结果**：同一文件通过 `/raw` 与 API 得到不同字节/不同 ETag/不同 Content-Type；Range 在 GBK 文件上坏掉；kkFileView 拿到转码字节或目录请求拿到 SPA HTML 而非 404/重定向。
- **建议 AD（收紧 AD-11，新增 AD-8 联动）**：
  1. 二分语义冻结：**`/raw` 永远返回磁盘原始字节，绝不转码**（仅按内容设置 `Content-Type`；文本 charset 可由探测结果声明但 body 不改写），`?download` 同样原始字节；需要 UTF-8 文本转换（Markdown 渲染、代码高亮、旧兼容文本输出）只发生在 **`GET /api/v1/.../file`（非 raw 模式）**，返回 JSON `{path, encoding, content}` 或明确 `text/plain; charset=utf-8`。若要保留旧 `/raw` 的文本转码兼容，必须显式限定"仅对可探测为 GBK 且非 download 且整文件请求（无 Range）"，但建议直接采用前者并在 AD 写明取舍。
  2. `Range`、`ETag`、条件 GET 仅基于原始字节；定义 ETag 算法（建议 `W/"<size>-<mtimeUnixNano>"` 或 commit+path）、`Cache-Control`、304 必须带的头、HEAD 行为，并规定 `/raw` 与 API `mode=raw` **必须返回相同 ETag/Content-Type/Disposition**。
  3. 冻结非成功响应矩阵（表）：`/raw` 文件缺失→404 纯文本还是 JSON；目录无 `index.html`→302 到 SPA 路径（含 query 保留）还是 HTML 404；越权→404 不回显路径；`/api/v1`→AD-10 JSON；`/hook`→纯文本或 JSON 见表。
  4. 明确内部/隐藏文件可访问矩阵（`gitage.config.json`、`gitage.push.json`、`.git`、`.` 前缀、`.assets`、`projects/.staging`）对 `/raw`、API file、tree、catalog、deploy copy 五条路径的统一规则。

### C-4 部署串行锁粒度与任务状态机冲突（AD-5 按 `fullName` vs DESIGN 按 `owner/repo`；队列/顺序/合并/重试/恢复未定）
- **构建单元 A**：`service/webhook`（验签、过滤、入队，AD-6）
- **构建单元 B**：`service/deploy` worker（claim、git、publish、状态迁移，AD-5）
- **双方都合规的做法**：
  - AD-5 写"at most one running task per `fullName`"（含 branch）；DESIGN 7.4 写"同一 `owner/repo` 通过 keyed mutex 串行（不同分支也串行，避免工作区/忽略规则竞争）"。B 按 AD-5 按 branch 锁，于是同 repo 的 branch A 与 branch B 并行；若两者共享 `repos/<owner>/<repo>/...` 下 git 全局 lock、或 `projects/.staging` 清理/ignore 清单（旧 `repos/.ignore/<owner>/<repo>.txt`）则竞争；A 假设"同 repo 串行"才安全。两者都自称符合文档之一（DESIGN 非绑定）。
  - 同一 ref 连续 push：A 可每次入队一行；B 可 FIFO 逐个部署（旧内容被中间版本覆盖后又覆盖，浪费且可能回退）；或 B 认为应合并/覆盖排队中的同 ref 任务（将其置 superseded/cancelled），但 AD-5 状态枚举只有 `queued|running|success|failed`，无 `cancelled/superseded`。写入 `deploy_task` 的 `ref`/`branch`/`commit_after` 由谁解析：A 在入队时写（payload 中 `after` 对 GitLab/Gitea 字段名不同且可能是零串 `0000000`），B 在 rev-parse 后回填；DESIGN 步骤 3 说 worker 写任务记录，AD-5 未说。`deploy_status` 在同时存在多条任务时返回哪一条（running 优先？最新？）未定。
  - 手动触发 `POST /admin/repositories/:id/deploy` body（DESIGN 写 "branch/ref"）由 A/B 各自解析：传 branch 时 fetch `origin <branch>`；传任意 ref（tag/sha）时 checkout 逻辑未定义，可能污染工作区导致下次 webhook fetch/reset 失败。重试失败任务：重试是否复用原 `payload_json` 与 `commit_after`（yes 应重新拉最新远端 HEAD 还是锁旧 commit）未定；对 `success` 任务重试是否允许。
  - 启动恢复：AD-5 "any `running` tasks are reset to `queued`"；但若进程在 `target→.old` 与 `staging→target` 两步 rename 之间崩溃，`projects/<owner>/<repo>/<branch>` 不存在而 `.old` 残留；恢复只重置 DB 行，不修复目录，下一次任务执行 `git`/staging 时可能基于不一致状态或直接失败；`.staging` 残留无人清理。AD-5 未定义启动对账（reconcile）流程与 `.old` 命名规则。
  - 失败重试 attempt 计数、错误消息格式、`started_at` 复位未定。
- **不兼容结果**：并发布/同 repo 多分支任务竞态损坏 worktree 或 staging；重复 push 出现乱序发布（旧 commit 后完成覆盖新 commit）；崩溃后目录缺失无法自愈；`deploy-status` 与任务列表对同一仓库给出不同结论。
- **建议 AD（收紧 AD-5）**：
  1. 统一锁粒度：明确**串行键**（建议按 `owner/repo`，覆盖所有 branch/tag 与手动部署，理由：共享 worktree 与 ignore 规则）并规定 worker 内 keyed mutex 与全局并发许可的获取顺序；写入 AD 覆盖 DESIGN 的表述。
  2. 明确队列策略：同一 `(fullName)` 的排队任务是否合并（例如新 push 将既有 `queued` 任务标记 `superseded` 或直接更新其 commit/ref 后重用），FIFO vs 最新优先；状态枚举补充 `cancelled`/`superseded` 或明确不合并并按 FIFO 严格顺序执行（需保证不出现旧 commit 覆盖新 commit：以 `commit_after`/时间戳比较拒绝过期任务）。
  3. 明确字段所有者：webhook 仅写原始事件（platform、ref、before/after、payload_json、repository_binding_id），`branch`/`commit_before/after` 的规范化由 `service/webhook` 在入队时按平台适配器产出；`commit_after` 的实际 HEAD 由 worker rev-parse 更新到任务记录（区分 `event_commit_after` 与 `deployed_commit`）。
  4. 明确发布协议：崩溃安全的 swap 步骤（建议 `target→old`、`staging→target`、`delete old` 三步 + 启动 reconcile 规则：若 target 缺失且同名 `.old` 存在则回滚 rename；清理孤儿 `.staging/*` 与 `.old`；`.staging/.old` 命名与扫描忽略规则入 AD-4）；明确单进程独占假设（同一 `data_dir`/`projects` 不允许双实例运行，SQLite 锁不足以防双 worker）。
  5. 明确手动部署 body 契约（`{branch: string, ref?: string}` 或 `{ref}`）、tag/sha 处理规则、重试语义（是否重新 resolve 远端 HEAD、允许的状态集合、attempt 上限）与 `deploy-status` 的精确判定（多任务优先级、字段）。

### C-5 部署中状态、缓存失效时点与读取一致性（读者在 swap 窗口/并发部署中看到什么）
- **构建单元 A**：`service/deploy`（发布 + 调 cache invalidate）
- **构建单元 B**：`service/content` + `store/cache` + `handler/raw`（列出/读文件/缓存）
- **双方都合规的做法**：
  - AD-4/AD-5 只说"After a successful publish, all in-memory caches/indexes for that `fullName` are invalidated"，未定义 who owns cache（`store` 的 cache 由 deploy 调 `store.Invalidate(fullName)`，还是 content 自己维护而 deploy 发事件？AD-3 依赖方向允许 service→store，但 deploy 是否可 import content 未定）。
  - 项目列表/首页索引是**全局键**（`projects/projects`、`index/meta`，旧 FR-2.1/2.2），不是 `fullName` 前缀；deploy 只失效 `fullName` 时列表/首页仍展示旧 `readme`/旧 `updated_at`/旧分支直到重启；B 可能按 AD-4 在启动重建后只在某 TTL 刷新；双方都符合"derived caches invalidated on deploy"的模糊表述。
  - 读取时点：A 在 rename 后立即 invalidate，然后才标 `success`；并发读在两步 rename 之间（target 暂消失）触发 `os.Stat` 失败，B 返回 404（或按"失败保持旧版本"期望返回旧内容却拿不到）；B 可在 invalidate 之前的读请求把旧内容缓存回写（cache stampede / 失效后回填旧值），无版本号/代际机制可防。
  - 部署进行中页面行为：旧 FR-2.4/1.10 是 503 + `#pending#`；新 AD 没有规定 `/raw`、`/api`、SPA 在 `deploy-status=running|queued` 时必须返回什么（DESIGN 7.4 写"`/raw` 视情况返回 503 文本/JSON"，"视情况"不可判定）。A 认为应拒绝读取/返回 503；B 认为继续服务旧版本（AD-5 "failure previous directory remains intact" 暗示旧版在线）。前端按哪种展示也不同。
  - ETag/文件元信息缓存（`git log -1` 查 `repos/` worktree）：部署过程中 worktree 被 `reset --hard`，B 读 `repos/` 拿到新 commit 的 meta 并缓存为旧版本文件的 meta；失效仅按 `fullName` 键，与 `HEAD` 绑定靠约定（DESIGN 7.5 说 key 含 HEAD commit，但 AD 未要求，也不在 AD-11 ETag 规则中）。
  - `pageConfig` 缓存（旧 PAGE_CONFIG_MAP 永不失效是已知 bug）新 AD 只说 invalidate on deploy，但 key 是 `fullName` 还是 `fullName+config mtime` 未定；手动改磁盘文件（非部署）后行为不同（AD-4 说 "stale listings after manual filesystem changes" 要防止，但只在启动重建，未提供刷新接口/文件系统监视/请求期 stat 校验）。
- **不兼容结果**：部署后首页/列表 10 分钟不更新或永久旧数据；部署窗口内随机 404；部署中旧版/503 行为前后端不一致；缓存把旧内容复活。
- **建议 AD（收紧 AD-4、AD-5、AD-12，新增缓存一致性条款）**：
  1. 定义**内容代际（generation）**：`store` 暴露按 `fullName` 的原子快照/版本号（每次 publish 成功后递增并切换根路径或快照指针）；读取路径先取 gener或直接读目标目录，保证不观察到两步 rename 中间态（例如 rename 用 `renameat2(RENAME_EXCHANGE)` 不可用时，读侧在失败时检测 `.old` 并回退，或采用版本目录 + 原子切换符号链接/指针表；若保持现有两步 rename，AD 必须规定读者遇 ENOENT 时短重试并回退 `.old`）。
  2. 明确缓存归属：所有派生缓存归 `store/cache`（或统一 `content` 层），`deploy` 通过单一 `InvalidateFullName(fullName)` 触发，其语义**强制包括**：该 `fullName` 全部键 + 全局项目列表/首页索引（或全局索引项级更新）；同时定义失效与读取的互斥/版本校验（invalidate 后旧读不得回填：带 generation 比较）。
  3. 明确部署中的读取契约：`/raw` 与 `/api` 读取在 `queued|running` 时是**继续服务旧版本**（推荐，符合"旧产物保持在线"）还是返回 503；若 503，规定状态码、`Retry-After`、body 格式与前端提示；`deploy-status` 与内容端点保持一致。`/raw` 不得因部署中 503 阻塞 kkFileView 对旧版本的引用或明确接受。
  4. `ENABLE_FILE_INFO` 元信息缓存键必须含已发布 commit（从 `projects/<...>/gitage.push.json` 或部署记录读取，不得依赖可能在部署中的 `repos/` 当前 HEAD），AD-4/AD-5 写明。
  5. 明确手动磁盘改动策略：要么规定运行期以请求期 stat/清单为准（无 TTL 永久缓存），要么提供 `POST /api/v1/admin/cache/refresh` 并写明启动重建是唯一自动路径。

### C-6 SPA 路由 vs `/raw` vs 301 vs 静态资源 vs `/api/v1` 的优先级与冲突路径未冻结
- **构建单元 A**：`handler/router.go` + `handler/spa.go`（AD-1、AD-12）
- **构建单元 B**：`web/src/router/index.ts`（AD-1、AD-2，DESIGN 10.1）
- **双方都合规的做法**：
  - AD-1 规定 `/projects/**` 与 `/projects/:user` 是 SPA 入口，`/raw/:user/:project/:branch/**` 是服务端文件端点，"other non-API, non-file paths fall back to SPA index.html"。但旧 FR-2.4 中 `/projects/:user/:project/:branch/<file>` 曾是**直接文件/页面服务路径**（相对链接、旧书签指向 `.html`/`.png` 等）。A 按 AD-1 全部交给 SPA；B 的 Vue 路由 `/:pathMatch(.*)*` 会把 `.png` 当作文件视图路径尝试 API 渲染 —— 若旧书签指向真实文件（如 `/projects/u/p/b/guide/imgs/a.png`），不再返回图片而是 SPA HTML（内容类型 text/html），破坏旧站外链。需要显式规则。
  - DESIGN 5.1 的 301 规则："对 SPA 页面路径中无尾斜杠且末段无扩展名的请求 → 301 补 `/`（保留查询串）"（旧 FR 是"不保留查询串"）。此规则会作用于 `/projects/user`（DESIGN 路由表有 `/projects/:user`）、`/about`、`/manage`、`/hook`（旧 `/hook` → 301 `/hook/`，但 DESIGN 只写 SPA 页面路径）、`/healthz`、`/api/v1/...`（各 resource 无尾斜杠且无扩展名，如 `/api/v1/projects` 会被 301？"SPA 页面路径"未定义集合）。B 的 Vue Router 可能配置 `/projects/:user`（无斜杠），被服务端 301 到 `/projects/user/` 后匹配到 `/:pathMatch(.*)*` 404；或 B 配置 `/projects/:user/` 而后端不补斜杠。两边都自称合规。
  - `/assets/**`：AD-1 "Built frontend assets are served under `/assets/**`"；请求不存在的 `/assets/foo.js`（旧版本浏览器缓存）A 可走 SPA fallback 返回 HTML 200（JS 解析错误）或返回 404。未规定。
  - `/api/v1` 精确路径 vs 前缀：`/api/v1`（无末尾）是否 JSON 404；`/api/v1/unknown` JSON 404 已定，但 `OPTIONS`/方法不允许 `405` 的 body 格式未定。
  - `/favicon.ico`、`/robots.txt`、根 `/index.html`、`/static/*`（旧 FR-5.4 遗留）是否保留/重定向未定；A 可能把 `/static/*` 当 SPA fallback，B 以为仍是旧静态资源。
  - 路径中出现 `%2F`、`..`、双斜杠 `//projects/`、大小写 `/Projects/` 的规范化由谁做（Gin redirectTrailingSlash/RedirectFixedPath 默认行为会先于 handler 产生 301/307，与自定义 301 规则冲突）。
- **不兼容结果**：无斜杠入口死循环/404；旧文件链接变成 HTML；缺失 JS 被当 HTML 返回；Gin 默认重定向与自定义 301 双重跳转丢失 query；不同层级 fallback 顺序导致安全或缓存问题。
- **建议 AD（收紧 AD-1，新增"路由优先级表"）**：
  1. 在 AD-1 中给出**有序匹配表**（从上到下唯一归属）：`/api/v1/**`（含未匹配 JSON 404，禁 trailing-slash 重定向到改写方法）→ `POST /hook/` 与 `/hook` 301 → `/raw/**`（含目录/404 规则见 C-3）→ `/assets/**`（仅存在文件，否则 404，绝不 fallback）→ 其他已枚举静态根文件 → SPA 路由白名单（`/`、`/projects/`、`/projects/:user/`、`/projects/:user/:project/:branch/**`、`/manage/**`、`/about`）→ 未知路径 SPA `index.html`（HTTP 200 还是 404 需明确；SPA 内 NotFoundView）。其余一律不 fallback。
  2. 冻结尾斜杠规则：明确哪些路径规范化（301 保留/不保留 query，与旧 FR 一致性取舍）、是否关闭 Gin 的 `RedirectTrailingSlash`/`RedirectFixedPath` 以免与自定义规则叠加；明确 `/projects/:user` 与 `/projects/:user/` 谁是规范形式且 Vue Router 两端同时接受；规则仅对 SPA 白名单生效，不作用于 `/api/v1`、`/raw`、`/assets`、`/healthz`。
  3. 明确旧文件型 `/projects/...` URL（带扩展名）策略：全部进 SPA 并在前端按浏览器 URL 判断（若是文件则 302 到 `/raw/...` 或由前端跳转），还是后端按存在性分流到 `/raw`；若选"后端分流到 `/raw`"要写明与 SPA 路由的优先关系（旧书签兼容优先）。
  4. 明确 `/assets/**` 缺失 404 且不可被 SPA fallback 接管；未知 `/api/v1` 404 为 AD-10 envelope；列出保留/废弃的旧静态路径（`/static/*`、`/misc/about/`）并规定重定向或 404。

### C-7 Webhook 响应契约与"部署前配置真值来源"冲突（平台 API vs worktree；AD-10 包络 vs 旧纯文本/`{"code":"OK"}`）
- **构建单元 A**：`handler/webhook.go` + `service/webhook`（识别平台、验签、过滤、入队，AD-6）
- **构建单元 B**：`service/deploy`（执行 git、读取 `gitage.config.json`、决定 branch/tag/ignore，AD-5）
- **双方都合规的做法**：
  - 过滤规则需要 `gitage.config.json` 的 `branch`/`tag`（FR-1.5/1.8）：旧版在 **webhook 阶段**通过平台 API 拉取远端 `?ref=<after>` 的配置再判定，不匹配则不入队；新版 AD-6 说凭据"also used for repo config reads"，AD-5 只字未提；DESIGN 7.4 步骤 5 是 worker 在 checkout 后从 worktree 读 `ignore`。于是 A 可以在验签后用平台 API 读远端 config 决定是否入队（并据此过滤 branch/tag），B 在 worker 读 worktree config；当远端配置与 worktree 配置不同（如刚推送修改了 config，或 API 读取失败/限流/权限不足、Gogs 无 contents API）时，A 和 B 对同一事件作出相反决定（入队 vs 忽略、部署 vs 不部署）。谁拥有 `branch`/`tag`/`ignore` 的权威与失败策略（API 失败是否仍入队）未定。
  - Webhook 响应格式：AD-10 说"`/api/v1` ... Success responses return the resource or list object directly / Errors always return JSON with `error` object"；但 AD-1/AD-6/AD-7 把 `/hook/` 排除在 `/api/v1` 之外，AD 未定义其响应。旧 FR-1.3/1.6 是纯文本 200 `Currently accepts PUSH event only`、`{"code":"OK"}`/`{"code":"FAIL"}`；DESIGN 7.3 写 `200 {"code":"OK","message":...}` 与"事件不支持返回 200 message（或 202 忽略）"——"或"不可判定，且与 AD-10 成功直接返回资源冲突。验签失败 401/403 的 body 未定；非 POST `/hook/` 405 纯文本（旧） vs JSON；A 可任选，前端/平台/测试无法共同断言。
  - 事件识别与平台匹配：AD-6 说"matched to a repository binding and verified strictly per platform"；payload 中仓库标识字段因平台与事件类型而异（Gitea `repository.full_name`、GitHub `repository.full_name`、GitLab `project.path_with_namespace` + `project.id`、Gogs `repository.full_name`；tag `create` 事件 Gitea 含 `ref_type`/`ref` 但 GitHub 是 `ref_type: tag` + `ref: refs/tags/x`；GitLab Tag Push 事件名 `Tag Push Hook` 且 payload 有 `before` 全零）。A 与 B（写 `deploy_task.branch/ref` 与 `repository_binding` 关联）对 `branch` 规范化、大小写、重命名、多级 ref、`enabled=false`（拒绝 403 还是 200 ignore）、未知仓库（403 vs 404 vs 200）、重复 delivery（无去重要求，A 可每次入队、B 可去重）各自合理实现。`gogs` secret 传 query `?secret=`（DESIGN 7.2/7.3）与 AD-6 只说 "Gogs URL secret"，具体 query 名/参数位置、以及是否正确写入 `<PUBLIC_URL>/hook/?secret=...`（`hook_url` 存不带 secret 还是带）未冻结。
  - 验签 body 读取：AD-6 要求 HMAC(body)；handler 需缓存原始 body 供验签与解析；body 大小上限、`X-Hub-Signature-256` 同时存在 `X-Hub-Signature`(sha1) 时是否拒绝、签名格式大小写、GitLab token 常量时间比较均已说，但哈希算法选择（GitHub 仅 sha256 强制）与头部缺失状态码（400 vs 401）未冻结。
- **不兼容结果**：配置修改后首次 push 被错误过滤或未更新 ignore；平台 API 不可用时合法 push 被丢弃或非法 push 入队；响应格式不匹配导致 Git 平台标记投递失败/反复重试；Gogs hook 注册生成的 URL 与实际验签读取的参数不一致；同一事件重复部署或漏部署。
- **建议 AD（收紧 AD-6，新增 webhook 响应/事件适配表）**：
  1. 明确**配置读取权威与阶段**：规定 webhook 阶段仅做与配置无关的过滤（事件类型、push/tag、ref 提取）或必须完成远端 config 判定；二选一并写明失败关闭/失败开放（推荐：验签通过后仍入队，config 判定与 ignore 在 worker 内基于同一 commit `rev-parse` 出的 worktree 执行，避免两次读取不一致；若要保持旧"不匹配则忽略"，规定先按平台 API 读取、失败时拒绝入队并返回明确码，且 deploy 仍以 worktree 为准并记录冲突）。`branch`/`tag` 字段的语义和默认值（`master`）写入 AD-5/AD-6。
  2. 冻结 `/hook/` 响应矩阵：按平台要求的成功状态（均 200/202 明确一个）、body schema（可用 JSON `{status:"accepted"|"ignored"|"rejected", message, taskId?}` 或纯文本，明确一个并在 AD 中声明"不受 AD-10 约束/或受其约束"）、验签失败（401 还是 403，按平台分别定义）、未知 repo（403/404）、非 POST（405 + body）、事件忽略（200/202 + body）。Git 平台只关心 2xx 与否，因此也可直接规定统一规则。
  3. 冻结平台适配表：每平台事件头 → 事件名映射、仓库标识字段 → binding 查找键（含 GitLab project id 可选）、ref 解析与 `branch` 规范化（多级 branch 原样保留）、tag 判定（`ref_type` 或 `refs/tags/`）、`delivery` 唯一性去重策略（建议以 platform+delivery id 保留/忽略，不依赖 AD 未定义的列则显式声明"不去重"）、`enabled=false` 行为。
  4. Gogs：规定 secret 仅存 DB、hook URL 注册为 `/hook/`（不带 secret）且 Gogs 平台配置 secret 字段走其支持的机制，或明确 query 参数名（`?secret=`）及 `hook_url` 存储形态与验签读取逻辑，两端一致；所有平台验签常量时间、缺头/格式错的状态码统一。

---

## High

### H-1 认证/CSRF/session 细节二选一，中间件与 SPA 可各选一套
- **构建单元 A**：`handler/middleware.go`（AD-2、AD-7）
- **构建单元 B**：`web/src/api/client.ts` + Pinia auth store（AD-2、DESIGN 6.2）
- **合规但冲突**：
  - AD-2 写"must carry an `X-Requested-With` header **(or equivalent CSRF token)** enforced by middleware"——两个分支：A 只校验 `X-Requested-With: XMLHttpRequest`；B 只发送 double-submit CSRF token（cookie+header）而不发 `X-Requested-With`（或反向），双方都符合 AD 文本，结果所有写请求 403。
  - Cookie 名、属性（`Secure`、`SameSite`、`Path`、域）、session id 是否轮换；DESIGN 才出现 `gitage_session`，AD 未冻结，A 可自定而 B（若前端做乐观登录态判断/文档/测试）依赖它；CSRF 对 `login`、`logout`、外部 OAuth 回调（GET）是否强制未定。
  - "read endpoints anonymous"边界未穷举：`/api/v1/meta`、`/api/v1/auth/providers`、`/api/v1/projects*`、`/api/v1/users/:user/projects`、`/api/v1/.../deploy-status`、管理读取（`GET /admin/credentials`、`GET /admin/repositories`、`GET /admin/deploy-tasks`、`GET /admin/config`）——哪些 401、哪些匿名？若 B 未登录打开首页调用 deploy-status（匿名）而 A 把它列为 admin，首页对匿名用户 401。
  - 同时携带 Cookie 与 Bearer（或 Bearer 失效 + 有效 Cookie）时采用哪一个（应 Bearer 优先还是拒绝歧义）；Bearer 命中 disabled token/用户返回 401 还是 403；session 过期与滑动续期的并发写（每请求 UPDATE `expires_at` 的竞态与 `last_used_at` 写放大）。
  - 前端 401 处理（跳登录）与 `/manage/**` 路由守卫归属（仅前端阻止进入还是后端对页面 shell 也重定向）未定；CSRF 403 错误码与 401 区分需一致。
- **建议 AD**：AD-2 只保留**一种**浏览器写保护机制（推荐：会话 cookie + 双提交 CSRF cookie/header，或强制 `X-Requested-With`，删除 "or"），冻结 cookie 名/属性、会话 TTL 与续期策略（是否滑动、刷新阈值）、Bearer 与 cookie 并存优先级；AD-7 附完整匿名/需认证端点表（明确 `meta`、`projects`、`tree`、`catalog`、`file`、`deploy-status`、`auth/me`、`auth/providers`、`admin/*` 读接口）；定义 401/403 语义（未认证 vs 认证不足/CSRF 失败）与前端处理约定。

### H-2 错误码无注册表，`/raw`、`/hook`、SPA fallback 与 `/api/v1` 错误契约分裂
- **构建单元 A**：`internal/model/errors.go` + `handler` 错误映射（AD-10、Consistency "errors mapped in handler layer to AD-10 envelope"）
- **构建单元 B**：`web/src/api/client.ts` 统一错误处理 + 页面错误态（AD-10、DESIGN 10.2）
- **合规但冲突**：AD-10 只规定 `code` 是"stable uppercase snake string"，没有枚举/命名空间/HTTP 映射；A 可产出 `VALIDATION_FAILED`(400) vs B 预期 `INVALID_REQUEST`(422)；`NOT_FOUND`/`RESOURCE_NOT_FOUND`/`PROJECT_NOT_FOUND`；`UNAUTHORIZED`/`AUTH_REQUIRED`；`CONFLICT`/`ALREADY_EXISTS`；`RATE_LIMITED`；`DEPLOY_IN_PROGRESS`。`details` 形状未定（字段级错误 `{field,reason}` 数组 vs map）；未知字段拒绝（AD-10）对应 400 的 code 未定；重复创建（唯一约束冲突）状态码 409 未定；请求体过大 413；不支持方法 405 与 `Allow` 头。错误 envelope 只约束 `/api/v1`，但前端统一错误处理可能期望所有接口 JSON（`/raw` 越权 404 HTML、`/hook` 旧纯文本）。中文 `message` 是否面向用户、是否 i18n 未定。生产不暴露内部路径（DESIGN 14）与 `message` 拼接 `error.Error()`（含文件系统路径/SQL 错误）冲突。
- **建议 AD**：在 AD-10 增加错误码表（至少初始集合：`VALIDATION_FAILED`、`UNAUTHENTICATED`、`FORBIDDEN`、`NOT_FOUND`、`CONFLICT`、`PAYLOAD_TOO_LARGE`、`UNSUPPORTED_MEDIA_TYPE`、`RATE_LIMITED`、`INTERNAL`、`DEPLOY_IN_PROGRESS` 及业务码），每码绑定 HTTP 状态；规定 `details` 结构（如 `{fields:[{field,message}]}` 或自由 object 但前端只依赖 code+message）；规定 handler 统一错误映射函数、内部错误仅日志不进入 `message`；明确非 `/api/v1` 端点的错误格式（引用 C-3/C-7 矩阵）与 405/404/413 行为。

### H-3 previewType 判定规则与目录/列表/tree/catalog 携带方式、kkFileView 编码不一致
- **构建单元 A**：`service/content`（previewType 计算、catalog/tree、`/meta`）
- **构建单元 B**：Vue `FilePreview` + `MarkdownView` + `api/client`（按 previewType 分流、拼 kkFileView URL）
- **合规但冲突**：
  - DESIGN 表把 `txt` 同时列在 `markdown`（"按内容/Markdown 启发式"）和 `code`（"txt, sql, java..."）下；A 与 B 对 `.txt`/`.text` 的判定可任选其一（AD-8 枚举只有 `markdown`/`code`，未给扩展名到类型的唯一映射表和优先级）。AD-8 的 "Office containers and similar" 未列全（`xmind` 在 AD 写到了，`vsdx` 写了，但 `wps/et/odt/rtf/csv/eml` 等归哪类、是否算 Office 未定）；扩展名大小写（`.PDF`/`.DocX`）、无扩展名文件、点开头文件；`json` 是 `code` 还是 `download`（DESIGN 列 code，但旧 handler 也把 json 当代码围栏）。
  - 哪些响应携带 previewType：AD-8 说"backend computes a previewType for every file"，但 tree 节点设计有字段，catalog 旧节点有 `previewable`（FR-2.7）/无 previewType（FR-2.6），文件详情 `/file` 是否返回、`/meta` 是否有默认映射表未定。B 若只在 tree 里读到 previewType，从 catalog 点击文件或直接 URL 打开时拿不到；A 若期望 B 自己按扩展名映射，则与 AD-8"backend computes"冲突。
  - `KK_FILE_VIEW` 未配置时：AD-8 说 "if `KK_FILE_VIEW` is unset, office falls back to `download`"。是 A 直接把 `previewType` 计算为 `download`，还是 A 返回 `office` 而 B 检查 `/meta.kkFileViewUrl` 为空后降级为下载？两边理解不同：A 返回 `download` 且 B 也做判断都还好；若 A 返回 `office`、B 因 `/meta` 字段名/为空判断失误仍渲染 iframe → 白屏。
  - kkFileView URL 编码："built-in base64 URL encoding on the frontend" 未冻结算法：`btoa(encodeURI(url))` vs `base64url(url)` vs `btoa(url)` 后再 `encodeURIComponent`；标准 base64 含 `+ / =` 直接放 query 需 percent-encode；URL 是否要绝对 URL（用 `PUBLIC_URL`）还是相对 `/raw/...`（kkFileView 需能回连，AD-11/DESIGN 9 含糊）；`onlinePreview?url=` 的路径前缀来自配置 base 是否含尾斜杠；`kkFileViewUrl` 暴露给前端时是否需要代理/鉴权。
  - `/meta` 字段（`kkFileViewUrl`、`enableFileInfo`、站点名、`publicUrl`）只在 DESIGN 出现，AD 未冻结（与 C-2 相关）。
- **建议 AD**：AD-8 增加**唯一扩展名→previewType 映射表**（含优先级、大小写归一、未知/无扩展名规则、`.txt` 等歧义项裁决、Office 完整集合与可配置扩展）；规定所有文件相关响应（tree/catalog 节点、file 详情、`/meta` 可选映射）统一携带 `previewType`，且 `download` 降级由后端在计算时决定（`KK_FILE_VIEW` 为空时直接输出 `download`）或明确由前端降级并给出判定字段；冻结 kkFileView URL 构造公式（含 base URL 形态、目标 URL 用绝对 `PUBLIC_URL` + `/raw/...`、`encodeURIComponent` + base64url 与否、与现有 kkFileView 版本对齐的测试用例）；冻结 `/meta` schema 与字段名。

### H-4 目录/文件列表过滤、排序与路径 URL 编码（`encodeURI` vs `url.PathEscape` vs `URLSearchParams`）
- **构建单元 A**：`service/content` 生成 tree/catalog 节点（`path`、`file`、`ext`、`size`、过滤）
- **构建单元 B**：Vue 组件构造请求（`/file?path=...`、`/raw/...`、markdown 图片改写）与展示
- **合规但冲突**：
  - 旧 catalog 的 `file` 是 `encodeURI` 相对路径（FR-2.6，不转义 `#`/`?`/`+` 等保留字符）；AD-10 只说 `path` 是 "slash-separated relative paths"，未说是否已 URL 编码、是否带前导 `/`、相对哪一层（proot 还是 branch 根）。A 可输出已编码 `file`；B 再用 `encodeURIComponent` 二次编码（或反之），文件名带空格/`#`/`+`/中文时 404。
  - explorer/tree 过滤：DESIGN 8.3 说跳过 `.` 开头、`.assets`、config/push、隐藏项；AD-4/AD-11 未写。catalog 只纳入有可预览类型（Office/PDF/图片/md/txt）——A 的"可预览"集合与 B 的 `previewType != download` 可不同；symlink、目录名以 `.` 结尾、`.well-known`、`node_modules` 是否展示；`meta`（文件 VCS 信息）关闭 `ENABLE_FILE_INFO` 时为 `{}` 还是省略、开启时 `{user,date,message}` 字段名与旧的 `commit` 结构未定。排序规则（目录优先、名称小写升序）在 DESIGN 8.3，AD 未冻结；中文/数字自然排序 vs 字典序两边可不同；`/projects` 列表 `sort=updatedAt` 字段/方向/默认值只在 DESIGN 5.2。
  - `catalog` 旧字段兼容性：AD-10 说 JSON camelCase，旧 catalog 字段是小写 `type/name/children/ext/file/meta`（恰为小写单字，无冲突）但旧正文里 `file` 与 AD-10 文件名不冲突；`tree` 节点 `type` 取 `dir|file` vs `'directory'|'file'`；两套结构并存易混。B 可能统一按 tree 消费而 A 两种都发或字段不同。
  - 路径参数：`?path=/docs`（DESIGN 5.2 示例带前导 `/`）vs AD-10 "slash-separated relative paths"（通常无前导 `/`）；A 校验拒绝前导 `/` 而 B 发送 `/docs` → 400/404；空路径、根目录 `path=` vs 省略、尾斜杠、`.`/`..` 段、连续 `//`、URL 解码顺序（先解码再校验 vs 先校验再解码，`%2e%2e` 绕过风险）。
- **建议 AD**：AD-10/AD-11 冻结路径约定：API 输入输出 `path` 为**已解码**的逻辑相对路径，无前导 `/`、无尾 `/`、以 `/` 分隔、空串表示根；前端负责一次编码，后端解析一次；禁止双重编码；`catalog.file` 若保留旧兼容则明确其相对基准与编码（或标注废弃改由前端用 `path` 拼 `/raw`）；冻结 tree/catalog 节点 schema、过滤矩阵、排序规则（含大小写折叠与非 ASCII 排序）、`meta` 开关行为；规定后端路径规范化顺序（先完全解码一次 → 清理 `.`/`..`/重复斜杠 → `filepath.Rel` 校验），对 `%2e%2e`、`%2f`、NUL、控制字符拒绝（见 M-5）。

### H-5 `gitage.push.json` 的写入格式与读取解释无单一权威
- **构建单元 A**：`service/deploy`（写 `gitage.push.json`，AD-5）
- **构建单元 B**：`service/content` + 前端展示（读它生成列表/分支概览/首页，AD-4、AD-10 "returned verbatim"）
- **合规但冲突**：
  - AD-4 说"formats preserved from the Node version"，AD-5 说"writes `gitage.push.json`"；旧 FR-1.8 是把 **原始 webhook 载荷**写入工作副本再复制。但 GitLab/Gogs/Gitea/GitHub 的 payload 结构不同，且新系统有 `deploy_task`（含 `commit_after`、event、payload_json）。A 可写入原始 payload（原样字节）或规范化包装（`{...payload, branch, commit}` 或 pretty-print、字段重排、JSON 缩进、HTML escape 设置不同）；B 按旧页面需要解析 `repository.full_name`、`repository.updated_at`、`pusher`、`head_commit.message`、`commits` 等，并可能依赖文件 mtime 或内容 hash 做排序/缓存键。A 重排/包装/压缩后，"verbatim" 对新写入与旧样本不同；B 对缺字段/`null` 的容错规则不同。
  - 多平台 payload 差异下，B 需要的统一字段（branch、readme、updatedAt）是 A 在写入时派生补充，还是 B 从 payload 推断并在读取时补 `branch`（旧 FR-2.1 明确在读时附加 `branch`、`readme`、`commits`）？若 A 补进文件，旧格式兼容性破坏且有重复；若 B 补在 API 层，`/api/v1/projects/:u/:p/:b` 的 `push` "verbatim" 不含派生字段而列表需要派生字段，B 内部两种形状。
  - 旧样本中可能存在损坏/缺失/非 UTF-8 的 `push.json`：A 写时原子性（写临时文件再 rename？）、编码；B 读取容错（DESIGN 8.1 跳过并告警）未入 AD；列表排序依据 `repository.updated_at`（字符串时区格式因平台而异，Gitea RFC3339、GitHub 带 Z）解析失败回退到 mtime 还是 0 未定。
  - `gitage.push.json` / `gitage.config.json` 是否会被下一次部署的 ignore 规则误删/覆盖、是否在 staging 中生成（在 worktree 写 `push.json` 再复制，会污染 worktree 的 git status，下次 `git reset --hard`/`git clean -fd` 删除或保留，取决于文件是否被 gitignore；A 与 B 对"staging 中包含这两个文件"一致但写入位置/时序未冻结）。旧 `projects/` 中 `#pending#` 与 `.git` 样本（FR 风险）是否在扫描与复制时清理未写。
- **建议 AD**：AD-5/AD-4 冻结 `gitage.push.json` 写入契约：内容为原始 webhook payload JSON 的**字节级保留或规范化定义**（明确：解析后以 UTF-8 `json.MarshalIndent` 重新序列化并保留全部原始字段/嵌套原名，还是在 staging 阶段直接复制原始 body；选择其一并写测试向量）；派生字段（branch、readme、commits、fullName）只在 API 响应包装层补充，绝不写入文件；写入位置在 staging 目录而非 worktree（或明确 worktree 写入 + gitignore + 每次 deploy 覆盖）；旧样本读取容错、缺失 push 的分支是否出现在列表（DESIGN 隐藏 vs 显示带空 push）在 AD 明确；统一列表排序的时间解析与回退规则。

### H-6 ignore 规则语义、应用阶段与 `.git`/内部文件处理
- **构建单元 A**：`platform/fs` 的 ignore 匹配器 + `service/deploy` staging 复制（AD-5）
- **构建单元 B**：`service/content` 目录展示/catalog 过滤 + 配置读取（AD-4、DESIGN 8.2/8.3）
- **合规但冲突**：AD-5 只说 "applying `ignore` rules (plus `.git`) in Go"，DESIGN 说 "`doublestar` 风格，目录/文件匹配，统一跨平台"。未冻结：模式语法（doublestar glob vs gitignore：`!` 否定、尾部 `/` 仅目录、前导 `/` 锚定根、`**` 中间、大小写、反斜杠）、相对于 worktree 根还是 `path` 目录、是否匹配后代的隐含规则、`ignore` 中写 `gitage.config.json`/`gitage.push.json` 是否允许排除、`.git` 是仅顶层 `.git` 还是任意层级 `.git`。A 与 B 各自实现匹配器（或 B 假定已复制后的树直接展示不应用 ignore）会不一致：A 用 `path.Match` 语义（`*` 不跨 `/`）而 B 用 doublestar，或 A 忽略 `.git` 但 B 过滤 `.git*`；被 ignore 排除的文件在 API 目录树中是否应消失（因为根本不在 `projects/` 里）无需 B 再过滤，但 B 可能额外过滤 `.` 开头/`.assets` 让用户困惑。
  - 配置来源：A 在第 5 步读 worktree `gitage.config.json`（DESIGN 7.4）；webhook 过滤用远端 API 配置（H-7/C-7）。如果用户本次 push 同时改了 config 里的 `ignore`，用哪个版本（新 commit 的 config）合理，但若 `branch` 字段不匹配新分支，A 已部署而 webhook 已过滤的分歧。配置解析：`type` 大小写敏感（旧代码 `markdown` 大小写敏感，FR 表注）、未知字段忽略还是报错、非法 JSON 时部署失败还是默认配置、`index` 值为数组还是字符串、`path` 越界（`../`）如何处理。
  - 大小写与 Windows/Unix：ignore 的 Windows 反斜杠、保留文件名、NTFS 大小写不敏感导致 `A.md`/`a.md` 冲突。
- **建议 AD**：AD-5 明确 ignore 语法与库语义（选择 gitignore 语义或 doublestar 并固定匹配规则、相对根、否定、目录、大小写策略、`.git` 全树排除、强制包含 `gitage.config.json` 与 `gitage.push.json` 的规则）；规定 deploy 使用的 config 版本（该任务 checkout 出的 commit 的 worktree 版本）与非法 config 的处理（记 task failed 保持旧产物，还是降级默认）；config schema 校验规则与未知字段策略（与旧兼容：宽容读取，写端不接受未知字段仅针对 API 请求体，不针对仓库内文件）；B 不重复实现 ignore，只做展示过滤且与 AD-5 共享同一规则定义（可放 `model`/`platform` 共享函数，避免两套）。

### H-7 仓库绑定唯一键与多平台/多实例身份（owner/repo 冲突）
- **构建单元 A**：`service/platform`（凭据/仓库绑定 CRUD、hook 注册，AD-6）
- **构建单元 B**：`service/webhook`（匹配绑定）+ `service/deploy`（按绑定取凭据与 clone URL）
- **合规但冲突**：DESIGN 4 表写唯一 `(owner, repo)` 但又注"（单平台内；若多平台同仓库可带 platform）"——未决。AD-6 的 `repository` 绑定有 `credential id, owner, repo`，未规定唯一键与是否允许同一 `owner/repo` 绑定到不同平台/实例（Gitea 与 GitLab 都有 `owner/repo`，或内网双 Gitea 实例）。若唯一键 `(owner,repo)`，A 会拒绝第二条；B 在 webhook 匹配时无法区分平台（Gitea 事件与 GitLab 事件仓库同名），可能匹配错绑定并验签失败或克隆错 URL；若唯一键 `(credential_id, owner, repo)`，磁盘布局 `projects/<owner>/<repo>/<branch>` 必然冲突——两个平台同名仓库互相覆盖，且 API 路由不含平台维度无法区分。AD-4 的内容布局未为平台留维度。
  - hook 注册幂等匹配"按 URL 匹配"（AD-6：list hooks, match by URL）：`<PUBLIC_URL>/hook/` 对同一平台实例的所有仓库**完全相同**（旧系统是全局 `/hook/`），若平台存在其他来源/同名 URL 的 hook，或同一仓库重新绑定但 secret 不同，A 在更新 hook 时是否轮换 secret（重新生成 secret 并覆盖 DB，旧 hook 事件验签失败窗口）；`webhook_id` 为空（手动注册/旧数据）时如何匹配；删除绑定时是否删平台 hook（DESIGN "可选"）。
  - `repository_binding` 被删/禁用时历史 `deploy_task` 外键（ON DELETE 行为未定：删除绑定是否级联任务、保留孤儿展示）；凭据删除被绑定引用（RESTRICT vs 级联）。
  - `owner/repo` 大小写与重命名（GitHub repo rename 后 webhook payload 用新名匹配不到旧绑定）；`clone URL` 构造（平台 base_url + owner/repo + `.git`，GitLab 为 group/subgroup/repo 多级 namespace，`owner` 单字段装不下 `group/sub/proj`——与 C-1 类似，owner/repo 拆分假设两级）。
- **建议 AD**：明确内容磁盘布局与 API 是否需要平台维度（建议 MVP 规定 `(owner, repo, branch)` 全局唯一，同一绑定表强制 `unique(owner, repo)` 且 owner 允许含 `/` 的多级 namespace 或明确不支持 sub-group 并报错）；若允许同仓库多平台则明确冲突策略（拒绝重复绑定 vs 加 platform 维度并改 `projects/<platform>/...` 破坏旧布局——应拒绝重复绑定）。冻结唯一键、大小写归一、绑定时 secret 生成/轮换规则、hook 匹配回退（id 优先、URL 其次）、删除绑定/凭据的引用行为、sub-group namespace 在 owner/repo 字段与 URL 中的编码。

### H-8 迁移工具与运行期数据/服务互操作（migrate 写什么、何时跑、与索引扫描和加密格式的关系）
- **构建单元 A**：`cmd/gitage/migrate`（AD-9、DESIGN 12）
- **构建单元 B**：`cmd/gitage` 启动扫描 + `service/auth/platform`（AD-4、AD-6）
- **合规但冲突**：
  - AD-9：`gitage migrate` 导入旧 config、`storage/tokens.json` 为平台凭据/notes、校验 `projects/`、忽略 `.cache/`，幂等。未规定：migrate 是否要求服务已停止（写 SQLite 需与运行中进程通过 WAL/busy_timeout 共存？启动扫描索引与迁移同时进行？）；`--legacy-root` 与新 `paths.project_root` 的关系（原地迁移 vs 复制）；旧 `tokens.json` 映射的平台类型推断失败时是失败、跳过还是生成占位凭据（DESIGN 说"按 url/host 推断或要求指定；用户确认后…或输出临时导入文件"——未决）；迁移写入的密文由 migrator 加密还是运行期服务加密（见 H-9，两边若各自实现 AES-GCM 封装必不兼容）；迁移是否生成每仓库 `webhook_secret` 并回写平台 hook（旧系统无 secret，新系统强校验，不注册 hook 的旧仓库在用户配好凭据前无法部署——是否默认禁用绑定/仅导入为草稿）。
  - 旧 `projects/` 样本：无 `gitage.push.json` 的分支（DESIGN 8.1 说读取失败跳过——迁移后列表不可见）；旧 `#pending#` 目录、旧 `.git` 目录残留（FR 风险 + 样本 tar 明确存在）、空目录、符号链接；迁移"校验并报告"但**不修复/不清理**，运行期扫描是跳过还是报错/是否会被当作分支展示——A 与 B 对同一路径的处理需一致。`projects/.staging` 被扫描器忽略（AD-4 未列举 `.staging`/`.old`，DESIGN 8.1 说跳过 `.staging`、`#pending#` 等内部目录——`.staging` 是多个点目录，扫描规则未冻结）。
  - 迁移 config key 映射：旧 `config` 键名（`HOST/PORT/PROJECT_ROOT_PATH/PROJECT_CHECKOUT_PATH/LOG_PATH/LOG_LEVEL/KK_FILE_VIEW/ENABLE_FILE_INFO/PROJECT_ROOT_URL/DEBUG`）到新 YAML 的映射与**生成文件位置**（默认写新 config 还是只 stdout）、env 覆盖优先级、`GIT_USERNAME/GIT_PASSWORD` 处置、`DEBUG` 丢失；幂等性以什么为键判定（credential `(platform, base_url, name)` 唯一约束的 name 如何取；旧 token 无 name）。
  - 迁移是否触及 `projects/<owner>/<repo>/<branch>` 布局改造（如转义含 `/` 分支，见 C-1）；若布局未变，新扫描器如何识别旧目录中的非法分支/遗留文件。
- **建议 AD**：AD-9 明确 migrate 为**离线命令**（要求服务停止或获取与 worker 相同的启动锁/文件锁，禁止并发运行；或明确支持在线并给 SQLite 事务/锁策略）；冻结旧→新配置键映射表与输出目标；冻结旧 token 推断规则与冲突/无法推断时的默认动作（跳过并报告）；明确 migrator 复用 `service/platform` 的加密封装（禁止另写）；明确导入后仓库绑定初始状态（默认 `enabled=false` 待注册 hook，还是启用但无 secret 时拒绝 webhook）；明确 `projects/` 迁移校验项与运行期扫描共享的"合法分支目录"识别规则及内部目录清单（`.staging`、`.old`、`#pending#`、`.cache`、任意 `.` 开头顶层目录、`gitage.*` 文件）；旧无 push.json 分支的可见性策略（保留展示还是隐藏并报告）写入 AD-4/AD-9。

### H-9 凭据/secret 加密封装与主密钥解析无格式契约
- **构建单元 A**：`platform/crypto`（或 `service/platform`）实现 AES-GCM 加解密，供运行期读写
- **构建单元 B**：`cmd/gitage/migrate` + 可能的 key 轮换/测试工具生成加密值；`config` 解析 master key
- **合规但冲突**：AD-6 只说 "AES-GCM with a master key from config/env"。未定义：密钥字节来源（32 字节原始 / base64 / hex / 任意长度经 HKDF/SHA-256 派生）；nonce 长度与存放位置（密文前缀 vs 单独列）；是否带版本/key id 头（DESIGN 说"预留 key id"）、AAD（是否绑定表名/字段/ID 防密文搬移）；密文编码（BLOB raw 有、API 返回脱敏掩码 `****`/前 4 后 4 / 布尔 hasToken）；master key 缺失或为空时启动失败还是生成临时 key（后者重启后无法解密，AD-9 说必填）；`GITAGE_MASTER_KEY` 与 YAML 同设时优先级；无法解密旧密文（key 变更）时 API 与部署的错误行为（返回 500 还是标记 credential invalid），是否提供重新录入路径。AD-9 未把 master key 与加密细节纳入必需配置说明。`session`/`api_token` 不加密（哈希）与会话 id 熵源未定（低风险但属安全契约）。
- **建议 AD**：在 AD-6 冻结加密信封：`master_key` 为 32 字节（base64/hex 解码规则明确），密钥派生（若允许任意长则 HKDF-SHA256 info=固定串）；密文格式 `v1 || nonce(12) || ciphertext || tag`（或带 key_id 前缀），AAD=表名+列名+行 ID 或明确不绑定；解密失败行为；YAML 与 env 优先级；启动缺失 master key 直接失败；API 脱敏形状（固定 `{"hasToken":true,...}` 或 `"****"`）冻结；migrate 必须调用共享 crypto 函数。将 `security.master_key` 明确列为 AD-9 必需项。

---

## Medium

### M-1 分页、排序、ID 稳定性与列表语义边界
- **构建单元 A**：list handlers（AD-10）；**构建单元 B**：前端列表/分页组件
- **冲突**：AD-10 规定 `page` 1-based、`pageSize`，但默认 pageSize、最大值（如 100）、非法值（`page=0/abc` → 400 还是夹取）、`total` 是过滤后总数、页码越界返回空 items 还是 404、排序参数名与允许值（DESIGN 仅 `sort=updatedAt`）、排序方向、稳定次序（同 updatedAt 时的 tie-breaker）、`/admin/deploy-tasks?status=&page=` 是否强制 `pageSize` 上限均未定。ID：AD-10 说 "opaque strings"，但 `repository_binding.id` 与 `fullName` 在路由中何时使用（`/admin/repositories/:id/hook` 用 id；公开面用 owner/repo/branch）未明确混用规则；deploy task id 是否返回给 webhook/前端；`items` 为空时为 `[]` 而非 `null` 未定。
- **建议 AD**：在 AD-10 补充分页默认/上限/错误处理、排序参数枚举与 tie-breaker、列表排序稳定性、空数组规范、ID 使用约定（内部资源用不可猜测 opaque id，内容身份用 owner/repo/branch）；`pageSize` 超限策略。

### M-2 部署任务幂等、重复 webhook、手动与自动部署交互
- **构建单元 A**：webhook（入队）；**构建单元 B**：deploy worker/API（重试、手动触发）
- **冲突**：Git 平台重投同一 delivery/同一 commit 时 A 是否去重（无去重规则，AD-5 未提）；手动部署与 webhook 同时针对同分支的排队顺序与优先级；已 `success` 任务再次手动触发（新建任务）vs 重试接口；`failed` 任务 `retry` 是否校验仓库仍启用/凭据存在；任务取消（无端点、无状态）在优雅退出时的表现（AD-12 "leaves the task in a resumable state per AD-5"）；同一 commit 重复部署是否允许跳过（幂等优化）——A/B 可各自实现导致测试预期不同。
- **建议 AD**：明确不承诺 webhook delivery 去重（或给出基于 delivery id 的唯一约束）；规定手动部署总是创建新任务；规定重试语义（重新入队同一任务记录，attempt+1，worker 重新 fetch 远端）；明确同 commit 不跳过或可跳过；任务取消/删除无接口则显式声明。

### M-3 Session/API Token 生命周期细节
- **构建单元 A**：`service/auth`（session、token、密码）；**构建单元 B**：middleware + 管理页
- **冲突**：`api_token.token_hash` 算法（SHA-256 无盐 vs HMAC-SHA256 vs bcrypt）与 token 前缀/长度、展示一次明文还是可再次查看（旧 tokens API 返回明文，新安全要求应只显示一次，未写进 AD）；`last_used_at` 每请求更新导致 SQLite 写锁竞争是否允许节流；sessions 清理（过期行删除时机、登出删除、禁用用户立即失效）；滑动续期是每次请求都写还是超过阈值写；OIDC/LDAP 回调路由与开启条件、首次自动建号归属/Collision、local 永远可用（AD-7）；登录失败限流（DESIGN 14）是否绑定 middleware（AD 未列）；bcrypt/argon2 参数未固定导致成本不一致。
- **建议 AD**：明确 token 一次性明文展示与算法（如 SHA-256 hex，前缀 `gitage_pat_`）、last_used 节流；会话清理与禁用用户失效；登录限流归属与参数；外部 provider 回调 URL schema、账号映射规则与 local fallback。

### M-4 路径安全边界：symlink、大小写、Unicode、保留名
- **构建单元 A**：`platform/fs` safe join（AD-11）；**构建单元 B**：deploy 复制/staging 与索引扫描
- **冲突**：AD-11 用 `filepath.Rel` 校验防 `..`，但不防 **projects/ 内符号链接** 逃逸（部署产物中若含 symlink 指向 `/etc`，复制时保留符号链接则读文件逃逸；AD-4/AD-5 未规定 symlink 复制策略：拒绝/解引用/跳过）。Windows 保留名（CON、NUL...）、大小写不敏感目录冲突、尾随点/空格、NFC/NFD 文件名（macOS 上传）、路径长度限制；控制字符/NUL/反斜杠（`\` 在 URL 中为字面量还是分隔符）；隐藏文件判断用 `.` 前缀还是 `filepath.IsHidden`（Windows hidden attribute）；`filepath.Clean` 对 `a/../b` 的规范化是否在拒绝前进行（应拒绝任何 `..` 段而非仅最终路径，旧 FR-2.4 曾是纯前缀校验）。git worktree 内 `.git` 是文件（submodule/worktree）还是目录、submodule 内容是否部署。
- **建议 AD**：AD-11 补充：拒绝任何包含 `..` 段或 NUL 的路径（解码后），symlink 解析后必须仍在根内（或部署复制时禁止/解引用 symlink 并记录），部署忽略 `.git`（任意层级）、拒绝复制指向根外的 symlink；控制字符与反斜杠策略；明确列表/直读对隐藏文件规则。

### M-5 `/healthz` 响应契约与优雅退出/崩溃恢复的步骤边界
- **构建单元 A**：`cmd/gitage` 进程生命周期 + `handler` healthz（AD-12）；**构建单元 B**：部署/运维（health 探测、重启恢复）
- **冲突**：DESIGN 说 healthz 检查 DB ping + 磁盘可写；AD-12 只说暴露 `GET /healthz`，未定响应体/状态码（如 `{"status":"ok"}` 200 vs 503 字段 `checks`）、是否匿名（应匿名）、是否检查 worker/迁移锁。SIGTERM：AD-12 说"waits for the current task step or leaves the task in a resumable state per AD-5"——"current task step"定义未定（每个 git 子命令间？staging 复制中不可中断？）；若正在两步 rename 中被强杀，见 C-4 恢复；HTTP 优雅退出超时时间、是否拒绝新 webhook（应返回 503 还是 200 入队由重启恢复处理——DB 仍可写但 worker 停，入队后可恢复，可接受但需明确）。
- **建议 AD**：冻结 healthz 响应 schema 与 503 条件；规定 shutdown 顺序（停止接受新连接/webhook → stop worker 至安全点 → 关闭 DB），worker 安全点定义（任务步骤级 checkpoint，非中断 rename 窗口），超时后强杀仍依赖启动 reconcile。

### M-6 日志字段、脱敏范围与关敏感信息泄漏面
- **构建单元 A**：logging middleware + `platform/logging`（AD-12）；**构建单元 B**：webhook/Auth/platform/deploy 各 service 业务日志
- **冲突**：AD-12 说请求日志包含 method、path（without secrets）、status、latency；但 Gogs webhook secret 在 **query 参数** `?secret=` 中，auth 回调带 `code/state` token，`?download` 之外 query 可能含 token；"path without secrets"需明确剥离 query 还是仅对已知参数脱敏；请求体日志（payload 含仓库/邮箱/签名）是否记录；`X-Hub-Signature`、`Authorization`、cookie 头过滤；slog 属性键命名（`request_id`、`task_id`、`fullName`）与轮转参数（大小/保留/压缩）只在 DESIGN 有 lumberjack；脱敏掩码格式；错误日志包含 `exec.Command` 参数（token 通过 `-c http.extraHeader=Authorization: Bearer ...` 传入会成为**进程参数**，DESIGN 7.1 允许 `-c http.extraHeader`，但进程参数会被 `ps` 看到，与 FR「不出现进程参数/日志」冲突：若日志打印 args 或 git 错误输出含 URL/header 需脱敏；AD-6 说 token 不写日志，AD-5 说 `exec.Command` 参数数组，platform/git 是否把 args 写 debug 日志未禁止）。`GIT_ASKPASS` 临时脚本权限/清理。
- **建议 AD**：AD-12 冻结日志字段与脱敏规则（query 全剥离或参数白名单；禁止记录 body、签名、Authorization/cookie、git 参数中的 token、`GIT_ASKPASS` 内容；规定 git 凭据注入方式只选 `GIT_ASKPASS`/环境+`-c` 不进 argv 或明确日志禁止打印 argv）；轮转参数默认值；`request_id`/`task_id` 结构字段。

### M-7 前端相对资源改写、`/meta` 配置与旧页面信息（editUrl/repoUrl/about）来源
- **构建单元 A**：`service/content`（生成 repoUrl/editUrl/push/context）；**构建单元 B**：Vue markdown 渲染器与页面模板
- **冲突**：旧 FR-3.1 前端把相对图片路径从 `/projects` 改写为 `/raw`；新 SPA 页面 URL 如何拼 `/raw` 依赖 pageConfig 基准（`path`）、markdown 所在相对路径与 branch 身份编码（含多级分支/特殊字符），A 若在 API 返回已改写 HTML/路径 vs B 在前端改写未定（AD-8 只说前端 markdown-it 渲染，未规定资源 URL 解析规则：相对图 `./img.png`、`/img.png` 绝对路径、`../`、带 query/fragment、`data:` 外链是否拦截）。`editUrl`/`repoUrl` 依赖平台凭据 base_url、`html_url`、分支名，AD-4 说这些派生自文件系统 + push；旧 FR-1.13 用 git remote；新系统若靠 push payload `repository.html_url`（旧 payload 有），缺失时回退规则与前端是否静默隐藏按钮未定。旧 `/misc/about/`（FR-5.5 依赖清单）新 `/about` 数据来源（构建元数据、Go/前端版本）未在 AD 定义，A/B 可各造。`/api/v1/meta` 是否提供 `publicUrl` 给前端拼 `/raw` 绝对地址（kkFileView 需要）。
- **建议 AD**：AD-8/Consistency 补 frontend 约定：markdown 内相对资源 URL 一律按"文档文件所在目录的相对路径"解析并映射为 `/raw/<encoded fullName>/<path>`（给出算法与编码规则），禁止依赖后端 HTML 改写；API 返回 `repoUrl`/`editUrl` 字段（或提供 ruletemplate）与缺失回退；`/about` 与 `/meta` 数据来源冻结（构建期 git commit、版本号等）。见构建信息要求（若后续接入）。

---

## Low

### L-1 时间/空值/可选字段的序列化细节
- **构建单元**：model → handler（序列化）vs 前端 API 层
- **冲突**：RFC3339 UTC 是否允许 `Z` 与 `+00:00` 混用、是否带毫秒、数据库时间（SQLite TEXT 格式 ISO8601 带 T/无 T/本地时区）与 API 输出是否同一解析；`null` vs 省略字段；空字符串；数值 `size` 是否 64 位整数安全（前端 TS number 精度，大文件 >2^53 不现实但可约定）；bool 字段命名（`enabled`、`isImage`、`isSvg` vs `previewable`）。
- **建议 AD**：规定 API 时间格式为 `time.RFC3339`（秒级或毫秒级固定）UTC `Z` 结尾，DB 存 UTC epoch 或规范字符串二选一；可选字段统一 `null` 或省略策略；`isImage`/`isSvg` 是否保留（与 `previewType` 冗余）。

### L-2 `fullName` 在 URL 与 API 中的重复表示与 plural/kebab 命名
- **构建单元**：handler 路由命名 vs 前端 client 路径
- **冲突**：AD-10/Consistency 说 "API paths plural kebab/lowercase"，DESIGN 给出 `/api/v1/users/:user/projects`、`/deploy-tasks`、`/admin/credentials`；未明确 `/admin` 前缀是否所有管理接口统一、是否用 `/api/v1/projects` 同时承担匿名列表与管理员操作（如 deploy）；`/api/v1/auth/me` 与 `/api/v1/admin/config` 的命名。前端 client 可依 DESIGN 硬编码、后端可改为 `/api/v1/repositories` 等。
- **建议 AD**：列出 MVP 端点路径表（即便 schema Deferred），声明端点命名规则与 HDL 层的 `/admin` 前缀语义；或规定 OpenAPI/路由清单为既有契约不可单方面改。

### L-3 构建/版本信息与 `/about` 数据来源
- **构建单元**：`cmd/gitage` 构建注入 + 前端 AboutView
- **冲突**：旧 `/misc/about/` 列依赖；新 `/about` 展示什么（Go 版本、前端版本、git commit、构建时间）未定；前端版本从 `/meta` 还是注入构建常量；若后续需要 git build info（全局规则），AD-12 未预留。
- **建议 AD**：约定构建期注入版本/commit/buildTime 并在启动日志与 `/api/v1/meta`（或 `/about` 专用端点）暴露字段名；声明 `/about` 数据来源。

---

## 附录：建议在冻结前补齐的最小 AD 清单（按优先级）

1. **AD-13 身份与路径编码**：`fullName` 编码、多级 branch/namespace、tag 目录、URL 编码函数（C-1、H-7、H-4）。
2. **AD-14 API DTO 与错误码契约**：共享子结构字段表、错误码表、`/hook` 与 `/raw` 响应矩阵、分页/排序默认值（C-2、H-2、M-1）。
3. **AD-15 文件响应双轨**：`/raw` 原始字节 vs API 文本转换、Range/ETag/Disposition/目录与 404、隐藏/内部文件可访问矩阵（C-3）。
4. **AD-5 修订**：锁粒度统一按 repo、队列合并/顺序、字段所有者、崩溃安全 swap + 启动 reconcile、手动部署/重试/deploy-status 语义（C-4、M-2）。
5. **AD-4 修订**：缓存归属与 generation 版本、全局列表索引失效、部署中读取行为、file-info 缓存键（C-5）。
6. **AD-1 修订**：路由优先级表、尾斜杠 301 规则、旧文件 URL 分流、`/assets` 404、未知 SPA 状态码（C-6）。
7. **AD-6 修订**：config 权威/阶段、平台事件适配表、Gogs secret、唯一键/多平台、加密信封、master key（C-7、H-7、H-9）。
8. **AD-9 修订**：migrate 离线假设、字段映射、初始绑定状态、与运行期扫描共享的目录合法性与内部目录清单（H-8）。
9. **AD-8 修订**：完整 extension→previewType 表、携带位置、kkFileView URL 公式、`/meta` schema（H-3）。
10. **AD-2/AD-7 修订**：单一 CSRF 机制、cookie/会话细节、匿名端点表、401/403 语义（H-1、M-3）。
11. **AD-11 修订**：路径规范化顺序、symlink/Unicode/隐藏文件细则（M-4）。
12. **AD-12 修订**：healthz schema、shutdown/worker 安全点、日志脱敏与轮转（M-5、M-6）。
