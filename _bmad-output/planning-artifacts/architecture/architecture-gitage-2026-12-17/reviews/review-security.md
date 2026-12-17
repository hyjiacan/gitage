# 安全评审报告 — Gitage Rewrite（Go + Gin / Vue 3）

- **评审对象**：`ARCHITECTURE-SPINE.md`（主）、`DESIGN.md`（辅）
- **需求基线**：`_bmad-output/planning-artifacts/requirements-spec.md` §4.1 安全问题清单（及 §3、§5 相关约束）
- **评审视角**：安全（威胁建模 + 不变量完备性）
- **日期**：2026-12-17
- **评审人**：安全评审子代理（只读评审）

---

## 0. 结论（Verdict）

**Changes required（需修订后通过）**。

架构骨架（AD-1 ~ AD-12）已经覆盖了需求基线 §4.1 的大部分"显性"风险方向：去掉了硬编码 Git 凭据、参数化 `exec.Command`、`filepath.Rel` 路径校验、Webhook 强验签、凭据 AES-GCM 加密、管理接口鉴权、移除开放代理、错误脱敏等，方向正确。但**大量关键安全约束停留在 DESIGN 的"清单/可选项"层（如 CSP 可选、限流只在 §14），没有上升到 SPINE 不变量**；同时存在 **2 项 Critical 级遗漏**（同源主动内容 XSS、Git 凭据注入方式自相矛盾）和多处 High 级缺口（Webhook fail-open 开关、主密钥轮换/失败关闭、符号链接与 Windows 路径、CSRF/CORS、kkFileView URL 约束、日志/错误脱敏边界）。

若按当前 SPINE 直接进入实现，可能出现：管理员会话被仓库内容 XSS 接管、PAT 出现在进程参数中、`require_secret: false` 导致无验签部署、主密钥无法轮换、符号链接越界读取等可被利用的安全缺陷。

---

## 1. 需求基线 §4.1 覆盖对照

| # | 现状风险（requirements-spec §4.1） | SPINE / DESIGN 对应 | 覆盖评价 |
|---|---|---|---|
| 1 | `/hook/` 无验签/去重；`clone_url`/分支/目录名由载荷决定可克隆任意仓库 | AD-6 强验签；AD-5 参数化 git | **部分**：缺去重、缺"禁止使用载荷 URL/分支直接拼路径"的显式不变量、Gogs 弱校验无补偿、`require_secret` 可关 |
| 2 | 默认 Git 凭据硬编码且注入 URL | AD-6 无硬编码、加密存储；AD-9 迁移 | **部分**：DESIGN §7.1 仍允许 `-c http.extraHeader` 命令行传 Token（见 H2） |
| 3 | `/manage/`、`/api/tokens/*` 无鉴权；Token 明文存储/返回 | AD-2、AD-4、AD-7；DESIGN §6.2 | **基本覆盖**：缺默认拒绝的公开接口白名单、初始管理员 fail-closed、会话/Token 存储细节 |
| 4 | `/proxy` 开放代理（SSRF）、双重解码、无超时 | AD-1 路由归属移除；AD-6 平台 API | **隐含覆盖**：SPINE 未明文禁止开放代理与用户可控出站 URL；出站超时/重定向未入不变量 |
| 5 | 路径越权用 `startsWith` 前缀；cache key 可穿越 | AD-11 `filepath.Rel` 无 `..` | **不完整**：缺符号链接、Windows 大小写/保留名/ADS、编码分隔符、保留目录（`.staging`/`#pending#`/`.git`） |
| 6 | 500 暴露 `err.stack`；503 原始 HTML | AD-10 错误信封；AD-12 日志 | **部分**：缺"生产响应绝不包含堆栈/内部路径/上游错误体"的显式不变量；`deploy_task.error` 存 git 原始 stderr 风险 |
| 7 | shell 命令字符串拼接（命令注入） | AD-5 `exec.Command` 参数数组 | **基本覆盖**：缺 ref/branch 选项注入（`--` 开头）与 `--` 终止符、`GIT_TERMINAL_PROMPT=0` |
| 8 | 缺口令硬编码、Token 双实例不同步、`#pending#` 当用户目录 | AD-4 不用 `#pending#`；AD-9 迁移；AD-7 密码哈希 | **部分**：旧 `projects/` 磁盘上仍可能残留 `#pending#`/`.git`（样本 `projects.tar` 已证实），需明确扫描/访问排除 |
| 新增 | XSS（Markdown/Vue/`/raw` 内容）、CSP/安全头、CSRF/CORS、OIDC/LDAP、kkFileView、限流/超时、主密钥轮换 | DESIGN §14 零散提及 | **缺失**：绝大多数未写入 SPINE 不变量 |

---

## 2. Critical

### C1. `/raw` 同源主动内容导致存储型 XSS，可接管管理员会话

**证据**
- AD-1：`/raw/:user/:project/:branch/**` 直接提供仓库原始字节；AD-8：`svg` 原生渲染；AD-11：文件响应仅约定 `Content-Type`/`Content-Disposition`/`Range`/`ETag`，**没有任何主动内容隔离或 CSP 约束**。
- DESIGN §8.4：`svg` 为"内嵌/`<img>`"；`markdown` 走 markdown-it + mermaid；DESIGN §14 仅写"CSP 可选"。
- AD-12 无安全响应头不变量；SPINE 通篇无 CSP / `X-Content-Type-Options` / `X-Frame-Options`。
- AD-2 的 CSRF 方案是 `X-Requested-With` 头。同源脚本可自由附带该头发起 `fetch`，因此 **同源 XSS 可完全绕过 CSRF 防护**，且管理会话 Cookie（HttpOnly）自动携带。

