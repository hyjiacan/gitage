# Gitage 日志功能优化方案

> 基于对当前 Go 实现（`internal/platform/logging.go`、`handler`、`service`、`store`、`cmd/gitage`、前端管理页）的只读分析，经两个子代理独立审阅后合并。
> 目标：运行日志、审计日志、部署工作日志三本账职责清晰、可关联、可脱敏、可控增长，不引入外部日志平台或重型依赖。

## 1. 现状关键缺陷

1. **时间排序错误**：`audit_log` / `deploy_task` 使用可变精度 `RFC3339Nano` 字符串排序，`...00Z` 与 `...00.5Z` 跨秒比较顺序颠倒，分页也不稳定。需整数 `created_at_ms` + `ORDER BY created_at_ms DESC, id DESC`。
2. **敏感信息泄漏**：`RedactQuery` 未覆盖 OIDC/OAuth2 回调 `?code=&state=`；百分号编码 key（如 `%73ecret`）可绕过；`RedactString` 未覆盖 `Authorization: Bearer ...`、`token=`、`Cookie:`。
3. **panic 请求无访问日志**：`CustomRecovery` 在 `requestLogMiddleware` 外层，，业务 panic 后请求日志不执行。
4. **日志写入失败静默**：`MkdirAll` 错误被丢弃；`MultiWriter` 中 stdout 失败会阻断文件写入；轮转/Close 错误忽略。
5. **调度器日志风暴**：DB 异常时 `schedule()` 每 500ms 打一条 Error；`ClaimTask` 失败静默。
6. **部署任务列表/队列反复搬运大字段**：`taskCols` 包含 `payload_json`（上限 5MB）与 `push_json`，`ListQueuedTasks` 每 500ms 轮询也全量读取。
7. **审计写入静默丢失**：`writeAudit` 全部忽略错误；导出固定 10000 条静默截断，返回 `total=len`。
8. **登录失败 actor 归属错误**：禁用账号或密码错误时把被尝试用户名写成 actor，无法区分原因；限流 429、已认证 403、CSRF 403 未留痕。
9. **生命周期日志不完整**：启动日志在 `net.Listen` 成功前打印；Shutdown/Stop 超时错误被忽略；后台回填/会话清理不参与优雅退出。
10. **健康检查缺口**：`/healthz` 只 ping DB，与 AD-12 “DB ping + 可写目录”不一致；admin health 每次创建临时文件探测目录。
11. **部署重试丢历史**：仅保留 `attempt` 计数与最新 error，看不到失败阶段与历次尝试。
12. **可配置性不足**：日志格式仅 Text、轮转参数写死 50MB/5 份/30 天/gzip、无访问日志开关与降噪；`SetTrustedProxies(nil)` 写死且 `X-Forwarded-Proto` 无条件信任。

## 2. 原则

- 三本账分工：运行日志（过程/耗时/上下文/告警，短中期文件轮转）、部署工作日志（结构化步骤，中期 DB 查询）、审计日志（谁做了什么，长期保留）。
- 不新增外部依赖：继续标准库 `log/slog`（JSON 用 `slog.NewJSONHandler`）+ 已有 `lumberjack.v2`；不引入 Prometheus/OpenTelemetry/ES/Kafka。
- 默认兼容：旧 `config.yaml` 无需修改；新增配置全部有默认值，行为等价现状。
- 单一脱敏入口 + 统一错误摘要：日志、`deploy_task.error`、审计使用同一份 `SanitizeErrorSummary` 结果。
- 关联键：`requestId`（HTTP → 日志/审计）、`taskId`（webhook → deploy_task → 步骤 → 审计 → 日志）。

## 3. 运行日志与可观测性

### 3.1 日志器核心（`internal/platform/logging.go`、`platform/config.go`）
- 新增 `LoggerOptions` 与 `NewLogger(opts)`，保留旧 `InitLogger` 包装兼容；服务层字段不变。
- 持有 `*slog.LevelVar`（预留运行期调级）、独立扇出 writer（stdout 与 lumberjack 互不阻断）、错误计数与最后错误；启动时探测目录可写，失败降级 stdout + stderr 告警，不阻断服务。
- 统一时间格式（毫秒级 RFC3339）、基础属性 `service=gitage`、`version`。
- 新配置（全部可选）：

