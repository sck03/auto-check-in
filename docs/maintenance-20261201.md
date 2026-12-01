# 1.0.11：AnyRouter 主动签到与构建修复

核对日期：2026-12-01（北京时间）。源码版本为 1.0.11，数据库仍为 v6，备份仍为 v1；源码提交不等于已发布 GitHub Release。

## 问题与协议证据

- GitHub Verify [43185356026](https://github.com/sck03/auto-check-in/actions/runs/43185356026) 对提交 `810a7a1` 的 Windows 和容器检查通过，Linux 在 `Check reachable Go vulnerabilities` 失败。日志报告 `net/http@go1.27.3` 命中 [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859)，修复版本为 `go1.27.4`。这是标准库漏洞检查失败，不是关闭检查即可解决的脚本语法问题。
- AnyRouter 首页已使用新版 New API 控制台。浏览器读取公开 `/api/status` 得到 `version=v1.0.0-rc.52`、`checkin_enabled=true`、`turnstile_check=false`。后两项可能随站点配置变化，程序不硬编码当前开关值。
- New API `v1.0.0-rc.52` 指向提交 `04dfcbb7128982d78b63a2ecb15f6d20c7305f44`。[路由](https://github.com/QuantumNous/new-api/blob/04dfcbb7128982d78b63a2ecb15f6d20c7305f44/router/api-router.go) 注册 GET/POST `/api/user/checkin`；[控制器](https://github.com/QuantumNous/new-api/blob/04dfcbb7128982d78b63a2ecb15f6d20c7305f44/controller/checkin.go) 返回 `data.stats`、`quota_awarded` 和 `checkin_date`。POST 经过 Turnstile 中间件，开启验证码时仍需按站点要求处理。
- 已核对公开页面、状态及上游源码，未使用真实账号领取奖励；本地浏览器测试使用隔离 fixture。不能将 fixture 通过表述为线上账号验收通过。

## 实现与兼容处理

1. AnyRouter 专用模板保留，默认使用浏览器；签到路径改为 `/api/user/checkin`，与通用 New API 共用 `apiCheckIn`。移除旧 `visitCheckIn` 和不再使用的浏览器 `Visit` 方法。
2. 执行先核验账号，再查询今日状态。已完成时零 POST，未完成时提交一次；限流、服务故障、无效状态和验证页不会放行签到。明确关闭签到时显示需要处理。
3. 写入响应丢失或内容不明确时，只读复核最多五秒。取消后不启动新请求；无法确认仍保留待核对状态，不重放 POST。
4. `domain.Site.Normalize` 统一兼容默认值；启动在事务中迁移旧配置并递增站点版本，保存和恢复共用相同规则。仅补齐空 AnyRouter 路径，保留自定义地址、路径和选择器。
5. 旧 `authenticated_visit` 历史记录保留，解除其对应的账号完成标记，并从实际签到尝试数中排除。真实签到记录、后续失败、人工暂停、活动任务及限流时间保留原语义；恢复旧备份也执行相同处理。
6. go.mod、Verify、Release、Docker 和构建提示统一 Go 1.27.4。保留 govulncheck；无前端失败产物时不再产生空上传警告。npm 锁文件改用官方仓库下载，依赖版本和完整性校验未改变。

## 验证记录

- 领域、适配器和存储回归通过，覆盖旧配置升级、事务回滚、备份恢复和当天旧访问记录解除阻塞。
- AnyRouter 真实 Chromium 专项通过：刷新 Cookie 恢复、令牌复用、奖励读取、重复执行零额外 POST、会话释放和单浏览器进程复用。
- 前端类型检查、生产构建及 43 项网页端到端回归通过。
- `go vet ./...`、actionlint 和 npm audit 通过；Go 1.27.4 的 govulncheck 报告零可达漏洞。
- Windows 本地 `CHECKIN_BROWSER_TEST=1 go test -race ./...` 全部通过，含真实 Chromium；前端 43 项回归全部通过。GitHub Linux、Windows 和容器结果以本提交的 Verify 为准。
- `scripts/build.ps1 -SkipTests` 完成 Windows / Linux 1.0.11 打包；服务程序版本及 Go 1.27.4 构建信息、归档成员、Linux 执行位和 SHA256 校验均已核对。测试在打包前单独完整执行。

## 资源与清理范围

协议复用减少重复分支和页面导航；复核使用统一有界等待，不增加后台轮询、浏览器进程或第三方运行依赖。没有宣称未经测量的内存或速度提升比例。保留既有资源池、连接池和会话隔离设计。

已删除被替代的两份 1.0.10 本地压缩包、本轮临时下载的两份站点脚本和协议副本，共 5 个文件、24,636,636 字节（约 23.5 MiB）；同时移除不再使用的访问签到代码。保留用户数据、当前工具链、1.0.11 成品和有日期的历史维护记录。
