# Reality Review — Gitage Rewrite (Go + Gin / Vue 3)

- 评审角色：finalize reviewer 1（技术选型现实校验）
- 评审日期：2026-12-17
- 评审对象：
  - `D:\gitage\_bmad-output\planning-artifacts\architecture\architecture-gitage-2026-12-17\ARCHITECTURE-SPINE.md`
  - `D:\gitage\_bmad-output\planning-artifacts\architecture\architecture-gitage-2026-12-17\DESIGN.md`
- 对照依据：仓库现有 Node 实现（`app/`、`web/`、`package.json`）、`_bmad-output/planning-artifacts/requirements-spec.md`、本机工具链、内网 Go proxy 与 npm registry。
- 限制：离线环境，未使用 WebSearch；外部平台/第三方文档只能依据既有代码与本机内网服务实测，无法核验项已在 §5 列出，必须在脚手架与集成测试阶段实测确认。

---

## 1. 结论（Verdict）

**Conditional — 需修订后进入脚手架（changes requested before scaffold）**

- 技术方向（Go 单二进制 + Gin + modernc SQLite + Vue 3 SPA + `go:embed` + 系统 git CLI + 外部 kkFileView）本身合理，且**所有被点名的 Go/Node 包都能从内网源解析到具体版本**，本机环境满足硬性下限（Go 1.26.3 / Node 22.23.5 / git 2.52.0）。
- 但存在 **8 项 High** 问题集中在“**已选型但未按真实平台/旧代码语义校验**”：
  1. 四平台 webhook 验签头与 Hook API 字段有多处与事实不符（Gitea 签名头格式写错；GitLab 事件名/字段名不匹配；GitHub/GHE API base path 缺失；Gogs secret 能力未验证）。
  2. Git 凭据注入使用 `-c http.extraHeader` 会经 argv 泄露 token，且各平台认证格式不同。
  3. 四平台 webhook payload 结构不同，但契约承诺 `gitage.push.json` 原样写入/返回，旧 UI 字段（`pusher.*`、`repository.updated_at`、`repository.owner.username`）只在 Gitea/Gogs 载荷中存在。
  4. `/raw` 的旧路径根是 `<branch>/<config.path||docs>`（带 `readme.*` 例外），契约未显式写明，按字面实现会破坏旧链接与 kkFileView 取文件路径。
  5. kkFileView 的 base64 编码契约与旧实现不一致，且实测 URL-safe base64 被本机 kkFileView 拒绝/异常。
  6. “原子发布”是两次 rename，存在崩溃窗口与 Windows 句柄锁问题。
  7. 路径安全只写 lexical `filepath.Rel`，未处理符号链接逃逸，且 `owner/repo/branch` 作为写盘路径段未校验。
  8. Stack 版本大量写“latest at scaffold”，且与 2026-12-17 内网 registry 实际 latest 存在主版本漂移。
- 没有发现 Critical 级阻塞项；上述 High 项均可在开工前通过修订 AD / 补充平台适配矩阵 / 增加启动恢复与路径校验设计解决。

---

## 2. 已做现实校验（Positive Evidence）

### 2.1 本机环境

| 检查项 | 实测结果 | 对架构的含义 |
| --- | --- | --- |
| Go | `go version go1.26.3 windows/amd64` | 与 Stack 一致；可满足 `modernc.org/sqlite v1.64.0`、`go-ldap/ldap/v3 v3.4.15` 的 `go 1.26.0` 硬下限 |
| CGO | `CGO_ENABLED=0` | 与 `modernc.org/sqlite`（纯 Go）匹配；不要改回 mattn/go-sqlite3 |
| Go proxy | `GOPROXY=http://172.16.51.188:8081/repository/goproxy-public/`，实测 `@latest` 返回 200 | 内网可拉依赖；`GOSUMDB=off`，无 sum.golang.org 阻断；`GOTOOLCHAIN=auto` |
| Node | `v22.23.5` | 满足 Vite 7（`^20.19.0 \|\| >=22.12.0`）与 pdfjs-dist 5.7（`>=22.13.0 \|\| >=24`）；但**不满足旧 package.json `volta.node=24.10.0` 声明**（本机无 24） |
| Yarn | `1.22.22`，registry `http://172.16.51.188:100` | 内网 Verdaccio 可达；新前端需提交 `yarn.lock` |
| git | `git version 2.52.0.windows.1` | 满足 `>=2.30` 运行时依赖 |
| kkFileView | `http://172.16.51.186:8012/` HTTP 200；`/onlinePreview` HTTP 200，首页标题“kkFileView演示首页” | 服务可达；但版本号未知，编码契约需现场实测（见 F-06） |

### 2.2 选型包在内网源的实际可解析版本（2026-12-17 查询）

**Go（内网 goproxy `@latest`）**

| 模块 | 实际可解析版本 | go 指令/备注 |
| --- | --- | --- |
| `github.com/gin-gonic/gin` | `v1.12.0` (2026-02-28) | `go 1.25.0`；注意依赖图包含 quic-go、mongo-driver 等，脚手架时检查体积/传递依赖 |
| `modernc.org/sqlite` | `v1.64.0` (2026-12-01) | `go 1.26.0` |
| `gopkg.in/yaml.v3` | `v3.0.1` (2022-05-27) | 稳定但多年未更新 |
| `gopkg.in/natefinch/lumberjack.v2` | `v2.2.1` (2023-02-06) | 可配合 slog `io.Writer` |
| `golang.org/x/oauth2` | `v0.38.0` (2026-11-06) | — |
| `github.com/coreos/go-oidc/v3` | `v3.22.0` (2026-12-03) | `go 1.25.0`；import 路径 `github.com/coreos/go-oidc/v3/oidc` |
| `github.com/go-ldap/ldap/v3` | `v3.4.15` (2026-10-07) | `go 1.26.0` |
| `golang.org/x/crypto` | `v0.62.0` (2026-12-15) | — |
| `golang.org/x/text` | `v0.45.0` (2026-12-09) | GB18030/GBK、UTF-16 解码 |
| `github.com/bmatcuk/doublestar/v4` | `v4.10.7` (2026-11-22) | **DESIGN 使用但 Stack 表未列** |

**npm（内网 registry `@latest` 与指定主版本可用性）**

| 包 | Stack 指定 | registry latest | 指定主版本内可用最新 | 约束 |
| --- | --- | --- | --- | --- |
| vue | 3.5.x | 3.5.47 | 3.5.47 | 符合 |
| vite | latest 7.x | 8.4.4 | 7.3.8 | 漂移一个主版本；Vite 7.3.8 engines `^20.19.0 \|\| >=22.12.0` |
| typescript | 5.x | 7.0.2 | 5.9.3 | 漂移两个主版本 |
| pinia | 3.x | 4.1.1 | 3.0.4 | 漂移一个主版本；3.0.4 peer `vue ^3.5.11`, `typescript >=4.5.0` |
| vue-router | 4.x | 5.7.2 | 4.6.5 | 漂移一个主版本；4.6.5 peer `vue ^3.5.0` |
| element-plus | 2.x | 2.14.9 | 2.14.9 | peer `vue ^3.3.7`，兼容 |
| markdown-it | 14.x | 15.1.0 | 14.3.4 | 漂移一个主版本 |
| markdown-it-anchor | 未列 Stack（DESIGN 用） | 10.1.0 | 10.1.0 | peer `markdown-it *`, `@types/markdown-it *` |
| highlight.js | 11.x | 11.13.0 | 11.13.0 | engines `node >=20` |
| shiki | "latest" | 4.6.1 | 3.23.0 / 2.5.0 | 未钉版本；async API，产物大 |
| mermaid | 11.x | 13.0.0 | 11.17.2 | 漂移两个主版本 |
| pdfjs-dist | latest 5.x | 6.5.438 | 5.7.284 | 漂移一个主版本；**5.7.284 engines `node >=22.13.0 \|\| >=24`** |
| vue-pdf-embed | 未列 Stack（DESIGN 用） | 2.1.7 | 2.1.7 | peer `vue ^3.3.0` |
| axios | 未列 Stack（DESIGN 用） | 1.22.0 | 1.22.0 | — |
| dayjs | 未列 Stack（DESIGN 用） | 1.11.23 | 1.11.23 | — |