**攻击路径**
1. 拥有任意仓库推送权限的人员（或已被攻陷的上游仓库）提交 `evil.svg` / `evil.html` / `evil.xml` / `gitage.config.json` 中无害路径下的 HTML 文件。
2. 部署到 `/raw/<owner>/<repo>/<branch>/evil.svg`，响应 `Content-Type: image/svg+xml` 且与 Gitage 同源。
3. 管理员在浏览器直接打开该 `/raw` 地址（如在文件浏览页新窗口预览、被诱导点击、或 SPA 中 `<iframe>`/`v-html` 加载），SVG 内脚本在 Gitage 源执行，读取 `/api/v1/auth/me`、创建管理员 Token、修改凭据/仓库绑定（`X-Requested-With` 由脚本自行设置）。
4. Markdown 同理：markdown-it 若开启 raw HTML、mermaid 未设 `securityLevel: 'strict'`、或 Vue 用 `v-html` 渲染未净化 HTML，均可触发同源 XSS。

**建议（必须上升为 SPINE 不变量）**
- 所有用户可控内容（`/raw/**`、`/api/v1/.../file?mode=raw`）按 "active content" 分类处理：
  - `text/html`、`application/xhtml+xml`、`image/svg+xml`、`text/xml`、`application/xml`、JS/CSS 等，要么走**独立无 Cookie 的内容源**（如 `content.<domain>` 或独立端口/沙箱域），要么强制 `Content-Disposition: attachment` + `X-Content-Type-Options: nosniff`，绝不在带会话的 Gitage 源内联执行。
  - 即使是"仅下载"类型，也始终附加 `X-Content-Type-Options: nosniff`。
- 创建 SPA 响应安全头不变量：`Content-Security-Policy`（至少 `default-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'self'`，按 Element Plus/Vite 需要最小化 `style-src`）、`X-Frame-Options`/`frame-ancestors`、`Referrer-Policy: same-origin`、HTTPS 下的 `Strict-Transport-Security`。
- 前端渲染不变量：默认禁止 `v-html`；Markdown 关闭原始 HTML 或经白名单净化（DOMPurify）；链接强制 `rel="noopener noreferrer"` 并拦截 `javascript:`/`data:text/html`；mermaid 固定 `securityLevel: 'strict'`；SVG 预览只能用 `<img>`/沙箱 iframe/blob，禁止内联注入 DOM。
- 验收测试必须包含恶意 SVG/HTML/Markdown 用例，断言不会在应用源执行脚本、会话不可被读取。

### C2. Git 凭据注入方式在 DESIGN 中自相矛盾，`-c http.extraHeader` 会泄露 Token 到进程参数

**证据**
- DESIGN §7.1 第 3 点原文："通过 git CLI 的 `-c http.extraHeader=Authorization: ...` 或临时 `GIT_ASKPASS` 环境注入（**避免 token 出现在 URL / 进程参数 / 日志**）"。
- `git -c http.extraHeader=Authorization: Bearer <PAT> ...` 中的 `-c` 值是**命令行参数**，在同机进程列表、`/proc/<pid>/cmdline`、审计/监控、崩溃转储中可见，与括号内目标直接冲突。
- AD-5 只写 `exec.Command` 参数数组；AD-6 只写"加密存储/不写日志"，未禁止 `-c` 传凭据，也未规定 clone URL 必须无凭据、不得由载荷决定。

**风险**
- 任何能列出进程的本地用户可窃取平台 PAT（通常具备仓库读写 + hooks 权限），进而篡改仓库或在 Gitea/GitLab 横向移动。
- 若后续实现顺手用 `git remote set-url origin https://<token>@host/...`，Token 会永久落入 `repos/.../.git/config`，并可能出现在 `git` stderr、`deploy_task.error` 与日志中。

**建议**
- 删除 `-c http.extraHeader=...` 作为可选方案；固定为：
  - 通过 `GIT_CONFIG_COUNT` / `GIT_CONFIG_KEY_0=http.extraHeader` / `GIT_CONFIG_VALUE_0=Authorization: ...` 环境变量注入（不进入 argv），或私有的 `GIT_ASKPASS` 临时脚本（目录/文件 0700/0600、每次任务生成、结束后删除、不写入日志）。
  - 远端 URL 仅由 `credential.base_url + owner + repo` 服务端拼装且**不含 userinfo**；每次命令显式 `GIT_TERMINAL_PROMPT=0`、`GIT_ASKPASS` 可控，禁用 credential helper 落盘（`-c credential.helper=` 可用，因为不含秘密）。
  - 设置 `GIT_TRACE*`/`GIT_CURL_VERBOSE` 默认关闭。
- 写入不变量：**任何凭据不得出现在 argv、URL、`.git/config`、日志、`deploy_task.error`、API 响应中**；持久化错误信息前对已知 secret 做替换/脱敏。
- 同时约束：clone/fetch 目标必须与绑定的 `platform_credential.base_url` 同源（host/scheme/port），不得跟随由 payload 提供的 `clone_url`/`repository.full_name` 之外的地址，防止把 Token 发送到攻击者主机。

---

## 3. High

### H1. Webhook 验签存在可关闭开关与缺失的"先验签后信任"边界

**证据**
- 需求 FR-6.2 要求"强校验、校验失败拒绝部署"，AD-6 也写 "invalid or unknown requests are rejected with 401/403 and never enqueued"；但 DESIGN §11 配置示例保留 `webhook.require_secret: true`，AD-9 又写"配置包含 webhook verification mode"。
- SPINE AD-6 未规定：对原始请求体（字节）验签、HMAC 常量时间比较细节、delivery 去重、载荷大小上限、未知仓库/签名失败统一错误、平台事件头与绑定平台一致性校验。
- DESIGN §7.3 提到常量时间比较，但未进入 SPINE；去重与大小限制仅在 DESIGN §14 一句话。

**风险**
- 配置误设为 `require_secret: false` 时，任何能访问 `/hook/` 的人均可伪造推送（回归 §4.1 #1）。
- 攻击者同时发送 `x-github-event` 与 `x-gitea-event` 等多头，若按"第一个匹配头"识别（旧 `hook.js:8-20` 正是遍历 Gitea/Gogs/GitLab/GitHub），可能用 A 平台绑定的 secret 与 B 平台事件头/载荷混淆；必须按绑定平台选择校验器。
- 无 delivery 去重：同一合法 webhook 重放/平台重试可无限入队，放大部署 DoS，并可能把旧事件误当新事件处理。
- Webhook 体无上限，攻击者在验签前即可用大 body 消耗内存。

