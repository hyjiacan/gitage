# Gitage 现状需求规格（AS-IS）与迁移基线

> 来源：对现有 Node.js 代码的 5 路并行只读扫描（核心 HTTP 栈 / Git 部署与业务路由 / WET 模板引擎 / 文档处理与前端 / 配置与目录布局）。
> 文档定位：**逆向分析现有行为，作为 Go + Gin / Vue3 重写的基线；不引入未经确认的新需求。**
> 版本基线：`package.json` v0.7.2，分支 `next`。

---

## 1. 系统定位与范围

Gitage 是基于 Git 的内网静态站点 / 文档站点服务：

- 接收 Gitea/Gogs（以及探测 GitLab/GitHub 事件头）的 Webhook，检出仓库并部署
- 托管 `projects/<owner>/<repo>/<branch>/` 产物，提供：
  - 首页、项目/用户列表
  - 无论文/文档站页面（Markdown 渲染 + 目录树 + 代码高亮 + Mermaid）
  - 原始文件访问、下载、目录浏览（explorer）
  - 文档在线预览（PDF / Office / XMind，当前部分走 kkFileView）
- 提供管理页与 Token CRUD API（当前未鉴权、未接入业务鉴权）
- 自研 HTTP 路由、自研 WET 模板引擎（服务端渲染全部页面）

**本次重写范围（推断自目标约束）：** 全部 Node.js 服务端能力（HTTP、业务路由、部署、文件服务、文档处理、缓存、配置、日志、管理 API）迁移为 Go + Gin；全部页面由 Vue 3 前端承担前后端分离；现有前端脚本（jQuery/Bootstrap/自研脚本）由 Vue 3 + 成熟库替代或重写。现有历史静态页与旧模板不再作为对外契约（仅作行为参考）。

---

## 2. 功能需求（AS-IS 行为清单）

### FR-1 仓库部署（Webhook 驱动）

| 编号 | 行为 | 代码依据 |
|---|---|---|
| FR-1.1 | `POST /hook/` 接收 Webhook；非 POST 返回 405 纯文本；路由层会对无尾斜杠路径 301 补 `/`（因此 `/hook` 会被重定向） | `app/routes/hook.js:84-143`, `app/router.js:58-62` |
| FR-1.2 | 按 `x-gitea-event` / `x-gogs-event` / `x-gitlab-event` / `x-github-event` 识别平台；缺失返回 400；同时要求 `x-<host>-delivery`，缺失返回 400 | `app/routes/hook.js:6-20,94-123` |
| FR-1.3 | 仅处理 `push` 与 `create` 事件；其他事件返回 200 纯文本 `Currently accepts PUSH event only` | `app/routes/hook.js:109-114` |
| FR-1.4 | 从 `ref` 解析分支（`ref.split('/')[2]`，嵌套分支会截断）；`ref_type` 为 `branch`/`tag` | `app/routes/hook.js:28-29` |
| FR-1.5 | 部署前读取远端 `gitage.config.json`：由 `repository.html_url` 的 origin 拼 Gitea API `/api/v1/repos/{full_name}/contents/gitage.config.json?ref={after}`，base64 解码解析；配置中的 `branch`（默认 `master`）不匹配则忽略；`tag: true` 时要求 `create` + `ref_type=tag` | `app/routes/hook.js:31-70` |
| FR-1.6 | 校验通过后异步入队部署（不阻塞 webhook 响应）；成功返回 `200 application/json` `{"code":"OK"}` / 被忽略时带 `message`；异常也返回 200 `{"code":"FAIL","message":"..."}`；无签名校验、无 delivery 去重 | `app/routes/hook.js:71-74,130-140` |
| FR-1.7 | Git 更新：已有工作副本（`repos/<owner>/<repo>/<branch>`）执行 `remote set-url`、`clean -f -d`、`fetch --prune`、`reset --hard`、`checkout -B`、`merge --abort`、`pull`；新目录执行 `git clone -b <branch> <url>`（URL 注入配置的 Git 凭据） | `app/misc/deploy.js:38-99` |
| FR-1.8 | 将 Webhook 原始载荷写入工作副本 `gitage.push.json`，随后将整个工作副本（排除 `.git` 与 `gitage.config.json` 的 `ignore` 列表）复制到 `projects/<owner>/<repo>/<branch>/`；复制前整体删除旧目录（无回滚） | `app/misc/deploy.js:104-177` |
| FR-1.9 | 复制方式：Windows 用 `xcopy /S /I /Q /EXCLUDE:<file>`（绝对路径清单），Linux 用 `rsync -ar --exclude-from <file>`（相对路径清单，追加写入）；忽略清单位于 `repos/.ignore/<owner>/<repo>.txt` | `app/misc/deploy.js:141-177` |
| FR-1.10 | 部署进行中通过标记文件 `projects/#pending#/<owner>#<repo>#<branch>` 标识；页面请求返回 503 提示“项目正在部署”；无真正并发锁，先完成者会提前清标记 | `app/misc/deploy.js:13-21,58,186-191` |
| FR-1.11 | 部署成功后失效缓存：`index/meta`、`catalog/<full>`、`handlers/<full>`、`projects/projects`、`file-vcs-info/<full>`；失败仅记日志，无重试/告警 | `app/misc/deploy.js:179-184,186-187` |
| FR-1.12 | `ENABLE_FILE_INFO=true` 时通过 `git log -1 --format=fuller -- <file>` 生成文件元信息 `{user, date, message}` 并缓存到 `.cache/file-vcs-info/...`；默认关闭返回 `{}` | `app/misc/deploy.js:218-282` |
| FR-1.13 | `getRepoUrl`：通过 `git remote get-url origin`（回退 `git remote -v`）取得仓库上游地址，供页面构造源码/编辑链接 | `app/misc/deploy.js:284-293` |

`gitage.config.json` 字段（唯一真值来自代码）：