### 2.3 已核对旧代码语义（架构假设与代码对照）

- `gitage.config.json` 字段与默认值（`type/path/index/branch/tag/ignore`）与 requirements 一致。
- 旧 `/raw/:user/:project/:branch/*` 实际根目录是 `projects/<u>/<p>/<b>/<config.path || "docs">`（`app/routes/project.js:41-42, 448-452`），文件路径来自 `renderMarkdown` 的 `path.relative(conf.root, filename)`（`app/routes/project.js:204, 330`）。
- 旧 kkFileView 调用为 `encodeURIComponent(Base64.encode(decodeURI(origin + url)))`（`web/static/scripts/file.js:119-120`），且 `base64.min.js` 引用缺失（`web/templates/file.html:16`）。
- 旧首页/项目页依赖 Gitea/Gogs 风格的 push 载荷字段：`repository.updated_at`、`pusher.avatar_url`、`pusher.username`、`pusher.full_name`、`repository.owner.username`、`commits`（`web/templates/index.html:39-49`、`project.html:25-33`、`user.html:31-34`、`file.html:76-86`）。
- 旧全局 301：非 `/` 结尾且 `path.extname(requestPath)` 为空的路径一律 301 补 `/`（`app/router.js:58-62`）；新设计限定为 SPA 页面路径并保留 query，属有意改进，注意 API 路径不能命中该规则。
- 旧编码回退是 `gb2312`（`app/misc/charsets.js:3-7`、`app/misc/util.js:23`），并支持 UTF-16 BOM（`Unicode` / `BigEndianUnicode`）；新设计改为 GB18030/GBK 是超集改进，但 UTF-16 BOM 不能丢。
- 旧配置默认值含硬编码 `GIT_USERNAME=teamcity` / `GIT_PASSWORD=123asd` 与内网 kkFileView 地址（`app/config.js:15-20`），迁移工具/示例配置必须避免继承。

---

## 3. Findings

> 严重级别：**High** = 按现状实现大概率破坏核心功能/兼容性/安全；**Medium** = 需在脚手架/实现前钉死或验证；**Low** = 改进建议/工程注意。

### F-01 [High] 版本钉死不足，且 Stack 与内网 registry 实际 latest 漂移

- **位置**：SPINE `Stack`（134-156 行）；DESIGN §10.2、§13（381-388、457-465 行）
- **现实校验**：
  - Go 侧“`v1.x latest at scaffold`”“`latest at scaffold`”不是可复现承诺；截至 2026-12-17，内网源已有明确版本（见 §2.2）。`modernc.org/sqlite v1.64.0` 与 `go-ldap/ldap/v3 v3.4.15` 均要求 `go 1.26.0`，所以 Go 1.26 是硬下限而非“验证过的 1.26.3 即可随意降级”；`gin v1.12.0` 要求 `go 1.25.0`。
  - npm 侧 Stack 指定的多个主版本已不是 latest：Vite 7.x vs latest 8.4.4、Pinia 3.x vs 4.1.1、Vue Router 4.x vs 5.7.2、markdown-it 14.x vs 15.1.0、mermaid 11.x vs 13.0.0、pdfjs-dist 5.x vs 6.5.438、TypeScript 5.x vs 7.0.2；但**指定主版本仍在源内**（7.3.8 / 3.0.4 / 4.6.5 / 14.3.4 / 11.17.2 / 5.7.284 / 5.9.3），需要明确“锁定旧主版本”还是“升级到 latest”。
  - `pdfjs-dist@5.7.284` 要求 Node `>=22.13.0 || >=24`，比 Vite 7 的 Node 下限（`>=22.12`）更高；本机 `v22.23.5` 正好满足，但若按旧 `package.json` 的 Volta 声明（24.10.0）或选 Node 20 会装不上/引擎告警。
  - DESIGN 使用的 `doublestar`、`markdown-it-anchor`、`vue-pdf-embed`、`axios`、`dayjs`、可能的 `ristretto` 未进 Stack 表。
- **建议**：
  1. 在 `Stack` 表写入明确版本（或“锁定到下述 minor，脚手架时以 `go mod tidy` / `yarn install` 锁定并提交 `go.mod`/`go.sum`/`yarn.lock`”），并在 `deferred/风险` 标注解析日期与内网源可达性。
  2. 明确选择：建议 Vue 3.5.47 + Vite 7.3.8 + TS 5.9.3 + Pinia 3.0.4 + Vue Router 4.6.5 + Element Plus 2.14.9 + markdown-it 14.3.4 + mermaid 11.17.2 + pdfjs-dist 5.7.284（或统一升级到 latest 并改 Stack，但需评估 TS 7 / Vue Router 5 / Pinia 4 迁移成本）。
  3. Node 基线统一为 `>=22.13`（推荐 22 LTS 或 24.x），并更新/移除旧 `volta.node: 24.10.0` 声明；CI/文档与本地一致。
  4. 不写 “latest at scaffold” 进入冻结的 spine；把实际解析结果回填。

### F-02 [High] Webhook 验签头与四平台 Hook API 字段存在事实性错误/未验证假设

- **位置**：SPINE AD-6（87 行）；DESIGN §7.2-7.3（272-289 行）；requirements Q5（202 行）
- **问题**：
  1. **Gitea 签名头格式错误**：DESIGN 写 “Gitea/GitHub：`X-Gitea-Signature` / `X-Hub-Signature-256` = `sha256=<hex>`”。GitHub `X-Hub-Signature-256` 确为 `sha256=<hex>`，但 Gitea 的 `X-Gitea-Signature` 按 Gitea 文档是**裸 hex HMAC-SHA256（无 `sha256=` 前缀）**。按当前描述实现同一解析器会拒绝所有真实 Gitea webhook。必须按平台分开解析，并对照目标 Gitea 版本实测（某些版本还会同时带 GitHub 兼容头，不能想当然）。
  2. **GitLab 字段/事件名不匹配**：DESIGN 写 `POST /projects/{id}/hooks` 时 “事件 push/tag_push”，但 GitLab API 实际 body 字段是 `push_events: true`、`tag_push_events: true`（不是 `events` 数组）；`X-Gitlab-Event` 的值是 `Push Hook` / `Tag Push Hook`（不是 `push`/`create`），GitLab 没有 `create` 事件（分支/标签创建通过 push/tag_push 且 `before` 为零提交体现）。按“仅 push 与 create”过滤会把所有 GitLab 事件当成不支持。项目 id 还需支持 URL-encoded `owner%2Frepo` 或先 `GET /projects/:id` 解析数字 ID。
  3. **GitHub Hook body/base path 缺失**：创建 hook 必须带 `name: "web"`（`config.url/content_type/secret`、`events: ["push","create"]`）；更新是 `PATCH /repos/{owner}/{repo}/hooks/{id}`。GitHub Enterprise 的 REST base 是 `https://host/api/v3`，而 `api.github.com` 无 `/api/v3`；DESIGN 未定义 `base_url` 归一化规则，按统一拼接 `/api/...` 会打到 GHE 404。
  4. **Gogs 假设未验证**：DESIGN/需求写“Gogs 验签降级为 URL secret query `?secret=`”。这依赖 Gogs 注册 hook 时把带 `?secret=` 的 URL 原样保存并在投递时保留 query；不同 Gogs 版本可能支持 `X-Gogs-Signature`/`config.secret`，也可能对 query 处理不一致。必须在目标 Gogs 版本上实测 hook 创建/列表/投递头；若用 URL secret，注册的 `hook_url` 必须包含 `?secret=`（影响幂等匹配与 secret 轮换）。
  5. **ping/test 事件**：GitHub 创建 hook 会立即发 `ping`；Gitea/Gogs/GitLab 也可能发测试/未知事件。AD-6 要求“unknown/invalid reject 401/403”，需明确 ping/test 事件在验签失败/成功时的响应（通常验签通过后 200 ignore，避免平台自动禁用 hook）。