**建议**
- 不变量：`POST /hook/` **始终**在验签通过后才允许进入业务处理/入队；不存在"跳过验签"的生产模式；如提供开发开关，必须显式 `--insecure-dev-webhook` + 仅绑定 loopback + 启动日志 WARN，且默认拒绝启动。
- 流程固定为：限制 body 大小（如 1–5 MB，`http.MaxBytesReader`，读取上限后再解析）→ 识别平台事件头并定位绑定 → 选择绑定平台对应的校验器 → 对**原始 body 字节**做校验（Gitea/GitHub 仅接受 HMAC-SHA256 头，不接受 SHA1；GitLab `X-Gitlab-Token`；Gogs query secret；均常量时间比较）→ 校验载荷中仓库标识与绑定一致 → 校验事件/分支 → 按 `X-*-Delivery` + 仓库/commit 去重（短 TTL）→ 入队。
- 明确"仓库 URL、owner/repo/branch 解析后的路径分量只能来自服务端绑定与经校验的 ref，禁止把 payload 中任意 URL/目录串写入文件系统路径"。
- 验签失败返回统一 401/403（不区分"仓库不存在/secret 不匹配/事件头不对"），并且不记录 secret。

### H2. Webhook 载荷信任与路径注入未约束（旧"克隆任意仓库"风险的残余）

**证据**
- AD-6 描述"matched to a repository binding"但未说明匹配后如何验证 `repository.full_name`/`project.id` 与绑定一致；AD-5 Step 4 写 `gitage.push.json` 到工作区，DESIGN §7.4 用 `<branch>` 拼 `repos/<owner>/<repo>/<branch>` 和 `projects/<owner>/<repo>/<branch>`。
- AD-11 仅约束"用户提供的路径段或相对路径相对根解析"；未明确 Webhook 的 `owner`/`repo`/`branch`/`ref`/`after` 也属于不可信输入，且需经过与 API 相同的标识符校验。
- DESIGN §7.3 第 4 点仅说修复多级分支 `split('/')[2]`，未规定 branch 合法性（如 `..`、`\`、`:`、`/` 以外非法字符、以 `-` 开头）。

**风险**
- 恶意/被篡改载荷（或合法 secret 持有者推送恶意分支名）可能导致 `branch` 含 `..`/分隔符/Windows 保留名，写入 `repos/` 或 `projects/` 越界，或在 Windows 上大小写碰撞覆盖其它仓库产物。
- 若实现以载荷里的 `repository.clone_url` 作为 clone 源（旧 `deploy.js` 直接使用了 `clone_url`），配合 H/C2 的凭据注入，可能把 PAT 发往攻击者主机，或克隆任意仓库（SSRF/凭据外泄）。

**建议**
- 不变量：绑定解析与仓库身份确认必须使用"服务端 binding 记录的 `(platform, owner, repo)` 与 credential 的 `base_url`"；载荷中的 URL 字段仅作展示/写入 `gitage.push.json`（且不得包含凭据），**绝不作为 git 远端或 HTTP 请求目标**。
- 定义统一 `SafeIdentifier`：`owner/repo/branch` 必须匹配平台允许的正则，拒绝 `.`、`..`、路径分隔符、控制字符、NUL、尾部点/空格、Windows 保留名、`#pending#`、`.staging`、`.git` 等；branch 额外通过 `git check-ref-format --branch` 或等价检查并拒绝以 `-` 开头；`commit_after` 校验为 40/64 位 hex 或完整 SHA；git 调用显式 `--`。

### H3. Gogs 弱校验（URL secret）缺少补偿控制与日志脱敏不变量

**证据**
- AD-6 将 Gogs 定为 "Gogs URL secret"；DESIGN §7.3 用 query `secret` 比较。需求 §4.1 与 DESIGN §14 虽提及安全清单，但 AD-12 只说 "Request logs include method, path (without secrets)"，未明确 query 中 secret 的脱敏；反向代理/接入日志（不在应用控制内）天然记录 query。
- 无 Gogs 特殊风险说明、无 secret 熵/长度/轮换要求、无"禁止把 query secret 回显到错误/重定向"的约束。

**风险**
- URL secret 易经访问日志、代理日志、Referer（若页面链出）、浏览器历史、链路监控泄露；拿到后即可伪造 Gogs 推送。
- Gogs 无 HMAC，无法保证 body 完整性/来源认证，重放无门槛。

**建议**
- 在 SPINE 明确：Gogs 属于降级 assurance，必须 (a) secret 高熵（≥32 字节随机）且可轮换，(b) 应用日志/错误/审计中**任何 query string 值一律不记录或显式脱敏**（不仅 `secret`，还包括 `code`/`state`/`token` 等），(c) 建议部署侧对该路径限制来源 IP 或置于可信反代后，(d) 必须校验 payload 仓库/事件/ref 与绑定一致（H1/H2），(e) 校验失败不泄露具体原因。
- 文档化残余风险；若运行环境可选，优先推荐 Gitea/GitLab/GitHub HMAC。

### H4. 主密钥生命周期、失败关闭与轮换缺失

**证据**
- AD-6："AES-GCM with a master key from config/env"；DESIGN §7.1："密钥不可频繁轮换（预留 key id）"；DESIGN §11 `security.master_key: ""`（注释"必填"）；无 key 版本、无轮换命令、无 AAD、无失败关闭行为。
- AD-9/AD-4 没有任何"主密钥缺失/格式错误时拒绝启动"的不变量；`gitage migrate` 也需要加密写入。