| 字段 | 类型 | 默认 | 说明 |
|---|---|---|---|
| `type` | string | 无（按静态站） | `markdown` 时启用文档站模式（大小写敏感） |
| `path` | string | `docs` | 站点内容根目录（相对分支根） |
| `index` | string | markdown：`index.md`→`readme.md`；其它：`index.html` | 首页文件 |
| `branch` | string | `master` | 仅 Webhook 校验使用 |
| `tag` | bool | `false` | 仅 `create`+tag 事件部署（且 tag 名需等于 `branch`） |
| `ignore` | string[] | `[]` | 复制排除项；部署时强制追加 `.git` |

### FR-2 站点与项目内容服务

| 编号 | 路由 | 行为 |
|---|---|---|
| FR-2.1 | `GET /` | 首页：汇总全部用户/项目/分支（读各分支 `gitage.push.json`，附加 `branch`、`readme`、`commits`），按 `repository.updated_at` 降序取前 16；结果缓存于 `.cache/index/meta` |
| FR-2.2 | `GET /projects/` | 项目列表页（缓存 `.cache/projects/projects`） |
| FR-2.3 | `GET /projects/:user` | 用户页：列出该用户所有分支项目；不存在 404 空响应 |
| FR-2.4 | `GET /projects/:user/:project/:branch/*` | 项目页面服务：<br>• 读取 `gitage.config.json` 得 `type/path/index`（进程内 `PAGE_CONFIG_MAP` 永久缓存，部署后不失效）<br>• 部署中 → 503 页面<br>• `/readme.(md|markdown|txt|text)` 特例 → 文档阅读壳页<br>• markdown 模式且扩展名是 md/txt 或被 http-handler 匹配 → 生成 `catalog` 目录树并返回 `file.html` 壳页<br>• 文件存在 → 直接输出原文件（按 `app/assets/mime.json`）<br>• 文件不存在 → **200** 返回 `explorer.html` 目录浏览页（不返回 404）<br>• 越权（纯字符串前缀校验）→ 404 页面 |
| FR-2.5 | `GET /raw/:user/:project/:branch/*` | 原始文件访问：<br>• 目录：优先 `<dir>/index.html`；否则返回 explorer 页面<br>• 文件：`?download` → `Content-Disposition: attachment` 原样下载；否则经 http-handlers 转换后返回<br>• 文本类（`text/*`）按 BOM/UTF-8 启发式/GB2312 兜底解码后输出<br>• 不存在/越权 → 404 页面 |
| FR-2.6 | 目录树（catalog） | 递归列举 markdown 根目录，过滤 `.` 开头及 `.assets` 结尾、跳过 `gitage.config.json` / `gitage.push.json`，仅保留 md/txt 或 handler 可匹配文件；节点结构：目录 `{type:'dir', name, children, meta}`，文件 `{name, ext, file(encodeURI 相对路径), meta}` |
| FR-2.7 | 目录浏览（explorer） | 列举目录实体并排序（目录在前、其余按名称小写排序）；字段：文件 `{name, type:'file', isImage, isSvg, previewable, meta}`，目录 `{name, type:'dir', isImage:false, meta}`；`gitage.config.json`/`gitage.push.json` 不展示 |
| FR-2.8 | 页面上下文 | 文档页注入：`$project`（push 载荷）、`kkfileview`、`userName/projectName/branchName`、`catalog`、`file`、`name`、`ext`、`isReadme`、`editUrl`；explorer 注入：`userName/projectName/branchName/repoUrl/paths/currentPath/entities/dirUrl` |

### FR-3 文档预览与格式处理

| 编号 | 行为 |
|---|---|
| FR-3.1 | Markdown 渲染在浏览器端完成：marked + marked-highlight + highlight.js（v9）+ mermaid（v10）；渲染器把相对图片路径从 `/projects` 改写到 `/raw` |
| FR-3.2 | 页面目录（TOC）由前端在渲染后的 DOM 上按 `h1..h7` 生成；标题锚点 `encodeURI(text)`；支持 12 小时内更新标红、当前文件定位 |
| FR-3.3 | PDF 由前端 `PDFObject.embed` 嵌入 `/raw/...` |
| FR-3.4 | 后端 http-handlers 注册表：按扩展名/MIME 顺序匹配，结果缓存到 `.cache/handlers/<owner>/<repo>/<branch>/<relpath>` + 同名 `.json` 元数据 `{ext,mime}`，部署时整分支失效 |
| FR-3.5 | 当前启用的 handler：`.xls/.xlsx → application/ms.excel`；`.doc/.docx → application/ms.word`；`.xmind → application/xmind`；`.pdf`；`.vsdx`；图片 `.jpg/.jpeg/.bmp/.png/.gif/.svg`（MIME `image/<ext>`）；文本/代码 `.txt/.sql/.java/.cs/.cpp/.mm/.h/.c/.js/.css/.log/.json` → 包成 Markdown 代码围栏以 `text/plain` 返回 |
| FR-3.6 | 已停用但保留源码的能力：`.docx` → mammoth 转 HTML 片段（含段落/字符样式内联样式定制）；`.xlsx` → SheetJS 转 HTML 片段（页签切换）；`.xmind` 原样透传 + 前端 xmind-viewer（G6）；EMF→PNG 外部工具 `tools/emf2png.exe`（仅注释代码引用） |
| FR-3.7 | 前端对 `xmind/vsdx/xls/xlsx/doc/docx` 优先交给外部 kkFileView（`window.kkfileview = KK_FILE_VIEW`，`/onlinePreview?url=<base64>`）；当前因缺少 `base64.min.js` 实际不可用 |
| FR-3.8 | explorer 前端支持图片/SVG 弹窗预览（含缩略图栏与加载 SVG 缓存）、文件弹窗预览（复用 loadFile）、通过 `/proxy/` 获取用户头像/全名（OpenProject 风格 JSON） |

### FR-4 管理与 API