```yaml
log:
  level: info
  format: text              # text | json
  file: true
  file_name: gitage.log
  stdout: true
  add_source: false
  rotation:
    max_size_mb: 50
    max_backups: 5
    max_age_days: 30
    compress: true
  access:
    enabled: true
    slow_ms: 1000
    log_static: false
    log_raw_success: false
    sample_raw_percent: 0   # 仅成功 /raw，0-100
    user_agent: true
    skip_paths: ["/healthz"]
server:
  trusted_proxies: []       # 空 = 不信任 XFF（现状）
```

- 环境变量：`GITAGE_LOG_FORMAT`、`GITAGE_LOG_FILE`、`GITAGE_LOG_STDOUT`、`GITAGE_SERVER_TRUSTED_PROXIES`（逗号分隔）。
- 字段规范：通用 `time/level/msg/event/service/version/requestId/userId/error`；HTTP 增 `route`（`c.FullPath()`）、`bytes`、`errorCode`、`userAgent`、`slow`；部署/Webhook 增 `taskId/deliveryId/platform/eventType/repo/branch/commit/attempt/trigger/stage/durationMs/reason/queueDepth/oldestQueuedSec`。
- 稳定事件名：`http.request`、`http.panic`、`server.started/stopping/stopped`、`config.loaded`、`db.migrated`、`webhook.accepted/ignored/rejected/duplicate`、`deploy.queued/started/succeeded/failed`、`deploy.queue_warn`、`index.backfill.started/finished`、`index.branch.failed`、`cache.rebuilt`、`audit.write_failed`。

### 3.2 脱敏与日志注入防护
- 重写 `RedactQuery`：按 `&`/`;` 拆分，对 key 做 `url.QueryUnescape` 并小写比较，命中替换值为 `***`，未命中保留原片段；解析失败回退正则。
- 扩展 key 名单：`secret, token, access_token, access_token_secret, refresh_token, id_token, password, passwd, pwd, code, state, key, api_key, apikey, sig, signature, auth, authorization, session, sessionid, jwt, client_secret`。
- 扩展 `RedactString` 模式：`Authorization:`、`Bearer <token>`、`Cookie:`、`token=...` 等。
- 新增 `SafeString(s, maxLen)`：去除 C0/C1 控制字符与 ANSI ESC，超长截断加 `…`；建议上限：error 2000、panic 4096、stack 8192、path 1024、userAgent 256、其他 512。
- 用 `SanitizeHandler` 包装 slog Handler，对所有字符串属性兜底脱敏/截断；业务侧不得把外部字符串拼接进 `msg`。
- 绝不记录：请求/响应体、Cookie、Authorization、平台 API 请求头、完整 webhook 签名/secret、数据库连接串、Git 凭据环境变量。

### 3.3 关联 ID 与中间件顺序
- `platform.NewRequestID()`（crypto/rand），生成后写入 `gin.Context`、`r.Context()`，并设置响应头 `X-Request-ID`；不信任客户端传入。
- 中间件顺序：`requestID → requestLog(defer) → recovery → securityHeaders → csrf → 路由`。
- `requestLog` 使用 `defer`，panic 被 recovery 处理为 500 后仍有访问日志，标记 `panic=true`。
- recovery 日志：`event=http.panic`、`error` 级别、含 `requestId/method/route/path/ip/userId`、截断堆栈（前 8KB）、内部再 recover 防日志自身 panic；响应保持通用 500。