**风险**
- 配置空/占位值时若进程生成临时随机密钥，重启后凭据与 webhook secret 全部不可解密（或更糟：出现明文/弱密钥回退路径）。
- 无法轮换：主密钥一旦泄露只能逐个重录凭据；无 key id 时多密钥并存不可行。
- 缺少 AAD 时，攻击者若获得 DB 写权限可将 A 仓库密文复制到 B 仓库/凭据行（密文替换），造成跨仓库 secret 混淆。
- 备份/权限：`config.yaml` 可能被提交进仓库或权限过宽（DESIGN §13 要求备份 config.yaml，含 master_key 风险未提）。

**建议**
- SPINE 增加不变量：
  - 主密钥必须为 32 字节（base64/hex 编码校验）；缺失、空串、示例占位值时**拒绝启动**（fail-closed）；不以硬编码默认值、不以临时随机密钥静默降级；需要显式 `gitage keygen`。
  - 密文格式包含 `key_id` + nonce + ciphertext，AES-GCM 附加数据（AAD）绑定实体类型与 ID（如 `credential:<id>` / `repo:<id>:webhook_secret`）；nonce 每次加密随机唯一。
  - 支持多密钥（当前主密钥 + 旧密钥环）解密与 `gitage rotate-key` 事务性重加密；删除旧密钥前确认全部重加密。
  - 主密钥不得写入日志/错误/API；`/api/v1/admin/config` 仅返回脱敏状态（是否已配置、key id）；配置文件权限建议 0600，环境变量优先。
- 迁移工具在无主密钥时不得把明文写入临时文件或 DB，必须先生成/提供密钥。

### H5. 路径安全不变量不完整：符号链接、Windows 语义、保留目录

**证据**
- AD-11 仅覆盖 `filepath.Rel` 拒绝 `..` 与字符串前缀；AD-5 复制工作区树到 staging 时未说明符号链接策略；AD-1 `/raw` 目录请求可返回 `index.html` 或 302；AD-4 说不用 `#pending#` 但未约束磁盘上历史残留（样本 `projects.tar` 有 `.git`、`#pending#`，requirements §4.3 亦证实）。
- DESIGN §5.3 隐藏文件策略未定；DESIGN §14 说禁止访问 `repos/`、`.git`、`data/`，未进入 SPINE。

**风险**
- Git 仓库可包含符号链接（mode `120000`）。若 staging 复制跟随符号链接，可把 `data/gitage.db`、`config.yaml`、`repos/` 甚至 `/etc/passwd` 内容复制进产物；若保留符号链接，`/raw` 与 `/api/v1/file` 读取时若跟随，则任意文件读。Windows 上还需考虑 junction/reparse point。
- Windows 大小写不敏感：`Owner/Repo` 与 `owner/repo` 指向同一目录，导致身份混淆、索引重复、权限/绑定错配；保留名（`CON`、`NUL`、`AUX`、`COM1`）、尾部点/空格、NTFS ADS（`file.txt::$DATA`）可绕过校验或导致非预期文件。
- 保留顶层目录：`/raw/.staging/...`、`/raw/#pending#/...`、`/raw/<user>/.git/...` 若路由/校验不排除，会暴露内部暂存或 git 元数据；遗留 `projects/` 中的 `.git` 目录可泄露仓库配置/历史，甚至若 `.git/config` 含凭据则更严重。
- 编码绕过：URL 双重解码、`%2f`/`%5c`、反斜杠、NUL、Unicode 规范化（NFC/NFD）差异。
- SPA fallback 与 `/raw` 边界：AD-1 写"其他非 API、非文件路径 fallback 到 index.html"，但未明确 `/raw/**`、`/assets/**`、`/hook/` 绝不 fallback；`/assets` 下穿越应 404。

**建议**
- 不变量：
  - 解析路径时先对原始 URL 路径做**恰好一次**解码，拒绝含 NUL、反斜杠（统一拒绝 `\`）、编码后的分隔符/`..` 段；按平台规范化后验证每个段；使用 `Lstat`/`O_NOFOLLOW`（Windows 检查 reparse point），解析后 `EvalSymlinks` 仍在根内；**部署复制阶段默认拒绝或跳过符号链接、硬链接、设备文件**，并在迁移报告中列出遗留符号链接。
  - 禁止 `projects/` 下任何层级的 `.git`（目录或文件）、`projects/.staging`、`#pending#`、隐藏内部目录（`.` 开头）被索引或通过任何端点访问；顶层保留名（`#pending#`、`.staging`、`data`、`repos`）不可作为 `owner/repo/branch`。
  - 身份标识（owner/repo/branch）规范化后拒绝 Windows 保留名/尾部点空格/非法字符；在 Windows 上检测大小写折叠冲突并拒绝/告警，索引查找使用规范化键。
  - 文件端点（`/raw/**`、`/api/v1/**/file`）对非法/不存在路径返回 404，**绝不**回落到 SPA `index.html`；`/assets/**` 使用 `embed.FS` 安全读取并拒绝 `..`；`/hook/` 非 POST 返回 405 不 fallback。
  - 可在路径校验中显式校验配置根目录（`project_root`/`data_dir`/`checkout_root`）不得互相嵌套或相等，`data/` 永不位于被服务根内。

### H6. CSRF / 会话 / 管理鉴权在 SPINE 层约束偏弱

**证据**
- AD-2：`SameSite=Lax` + "`X-Requested-With` header (or equivalent CSRF token)"；未规定 CORS 策略；未规定 Session 固定/轮换/存储哈希/`Secure` 强制；未规定登录限流、初始管理员失败关闭、Token 校验细节。
- DESIGN §6.2 提到 Origin/Referer 校验允许 `PUBLIC_URL`、会话 7 天滑动；但未进 SPINE，且 `session.id` 直接作为主键存储（DESIGN §4）。
- AD-7 只写"password hashed with bcrypt/argon2"，无参数/盐/重哈希；"local auth is always available as fallback"。