- **建议**：在 AD-6/DESIGN 增加“平台适配矩阵”表，列：事件头与取值、签名头与前缀、验签算法、Hook 创建/列表/更新/删除端点与 HTTP 方法、body 字段、项目标识编码、API base path、ping/test 处理；每平台配一份真实抓包 payload 做单测；在 §5 列出必须在目标实例验证的项。

### F-03 [High] Git 凭据注入 `-c http.extraHeader` 会经进程参数泄露 token，且平台认证格式不一

- **位置**：SPINE AD-6/安全清单；DESIGN §7.1 第 3 点（267 行）、§14（474 行）
- **问题**：
  1. DESIGN 同时写了 “通过 git CLI 的 `-c http.extraHeader=Authorization: ...`” 与“避免 token 出现在 URL / 进程参数 / 日志”。**这两者矛盾**：`git -c http.extraHeader=Authorization: Bearer <token> fetch ...` 中 token 在 argv 里，Linux 上同机其他用户可通过 `ps`/`/proc/<pid>/cmdline` 读取；Windows 进程列表也可查命令行。不应把 `-c http.extraHeader` 当作安全注入方式。
  2. 各平台 Git-over-HTTP 认证格式不同：
     - Gitea：`Authorization: token <pat>`（或 Basic `username:token`）
     - Gogs：Basic `username:token`（token 作为密码）
     - GitLab：Basic `oauth2:<token>` 或 `username:<pat>`；PAT 用 `private-token` 头只对 API 有效，git 走 Basic
     - GitHub：Basic `x-access-token:<token>`（或任意用户名 + PAT 作为密码）；`Authorization: bearer` 对 git smart HTTP 支持需实测
     单一 `Authorization: Bearer ...` 不能覆盖四平台。
  3. `http.extraHeader` 若不限定 host（`http.<url>.extraHeader`），存在向重定向/子模块/其它 remote 泄露的风险；Git 的 `-c` 还可能被 `GIT_TRACE`/`GIT_CURL_VERBOSE` 打出来。
- **建议**：
  1. 改用 **`GIT_ASKPASS` 指向自身可执行文件子命令**（如 `gitage git-askpass`，按 `GIT_ASKPASS` 协议从环境变量读取平台/用户名/token；环境变量只在子进程内，不进 argv），或 `GIT_CONFIG_COUNT`/`GIT_CONFIG_KEY_n`/`GIT_CONFIG_VALUE_n` 环境变量传 `http.<url>.extraHeader`（不进 argv，且按 host 限定）。
  2. 每个平台适配器返回 `(username, password/token)` 或 scoped header；统一设置 `GIT_TERMINAL_PROMPT=0`、`-c credential.helper=`、不把凭据写进 remote URL、不开启 trace；明确禁止日志打印环境变量。
  3. 对私有 CA 自签 HTTPS 的内网 Git 服务，补充 `GIT_SSL_CAINFO`/`http.sslVerify` 配置项（当前配置未包含）。
  4. 在集成测试矩阵中分别验证四平台 clone/fetch 认证（见 §5）。

### F-04 [High] 四平台 webhook payload 结构不同，`gitage.push.json` 原样写入/返回与旧兼容承诺冲突

- **位置**：SPINE AD-4/AD-10（75、111 行）；DESIGN §7.4（300 行）；旧代码 `web/templates/*.html`、`app/misc/deploy.js:104`、`app/routes/project.js:185-218`
- **问题**：
  - 旧实现把 webhook 原始载荷直接写入 `gitage.push.json`，旧模板只适配 Gitea/Gogs 字段：`repository.updated_at`、`repository.owner.username`、`repository.html_url`、`repository.clone_url`、`pusher.username/avatar_url/full_name`、`commits`、`ref`（`refs/heads/...`）。
  - GitLab push payload 的主对象是 `project`（`path_with_namespace`、`web_url`、`last_activity_at`），用户字段是 `user_username`/`user_avatar`，没有 `repository`/`pusher`；GitHub payload 有 `repository.owner.login`、`sender`、`head_commit`，没有 `pusher`/`updated_at`；GitHub `create` 事件 `ref` 是短名（如 `v1.0`，无 `refs/tags/` 前缀），Gitea/Gogs/GitLab 的 ref 形态也不同。
  - AD-10 要求“Stored `gitage.push.json` payloads are returned verbatim without renaming fields”，而 FR-1.8 又说写原始载荷；同时前端（首页排序、项目页、文件页头部、`editUrl` 计算）依赖旧字段。按现契约，GitLab/GitHub 部署后列表/页面会缺字段或报错；若在写入时规范化，又与“原样返回”冲突。
- **建议**：
  1. 在 AD-6 增加“载荷规范化（canonical push payload）”规则：保留平台原始载荷到 `gitage.push.json` 还是新增 `gitage.push.raw.json`，并定义规范字段（至少 `repository.owner.username`、`repository.name`、`repository.html_url`、`repository.updated_at`、`pusher.username/avatar_url/full_name`、`ref` 完整 `refs/...`、`after`/`before`、`commits`）。
  2. 显式定义 ref/事件归一化：GitLab `Push Hook`/`Tag Push Hook` → push/tag；GitHub `create` `ref` 补 `refs/tags/` 或按 `ref_type` 处理；`before` 全零视为创建。
  3. 同步更新 AD-10（“stored payload returned verbatim” 与 canonical 字段的关系）与旧 UI 字段映射；前端改版时也应以规范化载荷为准，避免继续依赖平台私有结构。

### F-05 [High] `/raw` 旧路径根目录语义未写入契约，按字面实现会破坏旧链接与 kkFileView 路径

