# 阶段 6：集成测试执行与回归结果

- 日期：2026-12-17
- 环境：Windows 11（Git Bash）、Go 1.26.3、git 2.52.0（真实 CLI 与本地 `file://` 裸仓库）
- 命令：`go test ./... -count=1`（集成用例随包执行）
- 日志：`_bmad-output/test-artifacts/logs/go-test.log`

## 最终执行结果

```text
ok  	gitage/cmd/gitage	2.399s
ok  	gitage/internal/handler	8.942s
ok  	gitage/internal/model	0.202s
ok  	gitage/internal/platform	1.632s
ok  	gitage/internal/service	77.000s
ok  	gitage/internal/store	2.589s
?   	gitage/web	[no test files]
```

`internal/handler` 集成测试覆盖：
- `TestRoutingSPAAndSecurityHeaders`
- `TestAuthCSRFAndRoles`
- `TestCredentialsBindingsHooksAPI`
- `TestWebhookDeployAndRawEndToEnd`

`internal/service` 部署/内容/平台/管理集成级测试覆盖：
- `TestPushDeploySuccessAndCredentialHygiene`
- `TestNestedBranchAndTagDeploy`
- `TestFailedDeployKeepsOldVersionAndRetry`
- `TestPublishFailureRestoresTargetAndRecovery`
- `TestIndexedAndLazyMeta`
- `TestManualDeployAndWorker`
- `TestContentListingAndOverview` / `TestContentTreeAndCatalog` / `TestContentFileReadAndRawResolve` / `TestContentMetaModesAndDeployStatus`
- `TestPlatformCredentialAndBindingService` / `TestServiceMasterKeyFailClosed`
- `TestAdminUserManagement` / `TestAdminConfigAndHealth` / `TestLoadRuntimeOverrides`
- Webhook 四平台：`TestWebhookGiteaPushFlow` / `TestWebhookBranchAndConfigRules` / `TestWebhookMultiLevelBranchBinding` / `TestWebhookGitLabAndGitHubAndGogs` / `TestClassifyAndNormalizeHelpers`

`cmd/gitage`：
- `TestMigrateImportsTokensAndValidatesProjects`
- `TestMigrateJSONOutputAndArgErrors`
- `TestInitAdminCommand`
- `TestBuildAppFailClosedWithoutMasterKey`

## 修复与回归摘要
1. raw 路径/文件名/下载头缺陷（审查 F-01/F-02）在集成测试中暴露并修复，回归全绿。
2. 内容根目录 302 目标改为 `?view=dir`（F-08），集成断言通过。
3. `Catalog`/`RecentUpdates` 补读锁（F-07）后重新执行全量测试通过。
4. 计划中的集成场景全部实现并通过，无跳过/禁用用例。