**风险**
- `SameSite=Lax` 不防同站子域或同源 XSS（C1），`X-Requested-With` 若不是强制同源校验/预检，且若服务端存在宽松 CORS（如反射 Origin + `Allow-Credentials: true`），跨源可携带 Cookie 发起写操作。
- 无会话 ID 登录后轮换 → 会话固定；DB 泄露会话 ID 即会话劫持；`Secure` 可配置为 false 且生产误配导致 Cookie 明文传输。
- 初始管理员若采用固定默认账号/密码（旧系统有硬编码传统），或零用户时管理接口默认放行，将直接失守。
- 登录端点无限流 → 口令爆破；Bearer Token 比较非常量时间/可枚举/可放 URL。
- 密码若用 bcrypt 低 cost 或未强制 argon2id 参数，离线破解成本低。

**建议**
- 不变量细化：
  - 浏览器写操作：除 `X-Requested-With` 外，强制校验 `Origin`（或 `Referer`）与 `PUBLIC_URL` 同源；CSRF 机制应按会话绑定（双提交 token 或签名 token），不回退为仅静态头；默认拒绝跨源 `CORS`（不发送 `Access-Control-Allow-Origin`），若需开发代理则同源代理。
  - 会话：登录成功轮换 session ID；Cookie 名可用 `__Host-gitage_session`，生产 `PUBLIC_URL` 为 https 时强制 `Secure`；DB 只存 session token 哈希；提供闲置/绝对过期与"登出即失效"；风险事件（改密/轮换 key）可失效全部会话。
  - 初始管理员：无固定默认口令；由 CLI/环境变量显式初始化或生成高熵随机密码仅输出一次并强制首登修改；无可用管理员时管理端点 fail-closed（401/503），绝不匿名放行。
  - 登录限流（按账号+IP，带退避）、失败响应统一；Bearer 仅从 `Authorization` 头读取，禁止 query；Token 高熵生成（`gitage_pat_` 前缀 + ≥256bit 随机）、仅存哈希、常量时间比较、可吊销/过期、记录 last_used；Token 与 Cookie 互不自动升级权限。
  - 口令哈希固定 argon2id（明确 memory/time/parallelism 参数）或 bcrypt cost ≥ 12；每口令随机盐；登录成功发现参数过旧则后台重哈希；禁止空口令与过短口令。

### H7. kkFileView iframe / URL 构造缺少 SSRF 与 iframe 沙箱不变量

**证据**
- AD-8：`office` 通过 iframe 指向配置的 `KK_FILE_VIEW`，前端用 base64 拼 URL；AD-1 `/raw` 原始字节供 kkFileView；DESIGN §9：`<kkBase>/onlinePreview?url=<base64(encodeURI(fullRawUrl))>`；SPINE Deferred 将"kkFileView 的 auth/network 配置"留到后续。
- 无约束 iframe `sandbox`、`referrerpolicy`、是否允许同源、`fullRawUrl` 的来源（是否用 `window.location.origin`/Host 头）、kkFileView 是否能被诱导抓取任意 URL。

**风险**
- `fullRawUrl` 若由浏览器当前 `Host` 拼接，可被 Host 头投毒影响（或与 `PUBLIC_URL` 不一致导致内网地址泄露/SSRF 目标偏移）。
- 攻击者可构造/篡改前端参数，让 kkFileView 的 `onlinePreview?url=` 指向任意 URL（kkFileView 侧可能发起服务端请求 → SSRF 跳板，尤其 kkFileView 位于内网可访问元数据/管理面）。若前端允许任意预览 URL，该风险放大。
- kkFileView 若与 Gitage 同源（反代子路径），或 iframe 未加 `sandbox`，预览内容可能访问父页面/同源 API；Office 内容本身可能含宏/外链，渲染服务侧需隔离。
- 未配置时降级 download 已有，良好。

**建议**
- 不变量：
  - 预览 URL 由后端基于 `PUBLIC_URL` + 已校验的项目相对路径生成（或返回规范化路径由前端拼到固定 `PUBLIC_URL`），不得使用请求 `Host`；仅允许指向 `/raw/<owner>/<repo>/<branch>/<合法 relative path>` 且文件属于已发布产物。
  - 前端 iframe 固定 `sandbox`（按 kkFileView 实际需要最小化 `allow-scripts allow-same-origin` 谨慎选择；若 kkFileView 跨源，绝不与 Gitage 同源）、`referrerpolicy="no-referrer"`、显式 `allow` 最小化；与 Gitage 不同源部署（推荐独立子域/端口）。
  - 若 kkFileView 支持部署侧鉴权/网络 ACL，作为必选运维约束写入文档；至少限制其出网仅到 `PUBLIC_URL`，避免其成为开放 SSRF。
  - `/proxy` 明确不存在；任何后端出站请求（平台 API、OIDC 发现、LDAP、连接测试）不得接受用户可控 URL 或跟随跨域重定向携带凭据，且设连接/读取超时与响应体上限。

### H8. 日志与错误信息脱敏边界不足

**证据**
- AD-12："Request logs include method, path (without secrets), status, latency. Tokens, webhook secrets, passwords, and authorization headers are never logged."
- AD-10 只说错误信封有 `code/message/details`，"Prevents: leaked internal errors"，未规定 message/details 内容禁止项；DESIGN §7.4/§7.5 将 git 命令错误/解析异常写入 `deploy_task.error`；DESIGN §14 仅一句"生产环境不暴露堆栈/内部路径"。

**风险**
- "path (without secrets)" 未覆盖 query string（Gogs `?secret=`、OIDC `code`/`state`、可能的错误重定向参数）；若实现按完整 `RequestURI` 记录即泄露。
- Git 错误/平台 API 响应可能包含带凭据的 URL（尤其若违反 C2 时）、内部主机名、仓库路径；`deploy_task.error` 经管理 API/前端展示，可能外泄。
- 认证/授权错误若区分"用户不存在/密码错误/Token 无效"可被枚举。
- 详细 `details` 若包含 SQL/路径/上游响应体，会帮助攻击者。