- **位置**：SPINE AD-1（57 行）、AD-11（117 行）；DESIGN §5.3（222-227 行）、§8.2（327-330 行）；旧代码 `app/routes/project.js:41-42, 295-296, 330, 448-452, 525-549`
- **问题**：
  - 旧 `/raw/:user/:project/:branch/<path>` 解析为 `projects/<u>/<p>/<b>/<pageConfig.path || "docs">/<path>`；`/raw/<u>/<p>/<b>/readme.(md|markdown|txt|text)` 特例指向分支根；项目页面里的相对图片也按 `/raw/<u>/<p>/<b>/<相对文档根路径>` 重写（`web/static/scripts/file.js:83-95`）。也就是说，旧 `/raw` 并不以分支根为根。
  - 现有文档只写“`/raw/:user/:project/:branch/**` keeps its legacy semantics”，DESIGN §5.3 也只写 `/raw/:user/:project/:branch/<path>`，没有写 `config.path||docs` 的映射与 `readme.*` 特例。实现者若把 `/raw` 映射到 `projects/<u>/<p>/<b>/`，则：
    - 旧文档链接（如 `/raw/u/p/b/intro.md`）失效（旧文件实际在 `.../docs/intro.md`，但 URL 是 `/raw/u/p/b/intro.md`）；
    - Markdown 相对图片解析错位；
    - kkFileView 拼出的 `/raw/...` URL 指向错误位置。
  - 另：旧 `/raw` 非下载请求会对 txt/code 走 `http-handlers` 加 ```` ``` ```` 围栏、对 office/pdf 走 `.cache/handlers` 复制；新设计改为原始字节（这是合理的有意变更，但要写入“行为差异”并确认无消费者依赖）；目录无 `index.html` 时旧返回 explorer HTML，新设计 302 到 SPA（需纳入兼容性验收）。
- **建议**：在 AD-1 或 AD-11 明确写出：`/raw` 内容根 = `<branch>/<config.path || "docs">`，`readme.*` 例外回分支根；`/api/v1/.../file` 与 `tree` 的 `path` 基准同样明确（目前 DESIGN 5.2 的 `tree?path=/docs` 与 `file?path=` 基准含混）；用 `projects.tar`/`cache.tar` 样本做旧新 URL 对照 E2E。

### F-06 [High] kkFileView URL 编码契约与旧实现不一致，URL-safe base64 未验证且实测异常

- **位置**：SPINE AD-8（99 行）；DESIGN §9（360 行）、§16（496 行）；旧代码 `web/static/scripts/file.js:108-121`
- **问题**：
  - 旧实现：`/onlinePreview?url=` + `encodeURIComponent(Base64.encode(decodeURI(window.location.origin + url)))`，即**标准 Base64（`+`/`/`/`=`）** 再 URL 编码。
  - DESIGN 写的是 “URL-safe base64(encodeURI(fullRawUrl))”：字母表（`-`/`_`）与处理顺序（先 `encodeURI` 再 base64）都与旧实现不同。
  - 本机实测 `http://172.16.51.186:8012`：
    - `onlinePreview?url=` 传标准 Base64（URL 编码后，样本 base64 含 `/`）返回“代码预览”页（HTTP 200，正常响应）；
    - 同一 URL 的 URL-safe Base64（把 `/` 换成 `_`）返回不同错误页，提取到错误文本“预览源文件来自未授信的目录，请停止访问！”。这不能替代正式版本说明，但足以证明**URL-safe 方案在当前部署上未被验证且可能失败**。
  - 另外 `kkFileView` 需要反向访问 `PUBLIC_URL/raw/...`：若 gitage 仅监听内网地址/反代未配置公网可达，kkFileView 拉不到文件；且 `/raw` 必须按 F-05 的旧根语义拼路径；中文/空格文件名、`#`/`?` 需实测。
- **建议**：默认采用与旧实现/实测兼容的标准 Base64 + `encodeURIComponent`，并保留 `encodeURI` 处理后的 URL 形式按实际 kkFileView 版本实测（准备 sample docx/xlsx/pptx/vsdx/xmind 与中文文件名）；在配置中提供编码模式开关仅在实测需要时启用；补充 `PUBLIC_URL` 对 kkFileView 可达性的部署检查与降级下载验收；CSP 若开启需允许 `frame-src` kkFileView origin。将“kkFileView 版本与编码格式”列入 §5 未验证项。

### F-07 [High] 发布“原子 swap”不是原子操作，且 Windows 目录 rename 存在句柄锁与崩溃窗口

- **位置**：SPINE AD-5（81 行）；DESIGN §7.4 步骤 7（303 行）
- **问题**：
  - DESIGN 步骤 7：`target` 存在则 rename 为 `staging/<task-id>.old`，再 rename staging → target，成功后删除 old。两次 rename 之间存在崩溃窗口：target 已移走、新目录尚未就位，此时：
    - 进程崩溃/断电会留下 target 缺失 + `.old` 残留，AD-5 声称“on failure previous directory remains intact”只在显式失败回滚时成立，不覆盖 kill -9/断电；
    - 并发读请求可能看到 404/空。
  - Windows 上：目录内有文件句柄被 HTTP 响应、杀毒/索引服务占用时，目录 rename/删除可能失败（`ERROR_ACCESS_DENIED`/`ERROR_SHARING_VIOLATION`）；Go 的 `os.Rename` 不重试。另外 Windows 大小写不敏感，仓库内仅大小写不同的文件/目录会冲突。
  - `.staging/<task-id>` 与 `projects/.staging` 需在索引扫描、备份、清理时一致排除；`gitage migrate`/扫描也必须跳过。
  - Linux 上同一文件系统内 `rename(staging, target)` 也不能直接覆盖非空目录（会 `ENOTEMPTY`），仍需要 swap 流程。
- **建议**：
  1. 明确这不是真正原子切换，改为“带启动恢复的交换协议”：任务开始/结束记录 swap 状态到 `deploy_task`（或 sidecar 文件）；启动时扫描 `.staging/`，若 target 缺失且存在对应 `.old` 则回滚恢复，若存在完整 staging 则补完 rename；过期 staging 清理；失败/重试可幂等。
  2. Windows 下 rename/删除加有界重试（短退避），必要时改用“先复制到新目录 + 清空旧目录内容再替换”并接受短暂窗口；测试杀毒/并发读场景。
  3. 文档明确 `projects/.staging` 与 `*.old` 生命周期及磁盘清理策略。

### F-08 [High] 文件服务路径安全遗漏符号链接逃逸；部署路径段与多级分支未校验