| 编号 | 路由 | 行为 |
|---|---|---|
| FR-4.1 | `GET /manage/`、`GET /manage/tokens/` | 管理首页与 Token 列表页（服务端模板渲染，无鉴权） |
| FR-4.2 | `GET /api/tokens/` | 返回 `{success:true, tokens:[...]}`（含明文 token） |
| FR-4.3 | `POST /api/tokens/` | 期望 JSON `{url, username, token}`；校验 URL 合法、`url+username` 唯一；返回 `{success:true, token}`；失败 400 JSON 字符串 |
| FR-4.4 | `PUT /api/tokens/:id` | 更新 `url/username/token/enabled` 非 undefined 字段；失败 400 |
| FR-4.5 | `DELETE /api/tokens/:id` | 删除；返回 `{success:true}` |
| FR-4.6 | `POST /api/tokens/:id/toggle` | 切换 `enabled` |
| FR-4.7 | 现状缺陷 | `HttpRequest.body` 是 Buffer，API/管理路由直接解构导致 POST/PUT 实际取不到字段（写接口不可用）；`api.js` 与 `manage.js` 各自持有独立 TokenManager 内存实例，互不同步；Token 目前**未接入任何鉴权/克隆认证** |
| FR-4.8 | `POST /proxy?target=<url>` | 服务端 GET 目标 URL，JSON 解析后返回（无白名单/超时/重定向/SSRF 防护）；前端实际以 GET 调用，前后端方法不一致 |

### FR-5 系统与运维

| 编号 | 行为 |
|---|---|
| FR-5.1 | 服务端配置：根目录无扩展名 `config` 文件，逐行 `KEY = VALUE`（值不可为空/含空格，整行 `#` 注释，按默认值类型转换 int/bool）；`NODE_ENV=production` 时 `root` 为 `__dirname`；启动自动创建 `projectRoot`、`repoRoot`、`logPath`、`cachePath` |
| FR-5.2 | `LOG_PATH` 下按 `YYYY-MM/YYYY-MM-DD.log` 追加，行格式 `[HH:mm:ss.SSS] [LEVEL] msg`；文件按 `LOG_LEVEL` 过滤，控制台始终输出全部级别；同步写入、无轮转 |
| FR-5.3 | 文件缓存 `.cache/<type>/<name>`（JSON，无 TTL，部署后定向失效）：`index/meta`、`projects/projects`、`catalog/...`、`handlers/...`、`file-vcs-info/...` |
| FR-5.4 | 静态资源：`/static/*` 映射到 `web/static`（第三方库由 `npm run download` 从 CDN 下载到 `web/static/lib`） |
| FR-5.5 | `/misc/about/` 展示前端依赖清单（`app/depends.js`） |
| FR-5.6 | 模板引擎：自研 WET（`app/wet`），支持 `{{JS 表达式}}`、`t-if/t-elif/t-else/t-for/t-with/t-tree/t-children/t-include/t-html/t-hole/t-fill`，依赖 htmlparser2 解析，按模板内容 md5 永久缓存 AST |

---

## 3. 对外契约汇总

### 3.1 服务端配置项（`config`）

| 键 | 默认值 | 含义 | 备注 |
|---|---|---|---|
| `HOST` | `0.0.0.0` | 监听地址 | |
| `PORT` | `1997` | 端口 | |
| `PROJECT_ROOT_PATH` | `projects` | 部署产物根目录 | 相对 `root` 或绝对路径 |
| `PROJECT_ROOT_URL` | `projects` | 未使用的死配置 | 兼容保留与否待定 |
| `PROJECT_CHECKOUT_PATH` | `repos` | Git 工作副本根目录 | |
| `LOG_PATH` | `logs` | 日志目录 | |
| `LOG_LEVEL` | `debug` | 文件日志级别 | |
| `DEBUG` | 非生产为 true | 模板调试/禁用模板缓存 | |
| `GIT_USERNAME` | `teamcity` | Git 认证用户名 | 默认值敏感，重写应去除硬编码 |
| `GIT_PASSWORD` | `123asd` | Git 认证密码 | 同上 |
| `ENABLE_FILE_INFO` | `false` | 是否读取 git log 文件元信息 | |
| `KK_FILE_VIEW` | `http://172.16.51.186:8012` | 外部在线预览服务地址 | 注入前端配置 |

固定文件名：`gitage.config.json`、`gitage.push.json`、`.cache/`、`web/`。

### 3.2 目录与文件格式

- 产物：`projects/<owner>/<repo>/<branch>/`（含部署内容、`gitage.config.json`、`gitage.push.json`）
- 工作副本：`repos/<owner>/<repo>/<branch>/`（git 工作区）、`repos/.ignore/<owner>/<repo>.txt`
- 部署标记：`projects/#pending#/<owner>#<repo>#<branch>`
- 缓存：`.cache/<type>/<name>`（JSON）；handler 缓存附带 `<name>.json` 侧车 `{ext,mime}`
- 日志：`logs/YYYY-MM/YYYY-MM-DD.log`
- Token 存储：`<cwd>/storage/tokens.json`（当前按进程 cwd 解析），包装格式：
  ```json
  { "__storage_meta": { "originalName": "tokens", "normalizedName": "tokens", "createdAt": "...", "version": 1 }, "data": [ ... ] }
  ```
  Token 字段：`id, url, username, token, enabled, createdAt, updatedAt`

### 3.3 编码规则

- 读取文本/JSON 文件：BOM 检测（UTF-8/UTF-16LE/BE）→ UTF-8 启发式 → 默认 `gb2312`（`app/misc/charsets.js`, `app/misc/util.js:17-29`）
- 响应头对 `text/*` 追加 `;charset=utf8`；MIME 查表区分大小写（扩展名带前导点）

### 3.4 错误/状态码现状

| 状态 | 场景 |
|---|---|
| 301 | 无尾斜杠且末段无扩展名 → 补 `/`（不保留查询串） |
| 400 | hook 缺事件头/delivery 头；API 参数错误（JSON 字符串） |
| 404 | 路由未匹配（空体）；项目/用户目录不存在（空体）；越权或 raw 文件不存在（HTML 404 页） |
| 405 | 非 POST 访问 `/hook/` |
| 500 | 未捕获异常渲染 500 模板并暴露堆栈 |
| 503 | 项目部署中渲染 503 模板 |

---

## 4. 非功能需求现状与问题清单

### 4.1 安全（需在重写中收敛）

