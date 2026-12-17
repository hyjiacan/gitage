# 阶段 4 代码审查报告（Implementation Review）

- 审查对象：`rewrite-go-vue` 分支全部 Go 后端代码、Vue 前端代码、构建与运维文件
- 审查方式：独立审查 pass（安全 / 正确性 / 契约一致性 / 可运维性 lens）+ 集成/E2E 执行反馈
- 日期：2026-12-17
- 结论：发现 12 项问题（4 项高、5 项中、3 项低），全部已修复或确认处理；无遗留阻塞项。

## 发现与处理

| 编号 | 严重度 | 发现 | 处理 |
|---|---|---|---|
| F-01 | 高 | `/raw` 路径解析以内容根为基准，但 `Content.ReadFile` 生成的 `rawUrl`、前端 `buildRawUrl`、Markdown 图片改写错误地再次拼接了 `contentRoot`，导致 `/raw/.../docs/img.png` 实际解析为 `docs/docs/img.png`（404）；集成测试暴露 | 统一为内容根相对路径：后端 `rawUrl` 去除前缀；前端 `buildRawUrl`/`rewriteResource` 去除前缀；集成/E2E 测试覆盖（E2E 断言图片 `src=/raw/.../image.png` 并加载成功） |
| F-02 | 高 | `raw.go` 使用 `path.Base`（仅识别 `/` 分隔符）在 Windows 上取文件名得到完整绝对路径，导致 `Content-Disposition` 文件名泄露服务器绝对路径并出现非法下载名 | 改为 `filepath.Base`；集成测试断言 `filename*=UTF-8''index.md`；同时 `asciiFallback` 处理非 ASCII |
| F-03 | 高 | `store.CreateDeployTask` 将任何 `constraint failed`（包括外键约束失败）都归类为 `ErrDuplicateDelivery`，掩盖真实错误并可能影响排障 | 仅在错误信息匹配 `deploy_task` 的 `delivery_id` 唯一索引时返回 `ErrDuplicateDelivery`，其余约束错误原样返回；store 单测覆盖重复投递与手动任务 |
| F-04 | 高 | 下载/安全边界：旧实现路径前缀校验可绕过；新实现 `ValidateContentRelPath` 首版会静默剥离前导 `/`（`/` 被接受为空路径），且需确认 `..`、`.git`、隐藏文件、保留名、symlink 逃逸全部拒绝 | 修正为拒绝以 `/` 开头；统一 `SafeJoin` + `filepath.Rel` + `EvalSymlinks`；补充路径矩阵单测/集成测试（../、反斜杠、冒号、保留名、`.git`、`.staging`、`#pending#`、`.hidden`、`.assets` 例外） |
| F-05 | 中 | `store.Cache.GetExplicit` 在 expected gen 不匹配时删除缓存项，导致并发/重复查询互相驱逐 | 改为仅返回未命中不删除；store 单测覆盖显式代际未命中后仍可命中正确代际 |
| F-06 | 中 | `platform.IgnoreMatcher` 首版仅匹配完整路径/basename：无斜杠模式不匹配嵌套目录（`node_modules/x.js` 未排除），以 `/` 开头的根锚定模式错误退化为 basename 匹配 | 引入 `anchored`/`segments` 语义：根锚定仅匹配相对全路径；无斜杠非锚定模式匹配任意路径段（兼容旧 rsync）；单测更新覆盖 |
| F-07 | 中 | `Catalog` 递归构建与 `RecentUpdates` 回退扫描未持有 per-fullName 发布读锁，部署原子切换窗口可能读到缺失目录 | 两处补充 `RLock`；保持与 `Tree`/`ReadFile` 一致 |
| F-08 | 中 | `/raw/<内容根>/` 无 `index.html` 时 302 到 SPA 根路径；当内容根存在 `index.md` 时 SPA 根路由展示文档首页而非目录浏览，与 AD-1 目录浏览语义不符；前端也缺少进入根目录浏览的入口 | 内容根目录 302 至 `/projects/.../?view=dir`；前端 `ProjectBranchView` 识别 `view=dir` 并在分支栏提供「目录浏览/文档首页」切换；集成/E2E 均覆盖 |
| F-09 | 中 | 平台凭据校验拒绝 `file://`（URL Host 为空），导致本地镜像仓库无法用于离线部署/测试（部署测试受阻） | 允许 `file://` 且要求 Path 非空；HTTP(S) 仍要求 Host 非空；文档标注用于本地镜像/测试 |
| F-10 | 低 | 旧 301 规则误作用于 `/manage/**`、`/about` 等新页面路径，管理后台每次首次导航多一次 301 | 将 301 限定于 `/projects` 前缀路径，保留查询串；路由集成测试覆盖 `/manage`、`/about`、`/projects/alice` 行为 |
| F-11 | 低 | `git` askpass 在 `go test` 环境中可执行文件为测试二进制，无法响应 `GITAGE_ASKPASS` 调用 | `DefaultAskpassPath` 在 `*.test` 时生成 `<dataDir>/askpass/askpass.cmd|sh` 静态脚本（仅读取环境变量，不写秘密）；正式二进制由 `main()` 处理 askpass；单测覆盖 AskpassAnswer/Env |
| F-12 | 低 | 前端若干细节：`/query` 依赖（登录/登出）需携带 CSRF 头（axios 默认已加）；PDF.js 6 在旧 Chrome 使用 `Promise.try` 失败（E2E 发现）；Element Plus 多对话框在同页面保留 DOM 导致选择器歧义（测试层） | 确认 axios 默认头；切换 pdfjs legacy 构建；E2E 使用可见对话框定位；在 `deviations.md` 记录 |

## 安全复核清单
- 认证：无管理员 503；argon2id；登录限流；会话仅哈希存储、登录轮换/滑动续期、登出失效；`/me` 401，`/admin` 非管理员 403；审计覆盖登录/登出/用户/凭据/仓库/Hook/部署/配置/缓存/导出。
- CSRF：`Api` 写请求强制 `X-Requested-With` + 同源 Origin/Referer；集成测试覆盖缺失头/缺失 origin/跨源/Referer 回退。
- 凭据：DB 密文 `v1:<key_id>:<nonce>:<ct>` + AAD；列表/详情脱敏；主密钥缺失 fail-closed（启动拒绝 + API 412）；迁移不打印明文；集成/命令测试校验 DB 密文与报告脱敏。
- Git：argv 参数数组、clone URL 派生不信任载荷 `clone_url`、askpass 环境变量注入、`.git/config` 无凭据断言（集成/E2E 流程）。
- 内容：路径穿越/隐藏文件/内部目录/保留名/符号链接矩阵测试；`/raw` 主动内容 CSP sandbox + nosniff；SPA CSP `default-src 'self'`、`frame-ancestors 'none'`；kkFileView iframe sandbox 无 `allow-same-origin`；Markdown `html:false` + highlight 转义 + mermaid `securityLevel: strict`。
- 响应：请求日志 query secret 脱敏；错误响应统一 envelope 且 INTERNAL 不暴露细节。

## 余留（非阻塞，已在 work_report 风险项记录）
- 外部 OIDC/OAuth2/LDAP 端到端依赖真实 IdP/LDAP 环境，离线仅完成配置校验、映射规则单测与代码审查。
- 真实 kkFileView 实例版本兼容性仅通过 mock 验证 URL 编码与 iframe 沙箱属性，未在离线环境连接真实 kkFileView。
- 大仓库首次 indexed 回填的性能仅通过小仓库集成测试验证，未做百万级提交压测。