- **位置**：SPINE AD-11（117 行）；DESIGN §7.4、§14（296-305、469-477 行）
- **问题**：
  1. AD-11 仅用 `filepath.Rel` 做词法校验。若 `projects/` 产物内存在指向仓库外的符号链接（仓库可提交 symlink，部署复制时若保留则 `/raw` 可读取 `/etc/passwd`、`data/gitage.db`、`config.yaml` 等），词法路径仍在根内，校验会放行。旧 xcopy/rsync 对 symlink 行为也不安全/不一致。应在部署复制阶段拒绝/跳过 symlink（`os.Lstat` 检查 `ModeSymlink`），服务阶段用 Go 1.26 的 `os.Root` / `os.OpenRoot`（`os.Root.Open`、`fs.FS`）将访问限制在根内并消除 TOCTOU；词法校验用 `filepath.IsLocal` 或显式判断 `rel == ".." || strings.HasPrefix(rel, ".."+sep)`（仅查 `..` 子串会误伤 `..foo` 文件名，仅查前缀会漏绝对/盘符）。
  2. `owner/repo/branch` 直接作为 `projects/` 与 `repos/` 路径段，未定义校验：来自管理页绑定/手动部署输入的 owner/repo 可能包含 `..`、`/`、`\`；分支名在 git 中合法但含 `/`（多级分支）会生成嵌套目录，而 URL 路由 `/projects/:user/:project/:branch/*` 与 `/raw/:user/:project/:branch/*` 无法区分 `feature/foo` 是分支还是路径；Windows 上合法 git 分支名可能含非法文件名字符/保留名（`aux`、`con`、尾部 `.`、`:`` 等），或在 Linux 创建的仓库内容含 Windows 非法文件名，导致部署复制失败。
  3. 多级分支：DESIGN §7.3 宣称修复 `split('/')[2]` 截断，但目录布局与 URL 路由未同步定义；`/raw` 与 SPA 页面 URL 只能把 `branch` 当作单段（Gin `:branch` 不含 `/`）。同时 GitLab 嵌套 namespace（`group/subgroup/repo`）同理与 `owner/repo` 两段模型冲突。
- **建议**：
  1. 部署阶段：只复制 regular file / dir，拒绝或跳过 symlink，记录警告；服务阶段使用 `os.Root`（或 `EvalSymlinks` + 二次根校验），并处理 `filepath.IsLocal` 边界；`data/`、`repos/` 永不在服务根内。
  2. 对 owner/repo 做严格白名单校验（`^[A-Za-z0-9][A-Za-z0-9._-]*$`，拒绝 `.`/`..`/保留名），与 Git 平台实际允许的仓库名对齐后决定是否放宽。
  3. 明确多级分支策略：要么限制分支名不含 `/`（部署时拒绝并报错），要么对路径编码/hash 并在 API/路由用编码段（如 `%2F`，需 Gin `UseRawPath`）并把已知分支最长前缀匹配写入契约；GitLab 嵌套命名空间同样明确“仅支持单级 namespace”或调整模型。

### F-09 [Medium] modernc SQLite 的落地细节与单实例假设需写入契约

- **位置**：SPINE AD-4/AD-5；DESIGN §4（142-166 行）
- **现实校验**：`modernc.org/sqlite v1.64.0` 纯 Go、可配 `CGO_ENABLED=0`，与本地环境匹配；但它与 `mattn/go-sqlite3` 的 DSN/pragma 语法不同，且高并发写入行为不同。
- **建议**：
  1. 明确 DSN 使用 modernc 的 `_pragma=` 写法（如 `?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)`），不要照搬 `_foreign_keys=on&_journal_mode=WAL`。
  2. 单实例单二进制假设写入 AD：SQLite 文件 + `projects/` 体积决定不支持多实例同时工作；启动恢复 `UPDATE running -> queued` 在多实例下会双跑任务。若未来多实例，需 leader 锁/租约。
  3. 写并发：`database/sql` 连接池建议单写连接（或事务内 `BEGIN IMMEDIATE`）避免 `SQLITE_BUSY`；任务 claim 用事务/`RETURNING` 原子更新；WAL 下备份需同时处理 `-wal`/`-shm` 或使用 `VACUUM INTO`/在线备份 API。
  4. 崩溃重启把 `running` 全量重置为 `queued` 可能形成“毒任务无限重启循环”，建议限制自动恢复次数（attempt 上限）或标记 `failed` 等人工干预。
  5. `ristretto` 在 DESIGN §8.5 是“可选/自建 LRU 均可”，未进 Stack；本项目数据量小，建议用 `sync.RWMutex + map[fullName]...` 或简单 LRU，避免引入 ristretto 的异步 admission 复杂度；若用则补入 Stack 并锁定版本。

### F-10 [Medium] Gin + `go:embed` 工程细节与默认行为冲突（未在结构种子/契约中体现）

- **位置**：SPINE AD-1/AD-10、Structural Seed（160-180 行）；DESIGN §10.2（388 行）
- **问题**：
  1. `go:embed` 不能跨包目录向上引用（不支持 `..`）。`//go:embed web/dist` 必须写在包含 `web/dist` 的包目录中（如新增 `web/embed.go`，`package web`，写 `//go:embed all:web/dist`）；`all:` 前缀不能省（否则跳过 `.` 开头文件）；`web/dist` 不存在或为空会导致编译失败，需要占位或 build tag。Structural Seed 没有 `web/embed.go`。
  2. Gin 默认 `RedirectTrailingSlash=true`、`RedirectFixedPath=false`（按版本）、`HandleMethodNotAllowed=false`：会与自定义旧 301 规则（SPINE/DESIGN：SPA 无尾斜杠补 `/` 且保留 query，API 不重定向）及 `/api/v1` 405/404 JSON 契约冲突；需显式设置 `gin.Engine` 的 `RedirectTrailingSlash=false`、`HandleMethodNotAllowed` 按需、`NoRoute` 分流（API JSON 404 / SPA `index.html` / 缺失 `/assets/*` 必须 404 而不是返回 index）。
  3. 带编码斜杠/中文/点的路径：Gin 默认解码路径再匹配，`%2F`、`..`、末尾点/空格在 Windows 上易出问题；`/raw/*filepath` 需评估 `UseRawPath=true` + `UnescapePathValues`，并只用解码一次的路径做安全校验。
  4. AD-10 “write endpoints reject unknown fields”：Gin `ShouldBindJSON` 默认**不**启用 `DisallowUnknownFields`，需全局 `gin.EnableDecoderDisallowUnknownFields = true` 或自定义 decoder/validator；不要误以为 binding 默认严格。
  5. `mime.TypeByExtension` 在不同 OS 结果不同（Windows 注册表/内置表，可能把 `.js` 变 `text/plain`、`.md` 缺失）；旧实现用固定 `app/assets/mime.json`。应把 MIME 表内置为 Go map/embed 文件保证跨平台一致，尤其影响 `/raw` 的 `Content-Type`、`charset=utf-8` 与浏览器渲染。
  6. Gin v1.12.0 的 `go.mod` 传递依赖较重（含 `quic-go`、`mongo-driver/v2`、sonic、validator 等），需在脚手架时看 `go mod graph`/二进制体积；若只追求轻量可评估 `chi` + 标准库 `net/http`（但 Gin 的 binding/middleware 生态更成熟，保留亦可，只需知情）。
- **建议**：结构种子补 `web/embed.go`；在 AD-1/AD-10 写明 Gin 路由开关与 NoRoute/405 行为；补固定 MIME 表；把上述开关写入脚手架验收清单。

### F-11 [Medium] 认证库可用，但配置与流程缺项需补齐（OIDC/OAuth2/LDAP）

- **位置**：SPINE AD-7（93 行）；DESIGN §6（235-254 行）、§11 配置（415-432 行）
- **现实校验**：`go-oidc/v3 v3.22.0`（`go 1.25`）、`x/oauth2 v0.38.0`、`go-ldap/ldap/v3 v3.4.15`（`go 1.26`）均可从内网源解析；与 Go 1.26 匹配。
- **建议/缺口**：
  1. **LDAP**：配置仅有 `url/bind_dn/bind_password/base_dn/user_filter`；需要 TLS 选项（`ldaps://` 或 StartTLS、自定义 CA/`InsecureSkipVerify`）、连接/读超时、`user_filter` 中用户输入必须用 `ldap.EscapeFilter` 转义（否则 LDAP 注入），并明确空白密码拒绝、搜索后以用户 DN 二次 Bind 的流程；`go-ldap` 的 `DialURL` 支持 `ldaps://`，StartTLS 需显式调用。
  2. **OIDC**：`oidc.NewProvider` 默认启动/首次登录时访问 issuer 的 discovery 文档，内网需配置 CA 或允许跳过校验（当前配置没有）；回调 URL 依赖 `PUBLIC_URL`；state/nonce/PKCE 与 state cookie 的过期/一次性校验需写入；允许邮箱域/自动建号/角色映射仅有文字描述，配置示例未给。
  3. **OAuth2（非 OIDC）**：配置只有 `enabled: false`，缺少 `auth_url/token_url/userinfo_url/scopes` 等；`auth.Provider` 接口方法同时含 `BeginLogin` 与 `Authenticate`，本地 provider 只实现后者、OIDC 只实现前者，建议拆成可选接口或返回 `ErrNotSupported` 并写明。
  4. **本地认证**：bcrypt 更简单成熟（注意 72 字节上限）；若选 argon2id 需约定 PHC 字符串格式与参数、升级策略。首次管理员初始化不能出现默认弱密码，随机密码只打印一次并强制修改或提示。
  5. **登录限流**与 CSRF：限流未列依赖（可用 `golang.org/x/time/rate`，需加入 Stack 或自实现）；登录 POST 也应校验 Origin/CSRF，避免 login CSRF。
  6. AD-7 措辞“所有 `/api/v1` 暴露 admin 数据的接口需鉴权”与 DESIGN 5.2 公开读接口并存，建议明确“公开只读内容 API 匿名，管理/写/敏感配置 API 需鉴权”。

### F-12 [Medium] 前端预览/渲染库版本与工程坑需钉死

- **位置**：SPINE `Stack`、AD-8（99 行）；DESIGN §8.4-8.5、§10.2（337-353、381-388 行）
- **问题**：
  1. Stack 写 `highlight.js 11.x or shiki latest`、`pdfjs-dist latest 5.x` 存在二选一/漂移未决：shiki 是 async highlighter、主题多但体积大（嵌入单二进制需 lazy chunk），highlight.js 11.13.0 同步、与旧实现风格接近、体积更可控；建议明确选 highlight.js 11.13.0（或 shiki 3.23.0/4.6.1 并设计按需加载）。
  2. `markdown-it 14.3.4` 属维护分支（latest 15.1.0），但可用；`markdown-it-anchor@10.1.0` 的 peer 依赖要求 `@types/markdown-it *`（TS 项目需补 `@types/markdown-it`），且其与 markdown-it 14/15 的实际 API 兼容性需 yarn 安装后验证。
  3. `pdfjs-dist@5.7.284`：Node engines `>=22.13.0 || >=24`；Vite 下需显式配置 worker（`pdfjs-dist/build/pdf.worker.min.mjs?url` 或 `GlobalWorkerOptions.workerSrc`），并复制 `cmaps/`、`standard_fonts/` 以支持中文 PDF；`vue-pdf-embed@2.1.7`（peer `vue ^3.3.0`）可作封装但需确认其内置 pdfjs 版本与自定义构建策略；pdfjs 6.5.438 已是最新，若留守 5.x 需写清理由并锁定。
  4. `mermaid 11.17.2`（latest 13.0.0）与 markdown-it 的集成需在渲染后异步 `mermaid.run`，注意安全配置 (`securityLevel`) 与失败降级；旧实现支持 `mermaid` 代码围栏与 `template` 提取，需对齐。
  5. Markdown 相对图片/链接规则：旧实现把 `/projects/.../<相对路径>` 替换为 `/raw/...`（`file.js:83-95`）；Vue Router history + `/raw` 文档根（F-05）语义必须一致，否则文档图片 404。
  6. 组件/E2E 测试工具（Vitest、Playwright、测试浏览器二进制）未进 Stack；离线环境下 Playwright 浏览器下载可能不可用，需确认内网镜像或预装路径。
- **建议**：Stack 表写入最终选定包与精确版本、移除 “or”；补 `@types/markdown-it`、`markdown-it-anchor`、`vue-pdf-embed`、`axios`、`dayjs`、测试工具；脚手架阶段跑通“中文 PDF + mermaid + 代码高亮 + markdown 相对图片”最小构建验证。

### F-13 [Medium] 迁移工具对旧 `storage/tokens.json` 结构与平台推断的现实假设；旧默认值/示例配置问题

- **位置**：SPINE AD-9（105 行）；DESIGN §11（410-412 行）、§12（444-453 行）；requirements FR-5.1、Storage 说明（100、137-141 行）
- **问题**：
  1. 旧 `storage/tokens.json` 是包装格式 `{ "__storage_meta": {...}, "data": [ {id,url,username,token,enabled,createdAt,updatedAt} ] }`（requirements 137-141 行）；DESIGN 只写“读取旧 storage/tokens.json → 每条 {url, username, token}”，实现若无包装解析会得到空/错数据；旧路径按 cwd 的 `storage/tokens.json` 解析，迁移命令需显式 `--legacy-root` 约定。
  2. 旧 Token 没有 platform 字段，且 `url` 可能只是 Git 平台实例根地址（如 `http://gitea.local:3000`）；仅凭 URL/主机无法可靠区分 Gitea/Gogs/GitLab/GitHub（自托管域名都可能）。迁移需用户确认或调用平台探测接口（`/api/v1/version`、`/api/v4/version`、`/api/v3/...` 等），并区分 PAT 与“用户名+密码/token”用途；`enabled=false` 的条目也应导入为禁用。
  3. 旧 `config` 默认含硬编码 `GIT_USERNAME=teamcity`、`GIT_PASSWORD=123asd` 及 `KK_FILE_VIEW=http://172.16.51.186:8012`（`app/config.js:15-20`）；DESIGN 示例配置也把 `http://172.16.51.186:8012` 写成默认值。虽然是内网地址非凭据，但 AD-9 要求示例默认不含环境真实信息，建议示例改为占位（`http://kkfileview.example.com`），迁移时对旧硬编码凭据只提示/要求重新录入，绝不写入新 YAML；`PROJECT_ROOT_PATH` 等绝对路径应原样保留并校验。
  4. 配置示例 `webhook.require_secret: true` 与 AD-6“强校验、无签名旧 Hook 拒绝入队”存在“可关闭”歧义；若保留开关需说明关闭仅用于迁移调试且属风险；否则删除。
- **建议**：迁移设计补充包装结构解析、平台类型推断/确认流程、dry-run 输出、幂等键（platform+base_url+name 或 url+username）；示例配置去环境真实 IP/默认凭据；明确 `require_secret` 取舍。

### F-14 [Medium] Webhook 去重、ping/test 事件、原始 body 验签与 GitLab delivery 头

- **位置**：SPINE AD-5/AD-6（81、87 行）；DESIGN §7.3（280-289 行）；requirements FR-1.2/1.6（32、37 行）
- **问题**：
  - AD-6 未定义 delivery 去重：Git 平台会重试 webhook，重复投递会入队多个 deploy_task（虽按仓库串行但浪费 clone/fetch，且可能把旧 commit 覆盖新 commit）。应利用 `X-Gitea-Delivery`/`X-Gogs-Delivery`/`X-GitHub-Delivery`/`X-Gitlab-Event-UUID`（或 `X-Gitlab-Webhook-UUID`）做幂等键/唯一约束。
  - 旧 FR-1.2 要求 `x-<host>-delivery` 头；但真实 GitLab 发送的是 `X-Gitlab-Event-UUID`/`X-Gitlab-Webhook-UUID`，**没有** `X-Gitlab-Delivery`（旧代码按 HOSTS 循环查 `x-gitlab-delivery`，会误拒真实 GitLab）。新 AD-6 未要求 delivery 头是合理的，不要从旧需求照搬。
  - 验签必须在 JSON 解析前对**原始请求字节**做 HMAC（Gitea/GitHub），并限制最大 body 大小；若先解析再序列化验签会因空白/键序失败。
  - ping/test/未知事件：见 F-02；需定义响应码与是否入队，避免平台因非 2xx 禁用 hook。
- **建议**：deploy_task 增加 `delivery_id`（或 `payload_hash`）唯一约束/去重窗口；写明按平台取哪个 delivery/UUID 头（GitLab 用 Event-UUID/Webhook-UUID，可能缺失时回退 `(ref, before, after)` 短窗去重）；ping/test 在通过验签后返回 200 ignored；原始 body 限制（如 5–10 MiB）并验签先行。

### F-15 [Medium] Webhook 阶段远端读取 `gitage.config.json` 的四平台端点未验证，且存在与 clone commit 的竞态

- **位置**：SPINE AD-6；DESIGN §7.1 第 2 点、§7.3（266、287 行）；旧代码 `app/routes/hook.js:42-45`
- **问题**：
  - 旧实现仅拼 Gitea 的 `contents` API（`repository.html_url + /api/v1/repos/{full_name}/contents/gitage.config.json?ref={after}`），新需求要求四平台；各平台端点/头部/返回值不同：
    - Gitea/Gogs：`GET /api/v1/repos/{owner}/{repo}/contents/gitage.config.json?ref=<sha>`（返回 base64 content；Gogs 旧版 contents API 可用性依赖版本）；
    - GitLab：`GET /api/v4/projects/{id}/repository/files/gitage.config.json/raw?ref=<sha>` 或 `/repository/files/...` JSON；
    - GitHub/GHE：`GET /repos/{owner}/{repo}/contents/gitage.config.json?ref=<sha>` + `Accept: application/vnd.github+json`，GHE base path 含 `/api/v3`。
  - 竞态：webhook 到达后通过 API 读取配置，若分支又前进或 API 返回的 `ref` 与随后 clone 的 commit 不一致，`branch/tag/ignore` 过滤与最终产物可能不一致；更稳妥是 worker 拉到目标 commit 后读 worktree 内配置，或至少固定 `commit_after` 做 checkout。
  - GitLab 嵌套 namespace 与 `owner/repo` 两段模型冲突（见 F-08）；从 payload 解析 `project.path_with_namespace` 需确定切分规则。
- **建议**：平台适配矩阵补“读取仓库配置”的端点/解析方式；worker 以 `commit_after`（或手动指定 ref）为单一事实固定检出，配置过滤优先在 worker 中做或校验 API 返回的 ref；Gogs contents API 兼容性列 §5 验证项。

### F-16 [Medium] 部署队列串行粒度文档不一致、ignore 语义变化、手动触发与锁边界

- **位置**：SPINE AD-5（“at most one running task per `fullName`”）；DESIGN §7.4（“同一 owner/repo 通过 in-process keyed mutex 串行（不同分支也串行）”）；旧实现 `app/misc/deploy.js:138-177`
- **问题**：
  - 两份文档串行粒度冲突：AD-5 按 `fullName`（owner/repo/branch）锁，DESIGN 按 owner/repo 锁。不同分支共享仓库但工作目录独立（`repos/<owner>/<repo>/<branch>`）；如果按 owner/repo 串行更保守且与旧 `.ignore/<owner>/<repo>.txt` 时代一致；应统一并写入 AD-5。按 fullName 锁时不同分支并发 fetch 各自目录通常安全，但同一 binding 的 hook/配置/任务状态、磁盘峰值和 staging 清理需考虑。
  - ignore 语义：旧 Windows 用 `xcopy /EXCLUDE`（绝对路径子串排除），Linux 用 `rsync --exclude-from`（相对模式），两者行为不同且含隐含规则（`.git` 追加；历史 `.ignore` 文件拼接）；新统一用 `doublestar`（`**/` 语法、锚定规则）会改变旧 `gitage.config.json` 中如 `node_modules`、`dist` 的匹配范围（`doublestar` 默认仅匹配根层，rsync 无斜杠模式可匹配任意层）。需明确兼容语义（如化简为匹配任意层/根层）并在迁移/文档中说明；仍强制忽略 `.git`、不复制 symlink。
  - 手动部署 `POST /admin/repositories/:id/deploy` 需校验 `branch/ref`（防止以 `-` 开头被 git 当作选项；`git check-ref-format` 或 `--` 分隔）；`git clean -fd` 会删除未跟踪文件，需确保在写 `gitage.push.json` 之前执行（当前顺序正确，但需固定步骤顺序并测试）。
  - 任务状态与缓存失效：部署成功后缓存失效、任务成功标记的顺序；若缓存失效前崩溃可能导致旧数据（重启重建可恢复）；启动时全量重建索引可覆盖。
- **建议**：统一 AD-5 与 DESIGN 的锁粒度（建议 owner/repo）；写清 ignore 规则匹配语义与 `.assets` 等过滤关系（展示过滤 `."` 开头/`.assets` 是目录列举过滤，不是部署 ignore；旧部署不会因 `.assets` 过滤不复制，注意 `gitage.config.json` 的 `ignore` 才决定复制）；手动部署 ref 校验与 git 选项注入防护写入 AD-5/安全清单；固定 deploy 步骤与崩溃恢复点。