1. `/hook/` 无签名/密钥校验、无去重，任何人可伪造推送；`clone_url`/分支/目录名由载荷决定，可引导服务端克隆任意仓库
2. 默认 Git 凭据硬编码且注入 URL
3. `/manage/`、`/api/tokens/*` 无鉴权；Token 明文存储/返回，且未接入业务
4. `/proxy` 开放代理（SSRF）、双重解码、无超时
5. 路径越权检查用 `abs.startsWith(dir)` 纯字符串前缀，未带分隔符边界；cache key 可路径穿越
6. 500 页面始终暴露 `err.stack`；`503.html` 使用原始 HTML 输出
7. shell 命令字符串拼接（分支名/URL/路径）存在命令注入
8. 缺口令硬编码、Token 双实例状态不同步、`#pending#` 被首页当作用户目录

### 4.2 性能与可靠性

- 全链路同步文件 IO（部署、目录遍历、缓存、存储、日志）阻塞事件循环
- `HttpResponse` 全量读内存再输出，无流式；无 CT/ETag/Range/304/gzip
- 部署无锁/无回滚/无重试，删除旧目录后失败即丢失线上版本
- 缓存无 TTL、非原子写、进程内 `PAGE_CONFIG_MAP` 部署后不失效
- 模板 AST 缓存按内容 md5 永久驻留内存

### 4.3 兼容与行为缺陷（可作为修正项）

- Router 方法限制失效（`routes[method#key] || routes[key]`）、前缀匹配误命中、`next()` 未 await
- `query` 解析不处理 `+`、不解码键名、空值为 `"undefined"`
- `Content-Length` 在 `writeHead` 之后设置不生效；所有响应头被 `encodeURI` 编码
- API body 未解析；handler `size` 门槛失效；SVG MIME 非标准
- WET 引擎：多分支 `if/elif/else` 同时渲染、AST 缓存残留条件状态、`t-for on="item of 10"` 单变量范围报错、include 相对路径解析错误
- explorer 页面脚本加载顺序错误；`base64.min.js` 缺失导致 kkFileView 失效；行号功能未初始化
- `projects.tar` 样本中存在旧版残留的 `.git` 与 `#pending#` 目录

---

## 5. 重写目标与已确认决策（Q1–Q7）

| 决策 | 结论 |
|---|---|
| Q1 URL 兼容 | **旧路径原样兼容**：Vue SPA 路由沿用 `/projects/...` 页面路径；后端保留 `/raw/...` 文件端点语义（含 `?download`），内部走新 Go 服务层 |
| Q2 文档预览 | **Office 类文档统一交给 kkFileView**（doc/docx/xls/xlsx/**ppt/pptx**/vsdx/xmind 等，含旧二进制格式）；Go 后端提供原始文件流并注入 `KK_FILE_VIEW`；修复缺失 `base64.min.js` 等接入缺陷；**PDF、图片/SVG、Markdown、代码文本仍前端原生渲染**（不走 kkFileView） |
| Q3 配置与存储 | **全新配置格式与存储格式**（不再直接读旧 `config` 与 `storage/tokens.json`），提供一次性**迁移工具**与说明可导入旧数据 |
| Q4 管理鉴权 | **内置用户名/密码登录（哈希存储）+ 可插拔外部认证（OIDC/OAuth2/LDAP）**；管理页与 `/api/v1` 写接口统一鉴权 |
| Q5 Webhook 校验 | **每仓库自动生成 Webhook Secret**，自动写 Hook 时一并配置；入库按平台规则强校验（Gitea/GitHub HMAC、GitLab Token 头、Gogs URL secret），支持 Gitea/Gogs/GitLab/GitHub 四平台事件头识别 |
| Q6 模板引擎 | **完全废弃 WET 与服务端模板**；页面全部 Vue 3 渲染，后端只提供 API / 文件流（必要静态页用 Go 模板亦可，不移植 WET） |
| Q7 缓存与目录 | **`.cache/` 不兼容**，Go 端改用内存缓存 + 可选持久化，启动时从 `projects/` 重建；`projects/` 目录及 `gitage.push.json` / `gitage.config.json` 作为真值数据保持兼容 |

### 5.1 新增功能需求（重写时实现）

| 编号 | 需求 |
|---|---|
| FR-6.1 **Git 平台凭据** | 管理页按平台实例（Gitea/Gogs/GitLab/GitHub）录入仓库访问 Token（PAT），支持多平台/多实例；Token 加密存储、接口脱敏返回、不写日志。用于：① 自动创建/更新/删除 Webhook（幂等：先列出匹配回调 URL 的 hook 再创建/更新）；② 拉取仓库 `gitage.config.json`（替代现有拼接 API 方式）；③ 克隆认证（替代硬编码 `GIT_USERNAME/GIT_PASSWORD`）；④ 支持手动触发“为某仓库写 Hook”。需配置本系统对外回调地址 `PUBLIC_URL` |
| FR-6.2 **每仓库 Webhook Secret** | 自动生成并随 Hook 写入；按平台规则校验（HMAC / Token 头 / URL secret），校验失败拒绝部署；无需兼容无签名旧 Hook |
| FR-6.3 **认证体系** | 本地账密（初始化管理员 + 密码哈希）+ OIDC/OAuth2/LDAP 外部登录；管理后台页面与 `/api/v1` 写接口统一鉴权，未登录 401 |
| FR-6.4 **新版配置与迁移工具** | 新配置格式（读取时支持环境变量覆盖），提供命令行迁移工具将旧 `config`、`storage/tokens.json`、`projects/`（及可选 `.cache/` 丢弃）迁移到新结构 |
| FR-6.5 **缓存** | 内存 LRU（可选磁盘持久化），按仓库/分支版本号失效；启动时从 `projects/` 重建索引，不读写旧 `.cache/` |
| FR-6.6 **预览** | kkFileView 覆盖 Office/Visio/XMind/PPT/PPTX；前端原生处理 PDF/图片/SVG/Markdown/代码文本；预览地址可配置且未配置时降级为下载 |

### 5.2 重写时一并改进的现状缺陷（已确认方向）

- 路由匹配与方法约束、查询解析、`Content-Length`/响应头、流式输出、请求体大小限制
- 路径安全边界（`filepath.Rel`/根约束）、SSRF 去掉开放 `/proxy`、命令参数化（`exec.Command`）
- 部署：按仓库串行队列、临时目录 + 原子发布 + 失败保留旧版、状态查询、去掉 xcopy/rsync 与 `.ignore` 文本依赖
- 不再兼容与不再保留：WET 模板、`tools/emf2png.exe`、`docserver.js`、`PROJECT_ROOT_URL` 死配置、旧前端脚本与 `download.js`

