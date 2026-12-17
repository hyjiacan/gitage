# Gitage 系统设计补充（可实施细节）

> 承接 `ARCHITECTURE-SPINE.md`（AD-1..AD-13）与 `DESIGN.md`。本文档补全实现级细节与对基线文档的 6 项修订（§A）。

## A. 对 spine/DESIGN 的修订（均来自阶段 1 评审）

- **A.1 内容根相对路径**：`tree` 请求参数 `path`、`TreeNode.path`、`CatalogNode.file`、`/api/v1/.../file?path=`、`file-meta?paths=` 一律相对**内容根** `projects/<owner>/<repo>/<branchKey>/<config.path||"docs">`（空路径=内容根）；`/raw` 请求路径亦相对内容根（`/readme.*` 特例除外，从分支根解析）。与文档 URL `/projects/:u/:p/:b/<path>` 对齐。取代 AD-10 “tree path 相对分支根”的表述。
- **A.2 Cookie Secure 默认值**：代码默认 `security.cookie_secure: true`；`config.example.yaml` 对外示例保持 true，内网纯 HTTP/本地开发/测试显式设 false。`PUBLIC_URL` 建议配置；CSRF 在 `PUBLIC_URL` 为空时回退比较 `Origin/Referer` 的 host 与请求 `Host`，仍强制 `X-Requested-With`。
- **A.3 绑定唯一键**：`repository_binding` 唯一键 `(credential_id, owner, repo, branch)`，支持同一仓库多分支绑定。Webhook 按 `owner/repo` 取全部候选绑定 → 过滤凭据平台与事件平台匹配 → 逐个用其 secret 验签 → 取验签通过且分支/事件规则匹配的绑定；均不通过返回 401。
- **A.4 元信息索引键**：`file_meta_index` / `file_index_state` 以 `(owner, repo, branch_key)` 为键，独立于 binding。
- **A.5 logout/CSRF**：`POST /api/v1/auth/logout` 匿名幂等返回 204；CSRF 规则见 A.2。
- **A.6 部署队列列补充**：`deploy_task` 增加 `push_json`（归一化后的 Gitea 兼容载荷，部署时写入 `gitage.push.json`）；`payload_json` 保留原始载荷。

## B. 配置模型（`config.example.yaml` 为准）

```yaml
site:
  name: Gitage
  description: Git 驱动的内网静态站点与文档服务
server:
  host: 0.0.0.0
  port: 1997
  public_url: ""            # 如 https://gitage.example.com；为空时 webhook 注册/RBCA 回退请求 Host
paths:
  project_root: projects
  checkout_root: repos
  log_dir: logs
  data_dir: data
database:
  path: ""                  # 空 => <data_dir>/gitage.db
log:
  level: info
  file: true
preview:
  kkfileview_url: ""        # 为空时 office 降级 download
security:
  master_key: ""            # 或 GITAGE_MASTER_KEY；存在密文时缺失 fail-closed
  cookie_secure: true
  session_ttl_hours: 168
  login_rate_limit: 10      # 每 5 分钟每 (ip+username) 失败次数上限
auth:
  local:
    enabled: true
  oidc:
    enabled: false
    issuer_url: ""
    client_id: ""
    client_secret: ""
    scopes: ["openid", "profile", "email"]
    allowed_email_domains: []
  oauth2:
    enabled: false
    auth_url: ""
    token_url: ""
    userinfo_url: ""
    client_id: ""
    client_secret: ""
    username_field: "login"
    email_field: "email"
    display_name_field: "name"
    allowed_email_domains: []
  ldap:
    enabled: false
    url: ""                 # ldaps:// 或配合 start_tls
    start_tls: true
    bind_dn: ""
    bind_password: ""
    base_dn: ""
    user_filter: "(uid=%s)"
    display_name_attr: "displayName"
    email_attr: "mail"
    allowed_email_domains: []
deploy:
  max_concurrent: 3
file_info:
  mode: indexed             # off | lazy | indexed
  initial_scan_days: 365
  initial_scan_max_commits: 1000
```