### F-17 [Low] 其他工程注意与一致性小项

- **Logging**：`lumberjack v2.2.1` 可用但 2023 年后无更新；它只做轮转 `io.Writer`，日志级别/JSON/脱敏仍由 `slog` 负责；Windows 下多进程/外部占用日志文件时轮转可能失败，需单实例假设与错误容忍。`slog.NewJSONHandler(io.MultiWriter(os.Stdout, lj))` 可在启动时构造。
- **YAML**：`gopkg.in/yaml.v3 v3.0.1` 多年未更新但稳定；建议 `decoder.KnownFields(true)` 严格校验配置；环境变量覆盖 `GITAGE_` + 下划线映射嵌套键（`server.port` → `GITAGE_SERVER_PORT`）需定义歧义规则（如键名含下划线时）并用测试覆盖。
- **编码**：AD-11 需明确 BOM 包含 UTF-16 LE/BE（旧 `charsets.js` 支持）与 UTF-8 BOM 去除；GB18030/GBK 回退仅用于文本候选（按扩展名/`Content-Type` 判定），避免二进制误判；`x/text/encoding/simplifiedchinese.GB18030` 解码异常字节策略要定义。
- **HTTP 静态/流式**：文件流建议用 `http.ServeContent`（自动 `Range`/`If-Modified-Since`/`If-None-Match`/HEAD/Content-Length），但需自行设置 `ETag` 与 `Content-Type`（含 charset）并注意 `Content-Disposition` 的 RFC 5987 编码与头注入（`filename*` + ASCII fallback，拒绝控制字符）。
- **CSP/iframe**：若启用 CSP，需为 kkFileView 的 iframe 配置 `frame-src <KK_ORIGIN>`，PDF.js worker 可能需要 `worker-src`；配置示例未提 CSP，若可选需说明影响。
- **测试/依赖**：DESIGN §15 提到 Playwright/组件测试但 Stack 无版本；离线环境需确认内网 npm 镜像与 Playwright 浏览器获取方式；建议后端 `go test ./...` + `httptest` 优先，前端构建后再跑 E2E。
- **旧 URL 兼容**：旧 `/misc/about/` 页面路径在新设计用 `/about`（DESIGN 10.1），未说明是否保留重定向；`/projects/:user/:project/:branch/*` 页面文件不存在时旧返回 200 explorer，新 SPA 可能显示 404/目录页，属行为差异，需验收确认（非栈问题，但属兼容风险）。
- **`go:embed`/构建产物**：前端构建产物哈希、`/assets/**` 长缓存 + `index.html` no-cache 的策略应写入 AD-1；`GITAGE_WEB_DIR` 覆盖嵌入目录的优先级与安全边界（只读配置路径）需定义。