---

## 6. 需求追溯

- 功能需求：FR-1 部署、FR-2 内容服务、FR-3 文档预览、FR-4 管理与 API、FR-5 运维基础、FR-6 重写新增（平台凭据/Secret/认证/迁移/缓存/预览）
- 详细设计见 `architecture-design.md`（AS-IS 架构、TO-BE Go+Gin/Vue3 架构、模块映射与库选型）

---

## 7. 重写需求规格（TO-BE SPEC，2026-12-17）

> 本章节在 AS-IS 基线之上固化为 Go + Gin / Vue 3 重写的交付需求。编号沿用 FR-1..FR-6，并补充 NFR、兼容契约、验收标准、边界条件与已确认决策 Q1–Q18。与第 1–6 章冲突时以本章节为准。

### 7.1 功能需求（TO-BE）

#### FR-1 仓库部署（Webhook 驱动 + 持久化队列）
- FR-1.1 `POST /hook/` 为唯一 Webhook 入口；非 POST 返回 405；请求体上限 5 MiB，超限 413，非法 JSON 400。
- FR-1.2 按 `X-Gitea-Event` / `X-Gogs-Event` / `X-Gitlab-Event` / `X-GitHub-Event` 识别平台；按 `owner/repo` 解析 `repository_binding`；无法识别或未绑定返回 401（不泄漏仓库是否存在）。
- FR-1.3 验签强制且不可关闭（对原始 body）：Gitea `X-Gitea-Signature` 裸 hex HMAC-SHA256；GitHub `X-Hub-Signature-256: sha256=<hex>`；GitLab `X-Gitlab-Token` 常量时间比较；Gogs query `secret` 常量时间比较（日志脱敏）。失败返回 401。同一仓库存在多个绑定/凭据时，使用任一验签通过的绑定。
- FR-1.4 事件过滤：Gitea/Gogs 接受 `push`/`create`；GitLab 接受 `Push Hook`/`Tag Push Hook`；GitHub 接受 `push`/`create`（create 仅 `ref_type=tag`）。其他事件返回 200 `{"code":"OK","message":"Ignore: ..."}`。`X-*-Delivery` 用于幂等去重（重复投递返回 200，不入队）。
- FR-1.5 分支/标签：解析 `ref`（`refs/heads/<branch>` / `refs/tags/<tag>`）；多级分支（含 `/`）使用 `branchKey` 编码（`~`→`~~`、`/`→`~`）作为目录名与 URL 段。`gitage.config.json` 通过平台凭据按推送 ref 拉取（失败回退已部署配置/默认配置）；配置 `branch` 显式非空且与绑定分支不同则忽略；`tag: true` 时仅接受标签事件并部署到绑定分支目录；非标签事件不部署到 tag 配置。
- FR-1.6 归一化：四平台载荷统一归一化为旧 Gitea push 兼容结构写入 `gitage.push.json`（保留 `repository`、`pusher`、`ref`、`before`、`after`、`commits`、`head_commit` 等）；原始载荷保存在 `deploy_task.payload_json`。
- FR-1.7 入队：验签与过滤通过后插入 `deploy_task(status=queued)` 并立即返回 200 `{"code":"OK"}`；部署由后台 worker 执行。
- FR-1.8 Worker：SQLite 持久化队列；同一 `owner/repo` FIFO 串行（跨分支串行），不同仓库并发上限 `deploy.max_concurrent`（默认 3）；启动时把 `running` 重置为 `queued` 并恢复；`failed` 任务可手动重试（`attempt+1`）。
- FR-1.9 Git 认证与检出：仅用系统 git CLI（`exec.Command` 参数数组 + 净化环境），凭据仅经 `GIT_ASKPASS` + 环境变量注入，不出现在 argv/URL/`.git/config`/日志/错误中；clone URL 由凭据 `base_url` 推导，禁止信任载荷 `clone_url`；支持 `token`（默认）与显式 `basic` 认证。
- FR-1.10 原子发布：将工作区复制到 `projects/.staging/<task-id>/`（应用 `ignore` doublestar glob：斜杠规范化、相对分支根、目录与文件匹配；`.git` 恒排除；`gitage.config.json`/`gitage.push.json` 不可排除），在 per-fullName 读写锁写锁内将旧目录改名为 `.old`、staging 改名目标、删除 `.old`；失败恢复旧版并保留在线内容；启动恢复残留 `.old`/清理孤儿 `.staging`。
- FR-1.11 部署状态：由 `deploy_task` 计算（不创建 `#pending#`）；API 返回 `{state: idle|queued|running, task?}`；部署窗口 `/raw/**` 返回 503 + `Retry-After`。
- FR-1.12 文件元信息：`file_info.mode: off | lazy | indexed`（默认 `indexed`）。`off` 返回空 meta；`lazy` 按需批量接口计算（缓存 key 含 fullName+HEAD+path）；`indexed` 在部署成功后用单次 `git log --name-status` 增量更新 SQLite 派生索引，首次限量后台初始化，未覆盖回退 lazy；禁止逐文件起 git 进程做全量扫描。
- FR-1.13 项目源码链接：由 push 载荷 `repository.html_url` 派生 `repoUrl`/`editUrl`，不调用 git remote。