### 3.4 访问日志分级与降噪
- 级别：≥500 → Error；401/403/429 → Warn；慢请求（≥ `slow_ms`）→ Warn + `slow=true`；其余 Info。
- 默认跳过 `/healthz`、`/assets/**`、`/favicon.*`、`/robots.txt`；`/raw` 成功默认不记录（可配置 Debug 或按 `requestId` 哈希确定性采样），`?download`、错误、慢请求始终记录。
- `respondError` 将错误码写入 context，访问日志读取 `errorCode`；panic 标记 `INTERNAL`。
- 不记请求头、请求体、响应体；`userAgent` 可配置关闭。
- 可信代理：`server.trusted_proxies` 非空时 `SetTrustedProxies`，否则保持 `nil`；`expectedOrigin` 仅在来源命中可信代理时采信 `X-Forwarded-Proto`。

### 3.5 事件日志补全
- **启动/配置/DB**：`config.loaded`（配置来源、监听地址、DB 路径、`file_info.mode`、`max_concurrent`、`masterKeyConfigured` 布尔，不打印密钥）；`db.migrated`（版本号与耗时）；先 `net.Listen` 成功再打 `server.started`，失败只打 Error 并退出。
- **关闭**：记录信号名、`server.stopping`、HTTP Shutdown 错误/超时、`deploy.Stop` 在途任务与超时、后台 goroutine 取消等待、`server.stopped` 总耗时；`log.Close()` 错误输出 stderr。
- **Webhook**：每次请求落一条结果日志 `webhook.accepted`（含 taskId/deliveryId/ref/ip/requestId）、`webhook.ignored`（reason：分支不匹配、binding 禁用、config 规则、tag 规则）、`webhook.duplicate`、`webhook.rejected`（missing_event_header/invalid_json/repo_unparsed/unknown_repo/signature_failed）；`fetchConfig` 平台 API 错误记录 Warn/Debug。禁止记录签名头、secret、payload 原文。
- **部署**：`deploy.queued/started/succeeded/failed` 带 `taskId/attempt/stage/durationMs/commit`；`schedule()` 的 DB 错误限频（30 秒一次 + `suppressed`）或退避，`ClaimTask` 失败不再静默；队列最老等待超阈值每 5 分钟一条 `deploy.queue_warn`；`recoverStaging/ResetRunningToQueued` 记录恢复数量/失败数。
- **索引/缓存**：`BackfillIndexed` 开始/结束汇总（total/processed/failed/durationMs/canceled）；`IndexBranch` 失败/回退与计数；`cache.rebuilt`（actor/projects/branches/elapsedMs）。
- **审计写入失败**：`writeAudit` 返回错误，调用处限频记录 `audit.write_failed`；`deploy_task` 状态写入失败记录保留。

### 3.6 健康检查
- `/healthz`：DB ping + 可写目录检查（logDir/dataDir/projectRoot/checkoutRoot），结果缓存 60 秒，异常返回 503；访问日志默认排除。
- `/api/v1/admin/health` 只增字段：`deploy.failed24h`、`deploy.oldestQueuedAgeSec`、`cache.entries`、`index.total/ready/failed`、`log: {level, format, file, dir, sinkErrors, lastSinkError}`、`uptimeSec`、`version`；可写探测缓存，`?refresh=1` 强制重测。
- 不做管理后台日志查看器/下载接口（运维通道已有，且涉及敏感信息二次暴露）。

## 4. 审计日志优化

### 4.1 数据模型与索引
- `audit_log` 追加列：`created_at_ms INTEGER`（回填旧行）、`severity`（info/warning/critical）、`task_id`、`request_id`；`result` 支持新增 `ignored`。
- 索引：`(created_at_ms, id)`、`(action, created_at_ms)`、`(result, created_at_ms)`、`(actor_user_id, created_at_ms)`、`task_id` 部分索引。
- 列表/导出排序统一 `created_at_ms DESC, id DESC`；旧数据回填在 Go 侧按批解析 `parseTimeStr`，可重入（仅回填 `created_at_ms=0`）。