环境变量：`GITAGE_` + 嵌套路径大写、`__` 或 `_` 均可（`GITAGE_SERVER_PORT`、`GITAGE_SECURITY_MASTER_KEY`、`GITAGE_SERVER_PUBLIC_URL`、`GITAGE_DATABASE_PATH`...）；额外兼容 `GITAGE_MASTER_KEY`、`GITAGE_CONFIG`、`GITAGE_WEB_DIR`。CLI：`--config <file>`、`--host`、`--port`。相对路径相对进程 cwd（或 config 文件所在目录？——定为相对 config 文件所在目录，若 config 为空则相对 cwd）。

## C. 路由与中间件链

Gin：`RedirectTrailingSlash=false`、`RemoveExtraSlash=false`、`HandleMethodNotAllowed=false`、`TrustedProxies=nil`。
1. 全局：Recovery（返回 JSON 500 envelope + 日志）、安全头（nosniff）、请求日志（脱敏）。
2. `/api/v1`：JSON body 限制；写方法 CSRF（Origin/Referer + X-Requested-With）→ 鉴权中间件（解析 cookie，`/me/**` 需登录，`/admin/**` 需 admin）→ handler。公开白名单路由不挂鉴权。
3. `/hook/`：单独读取 body（5 MiB），不经过 CSRF。
4. `/raw/**`：读锁 + 部署状态检查 + 路径解析。
5. `/assets/**`、SPA、`/healthz`。
6. `NoRoute`：按路径前缀判断：`/api/` → JSON 404；页面/其他 → SPA fallback 规则。

## D. 认证细节

- 密码哈希：argon2id，参数 m=19456 KiB, t=2, p=1, salt 16B, key 32B；格式 `$argon2id$v=19$m=19456,t=2,p=1$<b64salt>$<b64hash>`；常量时间比较。
- `gitage init-admin`：flag `--username`（默认 `admin`）、`--password`（或 `GITAGE_ADMIN_PASSWORD`；缺失时交互读取两次，非交互报错）；密码 ≥8；已存在同名用户拒绝（退出码 1）；写审计。
- 会话 cookie：名 `gitage_session`；`HttpOnly; SameSite=Lax; Path=/`；`Secure` 按配置；`Max-Age` = ttl；每次 HTTP 鉴权通过且剩余有效期 < ttl/2 时滑动续期（重写 cookie 与 DB expires_at）。
- CSRF：非安全方法：`X-Requested-With` 必须等于 `XMLHttpRequest`；Origin 优先，否则 Referer；解析后 scheme+host(+port) 与 `PUBLIC_URL`（或请求 `scheme://Host`）比较，不一致 403。
- 登录限流：内存窗口 5 分钟，key = ip + "|" + username；成功清零；超过阈值 429。
- 无管理员：`POST /auth/login`、LDAP 登录返回 503 `SERVICE_UNAVAILABLE`（message: 系统尚未初始化管理员）。
- 外部 Provider：
  - `Provider` 接口（仅此一个显式接口，符合 AD-3）：`BeginLogin` / `HandleCallback`（OIDC/OAuth2）与 `AuthenticateUsernamePassword`（LDAP）。
  - OIDC：`coreos/go-oidc/v3`，PKCE(S256)+state+nonce，cookie 暂存（HttpOnly，5 分钟），校验 ID Token issuer/audience/expiry/签名；取 `preferred_username`/`email`/`name`。
  - OAuth2：`golang.org/x/oauth2`，state+PKCE，换取 token 后访问 userinfo URL JSON 映射字段。
  - LDAP：`go-ldap/ldap/v3`，强制 `ldaps://` 或 StartTLS；服务账号 bind 搜索用户（`ldap.EscapeFilter` 转义用户名）→ 用户 DN + 密码重新 bind；超时 5s。
  - 身份映射：`auth_identity(provider, subject)`；命中则登录；未命中仅在 `allowed_email_domains` 允许（或列表为空=不限制？——定为列表为空时不自动建号，须管理员预建绑定；非空且邮箱域匹配时自动建 `user` 角色账号）；绝不按邮箱自动绑定已有账号（尤其 admin）。
  - OIDC/OAuth2 登录成功后建立会话并 302 到 `/manage`。