#### FR-2 站点与项目内容服务
- FR-2.1 `GET /` 首页：最近项目（按 push `repository.updated_at` 降序 Top16）；`GET /api/v1/projects` 分页列表；`GET /projects/` 项目列表页；`GET /projects/:user` 用户页；`/about` 关于页。
- FR-2.2 路由优先级：`/api/v1/**` → `/hook/` → `/raw/**` → `/assets/**` → `/healthz` → SPA 页面（公开 `/`、`/projects/**`、`/about` → `index.html`；`/manage/**` → `admin.html`；均 history fallback）→ SPA fallback（公开 `index.html` 200）。未知 `/api/v1/**`、旧 `/api/tokens/**` 返回 JSON 404。SPA 页面路径无尾斜杠且末段无扩展名 → 301 补 `/`（保留查询串）。
- FR-2.3 内容真值：`projects/<owner>/<repo>/<branchKey>/`（含 `gitage.push.json`、`gitage.config.json`）；扫描排除 `.staging`、`#pending#`、`.git`、`data` 与隐藏项；push JSON 读取失败记录警告并跳过，不导致 500。内存索引/缓存带 generation，部署成功递增受影响 fullName 与全局代数；不读写旧 `.cache/`。
- FR-2.4 内容根：`branchRoot/<config.path || "docs">`；`pageConfig.index`：显式 `index` 原样，否则 markdown 为 `index.md`（不存在则 `readme.md`），其他为 `index.html`。目录树/目录浏览/文件读取的路径均相对内容根。
- FR-2.5 `/raw/:user/:project/:branchKey/*`：匿名只读，精确原始字节（不转码）；`/readme.(md|markdown|txt|text)` 特例从分支根解析；目录：存在 `<dir>/index.html` 返回之，否则 302 到 SPA 页 `/projects/<u>/<p>/<bKey>/<相对内容根目录>`；文件支持 `ETag`、`Last-Modified`、条件 GET、`Range`、`?download`（`Content-Disposition: attachment; filename*=UTF-8''…`）；文本 MIME 的 charset 反映探测编码；主动内容（html/svg/xml）附加 `CSP: sandbox; default-src 'none'` 与 `nosniff`；部署中 503。
- FR-2.6 API：`GET /api/v1/meta`、`/projects`、`/users/:user/projects`、`/projects/:u/:p/:b`（overview：config、push、pageConfig、readme、repoUrl/editUrl）、`/tree?path=`、`/catalog`、`/file?path=`、`/file-meta?paths=`、`/deploy-status`、`/recent-updates`。
- FR-2.7 目录树（tree）：目录优先、文件按名称不区分大小写升序；节点 `{name,path,type,ext,size,isImage,isSvg,previewType,meta}`；排除 `gitage.config.json`/`gitage.push.json`/隐藏项。
- FR-2.8 catalog：递归内容根，过滤点号开头、`.assets` 结尾、config/push；仅纳入 md/markdown/txt/text 与可预览类型（office/pdf/image/svg）；目录 `{type:"dir",name,children,meta}` 无子项时跳过；文件 `{type:"file",name,ext,file(URI 编码相对内容根路径),meta}`。
- FR-2.9 文件 API 读取：文本按 BOM → 严格 UTF-8 → GB18030 解码返回 UTF-8；二进制返回 `mode` 提示或走 `/raw`。路径安全见 FR-5/NFR-SEC。

#### FR-3 文档预览与格式处理
- FR-3.1 后端单一权威扩展名表计算 `previewType ∈ {office,pdf,image,svg,markdown,text,code,download}`：office=doc/docx/xls/xlsx/ppt/pptx/vsdx/xmind 等；pdf；image=jpg/jpeg/png/gif/bmp/webp；svg；markdown=md/markdown；text=txt/text；code=sql/java/cs/cpp/mm/h/c/js/ts/css/log/json 等；其余 download。
- FR-3.2 office：统一走外部 kkFileView，URL = `<kkBase>/onlinePreview?url=<encodeURIComponent(standardBase64(absoluteRawUrl))>`；iframe 携带 `sandbox` 且无 `allow-same-origin`；`kkFileViewUrl` 未配置时降级为 download。
- FR-3.3 pdf 使用 pdfjs-dist 前端渲染 `/raw`；image/svg 原生 `<img>`；markdown 用 markdown-it（`html:false`）+ highlight.js + mermaid（严格安全级别）+ 目录/TOC；相对资源路径改写为 `/raw/...`；text 按 pre 展示（可识别 markdown 时按 markdown）；code 高亮；禁止未净化 `v-html`。
- FR-3.4 后端不做 Office 转换，不依赖 mammoth/xlsx/emf2png/docserver。

#### FR-4 管理、认证与 API
- FR-4.1 认证：本地账密（argon2id 哈希，`gitage init-admin` 创建管理员，无默认密码）；无管理员时登录返回 503；登录限流；可插拔 OIDC/OAuth2/LDAP provider（配置开启，实现 `auth.Provider` 语义）；登录写审计。
- FR-4.2 会话：HttpOnly `SameSite=Lax`（`Secure` 可配置，默认 false 以兼容内网 HTTP？——见 Q19）cookie `gitage_session`，随机 session id 仅存哈希于 `session` 表，登录轮换，可滑动续期，默认 7 天；前端不在 localStorage/sessionStorage 存凭据。
- FR-4.3 CSRF：所有 `/api/v1` 写请求（非 GET/HEAD/OPTIONS）必须同时满足 `Origin` 或 `Referer` 与 `PUBLIC_URL` 同源，且带 `X-Requested-With: XMLHttpRequest`；失败 403。不带 `PUBLIC_URL` 配置时，以请求 Host + scheme 回退比较（开发/内网部署），仍要求 `X-Requested-With`。
- FR-4.4 访问控制：`/api/v1` 默认拒绝；匿名白名单：meta/projects/users/branch overview/tree/catalog/file/file-meta/deploy-status/recent-updates/auth providers/login/callback/logout?（logout 需登录）。其余 401/403。角色 `user`/`admin`；`/api/v1/me/**` 仅本人资源（`owner_user_id`）；管理员管理全部；`/api/v1/admin/**` 需 admin。
- FR-4.5 普通用户「我的管理」：个人资料/修改密码/外部身份绑定查看/会话列表与登出；自己的 Git 平台凭据 CRUD+测试；自己的仓库绑定 CRUD、Hook 注册/更新/删除、手动部署、部署任务查看/重试；`gitage.config.json` 只读查看。
- FR-4.6 管理员「系统管理」：用户管理（创建/编辑/禁用/角色分配/重置密码/外部身份查看）、全部凭据/仓库绑定/Hook/部署任务、系统配置（站点/预览/认证/部署/路径只读/主密钥状态）、审计日志、健康状态与缓存重建、缓存/索引重建。
- FR-4.7 平台凭据：`platform_credential`（platform∈gitea/gogs/gitlab/github，base_url，auth_type∈token/basic，username，加密 secret，name，owner_user_id）；AES-256-GCM `v1:<key_id>:<nonce>:<ct>`（AAD=id+field），主密钥缺失且存在密文时 fail-closed；接口只返回脱敏值（保留尾 4 位或固定掩码），日志不含明文。保存前/测试接口调用平台 API 验证。
- FR-4.8 Hook 注册：每仓库随机生成 secret 并加密存储；幂等写平台 Hook（列出现有 Hook 按 URL 匹配，存在则更新否则创建），记录 `webhook_id`；支持删除平台 Hook；回调 URL `<PUBLIC_URL>/hook/`；平台 API 适配 Gitea/Gogs/GitLab/GitHub。
- FR-4.9 手动部署/任务：`POST .../deploy` 创建 `manual` 任务（使用已部署 push 载荷或最小归一化载荷）；任务列表分页/状态筛选；失败任务重试。
- FR-4.10 审计：登录/登出、用户创建/禁用/重置密码/角色变更/删除、凭据/仓库/Hook/部署操作、配置变更、缓存重建写入 `audit_log`（actor, action, target, result, ip, created_at），管理员可查询/分页/导出 JSON。

