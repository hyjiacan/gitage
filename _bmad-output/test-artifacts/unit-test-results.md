# 阶段 5：单元测试执行与回归结果

- 日期：2026-12-17
- 环境：Windows 11（Git Bash）、Go 1.26.3 windows/amd64、系统 git 2.52.0
- 命令：
  - `go build ./... && go vet ./...`
  - `go test ./... -count=1`
- 日志：`_bmad-output/test-artifacts/logs/go-build-vet.log`、`logs/go-test.log`

## 执行结果（最终回归）

```text
go build ./...: OK
go vet ./...: OK

ok  	gitage/cmd/gitage	2.399s
ok  	gitage/internal/handler	8.942s
ok  	gitage/internal/model	0.202s
ok  	gitage/internal/platform	1.632s
ok  	gitage/internal/service	77.000s
ok  	gitage/internal/store	2.589s
?   	gitage/web	[no test files]
```

全部包通过，退出码 0。

## 修复与回归记录
1. 初版 `TestHostClientGitLab` 以 `r.URL.Path` 断言 `%2F`，Go 服务端会解码 `Path`；改为 `EscapedPath()` 验证客户端确实发送编码路径（实现行为正确）。
2. 初版 ignore 匹配器嵌套目录/根锚定语义与预期不符，修正 `IgnoreMatcher` 后 `TestIgnoreMatcherAndCopyTree` 通过。
3. `CreateDeployTask` 唯一约束误判（F-03）与 `Cache.GetExplicit` 未命中误删（F-05）在单测中暴露并修复，回归通过。
4. 凭据校验首版拒绝 `file://` 导致本地镜像部署测试无法建凭据，修正后 `deploy_test.go` 全部通过（`TestPushDeploySuccessAndCredentialHygiene`、`TestNestedBranchAndTagDeploy`、`TestFailedDeployKeepsOldVersionAndRetry`、`TestPublishFailureRestoresTargetAndRecovery`、`TestIndexedAndLazyMeta`、`TestManualDeployAndWorker`）。
5. 前端类型检查与构建（收尾门禁，日志 `logs/web-type-check.log`、`logs/web-build.log`）：
   - `yarn type-check`: `vue-tsc --noEmit` 通过（Done in 6.71s）
   - `yarn build`: Vite 多入口构建通过（`index.html` + `admin.html` + `assets/*`）

## 重复性
- 全部测试使用 `t.TempDir()` 与独立 SQLite 文件，不依赖外部服务/网络；连续多次运行（含修复前后）结果稳定。
- 最终回归在阶段 4 审查修复后执行（上述日志为最终版本）。
