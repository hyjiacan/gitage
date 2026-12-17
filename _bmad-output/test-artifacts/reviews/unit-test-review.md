# 单元测试方案与用例评审报告（阶段 5）

- 评审对象：`test-artifacts/unit-test-plan.md` 及对应 Go 测试代码
- Lenses：覆盖度（FR/AC/边界）、断言质量、隔离性与稳定性、可维护性
- 日期：2026-12-17
- 结论：**CONCERNS（5 项非阻塞发现，已全部修订并回归）→ 通过**

## 发现

| # | 严重度 | 发现 | 建议/处理 |
|---|---|---|---|
| UT-1 | 中 | 首版未覆盖「跨绑定同 delivery 不冲突」「空 delivery 手动任务不冲突」等去重边界；且 `CreateDeployTask` 曾把外键错误误判为重复投递，测试未区分 | 已补 `TestDeployTasks` 场景并修正实现（仅 `delivery_id` 唯一索引冲突映射 `ErrDuplicateDelivery`）；列入覆盖矩阵 |
| UT-2 | 中 | 路径安全测试首版对 `/` 根路径与 `README.md` 大小写特例的期望与旧版语义不一致（旧版 readme 正则不区分大小写；API 根路径语义未钉死） | 明确 readme 特例大小写不敏感且解析至分支根；`ValidateContentRelPath` 拒绝前导 `/`；更新测试与设计补充 A.1/F-04 |
| UT-3 | 中 | 缺少「会话滑动续期」「最后管理员/自我保护」「Hook 幂等更新复用同一 secret」边界；删除凭据在建绑定时的冲突未单独断言 | 已补充 `TestSessionSlidingRenewal`、`TestAdminUserManagement` 自我保护/重置密码失效会话、`TestPlatformCredentialAndBindingService` register 两次（create=1/update=1/secret 不变）与 409 断言 |
| UT-4 | 低 | 新增的错误/日志脱敏测试仅覆盖 query 与 URL userinfo，未覆盖带 secret 参数的错误摘要 | 已由 `TestRedaction` 与 `TestHostClientErrorDoesNotLeakSecret`、部署失败脱敏断言覆盖 |
| UT-5 | 低 | 测试使用真实 `git` 与临时目录，单包耗时约 77s（service 包）；未在文档中说明并发与清理约束 | 在方案中说明串行/独立临时目录策略；CI/本地使用 `-count=1`；不引入额外 mock 端口抽象（遵循 AD-3/决策 7：仅系统 git CLI） |

## 覆盖度检查（摘要）
- 功能需求：FR-1（Webhook/部署/队列/元信息）→ 覆盖；FR-2（内容/路径/raw/列表）→ 覆盖；FR-3（previewType/编码）→ 覆盖；FR-4（认证/CSRF/凭据/绑定/Hook/审计）→ 覆盖（CSRF 主要在集成层）；FR-5（配置/日志/迁移/init-admin）→ 覆盖；FR-6（前端路由/UX）→ 由阶段 7 E2E 覆盖。
- 非功能：路径安全矩阵、凭据不泄露断言、fail-closed 主密钥、错误不暴露内部细节（handler 集成层）。

## 结论
处理完 UT-1..UT-5 后，单元测试方案覆盖充分、断言可定位；与集成测试（阶段 6）边界清晰：单元测试聚焦函数/模块与单服务行为，集成测试聚焦 HTTP 路由/中间件/端到端数据流。