#### FR-5 系统与运维
- FR-5.1 配置：单一 YAML（`--config` / `GITAGE_CONFIG`），`GITAGE_` 环境变量覆盖嵌套键（`GITAGE_SERVER_PORT`、`GITAGE_SECURITY_MASTER_KEY`、兼容 `GITAGE_MASTER_KEY`）；默认值不含任何凭据；旧 `config` 文件运行期不读取。
- FR-5.2 日志：`log/slog` 结构化输出 stdout + lumberjack 轮转文件（`<log_dir>/gitage.log`）；请求日志记录 method、脱敏 path（query 中 secret/token/access_token 与 Authorization/Cookie 均不记录）、status、latency；部署错误脱敏后入库。
- FR-5.3 健康与生命周期：`GET /healthz`（DB ping、目录可写）；SIGINT/SIGTERM 优雅关闭（HTTP shutdown + worker drain，未完成任务保持可恢复）；SQLite WAL + busy_timeout + foreign_keys。
- FR-5.4 迁移工具 `gitage migrate --legacy-root <dir> --config <yaml> [--dry-run]`：解析旧 `config` 映射（丢弃 GIT_USERNAME/GIT_PASSWORD/PROJECT_ROOT_URL 或经显式选项转 basic 凭据草案）；导入旧 `storage/tokens.json` 为加密凭据（不打印明文）；校验 `projects/` 报告异常（`#pending#`、内嵌 `.git`、多级分支）；忽略 `.cache/`；幂等；输出统计报告。
- FR-5.5 部署包：`Dockerfile`（多阶段：node 构建前端 → go 构建 → 运行镜像含 git）、`docker-compose.yml`（gitage + 可选 kkFileView sidecar）、`config.example.yaml`；单二进制嵌入前端（`GITAGE_WEB_DIR` 可覆盖）。
- FR-5.6 `gitage init-admin --username --password`（或环境变量/交互输入）创建管理员；密码至少 8 位；已存在拒绝覆盖。

#### FR-6 前端（Vue 3 MPA）
- FR-6.1 Vue 3 + Vite + TS + Pinia + Vue Router(history) + Element Plus；Vite 多页两入口：`index.html`（公开）与 `admin.html`（管理，`/manage/**`），独立 router/store/bundle，匿名入口不加载管理代码；构建产物 `web/dist` 由 `web/embed.go` `//go:embed all:dist` 嵌入。
- FR-6.2 公开页：首页（最近项目、最近更新展示）、项目列表（搜索/排序/分页）、用户页、文档阅读页（Markdown+目录树+TOC+高亮+mermaid+编辑/下载+最近更新视图）、目录浏览页（面包屑、列表/网格、名称/时间排序、最近更新高亮与筛选、元信息分批自动加载、预览弹窗、下载、部署中横幅）、文件预览页、关于页、404 页；顶部「管理」入口链接跳 `/manage`。
- FR-6.3 管理页：登录页、我的管理（个人资料/改密/会话/外部身份、我的凭据、我的仓库与 Hook、我的部署任务）、系统管理（用户、全部凭据、全部仓库、全部部署任务、系统配置/健康/缓存重建、审计日志）；路由守卫；401 跳登录。
- FR-6.4 界面设计要求：遵循阶段 2 产出的 DESIGN.md/EXPERIENCE.md 与去 AI 味规范（克制中性配色、无渐变/大圆角/emoji 口号、清晰信息层级、相对时间+绝对时间悬停、24h/7d 更新高亮、响应式、可访问性、离线无外网 CDN）。
- FR-6.5 相对时间展示：目录/explorer/catalog 显示最后修改相对时间（悬停绝对时间）与提交摘要；24h/7d 内更新醒目标记；支持按更新时间排序/filter；可见行自动分批调用 file-meta。

### 7.2 非功能需求
- NFR-SEC 路径安全：所有路径段/相对路径校验（拒绝空、绝对、盘符、反斜杠、`..`、`.`段、NUL、Windows 保留名/ADS 冒号、非法分支名）；解析后 `filepath.Rel` 校验且 symlink 解析后仍在根内；禁止访问 `repos/`、`data/`、`.git`、`.staging`、`#pending#`；点文件拒绝直读（`.assets/**` 例外可读但列表隐藏）。
- NFR-SEC 响应头：全站 `X-Content-Type-Options: nosniff`；HTML/SPA `Referrer-Policy: same-origin`、`frame-ancestors 'none'`、脚本仅 `'self'`；`/raw` 主动内容 `CSP: sandbox; default-src 'none'`；CORS 默认关闭；错误不暴露堆栈/绝对路径。
- NFR-REL 数据与一致性：内容真值仅 `projects/`；SQLite 只存运维元数据与派生索引；部署失败旧版在线；并发读不观测半切换。
- NFR-PERF 性能：大目录流式/分页；文件流式（`http.ServeContent`）；缓存带 generation；禁止 N+1 git 进程；HTTP 超时（ReadHeader 10s / Read 60s / Write 120s / Idle 120s）。
- NFR-COMPAT 兼容契约：`/projects/...`、`/raw/...`、`/hook/` 路径与语义；`projects/<owner>/<repo>/<branchKey>/`、`gitage.push.json`（Gitea 兼容）、`gitage.config.json`（type/path/index/branch/tag/ignore）；旧 `/api/tokens/*` 与 `/proxy`、`/static/*`、`/misc/about/` 废弃（`/api/tokens/*` JSON 404，其余走 SPA）。
- NFR-OPS 离线：构建与运行不依赖外网；前端资源全部本地打包；kkFileView 外置可选。
- NFR-OBS 可观测：结构化日志 + `/healthz`；不做 metrics/全文检索/内置 HTTPS。

