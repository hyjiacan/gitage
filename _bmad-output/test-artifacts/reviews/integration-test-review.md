# 集成测试方案与用例评审报告（阶段 6）

- 评审对象：`test-artifacts/integration-test-plan.md` 及对应集成测试实现
- Lenses：覆盖度（Webhook→部署→发布、迁移、API 契约、认证/CSRF、凭据/Hook、路径安全、`/raw`、编码）、真实度（是否真实 SQLite/git）、隔离与稳定性
- 结论：**CONCERNS（4 项，全部修订后通过）**

## 发现与处理

| # | 严重度 | 发现 | 处理 |
|---|---|---|---|
| IT-R1 | 中 | 首版未覆盖 GitLab/GitHub/Gogs 的 HTTP 层 webhook 验签（仅在 service 单测），也未覆盖「部署中 `/raw` 503」与「`/raw` 根目录 302 `?view=dir`」 | 补充 service 四平台集成测试与 handler 端到端用例（校正后断言 503 + Retry-After、302 目标）；覆盖矩阵 IT-04 |
| IT-R2 | 中 | 首版 `TestWebhookDeployAndRawEndToEnd` 使用 `/raw/.../docs/index.md`，与旧版 `/raw` 以内容根为服务根的语义冲突，测试暴露实现中 `rawUrl` 重复拼接内容根问题 | 统一修正实现与测试：raw 路径相对内容根；同步修正前端 `buildRawUrl`/Markdown 资源改写；在 `deviations.md` 与设计补充记录 |
| IT-R3 | 低 | Webhook 端到端仅测试 Gitea；GitHub/GitLab/Gogs 归一化依赖 service 测试 | 已通过 `TestWebhookGitLabAndGitHubAndGogs` 覆盖归一化字段与验签失败；E2E 通过 UI 验证 mock 平台 Hook 注册；列为残余覆盖说明 |
| IT-R4 | 低 | 迁移导入的凭据脱敏在 store 查询层未计算（仅 PlatformService 列表计算），测试首版直接检查 store 视图的 masked 字段失败 | 调整为在迁移测试检查「值未泄露 + DB 密文可解密 + API 层脱敏由 `TestCredentialsBindingsHooksAPI` 验证」；复查报告输出无明文 |

## 覆盖度结论
- Webhook→队列→worker→staging→原子发布→`/raw`/API 读：完整覆盖（含失败保留旧版、重试、崩溃恢复、多级分支、tag、手动部署）。
- SQLite 迁移：自动化打开/迁移与幂等；版本表存在。
- API 契约：公开只读、认证、CSRF、`/me`、`/admin`、错误 envelope、严格 JSON、分页字段。
- 平台凭据/Hook：四平台客户端 + 服务幂等 create/update/delete + API 归属。
- 路径安全：穿越/隐藏/内部目录/保留名/symlink 矩阵单测 + HTTP 层 400/404。
- `/raw` 兼容：字节一致、Range/ETag/download/302/readme/503/CSP。
- 编码：GBK API 解码与 `/raw` charset 探测（不转码）。
- 结论：通过，进入阶段 7。
