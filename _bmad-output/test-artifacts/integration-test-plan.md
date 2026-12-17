# 阶段 6：集成测试方案与用例设计

- 日期：2026-12-17
- 实现位置：`internal/handler/handler_test.go`（HTTP 全链路，`httptest.NewServer` + 真实 Gin 路由/中间件/真实 SQLite/本地 `file://` git 仓库）+ `cmd/gitage/cmd_test.go`（迁移与 init-admin）+ `internal/service/deploy_test.go`（真实 git 发布/恢复/索引）
- 目标：验证跨模块契约与端到端数据流，覆盖 AC-2/3/4/5/6/7/8 的后端部分。

## 1. 用例清单

| 编号 | 用例（测试函数/场景） | 覆盖内容 | 期望 |
|---|---|---|---|
| IT-01 | `TestRoutingSPAAndSecurityHeaders` | 路由优先级；`/healthz`；未知 `/api/v1` 与旧 `/api/tokens/*` JSON 404；SPA 公开/管理入口与 history fallback；CSP/Referrer-Policy/X-Frame-Options/nosniff；`/assets` 长缓存与缺失 404；`/hook/` GET 405；`/projects` 301 仅限旧路径并保留 query；`/about`、`/manage` 直接 200；`/raw` 缺失 404 | 全部符合 api-contract §1/§7 |
| IT-02 | `TestAuthCSRFAndRoles` | 无管理员登录 503；providers initialized=false；CSRF 缺失 `X-Requested-With`/缺失 Origin/跨源 403；Referer 回退通过；未知 JSON 字段 400；登录 Set-Cookie（HttpOnly/SameSite=Lax/Path=/、cookie_secure=false 不带 Secure）；匿名 `/auth/me` 与 `/me/profile` 401；普通用户 `/admin/**` 403 且 `/me/**` 200；登出需 CSRF、清会话、匿名幂等 204；审计记录 login/logout/user.create | 符合 AD-2/AD-7、api-contract |
| IT-03 | `TestCredentialsBindingsHooksAPI` | 凭据创建响应脱敏且无明文、DB 密文 `v1:`、测试连接（mock 平台返回用户名）、更新（secret 留空保留）；绑定创建 + `registerHook=true` 返回一次性 secret 与 hookUrl/webhookId/owner；平台侧首建后二次注册走 PATCH（create=1/update=1，secret 不变）；只读配置来源 platform；手动部署创建 manual 任务；任务列表归属隔离；其他用户不可读/测试/删除他人资源（403/空列表）；删除 Hook 调用平台 DELETE；解绑与删除凭据 | 符合 AD-6/AD-7、api-contract §3 |
| IT-04 | `TestWebhookDeployAndRawEndToEnd` | 通过 `/hook/` 收取 Gitea 签名 push → 入队 → 后台 worker 克隆本地 `file://` 镜像 → 忽略规则 → staging → 原子发布；错误签名 401 不入队；`/raw`：精确字节、charset、ETag、条件 GET 304、Range 206、download Content-Disposition、nosniff、主动内容 CSP sandbox、图片 MIME、readme 特例、目录无 index.html 302（根 `?view=dir`、子目录）、`.git`/忽略文件/traversal 404；API：meta/projects/用户项目（unknown 404）/overview/tree/catalog/file（文本/二进制/400/404）/file-meta（lazy 返回 git log 元信息）/deploy-status/recent-updates；部署窗口 queued 时 `/raw` 503 + Retry-After、deploy-status queued | 符合 AD-1/4/5/6/10/11/13 |
| IT-05 | `TestNestedBranchAndTagDeploy` | 多级分支 `feature/x` 部署至 `feature~x` 目录且 overview 返回真实 branch；tag 事件检出标签提交并发布至绑定分支目录 | AC-2/3 |
| IT-06 | `TestFailedDeployKeepsOldVersionAndRetry` | 远端不可用 → 任务 failed 且错误不含凭据、旧版本保持可读；恢复远端后 Retry（attempt+1）成功；成功任务重试被拒绝 | AC-3 |
| IT-07 | `TestPublishFailureRestoresTargetAndRecovery` | staging 缺失时发布失败并恢复旧 target；模拟 target 已移至 `.old` + 孤儿 staging → `recoverStaging` 恢复 target 并清理孤儿 | AD-5、AC-3 |
| IT-08 | `TestIndexedAndLazyMeta` | indexed：部署后 `IndexBranch` 单进程扫描生成元信息；tree/catalog/recent-updates 返回索引数据；增量更新与删除路径索引；lazy：`file-meta` 通过 worktree `git log` 返回作者/时间/消息；off 返回空；非法路径拒绝 | AC-8 |
| IT-09 | `TestMigrateImportsTokensAndValidatesProjects`、`TestMigrateJSONOutputAndArgErrors` | 旧 `config` 映射报告与敏感项丢弃警告；`storage/tokens.json` 导入（平台推断、`base_url` 取 origin、加密可解密、输出无明文、尾号掩码）；幂等跳过已存在；`projects/` 异常报告（`#pending#`、内嵌 `.git`、多级分支、坏 push json）；dry-run 不建库；JSON 报告与参数错误退出码 | AC-5、AD-9 |
| IT-10 | `TestInitAdminCommand`、`TestBuildAppFailClosedWithoutMasterKey` | init-admin 创建/重复/弱密码拒绝与输出无密码；存在加密凭据且无主密钥时 `buildApp` fail-closed 拒绝启动 | AC-1/4/5 |
| IT-11 | `TestMigration` 相关 store/service 测试 | SQLite 自动迁移与表结构、`schema_migrations` 幂等（store 单测 + 每次集成测试打开新库） | AD-4/AD-12 |
| IT-12 | `TestContent*`（service 层） | 内容索引/缓存 generation 失效（部署后 Bump 观察新内容）、编码转换（GB18030 API 解码 vs `/raw` 原始字节+charset）、路径安全 | AC-6 |
| IT-13 | `TestPlatformCredentialAndBindingService`、`TestAdminUserManagement`、`TestAdminConfigAndHealth` | 平台凭据/Hook 平台适配、管理用户与配置/健康/缓存重建的服务层契约 | AC-4/5 |

## 2. 环境与数据
- 每个集成用例独立 `t.TempDir()`：SQLite、projects、repos、logs、data 分离；`httptest.NewServer` 监听随机端口；`cfg.Server.PublicURL` 在 server 启动后更新为实际 URL 用于 CSRF 校验。
- 本地 git 仓库：`git init --bare` 作为远端镜像，`file:///` URL 作为凭据 `baseUrl`，真实 `git clone/fetch/checkout`；测试内以 `GIT_AUTHOR_*` 环境变量固定提交身份，不依赖全局 git 配置。
- 伪平台/伪 kkFileView：`httptest` 模拟四平台 API 与 hook 状态；E2E 使用 Node mock server。
- 前端资源：集成测试使用 `fstest.MapFS` 提供 index/admin/assets 占位；真实嵌入产物由构建与 E2E 验证。

## 3. 断言原则
- 数据流：Webhook 响应 → DB 任务状态 → 磁盘产物内容/忽略项 → `/raw` 与 API 读取结果全链路验证。
- 安全：断言明文不出现于响应/错误/`.git/config`；越权与穿越返回统一 404/400；主动内容 CSP。
- 稳定性：worker 测试轮询带 25s 超时并在结束时 `Stop`；无端口固定（除 E2E）。