### 4.2 事件补全与控噪
- 登录成功/失败：`auth.login` 失败时 `actor` 留空/系统，用户名放 `target`，`detail` 区分 `invalid_credentials` / `account_disabled` / `provider_error` / `domain_not_allowed` / `state_invalid`；`auth.rate_limited`（限流聚合）记 warning。
- 已认证用户 403：`authz.denied`（`requireAdmin`、归属校验；按 actor+target+action 1 分钟聚合）；匿名 401 不记。
- 会话：显式登出/撤销/删除/管理员重置密码已覆盖，补记“同时撤销全部会话”；被动过期不记。
- 外部登录：补 `auth.provision`（自动建号）/`auth.provision_denied`（域名受限拒绝）。
- 用户/凭据/仓库/配置：更新类动作 `detail` 记录变更字段（如 `role:user->admin`、`enabled:true->false`、`secret=rotated` 布尔），配置变更非敏感值可记摘要，敏感 key 只记 changed。
- Webhook：`deploy.ignored`、`webhook.rejected` 默认只写运行日志（含限频/聚合），不逐条写审计，避免匿名请求刷爆审计表；需要时配置聚合写入或按 IP 限流后采样。`deploy.enqueue` 写 `task_id` 列。
- `audit.export` 必记（筛选条件摘要、条数、是否截断）；`audit.view` 可选、按天聚合或配置开关，默认关闭。

### 4.3 写入可靠性与性能
- critical 事件（登录、用户/权限/凭据/配置变更、导出）同步写，检查错误 → `audit.write_failed` 日志 + health 计数 + 必要时追加 `logs/audit-fallback.jsonl`。
- 低价值高频事件（`deploy.ignored`、`authz.denied` 等）由单个后台 goroutine 缓冲批量写（约 50 条或 200ms 一事务）；队列满丢弃低级别并计数，不阻塞请求；优雅退出 drain。
- 不提供全局“关闭 critical 审计”的运行期开关；`audit.enabled=false` 仅用于测试/排障并显式告警。
- 保留策略：`audit.retention_days`（默认 365，0=永久），每日维护分批清理并写 `maintenance.cleanup` 审计。

### 4.4 完整性与归档
- 不引入哈希链/只追加触发器（同机密钥防不住有库权限者，且与清理冲突）；应用层不提供改删接口。
- 建议每日/每周将区间审计导出为 JSONL/CSV 归档到只读存储（CLI/管理接口），作为合规兜底；如未来有等保要求再评估 HMAC 链。

### 4.5 查询、导出与前端
- `GET /api/v1/admin/audit-logs` 参数：`from/to`、`action`（精确/多选/前缀）、`actor`、`target`、`q`、`result`、`severity`、`taskId`、`requestId`、`page/pageSize`（上限 100）。
- `GET /api/v1/admin/audit-logs/export`：`format=json|csv`、`from/to`、`limit`（默认 10000 可配），返回 `truncated` 与总匹配数；CSV 做公式注入防护（`= + - @` 前缀加 `'`）；流式写避免全量内存峰值；导出动作在读取后写审计。
- 新增 `GET /api/v1/admin/audit-logs/actions` 动作清单，替代前端硬编码。
- 前端 `AuditLogsView.vue`：时间快捷（1d/7d/30d/自定义）、目标/关键字、级别、动作多选、分页大小切换、详情抽屉（完整 detail、taskId 跳转部署任务、requestId）、导出 JSON/CSV 与截断提示；`result` 展示兼容 `ignored`；`AuditLog` 类型补可选字段。

## 5. 部署工作日志

