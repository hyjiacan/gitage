# 需求规格评审报告（阶段 1）

- 评审对象：`_bmad-output/planning-artifacts/requirements-spec.md`（§7 TO-BE SPEC）
- 对照基线：`requirements-spec.md` §1–§6、`ARCHITECTURE-SPINE.md`（final，AD-1..AD-13）、prompt 已确认决策 1–18
- 评审方式：独立评审子代理 lenses：完整性 / 可测性 / 一致性（对 spine）/ 安全与边界
- 日期：2026-12-17
- 结论：**CONCERNS（无阻塞，5 项须在修订记录中显式收敛）**

## 发现

| # | 严重度 | 发现 | 建议 |
|---|---|---|---|
| R1-1 | 中 | Cookie `Secure` 默认值与 AD-2 “Secure by default”存在措辞冲突（Q19） | 明确配置默认值与示例：生产配置示例 `cookie_secure: true`，内网 HTTP 示例/测试 false，并写入设计文档；以安全默认（true）为代码默认，测试/内网显式关闭，避免歧义 |
| R1-2 | 中 | `tree` 节点 `path` 在 AD-10 写“相对分支根”，TO-BE FR-2.4/2.7 写“相对内容根”，两者冲突 | 统一为“相对内容根（`config.path`，默认 `docs`）”，与 `/projects/:u/:p/:b/<path>` 文档 URL、catalog `file` 字段一致；在阶段 2 设计补充中记录该修订并说明不改写旧产物布局 |
| R1-3 | 中 | `repository_binding` 唯一键在 AD-6 为 `(credential_id, owner, repo)`，但多级分支/多分支绑定需要按分支区分 | 采用 `(credential_id, owner, repo, branch)` 唯一，并允许同一 `owner/repo` 多绑定；webhook 按 `owner/repo` 找到候选绑定后按平台+验签+分支匹配；写入设计补充 |
| R1-4 | 低 | `file_meta_index` 键在 DESIGN §4 用 `repository_binding_id`，但内容真值以 `owner/repo/branchKey` 为准，绑定重建/删除会使索引失联 | 派生索引按内容三元组 `(owner, repo, branch_key)` 存储，绑定仅用于触发部署与归属；写入设计补充 |
| R1-5 | 低 | 匿名白名单是否含 `logout` 不清晰；CSRF 在 `PUBLIC_URL` 未配置时的行为未定义 | 明确：`logout` 幂等且允许匿名调用（无会话直接返回 204）；CSRF 当 `PUBLIC_URL` 为空时回退比较 `Origin/Referer` 的 host 与请求 `Host`，仍强制 `X-Requested-With`；均写入修订 |
| R1-6 | 低 | 部署重试/审计、`/raw` 目录 302 目标对多级分支的 `branchKey` 编码未在需求层点明 | 补充：302 目标使用 `branchKey`；`/raw` 请求路径同样使用 `branchKey` |
| R1-7 | 低 | 缺少对旧前端静态资源路径 `/static/*`、`/misc/about/`、`/proxy` 的明确处置 | 明确废弃并落入 NFR-COMPAT（已写，但需在验收中抽查） |

## 覆盖度检查（摘录）

- FR-1..FR-6 全部在 §7.1 有可测试条款，并映射到 AC；FR-6（前端两入口/管理两层/元信息展示）覆盖充分。
- NFR 覆盖安全、可靠性、性能、兼容、离线、可观测；边界条件覆盖分支编码、空仓库、中文/特殊文件名、大文件、Windows 重命名、时区。
- 未发现与 Q1–Q18 的直接违背；上述 7 项需在修订记录中逐条给出落点。