## E. 平台凭据与 Hook 注册

- 校验：`platform ∈ {gitea,gogs,gitlab,github}`；`base_url` 必须 http/https（或 `file://` 仅用于本地镜像/测试，需注释说明）；`name` 非空 ≤64；`auth_type=basic` 时 `username` 必填、`secret` 为密码（可更新时留空保留旧值）。
- `secret` 仅在创建/更新时传入；API 永不返回明文；测试接口用解密 secret 调平台 `/user`（或等效）返回 `{ok, message, username}`。
- 平台 API 适配：
  - Gitea (`gitea`): 基础 `/api/v1`；认证 `Authorization: token <pat>`（basic 用 Basic auth）；`GET /user`；hooks `GET/POST /repos/{owner}/{repo}/hooks`、`PATCH/DELETE /repos/{owner}/{repo}/hooks/{id}`；`GET /repos/{owner}/{repo}/contents/{path}?ref=`（base64 content）；hook body `{type:"gitea", config:{url, content_type:"json", secret}, events:["push","create"], active:true}`。
  - Gogs (`gogs`): `/api/v1`；hooks 同路径；`GET /repos/{owner}/{repo}/raw/{path}?ref=`；hook body `{type:"gogs", config:{url, content_type:"json", secret}, events:["push","create"], active:true}`；若服务端不支持 config.secret，回调 URL 附加 `?secret=<secret>`（实现：hook URL 记录时保留 base url，Gogs 的 hook 注册 url 使用 `<hook_url>?secret=<secret>`，webhook 验签同时接受 query secret）。
  - GitLab (`gitlab`): 基础 `/api/v4`；认证 `PRIVATE-TOKEN: <pat>`（basic 用 Basic auth）；`GET /user`；hooks `GET/POST /projects/{url.PathEscape(owner/repo)}/hooks`、`PUT/DELETE .../hooks/{id}`；body `{url, token, push_events:true, tag_push_events:true, enable_ssl_verification:true}`；`GET /projects/{id}/repository/files/{url.PathEscape(path)}/raw?ref=`。
  - GitHub (`github`): `base_url` 为 API base（`https://api.github.com` 或企业 `https://host/api/v3`）；认证 `Authorization: Bearer <pat>`（或 token）；`GET /user`；hooks `GET/POST /repos/{owner}/{repo}/hooks`、`PATCH/DELETE .../hooks/{id}`；body `{name:"web", active:true, events:["push","create"], config:{url, content_type:"json", secret, insecure_ssl:"0"}}`；`GET /repos/{owner}/{repo}/contents/{path}?ref=`（base64）。
- Hook 幂等：列出全部 hooks 按 `config.url`（Gogs 比较忽略 query）匹配现有 hook → 存在 update，否则 create；结果写 `webhook_id` 与 `hook_url = <PUBLIC_URL>/hook/`（PUBLIC_URL 为空则返回 412 `PRECONDITION_FAILED`）。删除：有 webhook_id 调 DELETE，404 视为成功。
- secret 生成：32 字节随机 → hex（64 字符）；创建绑定时默认生成并加密；`POST .../hook` 若尚无 secret 则生成，已有则复用（并返回 `webhookSecret` 一次性仅在本次响应中）。

## F. Webhook 处理与归一化