### 5.1 步骤表 `deploy_task_step`
```sql
CREATE TABLE IF NOT EXISTS deploy_task_step (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id     TEXT NOT NULL REFERENCES deploy_task(id) ON DELETE CASCADE,
  attempt     INTEGER NOT NULL DEFAULT 0,
  seq         INTEGER NOT NULL,
  stage       TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'running', -- running|success|failed|skipped|warning
  started_at  TEXT NOT NULL DEFAULT '',
  finished_at TEXT NOT NULL DEFAULT '',
  duration_ms INTEGER NOT NULL DEFAULT 0,
  error_code  TEXT NOT NULL DEFAULT '',
  message     TEXT NOT NULL DEFAULT '',       -- 脱敏摘要 ≤500
  detail      TEXT NOT NULL DEFAULT '',       -- 脱敏截断 ≤4KB
  UNIQUE(task_id, attempt, seq)
);
CREATE INDEX IF NOT EXISTS idx_deploy_step_task ON deploy_task_step(task_id, attempt, seq);
```
- 在 `service/deploy.go` 的 `execute()` 引入 `stepTracker` 埋点：`resolve_binding`、`load_credential`、`decrypt`、`sync`（clone/fetch/checkout 可在 detail 记录子阶段）、`rev-parse`、`write_push_json`、`read_config`、`stage_copy`、`publish`、`index`、`cache_bump`。
- `gitage.config.json` 解析失败记 `warning`（不失败）；异步索引失败/回退记 step 不改任务终态；单任务步骤数上限（如 50）与 detail 总预算（如 16KB）。
- 重试：`RetryTask` 保留旧 attempt 的步骤，新 attempt 追加；`ResetRunningToQueued` / 启动恢复时把遗留 `running` 步骤标记为 `failed`（`interrupted`），不丢历史。

### 5.2 任务表扩展与载荷控制
- `deploy_task` 追加列：`failure_stage`、`failure_code`、`triggered_by_user_id`、`triggered_by_username`（不新增 `canceled` 状态，避免重建 CHECK 表）。
- 查询拆分：`ListDeployTasks` / `ListQueuedTasks` 等不读取 `payload_json`/`push_json`；`execute` 按需读取 `push_json`。
- 原始 `payload_json` 入库前限制（如 512KB 超限截断并标记）；`deploy.payload_keep_days`（默认 30）到期置 `'{}'`；不通过 API 暴露原始载荷。
- `push_json` 已公开写为项目 `gitage.push.json`，详情页可显式提供下载（可选）。
- 保留策略：`deploy.task_retention_days`（默认 90，0=永久）、`deploy.step_retention_days`（默认 30）、`deploy.payload_keep_days`（默认 30）；每日维护分批清理，级联删除步骤，写 `maintenance.cleanup` 审计。
- 增长估算：payload 是 DB 主因（100 次/日约 6–50MB/日、2–18GB/年），优先控制 payload；步骤表约 100MB/年。

### 5.3 API 与前端
- 列表接口增筛选：`branch`、`event`、`from/to`、`triggeredBy`、`commit`、`deliveryId`；固定排序 `created_at_ms DESC, id DESC`；权限保持普通用户仅本人。
- 新增 `GET /api/v1/{me|admin}/deploy-tasks/:id`：返回任务（含 `failureStage/failureCode/triggeredBy`、排队/执行耗时）+ 按 attempt 分组的步骤列表。
- 前端 `DeploysView.vue`：筛选扩展；列表显示状态+失败阶段、尝试次数、触发方式/触发人、排队/执行耗时、错误摘要；详情抽屉展示步骤时间线、历次 attempt、脱敏错误、手动重试；仅存在 queued/running 时自动刷新。
- 取消：仅 P2 做“排队中取消”（条件 UPDATE 为 `failed + failure_code=canceled`）；不做运行中强杀（与文件锁/原子发布恢复冲突），如需只做阶段间协作取消。

## 6. 优先级

### P0（安全与正确性底座）
1. 日志器核心重构 + 配置扩展（format/rotation/access/level var/sink 错误可见），旧 `InitLogger` 兼容。
2. 脱敏与 `SafeString`/`SanitizeHandler` 统一（补 OIDC `code/state`、编码 key、Bearer/Authorization/Cookie）。
3. `requestId` + 中间件顺序修正（panic 仍有访问日志）+ 访问日志分级/降噪。
4. Webhook/部署关键事件日志 + 调度 DB 错误限频（消除每 500ms 日志风暴）+ 统一错误摘要。
5. 审计正确性：时间排序迁移 `created_at_ms` + 稳定索引 + 导出 `truncated` + 失败登录 actor 修正 + 审计写失败可观测。
6. 部署步骤表 + `failure_stage/failure_code` + 步骤埋点 + 列表/队列拆列不搬 payload + 任务详情 API/前端。
7. 载荷入库大小上限与保留期控制（先止血 DB 增长）。