---

## 4. 对 Stack 表的建议修订（可直接照抄并锁定）

| Name | 建议值（2026-12-17 内网源可解析） |
| --- | --- |
| Go | 1.26.x（实测 go1.26.3；最低 1.26.0，因 modernc/sqlite 与 ldap/v3） |
| gin | `github.com/gin-gonic/gin v1.12.0`（go 1.25+；脚手架时检查传递依赖/体积） |
| SQLite driver | `modernc.org/sqlite v1.64.0`（CGO_ENABLED=0，已实测源可达） |
| YAML | `gopkg.in/yaml.v3 v3.0.1` |
| Logging rotation | `gopkg.in/natefinch/lumberjack.v2 v2.2.1` |
| auth | `golang.org/x/oauth2 v0.38.0`、`github.com/coreos/go-oidc/v3 v3.22.0`、`github.com/go-ldap/ldap/v3 v3.4.15` |
| crypto/text/glob | `golang.org/x/crypto v0.62.0`、`golang.org/x/text v0.45.0`、`github.com/bmatcuk/doublestar/v4 v4.10.7` |
| rate limit（如需） | `golang.org/x/time`（最新版以 `go get` 解析并锁定） |
| git | system CLI >= 2.30（本机实测 2.52.0） |
| Node（构建） | >= 22.13（实测 22.23.5；Vite 7 需 >=22.12，pdfjs-dist 5.7 需 >=22.13；不要只写 Volta 24.10.0） |
| Vue / Vite / TS | `vue 3.5.47`、`vite 7.3.8`（或另行决定升级 8.4.4）、`typescript 5.9.3`（或另行决定 7.0.2） |
| Router/State/UI | `vue-router 4.6.5`、`pinia 3.0.4`、`element-plus 2.14.9` |
| Markdown/Highlight | `markdown-it 14.3.4` + `markdown-it-anchor 10.1.0` + `@types/markdown-it`（按需）+ **二选一**：`highlight.js 11.13.0` 或 `shiki 4.6.1`（如选 shiki 需按需加载） |
| Mermaid | `mermaid 11.17.2`（或另行决定 13.0.0） |
| PDF | `pdfjs-dist 5.7.284`（或 `vue-pdf-embed 2.1.7`，需确认其 pdfjs 版本/worker 策略；升级 6.5.438 需 Node>=22.13） |
| HTTP/时间（前端） | `axios 1.22.0`、`dayjs 1.11.23` |
| kkFileView | external service；实测 `http://172.16.51.186:8012` 可达，版本/编码契约需现场实测（见 F-06） |