流程：读取 raw body → 识别头（顺序 gitea,gogs,gitlab,github）→ 解析事件名称校验是否支持 → 解析 payload JSON → 提取 `repository.owner`/`repository.full_name`/`repository.name`（兼容 GitLab `project`、GitHub `repository`）→ 候选绑定（owner/repo）→ 逐候选：凭据平台 == 事件平台 且验签通过 → 分支/事件匹配（见下）→ 过滤通过则入队并返回。
- 验签：Gitea `X-Gitea-Signature` hex(HMAC-SHA256(secret, body))；GitHub `X-Hub-Signature-256` 必须 `sha256=` + hex；GitLab `X-Gitlab-Token`；Gogs query `secret`（或 header `X-Gogs-Signature` HMAC 若存在一并支持）。全部 `hmac.Equal`/`subtle.ConstantTimeCompare`。
- 事件：
  - Gitea/Gogs：`push`、`create`；`create` payload `ref_type ∈ {branch, tag}`、`ref` 为名称。忽略其他。
  - GitLab：`Push Hook`、`Tag Push Hook`；`checkout_sha`/`after`；`project.path_with_namespace`；`user_username`。
  - GitHub：`push`、`create`；`ref`；create 的 `ref_type`。
- 分支/标签规则：
  - push 事件：`ref` 必须 `refs/heads/<name>`；目标分支 `name` 必须等于绑定 `branch`；若配置 `gitage.config.json` 的 `branch` 非空且不等于绑定分支 → 忽略（`Ignore: config branch mismatch`）；配置 `tag:true` 时 push 忽略。
  - tag 事件：仅当配置 `tag:true` 且绑定分支匹配配置 branch（若配置 branch 非空且 ≠ 绑定分支 → 忽略）时接受；部署到绑定 `branch`/`branchKey` 目录；`ref` 存 `refs/tags/<tag>`。配置 `tag:false` 时 tag 事件忽略。
  - 配置获取：使用凭据按 ref（tag 事件用 tag ref；push 用 commit after 或分支名）调平台 GetFile("gitage.config.json")；失败时回退读取已部署分支目录中的 `gitage.config.json`；再失败用默认配置（`{branch:"master", tag:false, ignore:[], path:"docs"}`）。配置 `branch` 为空/缺省时：默认值仅当绑定分支为 `master` 时视为 `master`，否则不强制（支持自定义/多级分支）；即比较逻辑：`expected := cfg.Branch; if expected == "" && binding.Branch == "master" { expected = "master" }; if expected != "" && expected != binding.Branch { ignore }`。
- 归一化（写入 `push_json` → `gitage.push.json`）：
  ```json
  {
    "ref": "refs/heads/master",
    "before": "<sha>",
    "after": "<sha>",
    "compare_url": "<html_url>/compare/<before>...<after>",
    "commits": [{"id","message","url","author":{"name","email","username"},"committer":{"name","email","username"},"timestamp","added":[],"removed":[],"modified":[]}],
    "head_commit": {...} | null,
    "repository": {"id","name","full_name","description","html_url","clone_url","ssh_url","website","private","fork","created_at","updated_at","pushed_at","default_branch","owner":{"id","login","username","full_name","email","avatar_url"}},
    "pusher": {"id","login","username","full_name","email","avatar_url"},
    "sender": {...},
    "forced": false
  }
  ```
  Gitea/Gogs 原载荷已基本符合：原样保留并补缺省字段（不改字段名）。GitLab/GitHub 按映射构造。
- 去重：`delivery_id` 取 `X-Gitea-Delivery`/`X-Gogs-Delivery`/`X-GitHub-Delivery`/`X-Gitlab-Event-UUID`；唯一索引冲突时返回 200 Duplicate。
- 响应：`Content-Type: application/json`。

## G. 部署 Worker