**建议**
- 不变量：
  - 日志记录使用结构化字段并白名单化；URL 仅记录 scheme/host/path，**query 一律不记录或按键名脱敏**；显式过滤 `Authorization`、`Cookie`、`Set-Cookie`、`X-Gitlab-Token`、`X-Gitea-Signature`、`X-Hub-Signature-256`、`password`、`token`、`secret`、`code`、`state`、`client_secret`、`bind_password`、`master_key`。
  - 生产错误响应绝不包含堆栈、文件系统路径、SQL 语句、上游响应体、内部 IP；统一 `INTERNAL_ERROR` + 请求 ID；仅服务端日志记录受控细节且同样脱敏。
  - `deploy_task.error` 存"分类 + 脱敏摘要"（保留排查所需的不含 secret 的 stderr 摘录），敏感串（PAT/secret/Authorization/URL userinfo）在落库前擦除；管理 API 返回前再脱敏。
  - 认证失败（登录/Token/会话）统一响应，不区分用户是否存在；Webhook 校验失败统一 401/403；`/healthz` 不返回路径/版本/凭据配置细节。

---

## 4. Medium

### M1. 匿名只读边界缺少"默认拒绝 + 公开白名单"不变量

**证据**
- AD-7："Read access to SPA pages, `/raw/**`, and `POST /hook/` is anonymous. All `/api/v1` endpoints that mutate state or expose admin data ... require auth."
- DESIGN §5.2 列出了公开读取与管理员接口，但 SPINE 用"mutate state or expose admin data"这种主观判断，未固化默认策略；`/api/v1/projects/.../deploy-status` 公开；`gitage.push.json` 原样返回（AD-10）。
- `/api/v1/admin/config` 返回有效配置（脱敏），`/api/v1/admin/credentials` 等属 admin。

**风险**
- 新加端点时判断偏差 → 匿名可读部署任务（含 error/凭据相关 URL）、仓库绑定、配置、Token 元数据。
- `gitage.push.json` 原样返回可能包含推送者邮箱/姓名（PII）或历史遗留的 `repository.clone_url`（若旧版曾写入带凭据 URL）——虽然旧版 deploy 写入的是原始 payload，通常不含凭据，但无法保证历史数据安全；私有仓库元数据也可能通过公开列表泄露（本系统定位内网匿名只读，需明确边界）。
- `deploy-status` 公开可能暴露任务错误/commit 信息。

**建议**
- 不变量：`/api/v1/admin/**` 及所有非 GET/HEAD 的 `/api/v1/**`（除登录/登出/回调等认证端点）默认必须认证；公开读端点采用**显式声明的白名单**（meta、projects/tree/catalog/file raw、users），新增端点默认受保护（fail-closed）。公开响应 DTO 白名单字段，不直接透传数据库行/内部错误/配置对象；`gitage.push.json` 返回前过滤或脱敏潜在凭据字段（如 URL userinfo）且确保写入时不含注入凭据；`deploy-status` 仅返回状态与公开 commit 元数据，不含 error 细节。
- 匿名文件端点与公开列表不暴露 `projects/.staging`、`#pending#`、隐藏内部文件、`.git`。

### M2. 请求限制、超时与限流未进入 SPINE

**证据**
- AD-10 只规定 API 请求体有大小限制；AD-5/AD-6/AD-12 无 HTTP 超时、header 大小、`/hook/` body 上限、登录/管理接口/Webhook 限流、部署队列容量与合并；DESIGN §14 提了一句"请求体大小限制、超时、登录限流"，但非约束。

**风险**
- Slowloris/大 header/大 body 耗尽连接与内存；Webhook 风暴或合法凭据泄露导致部署队列无限增长占满磁盘（`repos/` 工作区、任务表）；登录爆破；`/raw` 大文件并发读取耗尽 IO。
- 出站 HTTP 无超时/响应体上限（平台 API、OIDC、LDAP）可被慢响应拖死 worker，延续旧 `/proxy` 的"无超时"问题。

**建议**
- 不变量：Gin/`http.Server` 设置 `ReadHeaderTimeout`、`ReadTimeout`、`WriteTimeout`、`IdleTimeout`、`MaxHeaderBytes`；所有请求体经 `MaxBytesReader`（JSON API、Webhook 分别限额）；分路由限流（登录带失败退避与 IP/账号维度；`/hook/` 按来源 IP + 仓库；写管理接口按主体）；部署任务队列有上限与同仓库合并/最新优先策略，磁盘配额/清理 stale staging；出站客户端统一超时 + 响应体读取上限 + 不携带凭据跨域重定向策略。

### M3. OIDC / OAuth2 / LDAP 配置安全细节未固定

**证据**
- AD-7 只写"optional external providers (OIDC/OAuth2 and LDAP) behind a shared `auth.Provider` interface configured in YAML; local auth is always available as fallback"。DESIGN §6.1 提到 `go-oidc`、回调、映射 `auth_identity`、允许邮箱域/自动建号开关、LDAP `user_filter` 示例 `(uid=%s)`；DESIGN §11 `bind_password` 明文于 YAML。
- 无 SPINE 约束：OIDC `state`/`nonce`/PKCE 校验、ID Token 签名/issuer/audience/exp、`email_verified` 与域名白名单、自动建号/角色提升条件；OAuth2 非 OIDC 时如何验证身份；LDAP filter 注入转义、LDAPS/StartTLS、anonymous bind、超时、凭据脱敏。

**风险**
- 缺少 state/nonce/PKCE → 登录 CSRF/授权码注入；未校验 `email_verified` 或按邮箱自动关联本地 admin → 身份冒用/管理员接管；OIDC 配置允许任意 issuer（若管理员误配/外部可控）造成信任错配；LDAP `user_filter` 字符串拼接可被用户名注入（如 `*` 或 `)(|(uid=*))`）绕过认证或查询敏感目录；LDAP 明文连接泄露 bind 密码；`bind_password`/`client_secret` 进入日志/API。