### 7.3 验收标准（摘要）
- AC-1 本地 `go build ./cmd/gitage`、`go test ./...`、`yarn type-check`、`yarn build` 全部通过，构建产物可嵌入二进制启动。
- AC-2 四平台 Webhook 验收：正确签名入队并部署；错误签名 401；非 POST 405；不支持事件 200 Ignore；重复 delivery 去重；`gitage.push.json` 为归一化 Gitea 兼容结构。
- AC-3 部署失败保留旧版；重启恢复 queued 任务；并发同仓串行、跨仓并发。
- AC-4 认证：init-admin 后可登录；无管理员 503；CSRF 缺失头/跨源 403；未登录访问 `/me` 401、普通用户访问 `/admin` 403；审计有记录。
- AC-5 凭据加密：DB 密文 `v1:` 信封；API 脱敏；主密钥缺失 fail-closed；`gitage migrate` 导入旧 tokens 且不打印明文。
- AC-6 内容服务：`/raw` 字节一致、Range/ETag/download/302 目录/readme 特例/部署中 503；`/api/v1` 列表/tree/catalog/file/previewType 符合 DTO；路径穿越与非法分支被拒绝。
- AC-7 预览分流：office 生成标准 Base64+encodeURIComponent 的 kkFileView URL 并 sandbox iframe；未配置退化 download；pdf/image/svg/markdown/code 原生渲染。
- AC-8 元信息三模式：off 空；lazy 批量接口返回正确 meta 并缓存；indexed 部署后索引更新、目录显示更新时间并高亮 24h/7d。
- AC-9 E2E：首页/列表/用户页/文档/目录/预览/管理登录/凭据/仓库/Hook/部署状态/错误页流程通过，无控制台错误与失败网络请求。

### 7.4 边界条件
- 分支名：允许字母数字 `._-` 与 `/`（多级），拒绝 `..`、开头/结尾 `/`、空段、`\ : * ? " < > |`、控制字符、结尾点/空格、`.lock` 结尾；`branchKey` ↔ `branch` 可逆。
- 空仓库/无 docs 目录：页面显示空目录或 404，不 500；缺少 push 文件的分支跳过索引。
- 文件名为中文/空格/`#`/`?`：路径按 URL 编码处理，`file` 字段 encodeURI；下载 RFC 5987。
- 超大文件：`/raw` 流式；API 文本读取上限 5 MiB 返回 413/提示下载。
- 并发部署同仓不同分支：串行；同一 fullName 读写锁；Windows 重命名占用短重试。
- 无 master 分支的仓库：绑定分支自定义，配置 branch 为空时不强制 master。
- 时钟/时区：存 UTC RFC3339，前端展示本地时区。

### 7.5 已确认决策补充（Q8–Q19，承接 Q1–Q7）
- Q8 双 HTML 入口与 `/manage/**` 管理页（继承 prompt 决策 16）。
- Q9 管理两层角色 admin/user，`/api/v1/me/**` 与 `/api/v1/admin/**` 分离，`owner_user_id` 归属（决策 17）。
- Q10 file_info 混合模式 off/lazy/indexed 默认 indexed（决策 18）。
- Q11 包结构扁平 5 包 + 依赖方向（决策 14/AD-3）。
- Q12 部署队列 SQLite 持久化，按 owner/repo 串行、跨仓并发、staging + per-fullName 锁原子发布、失败保留旧版（决策 7/AD-5）。
- Q13 凭据 AES-256-GCM v1 envelope + GIT_ASKPASS 注入 + 禁止信任 clone_url（决策 6/AD-6）。
- Q14 `/raw/<目录>` 无 index.html 302 到 Vue 目录页（决策 11/AD-1）。
- Q15 缓存 generation + 启动重建 + 不兼容 `.cache`（决策 9/AD-4）。
- Q16 预览分流：office→kkFileView，其余前端原生（决策 2/AD-8）。
- Q17 范围：docker-compose 可选 kkFileView sidecar、无内置 HTTPS、无 metrics、无全文检索（决策 13）。
- Q18 工具与环境：离线、yarn、禁 WebSearch、禁截图、禁重复启动 dev server（决策 15）。
- Q19 Cookie `Secure` 默认策略：为兼容内网 HTTP 部署，`security.cookie_secure` 默认 `false`（由部署者在外置 HTTPS 反代后开启）；AD-2 中“Secure by default”在需求层解释为“生产配置示例默认 true，纯 HTTP 内网示例显式 false”。实现需在示例配置说明。

### 7.6 需求追溯矩阵
| 需求 | 来源 | 架构 AD | 验收 |
|---|---|---|---|
| FR-1 | AS-IS FR-1 + Q5/Q12/Q13/Q15 | AD-1,4,5,6,9 | AC-2,3,5 |
| FR-2 | AS-IS FR-2 + Q1/Q9/Q14/Q15 | AD-1,4,10,11,13 | AC-6 |
| FR-3 | AS-IS FR-3 + Q2/Q16 | AD-8,13 | AC-7 |
| FR-4 | AS-IS FR-4 + Q4/Q8/Q9/Q13 | AD-2,6,7,10 | AC-4,5 |
| FR-5 | AS-IS FR-5 + Q3/Q17/Q18 | AD-9,12 | AC-1,5 |
| FR-6 | Q6/Q8/Q10/Q18 | AD-2,4,10,11,13 | AC-1,8,9 |