> 说明：以上均为内网源实测可解析版本，但最终仍应以脚手架阶段 `go mod tidy` / `yarn install` 生成并提交 `go.mod`/`go.sum`/`yarn.lock` 的结果为准；这属于**已确认源可达、具体传递依赖待脚手架锁定**。

---

## 5. 必须在脚手架/集成阶段实测的“未验证项”清单

1. **四平台真实行为**（无法离线核验）：Gitea/Gogs/GitLab/GitHub 各自目标版本的
   - hook 创建/列表/更新/删除端点、HTTP 方法、body 字段（Gitea `config.secret`、GitLab `push_events`/`tag_push_events`、GitHub `name:"web"`）；
   - 验签头精确格式（尤其 Gitea `X-Gitea-Signature` 是否裸 hex、GitHub `X-Hub-Signature-256` 前缀、Gogs 是否支持 secret/signature）；
   - 事件头取值（GitLab `Push Hook`/`Tag Push Hook`）与 `create`/tag 行为、ping/test 事件、delivery/UUID 头名称；
   - 仓库配置读取端点（contents/raw）与 Gogs contents API 可用性；
   - API base path（GHE `/api/v3`、GitLab 相对路径根/嵌套 namespace）；
   - 样本 payload 抓包入库作为单测 fixture。
2. **kkFileView**：当前部署版本对标准 Base64 vs URL-safe Base64、`encodeURI` 顺序、中文/空格/`#`/`?` 文件名的实际行为；kkFileView 服务端对 `PUBLIC_URL/raw/...` 的网络可达性；真实 doc/docx/xls/xlsx/ppt/pptx/vsdx/xmind 预览验收（本机仅验证了 HTTP 200 和标准 base64 返回“代码预览”页）。
3. **Git 认证**：四平台 `GIT_ASKPASS`/scoped header 的 clone/fetch 实测；私有 CA/自签 HTTPS 场景；分支名含 `/`、中文文件名、仓库含符号链接/Windows 非法文件名的行为。
4. **OIDC/OAuth2/LDAP**：目标 IdP 的 discovery、回调 URL、TLS/CA、claim 映射；LDAP/LDAPS/StartTLS、`user_filter` 转义、空白密码、超时；登录限流与 CSRF 实测。
5. **Go 依赖解析**：`go mod tidy` 后 gin v1.12.0 传递依赖（quic-go/mongo-driver 等）与最终二进制体积；Go 1.26.3 + modernc v1.64.0 在 Windows/Linux 的构建与压力测试。
6. **前端构建**：Vite 7.3.8 在 Node 22.23.5 下构建；pdfjs-dist 5.7.284 worker/cmaps 中文 PDF；markdown-it-anchor 与 markdown-it 14 兼容；shiki/highlight.js 二选一的最终产物体积；Element Plus 按需导入；Playwright 浏览器在离线内网的可获取性。
7. **Windows 发布语义**：目录 rename/删除在并发读、杀毒/索引占用下的重试与失败恢复；启动时 `.staging`/`.old` 恢复逻辑的故障注入测试。
8. **migration**：`projects.tar`/`cache.tar` 真实样本（含 `#pending#`、旧 `.cache`、GB2312/UTF-16 文件、多级分支、旧 `storage/tokens.json` 包装结构）的迁移与对照验收。

---

## 6. 逐项决策核对摘要

| 决策 | 现实校验结果 | 结论 |
| --- | --- | --- |
| Go 1.26 | 本机 go1.26.3；modernc/sqlite、ldap/v3 要求 1.26.0 | 通过（写死最低 1.26.0） |
| Gin | 内网 v1.12.0 可解析；需处理 Redirect/NoRoute/RawPath/DisallowUnknownFields；依赖较重 | 有条件通过（补 Gin 开关/embed/MIME 细节） |
| modernc.org/sqlite | 纯 Go、CGO=0 匹配、v1.64.0 可解析；需 modernc DSN pragma、单写连接、单实例假设 | 有条件通过 |
| Vue 3.5 + Vite + TS + Pinia + Router + Element Plus | 指定主版本都可在内网源获取；Node 22.23.5 满足 Vite 7/pdfjs 5.7；但 latest 已漂移、Volta 声明陈旧 | 有条件通过（钉版本/统一 Node 基线） |
| markdown-it + highlight/shiki + mermaid | 14.3.4 / 11.13.0 / 4.6.1 / 11.17.2 可解析；highlight vs shiki 未决；anchor peer 要补类型 | 有条件通过（二选一、补 peer） |
| pdfjs-dist | 5.7.284 可解析但 Node>=22.13；worker/cmaps 工程配置未写；latest 6.5.438 | 有条件通过（补 worker/cmaps/Node） |
| OIDC/OAuth2/LDAP | 三库可解析且 Go 版本匹配；配置缺 TLS/端点/转义/限流 | 有条件通过（补配置/流程） |
| lumberjack / yaml.v3 | 可解析、可用但版本较旧；slog 集成可行 | 通过（低风险） |
| go:embed + SPA | 可行；需 `all:`、embed 包位于 web 根、dist 占位；Gin fallback 冲突需配置 | 有条件通过（结构种子补 embed.go） |
| kkFileView 集成 | 服务可达；编码格式与旧实现/实测不一致，URL-safe 风险 | 不通过（需改回标准 base64 并现场实测） |
| git CLI 凭据注入 | git 2.52 可用；`-c http.extraHeader` argv 泄露、平台格式不一 | 不通过（改 GIT_ASKPASS/环境注入） |
| 四平台 hooks API / 验签 | Gitea 签名头、GitLab 字段/事件名、GitHub name/GHE base path、Gogs secret 均存在错漏或未验证 | 不通过（补适配矩阵并实测） |

---

*本评审只读分析，未修改仓库代码或架构文档；仅生成本文件。*