- 状态机：`queued→running→success|failed`；`failed→queued` 重试（attempt+1，清空 error/started/finished）。
- 调度循环：通知 channel + 500ms ticker；事务/条件更新 `UPDATE deploy_task SET status='running', started_at=? WHERE id=? AND status='queued'`（rowsAffected=1 才执行）。并发计数 `deploy.max_concurrent`（默认 3，最小 1）；同 `owner/repo` 串行（activeRepos map）。启动时：`UPDATE deploy_task SET status='queued', started_at='' WHERE status='running'`；恢复 `projects/.staging/*` 中的 `.old` 目录；删除孤儿 staging。
- 版本化忽略规则：`ignore` 来自工作区 `gitage.config.json` 的 `ignore` 数组；匹配使用 `doublestar.Match` 对相对分支根、斜杠规范化路径；对文件路径及其任一目录前缀匹配即排除；`.git` 恒排除；`gitage.config.json`/`gitage.push.json` 恒包含；不复制符号链接（跳过或按普通文件复制，定为跳过并记录警告）。
- Git 命令（工作区 `repos/<owner>/<repo>/<branchKey>`）：
  - 新：`git -c credential.helper= clone --branch <branch> --single-branch --no-tags <cloneURL> <dir>`（tag 任务额外 fetch tag）。克隆 URL：由凭据 base_url 推导：针对 `github` 且 host 为 `api.github.com` → `https://github.com`；针对 `github`/`gitea`/`gogs` base_url 若以 `/api/v3` 或 `/api/v1` 结尾则去掉；其余 `strings.TrimRight(base, "/") + "/" + owner + "/" + repo + ".git"`。`file://` base 支持 `file:///path + "/" + owner + "/" + repo + ".git"`。
  - 已有：`git remote set-url origin <cloneURL>`；push 任务：`git fetch --prune origin +refs/heads/<branch>:refs/remotes/origin/<branch>` → `git checkout -f -B <branch> origin/<branch>` → `git reset --hard origin/<branch>` → `git clean -fdx`；tag 任务：`git fetch --prune origin +refs/tags/<tag>:refs/tags/<tag>` → `git checkout -f --detach <tag>`。首次 clone 后同样执行 checkout 保证。
  - 记录 `git rev-parse HEAD` 为 commit_after。
  - 环境：继承 `os.Environ()` 并强制 `GIT_TERMINAL_PROMPT=0`、`GIT_ASKPASS=<askpass路径>`、`GITAGE_GIT_USERNAME`、`GITAGE_GIT_PASSWORD`、`GIT_CONFIG_NOSYSTEM=1`？保留系统配置但命令行 `-c credential.helper=`；askpass 路径：当运行中的可执行文件名为 `gitage`/`gitage.exe` 时 `GIT_ASKPASS=<exe>` 并带命令 `__askpass`？GIT_ASKPASS 无法传参数；因此统一在 `<data_dir>/askpass/askpass.cmd`（Windows）或 `askpass.sh`（Unix，0700）写入不含量秘密的静态脚本：Windows `.cmd` 判断 `%1` 是否包含 `Username`/`username`/`sername` 输出 `%GITAGE_GIT_USERNAME%`，否则 `%GITAGE_GIT_PASSWORD%`；Unix `sh` 同理 `case "$1" in *sername*) printf '%s\n' "$GITAGE_GIT_USERNAME";; *) printf '%s\n' "$GITAGE_GIT_PASSWORD";; esac`。同时二进制支持 `gitage __askpass <prompt>` 以便直接使用（测试友好）。首次启动确保脚本存在。错误信息脱敏：替换 credential secret、password、URL userinfo、`Authorization` 等为 `***`，截断 2000 字符。
  - 凭据用户名：`auth_type=token`：`username = cred.Username`（空时：gitlab→`oauth2`，其他→`x-access-token`）；`password = secret`。`basic`：`username = cred.Username`，`password = secret`。
- 发布：staging `projects/.staging/<task-id>`；复制后写 `gitage.push.json` **在复制前的源工作区写**（工作区写入 `gitage.push.json`，复制时恒包含）；发布时：
  1. 获取 per-fullName 写锁。
  2. `old := projects/.staging/<task-id>.old`；若 target 存在 rename target→old（Windows 重试 20×50ms）。
  3. rename staging→target；失败则 rename old→target 并返回错误。
  4. 成功删除 old（失败仅告警）。
  5. 更新 task success/commit_after/finished_at；bump 缓存代数 fullName 与全局；通知元信息索引（indexed 模式后台执行 `indexBranch`）。