**建议**
- 不变量：
  - OIDC：强制 `state` + `nonce` + PKCE；严格校验 ID Token 签名、`iss`（与配置完全一致）、`aud`/`azp`、`exp`/`iat`、`nonce`；回调 URI 固定白名单；`auth_identity` 按 `(provider, subject)` 绑定，**禁止仅凭邮箱自动绑定既有本地管理员**；若启用自动建号，仅按配置的允许邮箱域/组创建普通或明确角色，默认不授予 admin，除非显式配置。
  - OAuth2（非 OIDC）：仅允许配置明确的用户信息端点并校验，identity key 固定为 provider subject；不允许任意重定向。
  - LDAP：`user_filter` 占位值必须按 RFC 4515 转义；强制 LDAPS 或 StartTLS（默认拒绝明文，除非显式开发开关）；禁止空密码 bind / anonymous bind；连接与查询超时；`bind_password` 仅从配置/env/密钥读取，不返回、不写日志；配置校验失败 fail-closed，不降级为绕过。
  - 本地认证始终可用但不绕过上述限制；外部 Provider 映射到 `admin_user` 时进行角色/启用状态校验。

### M4. 迁移工具对旧凭据的处理缺少保密与清理不变量

**证据**
- AD-9/§12：转换 `storage/tokens.json`；`GIT_USERNAME/GIT_PASSWORD` 仅提示导入或忽略；用户确认后加密写入 SQLite（或输出到临时导入文件）；幂等。
- SPINE 未规定 dry-run/日志/临时文件权限/旧明文清理/默认弱口令识别。

**风险**
- 迁移过程把 token 打印到控制台/报告/日志，或写入宽权限临时文件；旧 `config` 的 `GIT_PASSWORD` 默认 `123asd` 被当成真实凭据导入；旧明文 `tokens.json` 留在磁盘被继续读取；`--dry-run` 输出明文；迁移失败留下半加密/明文残留。

**建议**
- 不变量：迁移全程对 token/密码做脱敏（stdout/报告只显示 id/host/掩码）；不把 token 写入新 `config.yaml`；忽略旧默认值（`teamcity/123asd` 等）并明确警告；如需中间导入文件使用 0600 权限并在导入后删除，或直接内存加密写库；`--dry-run` 不产生密文与明文输出；迁移完成后报告旧明文文件位置并建议/提供安全清理步骤；无主密钥时拒绝写入凭据；幂等且失败回滚。

### M5. 密码/Token 哈希与敏感存储细节

（可视为 H6 的子项，单独列出以便实现验收）
- 密码：固定 argon2id/bcrypt 强度参数、盐、重哈希；禁止存储明文/可逆加密（LDAP 上游密码不落库）。
- API Token：仅存哈希（高强度随机值可用 SHA-256 + 常量时间比较，或 argon2）；`session.id` 同样只存哈希；DB 文件权限 0600/WAL 文件权限；`data/` 不被静态服务；备份说明包含密钥与 DB 的保密要求。
- 凭据更新接口：返回头/响应不回显 token；日志/审计记录操作主体与 id，不记录值。

### M6. Git 调用选项注入与执行环境硬化

**证据**
- AD-5 仅说 `exec.Command` 参数数组；DESIGN §7.4 使用 `--branch <branch>`、`fetch origin <branch>` 等。branch/ref 可能来自 webhook 载荷或管理员输入。
- 未固定 `GIT_TERMINAL_PROMPT=0`、`--` 终止符、拒绝 `-` 开头参数、禁用 hooks/credential helper、工作区权限。

**风险**
- 以 `--` 开头的 branch/ref 被 git 解析为选项（如 `--upload-pack`、`--config`）；`git log -- <relpath>` 若未加 `--` 或 path 以 `-` 开头可能解释为选项；恶意仓库 `.gitmodules`/submodule 未被初始化通常安全，但需明确不递归 submodule、不执行 hooks；`repos/` 工作区权限过宽泄露 `.git/config` 或对象。

**建议**
- 不变量：所有外部标识符（branch/ref/路径）校验后传入，必要时 `--` 分隔；禁用交互提示；不启用 submodule 递归；工作区目录 0700；`git config --local` 不写入凭据；`git log`/`grep` 路径参数置于 `--` 之后；子进程环境白名单化（仅传递必要变量，隔离宿主敏感 env）。

### M7. 安全响应头与反向代理信任

- 虽然 AD-12 未包含安全头，DESIGN §14 仅"CSP 可选"；应升级为 H/C 级不变量（见 C1/H7），并在部署文档明确：`PUBLIC_URL` 与实际访问同源一致；反代转发的 `X-Forwarded-For` 仅在可信代理后采信（限流 IP 识别防伪造）；TLS 终止后 Cookie `Secure`/HSTS 配置；不开放目录列表；禁用 TRACE/OPTIONS 非必要方法。
- 301 补尾斜杠与 `/raw` 目录 302：目标必须基于已校验路径并经 URL 编码，禁止 `//` 开头或外部 host 注入（open redirect）；保留 query 时同样校验。

### M8. 审计与运维安全可观测性

- SPINE 未要求管理操作审计（凭据增删/更新、hook 注册/删除、Token 创建/吊销、手动部署/重试、配置修改、主密钥轮换、登录成功/失败）。建议轻量审计表或结构化安全日志（主体、动作、对象 id、来源 IP、时间，绝不含 secret），便于事件响应与检测异常。

---

## 5. Low（加固建议）

