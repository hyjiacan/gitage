# 阶段 4 审查发现修复记录

- 对应审查：`code-review.md`（F-01..F-12）
- 日期：2026-12-17
- 结果：全部 12 项已处理并在单元/集成/E2E 回归中验证；无未决阻塞项。

| 编号 | 修复提交点/文件 | 回归证据 |
|---|---|---|
| F-01 | `internal/service/content.go`、`web/src/utils/path.ts`、`web/src/utils/markdown.ts`、`internal/service/content_test.go`、`internal/handler/handler_test.go`、`e2e/tests/gitage.spec.ts` | 集成 `TestWebhookDeployAndRawEndToEnd`（raw 文件 200/内容/图片/RawURL）；E2E test 1（图片 `src=/raw/teamcity/docs/master/image.png` 且 `naturalWidth>0`）、test 2（图片/Office/PDF 预览） |
| F-02 | `internal/handler/raw.go` | 集成 `download disposition` 断言 `filename*=UTF-8''index.md` |
| F-03 | `internal/store/deploy_tasks.go` | 单测 `TestDeployTasks`（重复投递返回 Duplicate 错误、手动无 delivery 正常创建）；集成 webhook 去重 |
| F-04 | `internal/service/content.go`、`internal/handler/handler_test.go`、`internal/service/content_test.go` | 单测 `TestValidateContentRelPath`、`TestValidateRelPathAndSafeJoin`；集成 traversal 400/404 与 `.git` 404 |
| F-05 | `internal/store/cache.go` | 单测 `TestCacheGenerationAndLRU` |
| F-06 | `internal/platform/ignore.go` | 单测 `TestIgnoreMatcherAndCopyTree`；部署测试 `ignored.tmp` 未发布 |
| F-07 | `internal/service/content.go`（Catalog）、`internal/service/content_meta.go`（RecentUpdates） | 编译、单测与集成回归；部署测试包含并发读锁路径 |
| F-08 | `internal/handler/raw.go`、`web/src/views/public/ProjectBranchView.vue`、集成与 E2E 用例 | 集成断言 `Location: /projects/o/r/master/?view=dir`；E2E 通过「目录浏览」进入并断言受限行/元信息/预览 |
| F-09 | `internal/service/platform.go` | 集成/E2E 使用 `file://` 本地镜像绑定手动部署成功（`demo/app` 项目发布并渲染） |
| F-10 | `internal/handler/spa.go`、`internal/handler/handler_test.go`、`e2e/tests/gitage.spec.ts` | 集成路由测试 `/projects` 301、`/manage`/`/about` 直接 200；E2E 登录后 `/manage/profile` 无重定向异常 |
| F-11 | `internal/platform/gitcli.go`、`cmd/gitage/main.go`、`internal/platform/platform_test.go` | 单测 `TestCloneURLAndAskpass`；集成部署成功 |
| F-12 | `web/src/components/PdfViewer.vue`、E2E 用例、`deviations.md` | E2E test 2 PDF 页数 `第 1 / 1 页` 且 canvas 宽度 >100；E2E 4/4 通过 |