- 读锁：`/raw`、`/api/v1` 内容读取、内容索引扫描（针对该 fullName）持读锁或使用原子 rename 语义；实现为 `service.PublishLocks`，内容服务读取文件/列目录前获取 RLock，部署发布获取 Lock。
- 启动恢复：对 `projects/.staging` 下每个 `*.old`：对应 target 缺失则恢复（rename 回 `projects/<...>`，从 task 记录/命名规则？——实现：`.old` 目录内不存 target 路径，改为命名 `<task-id>.old` 并在恢复时通过同名 task 查询 binding 推导 target；若无对应任务，则移动到 `projects/.staging/orphan-*` 并清理）；简单起见：`.old` 命名为 `<owner>~<repo>~<branchKey>.<taskID>.old` 以便恢复；孤儿 staging 目录直接删除。

## H. 内容索引与元信息

- 扫描：构建项目快照（缓存 key `listing`，genKey `global`）；遍历 `projects/` 一层（owner，跳过 `.staging`、`#pending#`、以 `.` 开头）→ repo → branchKey（跳过 `.` 开头与 `#pending#`）；读取 `gitage.push.json`，JSON 解析失败记警告跳过；读取 `gitage.config.json`（缺失默认）；`readme` 取分支根第一个 `^readme` 文件（不区分大小写）；`updatedAt` 取 `repository.updated_at`（RFC3339 或宽松解析），缺失用目录 mtime。
- `pageConfig`：`type`、`path`（`cfg.path` 或 `"docs"`，清理首尾 `/`；拒绝 `..`）、`index` 解析（显式 → md `index.md`/`readme.md` 存在性判断 → `index.html`）、`contentRoot` 相对路径、`hasIndex`。
- Tree：路径校验（相对内容根，拒绝 `..`、绝对、反斜杠、NUL、保留名）→ 目录列表；过滤隐藏/`gitage.config.json`/`gitage.push.json`；目录优先、文件按 `strings.ToLower` 升序；节点含 size（目录 0）；meta：indexed 模式查索引（未命中空或懒计算？tree 只查索引，未覆盖由 file-meta 接口补）；lazy 模式先返回缓存中已有 meta，其余空（前端再批量拉取）。
- Catalog：递归（深度上限 32，节点上限 20000）；仅纳入规则；目录无子节点跳过；`file` 用 encodeURI 等价规则（按段 `url.PathEscape` 但保留 `/`; Go 标准无 encodeURI，采用逐段 `url.PathEscape` 保留 `/`，与 JS encodeURI 对常见字符一致）。
- 文件读取：相对内容根校验；文本扩展名由 previewType/text 判定；读取上限 5 MiB；解码用 platform.DecodeText；返回 encoding。
- Meta 模式：
  - off：`file-meta` 全空；`meta` 空。
  - lazy：`file-meta`：先查缓存（key `meta|fullName|HEAD|path`，genKey `content|fullName/commit`），未命中后台/受限并发（4）执行 `git -C repos/<o>/<r>/<branchKey> log -1 --format=%an%x1f%aI%x1f%s --no-renames -- <configPath/path>`（失败空 meta 并短期缓存空）；缓存上限 4096 LRU。
  - indexed：部署成功后台 `IndexBranch`：range = `last_indexed_commit..HEAD`（无 last 时全量受 initial_scan_max_commits/days 限制）；执行 `git -C worktree log --name-status -z --format=%x1e%H%x1f%an%x1f%aI%x1f%s --no-renames <range>`（单进程）；解析每条 commit 的 M/A/D/R/C 状态路径，仅保留前缀 `<configPath>/` 下的文件，映射为内容根相对路径；INSERT OR REPLACE 索引并记录 last_indexed_commit=HEAD。启动时后台限量 backfill（每个有项目的分支若 state 缺失/落后，串行执行一次，限制提交数/天数）。`file-meta`：查索引，未命中回退 lazy git。`recent-updates`：索引按 date desc limit；索引为空时对 tree 文件（最多 100）lazy 计算后排序。
  - `git log` 输出解析注意 `-z` 与 `--name-status` 格式；单元测试用小仓库验证，若解析复杂可退而使用 `git log --name-status --format=...` 逐行解析并处理特殊字符（实现选择：使用 `-z` 解析 `\x00` 分隔）。