1. `Content-Disposition` 文件名经 RFC 5987 编码且过滤 CR/LF/引号，避免响应头注入；文件名展示经 Vue 转义。
2. `/healthz` 仅返回 `ok`/最小状态，不返回磁盘路径、DB 路径、版本具体构建号（或仅登录可见详细）。
3. 明确 `OPTIONS`/`TRACE`/`HEAD` 行为与白名单方法；路由未匹配方法返回 405 而非 SPA fallback。
4. 前端依赖供应链：锁定 `yarn.lock`、Vite 构建产物 SRI/完整性可选；后端 `go.sum` 锁定；限制 `go:embed` 与 `GITAGE_WEB_DIR` 外置目录权限（仅管理员可写）。
5. PDF.js/mermaid/highlight.js 对不可信输入解析时保持库为最新 patch，并依赖 CSP 限制脚本执行；大 PDF/大 Markdown 限制前端渲染大小/超时。
6. 错误页与 SPA 404 不泄露内部路由/版本；日志轮转权限 0600/目录 0700。
7. SQLite 使用参数化查询（避免拼接）；`settings` 表写入键白名单，不允许把敏感键存为明文覆盖项。
8. 删除/禁用凭据时检查被绑定的仓库（禁止静默失效或误删 hook），删除仓库绑定时提供是否删除平台 hook 的明确语义（已部分在 API 体现）。
9. 配置文件解析禁止 YAML 任意标签/锚点炸弹/超大文件；`--config` 路径权限校验；未知配置键拒绝或告警，避免 `require_secret: false` 之类静默生效。
10. 前端 CSP 兼容性若需 `style-src 'unsafe-inline'`（Element Plus），记录为已知残余风险并尽量用 nonce/hash；禁止 `unsafe-eval`。

---

## 6. 建议并入 SPINE 的不变量（可直接引用）

建议在 `ARCHITECTURE-SPINE.md` 增补/修订以下条目（编号仅为建议）：

- **AD-S1（Webhook 信任边界）**：所有 webhook 在验签通过前不得入队或触发外部请求；无生产"跳过验签"模式；按绑定平台选择校验器并对原始 body 字节常量时间校验；Gitea/GitHub 仅 HMAC-SHA256；GitLab Token；Gogs query secret 且 query 永不出现在日志/错误；校验载荷仓库标识与绑定一致；delivery/commit 去重；body 大小上限；仓库 URL/路径标识只来自服务端绑定与校验后的 ref。
- **AD-S2（凭据与密钥生命周期）**：AES-256-GCM + key_id + AAD（实体类型/ID）；主密钥缺失/占位/弱格式 fail-closed；`gitage keygen`/`rotate-key`；多密钥解密与重加密；secret 永不进入 argv、URL、`.git/config`、日志、错误、API 响应；Git 认证用 env 配置或受控 askpass，clone/fetch 目标与凭据 `base_url` 同源；克隆 URL 不含 userinfo。
- **AD-S3（主动内容与浏览器安全）**：用户可控内容（HTML/SVG/XML/JS 等）不得在带会话的应用源内联执行，走独立无 Cookie 内容源或强制附件 + `nosniff`；SPA 默认安全头与 CSP；Markdown/mermaid/Vue 渲染禁用未净化 HTML/脚本；iframe 最小 sandbox；CSRF 需同源校验 + 会话绑定 token；无宽松 CORS；Cookie `Secure`/`SameSite`/`HttpOnly`；会话登录轮换、仅存哈希；Bearer 仅头部、仅存哈希。
- **AD-S4（文件系统安全补全）**：禁止跟随/发布符号链接与 reparse point；拒绝反斜杠/NUL/编码分隔符与二次解码；`projects/` 中 `.git`（任意层）、`.staging`、`#pending#`、隐藏内部目录不可见不可服务；保留/非法/Windows 保留名与大小写冲突校验；`/raw`、`/api/v1` 文件端点不 SPA fallback；配置根目录互不嵌套，`data/` 不在可服务根内。
- **AD-S5（资源与错误）**：HTTP 超时/header/body 上限、路由限流与失败退避、部署队列上限/合并；出站客户端超时/响应上限/重定向策略；错误响应与 `deploy_task.error` 永不包含堆栈、内部路径、上游错误体或 secret（落库前后均脱敏）；认证/验签失败统一响应；管理操作审计。
- **AD-S6（认证 Provider 安全）**：OIDC 强制 state/nonce/PKCE 与 ID Token 全量校验、禁止按邮箱自动绑定管理员；OAuth2 身份键为 provider+subject；LDAP filter 转义、LDAPS/StartTLS、禁匿名/空密码、bind 密码脱敏；初始管理员无固定默认口令且无管理员时 fail-closed；本地密码 argon2id/bcrypt 强度与重哈希。
- **AD-S7（迁移保密）**：迁移输出与日志脱敏，`--dry-run` 不输出秘密；旧默认凭据被忽略并告警；不把旧凭据写入新 YAML；中间文件 0600 且用后删除；无主密钥拒绝写库；迁移后提示清理旧明文 `storage/tokens.json`。

同时将 AD-7 的"mutate state or expose admin data"改为"`/api/v1` 默认要求认证，公开读端点显式白名单"；将 AD-9 的"webhook verification mode"明确为仅决定平台/秘密来源，不允许关闭校验；把 DESIGN §14 的安全清单拆入上述 SPINE 不变量，避免"文档有、契约无"。

---

## 7. 待决问题（建议架构/产品确认）

1. `/raw` 内容是否允许独立域名/端口部署？若不允许，HTML/SVG 等主动类型是否接受强制 `attachment`（会影响旧行为"浏览器直接打开 svg/txt"? `txt` 可 `text/plain; charset=utf-8` + nosniff，SVG 预览由 SPA 以 `<img>` 方式读取，安全）。
2. 是否允许在 Gogs 上保留 query secret？若生产仅用 Gitea/GitLab/GitHub，可将 Gogs 标记为降级支持并在 UI 明示风险。
3. kkFileView 是否强制与 Gitage 不同源、独立鉴权/网络 ACL？决定 H7 的最终不变量强度。
4. 主密钥轮换是否要求首版即实现 `rotate-key`，还是明确"重录凭据"运维流程？建议首版至少支持 key_id 与多密钥解密，避免未来迁移困难。
5. `gitage.push.json` 原样返回与 PII/凭据脱敏的兼容性取舍（旧数据中是否可能存在带 userinfo 的 clone_url）。
