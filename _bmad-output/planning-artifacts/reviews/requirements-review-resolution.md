# 需求评审发现处理记录（阶段 1 修订）

- 对应评审：`requirements-review.md`
- 日期：2026-12-17
- 结果：全部 7 项已处理，无阻塞项；需求门禁通过，进入阶段 2。

| # | 处理结果 | 落点 |
|---|---|---|
| R1-1 | 已采纳安全默认：代码默认 `security.cookie_secure: true`；`config.example.yaml` 对外示例保持 true，内网 HTTP 部署与本地测试/集成测试显式设 false 并注释说明；更新需求 Q19 表述 | 需求 §7.5 Q19 修订；DESIGN 补充 §A.2；`config.example.yaml` |
| R1-2 | 已统一为“相对内容根”；`/raw` 与 `/api/v1/.../file`、目录树、catalog 均以内容根为相对基准；文档 URL `/projects/:u/:p/:b/<path>` 同基准 | 需求 §7.1 FR-2.4/2.7；设计补充 §A.1 |
| R1-3 | 已改为唯一键 `(credential_id, owner, repo, branch)`；支持同一仓库多分支绑定；webhook 解析候选绑定后按平台、验签、事件分支匹配，命中多个时取验签通过且分支一致者 | 需求 §7.1 FR-1.2/1.5；设计补充 §A.3；SQLite schema |
| R1-4 | 已改为按 `(owner, repo, branch_key)` 建派生索引与索引状态表，不依赖 binding 生命周期 | 设计补充 §A.4；`file_meta_index` schema |
| R1-5 | 已明确 logout 匿名幂等返回 204；CSRF 在 `PUBLIC_URL` 为空时回退比较 Origin/Referer host 与请求 Host，仍强制 `X-Requested-With` | 需求 §7.1 FR-4.3；设计补充 §A.5 |
| R1-6 | 已补充 `/raw` 路径与 302 目标均使用 `branchKey` | 需求 §7.1 FR-2.5；FR-1.5 |
| R1-7 | 已明确 `/static/*`、`/misc/about/`、`/proxy` 废弃（走 SPA/404），`/api/tokens/*` JSON 404 | 需求 §7.2 NFR-COMPAT；路由实现 |