- 缓存（`store.Cache`）：map + 互斥锁，条目 `{val any, genKey string, gen uint64}`，容量 4096（LRU 简化：超限淘汰随机/最旧插入，采用 container/list LRU）；gen 维护 map[string]uint64；`Bump(keys...)` 递增；`Get(key)` 校验条目 gen 与当前 gen 一致，否则未命中。用于 listing/pageConfig/tree/catalog/meta。

## I. 安全响应头与 CSP

- 全站：`X-Content-Type-Options: nosniff`。
- HTML（SPA 入口）：`Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-src 'self' blob: <KK_ORIGIN>; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'`；`Referrer-Policy: same-origin`；`X-Frame-Options: DENY`。
  - 注意 Vite 生产构建脚本为外部 module 文件（无 inline script）；若需内联（如 theme 初始化）应避免或加 nonce。
- `/raw` 主动内容（text/html, application/xhtml+xml, image/svg+xml, */xml）：`Content-Security-Policy: sandbox; default-src 'none'`；其他文件不附加 CSP。`/raw` 一律 nosniff。
- Markdown 渲染 `html:false`；mermaid `securityLevel: 'strict'`；kkFileView iframe `sandbox`（无 allow-same-origin）。

## J. 迁移工具

`gitage migrate --legacy-root <dir> --config <yaml> [--dry-run] [--import-git-basic]`
1. 打开配置（主密钥必需，若需导入 tokens；dry-run 可无主密钥但提示不可执行加密）。
2. 解析 `<legacy>/config` KEY=VALUE：映射报告（HOST/PORT/PROJECT_ROOT_PATH/PROJECT_CHECKOUT_PATH/LOG_PATH/LOG_LEVEL/KK_FILE_VIEW/ENABLE_FILE_INFO → 建议的 YAML 片段）；`GIT_USERNAME/GIT_PASSWORD` 丢弃并警告（`--import-git-basic` 时生成 basic 凭据草案）；`PROJECT_ROOT_URL` 丢弃。
3. 读 `<legacy>/storage/tokens.json`（`data[]` 项 `{id,url,username,token,enabled,createdAt}`）：对每项推断平台（host/url 含 gitlab→gitlab, github→github, gogs→gogs, 否则 gitea；可用 `--platform` 强制）；`base_url` = URL origin（去尾 `/`）；`name = legacy-<username>@<host>`；`auth_type=token`；secret 加密写入 `platform_credential`；幂等：已存在 `(platform, base_url, name)` 或已存在同 legacy 来源标记则跳过；绝不打印明文 token（日志与报告只出现掩码）。
4. 校验 `<legacy>/projects`（若存在）：统计 owner/repo/branch，报告 `#pending#`、分支目录内嵌 `.git`、branchKey 可逆性问题；不移动文件（运行时直接读取该目录需配置 paths.project_root 指向它）；建议迁移者在报告中复制/移动 `projects/` 到新配置路径。`.cache/` 忽略。
5. 输出纯文本报告（+ 可选 `--json`），退出码 0；有致命错误（配置无法打开/加密失败）非 0。

## K. 可观测与生命周期

