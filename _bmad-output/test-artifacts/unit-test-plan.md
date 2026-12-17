# 阶段 5：单元测试方案与用例设计

- 日期：2026-12-17
- 范围：`internal/model`、`internal/platform`、`internal/store`、`internal/service`、`cmd/gitage`
- 工具：Go 标准 `testing`；临时 SQLite（`t.TempDir()`）与本地 `file://` git 仓库；不访问外网。
- 目标：验证模块级正确性、边界条件、安全拒绝矩阵、错误映射；与 AC-1/2/3/4/5/6/7/8 及故事 E1–E5 对齐。

## 1. 覆盖矩阵

| 模块 | 用例文件 | 覆盖要点 | 对应 AC/Story |
|---|---|---|---|
| model | `internal/model/model_test.go` | branchKey 编解码与非法输入矩阵；owner/repo 段规则；错误码/HTTP 状态映射；时间 UTC 规范化 | AC-6, E1-S4 |
| platform 配置 | `platform/platform_test.go::TestLoadConfig*` | 默认值、YAML 解析、相对路径相对配置目录、环境变量覆盖（PORT/MASTER_KEY/FILE_INFO/MAX_CONCURRENT）、公共 URL/kk URL 规范化、非法配置错误 | AC-1, E1-S1 |
| platform 加密 | `TestSecretBox*`, `TestMaskAndIDs` | `v1:<key_id>:<nonce>:<ct>` 信封；AAD（实体 id/字段）不匹配失败；篡改/换密钥失败；空密钥 fail-closed (`ErrMasterKeyNeeded`)；hex/口令密钥派生确定性；脱敏保留尾 4 位；随机 ID/session 哈希 | AC-5, E1-S3 |
| platform 日志脱敏 | `TestRedaction` | query secret/token/access_token 脱敏；URL userinfo/秘密值替换；错误摘要截断 | AC-5, E1-S3 |
| platform 编码 | `TestEncodingDecode` | UTF-8/UTF-8 BOM/UTF-16LE/GB18030 解码；编码探测结果 | AC-6, E1-S4 |
| platform MIME/预览 | `TestPreviewAndMime` | previewType 全枚举映射（office/pdf/image/svg/markdown/text/code/download）；MIME 表；主动内容判定；catalog 纳入；Markdown 启发式 | AC-6/7, E2-S1 |
| platform 路径/文件 | `TestValidateRelPathAndSafeJoin`, `TestIgnoreMatcherAndCopyTree`, `TestWriteFileAtomicAndRenameRetry` | 相对路径拒绝矩阵（`..`/绝对/反斜杠/冒号/保留名/控制字符/尾部点空格）；symlink 逃逸拒绝；ignore 根锚定与路径段匹配；复制树排除 `.git`/忽略项且恒保留 config/push；原子写与重命名错误 | AC-6, E1-S4 |
| platform git 工具 | `TestCloneURLAndAskpass` | 四平台 clone URL 推导（GitHub/Enterprise/GitLab/Gitea）；askpass 用户名/密码应答；Environ 禁用 terminal prompt、注入 askpass 环境、无凭据 argv 风险；token/basic 身份映射 | AC-2/5, E1-S4/E5-S2 |
| platform 平台 API | `githost_test.go::TestHostClient*` | 四平台 `TestConnection`/List/Create/Update/Delete Hook/GetFile 路径、认证头、GitLab project 转义与 `PRIVILEGED-TOKEN`、GitHub `name:"web"`、Gogs raw 文件与 secret query、错误不泄密与状态码提取 | AC-2/5, E4-S1 |
| platform 迁移解析 | `TestLegacyParsing` | 旧 `config` KEY=VALUE 解析（注释/空值跳过）；`storage/tokens.json` 包装/数组格式；平台推断；Hook URL 规范化 | AC-5, E5-S4 |
| store 用户/身份 | `store_test.go::TestUserAndIdentityCRUD` | 用户名大小写不敏感唯一；启用管理员计数；筛选分页；外部身份唯一与级联删除；身份随列表返回 | AC-4, E1-S2 |
| store 会话 | `TestSessions` | 创建/查询/续期/列表；过期会话清理；按用户删除保留当前会话 | AC-4, E1-S2 |
| store 凭据/绑定 | `TestCredentialsAndBindings` | 凭据唯一冲突；密文/归属查询；在用在用凭据不可删；绑定唯一 `(credential, owner, repo, branch)`、同仓多分支允许；联表返回 credentialName/platform | AC-3/5, E1-S2/E4-S2 |
| store 部署任务 | `TestDeployTasks` | 重复 delivery 去重（同绑定）/跨绑定允许/空 delivery 不冲突；运行中任务查询；原子 claim 防重复；启动重置 running→queued；失败/重试 attempt+1；状态过滤分页；删除绑定级联任务 | AC-2/3, E1-S2/E5-S2 |
| store 审计/设置/索引 | `TestAuditSettingsFileMeta` | 审计按 action/actor/result 过滤分页；settings upsert/list；file_meta upsert/更新/删除/批量查询/最近列表/计数；索引状态读写；分支清理 | AC-8, E1-S2/E5-S3 |
| store 缓存 | `TestCacheGenerationAndLRU` | LRU 淘汰；generation bump 仅失效绑定代际条目；其他代际不受影响；显式代际匹配/未命中不删除 | AC-6, E1-S2 |
| service 密码/限流 | `auth_test.go::TestPasswordHashing`, `TestLoginRateLimiter` | argon2id 编码/校验/随机盐；密码/用户名校验；固定窗口限流允许/失败/重置 | AC-4, E3-S1 |
| service 登录/会话 | `TestLoginLocalAndSessions`, `TestChangePassword`, `TestSessionSlidingRenewal` | 无管理员 503；登录成功/错误密码/禁用用户；会话哈希存储（非明文）、登出失效与幂等；失败限流 429 与 IP 隔离；改密校验与旧密码失效；TTL 半程滑动续期 | AC-4, E3-S1 |
| service 外部身份 | `TestExternalIdentityResolution`, `TestProviderInfo` | 空域/不匹配域拒绝自动建号；允许域自动创建普通用户并复用身份；绝不按邮箱关联现有管理员；禁用用户拒绝；Provider 信息与 LDAP 未启用 404 | AC-4, E3-S3 |
| service Webhook | `webhook_test.go`（Gitea/GitLab/GitHub/Gogs/多级分支/规则） | 四平台事件头与验签（Gitea 裸 hex HMAC、GitHub `sha256=`、GitLab Token 头、Gogs query secret/X-Gogs-Signature）；错误/缺失签名 401、缺头/坏 JSON 400；不支持事件 200 Ignore；重复 delivery 去重；未知仓库 401；分支/配置 branch/tag 规则；禁用绑定 Ignore；多级分支 branchKey；GitLab/GitHub 归一化并忽略 `clone_url`（clone URL 由凭据推导）；tag create 事件与 GitLab Tag Push Hook；Gitea/Gogs 原样保留 | AC-2, E5-S1 |
| service 内容 | `content_test.go` | 索引扫描排除 `.staging`/`#pending#`/隐藏/坏 push；排序/分页/用户过滤；overview/pageConfig/index 回退（readme.md/index.html）；tree 排序/字段/隐藏过滤/子目录；catalog 纳入/排除/中文空格 encodeURI/空目录跳过；文件读取 UTF-8/GB18030/二进制 rawUrl；路径安全矩阵；ResolveRaw readme 特例/dir/隐藏/穿越；file_info off/lazy/indexed 元信息与 recent-updates；部署状态 idle/queued/running | AC-6/7/8, E2-S2/S3/S4 |
| service 部署 | `deploy_test.go` | 真实本地 git 镜像：push 部署成功（内容写入、ignore、`.git` 排除、push json、worktree、`.git/config` 无凭据）；二次推送更新；多级分支 `feature~x`；tag 部署；远端失效失败保留旧版并脱敏错误、恢复后重试成功；publish 失败恢复旧版；崩溃 `.old` 恢复与孤儿清理；indexed 增量索引（新增/修改/删除/中文路径）与 lazy git log 元信息、off 空元信息；手动部署与后台 worker 处理 | AC-2/3/8, E5-S2/S3 |
| service 管理/平台 | `admin_test.go` | 用户创建/更新/角色/禁用/重置密码/删除及最后管理员与自我保护；会话失效；审计记录；配置视图脱敏（主密钥/外部认证密钥）；运行期配置可改项校验并持久化、运行时生效；健康检查；缓存重建；凭据 CRUD/脱敏/加密入库/测试/归属；绑定校验/冲突/归属；Hook 幂等创建→更新（同 secret）→删除；PUBLIC_URL 缺失 412；只读配置来源优先级（deployed/platform/default）；主密钥缺失拒绝创建 | AC-4/5, E3-S2/E4-S2/S3/E5-S4 |
| cmd | `cmd/gitage/cmd_test.go` | `migrate` dry-run 不建库且无明文输出、真实导入加密可解密、幂等、projects 异常报告、JSON 输出与参数错误；`init-admin` 创建/重复拒绝/弱密码拒绝/输出不泄密；无主密钥且存在密文时 `buildApp` fail-closed | AC-1/5, E8-S1/E5-S4 |

