# 设计与 UX 评审报告（阶段 2）

- 评审对象：`design/api-contract.md`、`design/data-model.md`、`design/system-design.md`、`design/frontend-design.md`、`ux/ux-gitage-2026-12-17/DESIGN.md`、`EXPERIENCE.md`
- 评审 lenses：一致性（对 AD-1..AD-13）/ 安全 / 对抗性 / 现实校验（可实施性）/ UI/UX 与去 AI 味
- 日期：2026-12-17
- 结论：**CONCERNS（发现 8 项，均可在实现前修订；无阻塞）**

## 架构与安全 lens

| # | 严重度 | 发现 | 建议 |
|---|---|---|---|
| D-1 | 高 | `system-design §G` 只描述计划放置 `.old` 但命名 `projects/.staging/<task-id>.old`，启动恢复时无法从 `.old` 推导 target（需要 task→binding 或文件名编码），且 `system-design` 同时提到 `owner~repo~branchKey.taskID.old` 两种命名，实现者会二选一 | 钉死：`.old` 位于 `projects/.staging/`，命名 `<owner>__<repo>__<branchKey>__<taskID>.old`（owner/repo/branchKey 均满足段校验；用 `__` 分隔可唯一还原），恢复扫描按该格式推导 target；不匹配视为孤儿清理 |
| D-2 | 高 | Gogs 验签：DESIGN 说 query secret，但 `system-design §E` 写注册 hook URL 附加 `?secret=`，而 API 契约里 `hook_url` 字段与 `DELETE /hook` 匹配又要求忽略 query；实现容易在幂等匹配/验签上不一致 | 明确：DB `hook_url` 始终存 `<PUBLIC_URL>/hook/`；Gogs 平台侧注册 URL 为 `<hook_url>?secret=<secret>`；匹配现有 hooks 时比较忽略 query 的 URL；Webhook 验签 Gogs 接受 query `secret` 或 `X-Gogs-Signature` HMAC，请求日志脱敏 query secret |
| D-3 | 中 | 文本类文件 `/api/v1/.../file` 对二进制返回 415 或元数据二选一未钉死 | 钉死：previewType ∈ office/pdf/image/svg → 返回 200 `{path,name,ext,size,previewType,meta,rawUrl}`（无 content）；其余返回含 `content` 与 `encoding`；始终不带 content 的响应不设 `Content-Type: application/json` 之外的东西 |
| D-4 | 中 | 部署中读锁与 503：内容 API 是否也返回 503 未明确（只有 `/raw` 与页面横幅） | 明确：内容 API 在部署窗口仍可读（持 RLock 读取当前版本，发布原子切换），不返回 503；仅 `/raw` 按 AD-1 返回 503 + Retry-After。页面通过 deploy-status 展示横幅 |
| D-5 | 中 | `POST /api/v1/auth/logout` 匿名幂等 + CSRF：匿名无 cookie 时仍会校验 CSRF 头，SPA 正常携带；外部脚本调用会 403，符合预期，但需在契约说明 | 已补充：logout 仍需 CSRF 头（SPA 满足），无会话直接 204 |
| D-6 | 中 | 文件元信息 `git log -z --name-status` 解析对 Windows 路径/重命名格式敏感，缺少失败降级 | 补充：解析失败/输出异常时记录 warning 并跳过该次索引（保留旧索引），不阻塞部署；单测使用真实临时 git 仓库覆盖 M/A/D 与中文路径 |
| D-7 | 中 | 前端密码/凭据表单与 CSRF：axios 需对登录/登出同样加 `X-Requested-With`；若 `PUBLIC_URL` 与访问地址不一致（反代主机名差异），CSRF 会误拒 | 补充运维说明：`PUBLIC_URL` 必须与实际访问 origin 一致；开发/本地不配置时回退请求 Host。E2E 测试显式配置 PUBLIC_URL 与访问地址一致 |
| D-8 | 低 | UX 规范中「首页最近更新聚合」需要多次分支调用 `/recent-updates`，项目多时可能慢 | 限制：首页只对 Top 8 项目分支并发请求（限 4 并发），失败/超时（2s）静默忽略；其余在项目页查看 |

## UI/UX 与去 AI 味 lens

| # | 严重度 | 发现 | 建议 |
|---|---|---|---|
| U-1 | 低 | DESIGN.md 主色深青 `#1F4E4A` 与更新色 `#B45309` 在白底对比度：`#B45309` on `#FEF3E2` ≈ 4.6:1 达标；`#1D4ED8` on `#EAF0FE` ≈ 6.2:1 达标；`#71717A` 弱文字 on `#FAFAF8` ≈ 4.6:1 达标 | 通过，实现时保留这些值 |
| U-2 | 低 | 目录表格行高 40px 与移动端 44px 触控目标冲突 | 移动端 `<768px` 行高/操作按钮 ≥44px，桌面保持紧凑 |
| U-3 | 低 | 字体栈依赖本地系统可能无 IBM Plex Sans | 离线环境使用系统回退栈（system-ui/Segoe UI/微软雅黑），无需打包字体；已注明 |

## 结论
D-1..D-8、U-1..U-3 已写入修订记录（`design-review-resolution.md`）并回写设计文档；设计门禁通过。
