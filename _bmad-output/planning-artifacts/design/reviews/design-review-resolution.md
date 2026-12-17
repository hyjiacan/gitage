# 阶段 2 评审发现处理记录

- 评审：`design-review.md`（含架构/安全/UX 评审）
- 结果：全部 11 项已处理或确认通过；门禁通过，进入阶段 3。

| # | 处理 | 落点 |
|---|---|---|
| D-1 | `.old` 命名固定为 `<owner>__<repo>__<branchKey>__<taskID>.old`（位于 `projects/.staging/`），启动恢复按命名还原 target，非匹配目录作为孤儿清理；实现 `service/deploy.go` + 集成测试覆盖 | system-design §G（修订）；代码 |
| D-2 | `hook_url` 始终存 `<PUBLIC_URL>/hook/`；Gogs 平台侧注册时附加 `?secret=`，匹配时忽略 query；验签接受 query secret 或 X-Gogs-Signature | system-design §E/§F（修订）；代码 |
| D-3 | `/api/v1/.../file` 明确二进制返回元数据（无 content）+ `rawUrl`；文本返回 content+encoding | api-contract §2（修订）；代码 |
| D-4 | 内容 API 部署窗口持 RLock 可读，不返回 503；仅 `/raw` 503 | system-design §G（修订）；代码 |
| D-5 | logout 仍需 CSRF 头；无会话幂等 204 | api-contract §2；代码 |
| D-6 | 索引 git log 解析失败警告并跳过该次（不破坏旧索引不阻塞部署）；单测用真实临时 git 仓库覆盖 M/A/D/中文路径 | system-design §H（修订）；单测 |
| D-7 | 文档与示例配置注明 `PUBLIC_URL` 必须与浏览器访问 origin 一致；本地回退 Host；E2E 配置一致 | config.example.yaml；E2E 方案 |
| D-8 | 首页仅对 Top 8 分支聚合最近更新，限 4 并发，2s 超时静默降级 | frontend-design §3（修订）；HomeView |
| U-1 | 对比度核验通过 | DESIGN.md token 不变 |
| U-2 | 移动端行高与按钮 ≥44px 规则加入实现规范 | frontend-design §6；CSS |
| U-3 | 使用系统字体回退栈，不打包/不联网字体 | frontend-design §7；vite/CSS |