## 2. 关键边界用例清单（节选）
- 分支：`feature/x`、`a/b/c`、`feat~x/y` 往返；`a/../b`、`/x`、`x/`、`foo.lock`、`CON`、反斜杠/冒号/引号/竖线/尾部点/空格全部拒绝。
- 路径：空、`..`、`%2e%2e`、绝对、盘符、ADS 冒号、保留名、多余斜杠、隐藏点文件、`.git`/`.staging`/`#pending#`、`.assets` 例外、symlink 逃逸。
- 编码：UTF-8（含 BOM）、UTF-16LE BOM、GB18030 中文文本、ASCII 回退。
- 加密：AAD 实体/字段不匹配、密文篡改、key_id 不匹配、空密钥、hex/base64/口令主密钥。
- Webhook：缺失/错误签名、格式错误签名、重复 delivery、跨绑定同 delivery 允许、未知事件、branch create、tag 关闭/开启、多级分支、禁用绑定、空 body。
- 元信息：off/lazy/indexed 三模式、索引增量更新与删除、中文路径、超过 50 路径拒绝、无 worktree 回退空。
- 部署：忽略规则恒保留 config/push；失败保留旧版与错误脱敏；崩溃恢复；手动部署禁用绑定拒绝；重试仅允许 failed。

## 3. 断言质量标准
- 所有拒绝路径断言具体错误类型/HTTP 状态（`model.AsAPIError` 或 sentinel error），不只断言「有错」。
- 安全相关断言验证「值未出现」（明文不出现在密文、API JSON、日志/错误、`.git/config`、迁移报告）。
- 并发/时序使用 `-count=1` 独立临时目录，避免测试间共享状态；不依赖网络与外部服务。
- 失败测试信息包含输入与期望值，便于定位。

## 4. 执行方式
```bash
go test ./... -count=1
go build ./... && go vet ./...
```
（前端类型检查/构建属于阶段 7 收尾验证的一部分，见 `web-type-check.log`、`web-build.log`。）