- slog JSON 文本（TextHandler 或 JSONHandler，默认 Text）；stdout + lumberjack（`<log_dir>/gitage.log`, MaxSize 50MB, MaxBackups 5, MaxAge 30, Compress true）。`log.file=false` 仅 stdout。
- 请求日志字段：`time, level, msg="http", method, path, status, latency_ms, bytes, ip, user_id`。路径中的 query 参数：`secret`、`token`、`access_token` 值替换为 `***`（`/hook/` Gogs）。
- 优雅关闭：HTTP `Shutdown(ctx 15s)`；worker `Stop(ctx)`：不再领取新任务，取消正在进行任务的 git 命令上下文？——采用等待当前任务完成或超时 30s；未完成任务保持 running 由下次启动重置；进程退出。
- 启动恢复与 backfill：worker 启动时执行恢复；`file_info.mode=indexed` 时异步 backfill（可变数量，逐分支，受 max commits 限制）。

## L. 测试设计总览

- 单元测试（`go test ./...`）：model（branchKey/错误码）、platform（config/env、crypto 信封/AAD/fail-closed、encoding、ignore、fs 路径校验/拷贝、preview MIME、askpass 脚本与 git env 脱敏、平台 API 客户端用 httptest 模拟四平台）、service（密码哈希、登录限流、webhook 验签/归一化/事件过滤、deploy 忽略/发布恢复/状态机、content path/tree/catalog/preview/meta、authz 归属）、store（迁移、CRUD、去重、LRU 缓存 generation）。
- 集成测试（`go test -tags=integration ./...` 或 `internal/handler/*_test.go` 用 httptest + 真实 SQLite + 本地 git file:// 仓库）：路由优先级/CSRF/登录/init-admin/审计；凭据加密命中 DB 密文；仓库绑定+Hook（httptest 伪平台 API）；webhook 四平台签名→队列→worker→projects 发布→`/raw` 可读；失败保留旧版；迁移工具导入 tokens；路径穿越矩阵；`/raw` 302/Range/ETag/download/503；前端入口返回 index/admin。
- E2E（Playwright 或 chrome-devtools MCP，禁止截图）：启动 Go 二进制（构建后的前端嵌入），种子数据 `projects/` + `git` 仓库，覆盖首页/项目列表/用户页/文档页 Markdown 渲染/目录浏览与元信息/文件预览四类分流/登录/我的凭据/仓库绑定与 Hook/部署任务/系统管理/404/响应式与控制台错误检查。E2E 数据与运行脚本放 `e2e/`（不进嵌入 dist）。

## M. 实现阶段补充修订（2026-12-17）

以下修订在实现/测试阶段确认，完整清单见 `_bmad-output/implementation-artifacts/deviations.md`：

1. `/raw` 与内容 API 路径相对**内容根**（`config.path` 默认 `docs`）；`rawUrl` 不含内容根前缀（修正 A.1 相关表述）。
2. 内容根目录无 `index.html` 的 302 目标为 `/projects/<owner>/<repo>/<branchKey>/?view=dir`；前端分支栏提供「目录浏览 / 文档首页」入口；子目录仍为 `/projects/.../<rel>/`。
3. 旧 301 规则仅作用于 `/projects` 前缀路径，保留查询串；`/manage/**`、`/about` 直接返回 SPA。
4. `.old` 恢复目录位于 `projects/.staging/.old/<owner>/<repo>/<branchKey>`。
5. `repository_binding.owner` 在 API 返回；`repository_binding` 唯一键 `(credential_id, owner, repo, branch)`；`file_meta_index`/`file_index_state` 以 `(owner, repo, branch_key)` 为键。
6. 允许 `file://` 平台 `base_url`（非空 Path）用于本地镜像/离线测试。
7. 前端 TypeScript 使用 5.9.3（`vue-tsc` 与 TypeScript 7.0.2 导出表不兼容）；PDF 使用 `pdfjs-dist` legacy 构建以兼容旧版 Chrome（不依赖 `Promise.try`）。
8. `web/dist` 构建产物随仓库提交以便离线 `go build` 嵌入；E2E 使用 Playwright + 系统 Chrome，禁用截图/视频/trace，文本化证据。
