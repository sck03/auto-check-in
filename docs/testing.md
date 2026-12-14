# 测试与验收

自动化回归使用临时数据目录和本地模拟站点。执行前确认测试目录与日常使用的 `data` 分开。最近一次的结果和实测数据见[版本验收记录](progress.md)。

## 在 Windows 上复现

在仓库根目录执行。准备 Go 1.27.5、Node.js 24.18.0、npm 和 Chrome 或 Edge。`-race` 需要启用 CGO 并能从 PATH 找到兼容的 C 编译器。按实际安装位置调整浏览器路径。

```powershell
npm --prefix web ci
npm --prefix web run build

$env:CHECKIN_BROWSER_PATH = 'C:\Program Files\Google\Chrome\Application\chrome.exe'
$env:CHECKIN_TEST_BROWSER_PATH = $env:CHECKIN_BROWSER_PATH
$env:CHECKIN_BROWSER_TEST = '1'
try {
    go test -count=1 -timeout=6m ./...
} finally {
    Remove-Item Env:CHECKIN_BROWSER_TEST
}
go test -race -count=1 -timeout=8m ./...
go vet ./...

go build -trimpath -ldflags '-s -w' -o dist/checkin-server.exe ./cmd/server
npm --prefix web run test:e2e
```

`npm run build` 先做 TypeScript 检查。Go 构建会嵌入前端，因此修改界面后要重新构建前端和服务，再运行端到端测试。普通 `go test` 默认跳过需要 `CHECKIN_BROWSER_TEST=1` 的真实浏览器用例。Playwright 的结果保存在 `web/test-results/`，截图和桌面测试报告保存在 `artifacts/`。排障时请先检查并移除个人信息。

在可交互的 Windows 桌面运行以下命令，检查托盘、独立登录窗口和开机启动开关。脚本使用独立数据目录和测试用启动配置文件。

```powershell
./scripts/build.ps1
node scripts/native-smoke.mjs
Get-FileHash -Algorithm SHA256 -LiteralPath (Get-ChildItem -Path dist/*.zip,dist/*.tar.gz -File).FullName
```

对照 `dist/SHA256SUMS.txt` 检查本次生成的两个包。文件清单和 Linux 权限见[构建与发布](github-release.md)。Linux 服务和容器还需在对应环境中启动，容器步骤见[运行维护](operations.md)。

## 回归重点

| 范围 | 通过条件 |
| --- | --- |
| 模板与账号 | 可选协议、登录方式、时间下限与服务端校验一致。同站点密码账号和 OAuth 账号按各自执行方式分配资源 |
| New API 与 Sub2API | 已完成、身份不符、状态缺失或相互矛盾时不提交。回执丢失后只读复核。奖励为零与未提供分开显示 |
| 浏览器 | 覆盖授权跳转、账号隔离和取消后的资源释放。ArcaneAI 覆盖按钮延迟、身份不符、无领取资格和回执缺失 |
| 登录预览 | 保存时暂停截图，验证失败后恢复。让旧截图的 404 和本地倒计时先于保存成功响应到达，确认界面仍提示保存成功。未保存的会话正常到期 |
| 调度与存储 | 检查跨日、冷却到期、重启恢复和手动重试。只改名称、开关或计划时保持凭据密文不变。错误备份不能部分写入 |
| HTTP API 与界面 | 账号变更、跨日、冷却到期后刷新执行状态。桌面和 390 像素宽的手机视口均能操作账号，提示不会挡住按钮 |

## 性能复测

```powershell
go test ./internal/store -run '^$' -bench 'Benchmark(AccountList|AccountMetadataUpdateLargeSession)$' -benchmem -count=3
go test ./internal/store -run '^$' -bench 'Benchmark(BackupExport|BackupExportLargeSnapshot|HistoryQueries|PruneWithoutExpiredHistory)$' -benchmem
```

`AccountList` 分别测量查询和查询加 JSON 编码、ETag 计算。`AccountMetadataUpdateLargeSession` 在接近 2 MiB 的会话下切换账号开关。比较时保持机器、数据量和工具链一致，分别记录耗时、每次分配字节数及分配次数。

## 外站验收

1. 只使用站点允许且本人有权操作的一个账号。先关闭自动计划，按[站点配置](operations.md)选择模板和协议。核对网站上的当前用户、今日签到状态及领取条件。
2. OAuth 账号通过「浏览器登录」完成授权。遇到验证码或二步验证时由本人完成。保存后核对账号身份。
3. 手动执行一次，在网站与本地记录中核对日期、结果和奖励。当天已完成的账号应跳过提交。奖励缺失时保留未知值。
4. 若结果为「待核对」，先在网站确认是否已领取。不要反复点击或更换协议重试。确认状态一致后再开启自动计划，次日复查调度结果。

记录版本、站点、协议、登录方式和脱敏后的结果即可。不要把真实账号数据、浏览器会话或含凭据的网络记录提交到仓库。