### P1（运维完整性）
1. 审计异步批量写/降级 fallback；审计查询扩展（时间/目标/关键字/severity/taskId）+ CSV 导出 + 动作清单接口 + 前端详情抽屉。
2. 生命周期/后台任务可观察与优雅退出（启动顺序、Shutdown/Stop 错误、回填/会话清理 WaitGroup、DB 迁移日志）。
3. 可信代理解析配置 + `X-Forwarded-Proto` 信任模型一致。
4. `/healthz` 对齐 AD-12；`/api/v1/admin/health` 扩展队列/缓存/索引/日志 sink 字段。
5. 审计/部署/步骤保留期维护任务与 `maintenance.cleanup` 审计。
6. 索引/回填/缓存重建事件日志补全。

### P2（增量/可选）
1. 排队中任务取消（`failed + failure_code=canceled`）。
2. 可选 `deploy_task.request_id` 列、阶段间协作取消、`push_json` 详情下载。
3. 管理员临时调整日志级别接口（不持久化、写审计）。
4. 审计/任务归档 CLI 或管理接口（按区间导出 JSONL）。
5. 管理健康页展示新字段；审计 `audit.view` 按天聚合/开关。

## 7. 兼容性与迁移影响

- **配置**：旧 `config.yaml` 无需改动；新增配置项在 `DefaultConfig()` 填充默认值；非法值（format、大小、CIDR）启动时报错；`log.level/file`、`paths.log_dir` 语义不变。
- **数据库**：仅在 `internal/store/db.go` 迁移数组末尾追加版本；新增列带默认值 `ALTER TABLE ADD COLUMN`；新增表/索引 `IF NOT EXISTS`；`created_at_ms` 回填按批可重入；不重建 `deploy_task` 表（不新增状态）。
- **API/前端**：均为增量字段/参数/端点；`ListResponse` 形状不变；前端与后端同版本发布，`result=ignored` 兼容；旧数据步骤为空时详情页提示“历史任务无步骤记录”。
- **文档**：同步更新 `ARCHITECTURE-SPINE.md` AD-5/AD-7/AD-10/AD-12、`DESIGN.md` §14/§15、`deviations.md`（新配置键、迁移版本、端点、payload 保留策略）。
- **测试**：`platform` 脱敏/配置默认值/安全字符串表驱动测试；`handler` 断言 requestId、panic 后访问日志、`/healthz` 无日志、慢请求分级、CSRF/恢复回归；`store` 时间排序、步骤 CRUD、清理分批；`service` 步骤埋点、重试保留历史、错误摘要统一、队列错误限频；`go test ./... -race`。
- **部署**：Docker `logs` 卷不变；`GITAGE_LOG_FORMAT=json` 可用于采集；明确“每个日志文件单进程写入”，`init-admin`/`migrate` 不写服务日志文件。

## 8. 明确不建议的过度设计

- 不引入 Prometheus/OpenTelemetry 或外部日志采集/消息队列（离线内网、单体应用、无采集后端）。
- 不实现应用内日志上报、管理后台日志查看器/下载接口（敏感信息二次暴露与运维通道重复）。
- 不记录请求/响应体、请求头、SQL、完整 Git 命令与 stderr。
- 不对错误/慢请求采样或丢弃；采样只允许作用于成功 `/raw` 且默认关闭。
- 不为每个服务调用创建子 logger 或强制所有函数传 ctx。
- 不做运行期修改日志路径/轮转参数；不替换 slog。
- 不做审计哈希链/只追加 DB 触发器；不把审计与业务写绑定同一事务。
- 不新增 `canceled` 状态、不做运行中部署强杀取消。
- 不提供运行期网页开关关闭全部审计；不开放无鉴权 metrics 端点。
- 不做审计 FTS5 全文搜索与复杂报表（数据量年计 MB 级，现有索引足够）。
