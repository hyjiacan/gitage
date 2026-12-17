# 阶段 7：E2E 测试执行与回归结果

- 日期：2026-12-17
- 工具：Playwright Test 1.66.0 + 系统 Chrome（headless，`channel: 'chrome'`）
- 命令：`cd e2e && yarn test`（自动构建嵌入最新 `web/dist` 的二进制、初始化临时工作区、启动 mock 平台/kkFileView/gitage 服务）
- 日志：`_bmad-output/test-artifacts/logs/e2e-test.log`
- 红线：未调用任何截图 API；无 screenshot/video/trace 产物；观察证据全部为文本/DOM/属性/数值。

## 最终执行输出

```text
$ node support/prepare.mjs
管理员已创建: id=usr_09ad2a746eb134532a9d username=admin
E2E fixtures prepared in D:\gitage\e2e\.run
$ playwright test

Running 4 tests using 1 worker

  ✓  1 tests\gitage.spec.ts:30:1 › 1. 公开站点：首页、项目列表、用户页与文档渲染 (4.6s)
  ✓  2 tests\gitage.spec.ts:107:1 › 2. 目录浏览、文件元信息与预览分流 (1.9s)
  ✓  3 tests\gitage.spec.ts:204:1 › 3. 管理后台：登录、凭据、仓库 Hook、手动部署与发布验证 (9.1s)
  ✓  4 tests\gitage.spec.ts:324:1 › 4. 系统管理、审计、响应式与错误页 (3.7s)

  4 passed (27.2s)
Done in 41.86s.
```

## 文本化观察证据（对应用例）

1. **公开站点（test 1，4.6s 通过）**：首页标题/站点名/最近项目/描述可见；「最近更新」聚合条目文本匹配 `guide.md` 与 `fix typo in guide`；项目列表 2 行含 `feature/x`，筛选 `nobody` 显示空态；用户页 2 行与不存在用户提示；文档页分支栏显示 `teamcity`/`master`/`fix typo in guide`，Markdown h1「项目文档」、表格「自动部署」、代码块 `const hello`、图片 `src=/raw/teamcity/docs/master/image.png` 且 `naturalWidth>0`、`.mermaid-block svg` 可见、TOC 含「快速开始」「功能特性」；点击目录树 `guide.md` 后 h1「使用指南」且编辑/下载链接断言通过；`feature~x` 页显示 `feature/x` 与「特性分支文档」。
2. **目录浏览与预览（test 2，1.9s 通过）**：`?view=dir` 行含 `guide.md`/`index.md`/`中文 文件.md`，不含 `ignored.tmp`/`gitage.config.json`，首行 `sub` 目录；`guide.md` 行文本含 `fix typo in guide`、`24h 内` 与相对时间元素，`index.md` 含 `initial docs import` 且不含 `24h 内`；选择 `24h` 筛选后 `index.md` 行数为 0 而 `guide.md` 与 `sub` 保留；排序切换与网格视图卡片可见；图片 `naturalWidth>0`；`spec.docx` 的 iframe `src` 前缀为 `http://127.0.0.1:18199/onlinePreview?url=`，`url` 参数为标准 Base64（解码结果为 `http://127.0.0.1:18197/raw/teamcity/docs/master/spec.docx`），`sandbox` 含 `allow-scripts` 且不含 `allow-same-origin`；`data.xlsx` 同样出现 `iframe.kk-frame`；PDF 工具栏文本「第 1 / 1 页」，canvas 宽度 >100，无错误空态；`code.js` 出现 `code.hljs` 与 `.hljs-keyword`；`notes.txt` 出现纯文本内容；`page.html` 仅代码视图且页面无 iframe。
3. **管理后台（test 3，9.1s 通过）**：未登录 `/manage` 重定向到 `/manage/login?redirect=...`；错误密码显示「用户名或密码错误」（允许对应 401 资源日志）；正确登录进入 `/manage/profile`，侧栏含 `admin`/`管理员`/`系统管理`；凭据创建成功提示与脱敏 `••••••••oken`，mock 平台测试显示「连接成功（账号 mockuser）」；本地镜像凭据创建成功；绑定 `mockorg/mockrepo` 后一次性 Secret 对话框显示 64 位 hex secret 与 `http://127.0.0.1:18197/hook/`，行显示「已注册」「ID: 101」，配置对话框显示 `"type": "markdown"` 与来源「Git 平台 API」；绑定 `demo/app` 显示「未注册」；手动部署提示已创建任务，部署任务刷新至「成功」「手动」；公开页渲染 h1「演示应用」与「来自本地镜像仓库」，首页出现 `demo/app` 链接。
4. **系统管理与收尾（test 4，3.7s 通过）**：新增 `e2euser` 显示「普通用户」，编辑显示名保存成功；系统配置显示主密钥「已配置」与健康 `ok`；修改站点名称为 `Gitage E2E 站点` 保存后首页 h1 生效；重建缓存提示成功（15s 超时内完成）；审计表含 `auth.login`/`user.create`/`deploy.success`/`credential.create`，按 `auth.login` 筛选首行匹配；登出回到 `/manage/login`；390×844 下文档页 h1 可见、`scrollWidth - innerWidth <= 1`、菜单按钮可见并可展开导航；未知路径显示 404「页面不存在」与「返回首页」；`/api/tokens/` 返回 HTTP 404 且 `error.code=NOT_FOUND`。
5. **控制台门禁**：全部 4 个用例结束时 `errors` 数组为空（除测试 1 有意访问不存在用户页允许的 404 资源日志、测试 3 错误密码允许的 401 资源日志外，无任何 `pageerror` 或 `console.error`）。

## 发现并修复的问题（E2E 驱动）
1. **PDF 预览在系统 Chrome 无响应**：`pdfjs-dist` 6 主构建使用 `Promise.try`，浏览器抛出 `Promise.try is not a function`（通过临时调试脚本的 `pageerror` 文本定位）→ 切换为 `pdfjs-dist/legacy/build/pdf.mjs` + `pdf.worker.min.mjs`，并移除多余 `@ts-expect-error`；回归通过。
2. **根目录浏览不可达**：增加分支栏「目录浏览/文档首页」与 `?view=dir` 逻辑，同步修正 `/raw` 根目录 302。
3. **测试夹具**：初始/近期提交时间差、部署产物 ignore 结果、可见对话框定位与多元素定位修正后稳定通过。

## 回归记录
- 首次完整通过后，又在最终代码（含阶段 4 审查修复与阶段 5/6 回归）上重新构建前端并执行 `yarn test`：4/4 通过（27.2s），无失败用例、无跳过用例。
- 临时调试脚本 `support/debug-pdf.mjs` 已删除；`test-results/` 与 `e2e/.run/` 不纳入版本控制。
