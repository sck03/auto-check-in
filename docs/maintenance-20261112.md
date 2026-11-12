# 1.0.10：New API 浏览器认证兼容与资源边界

日期：2026-11-12。数据库保持 v6，备份保持 v1，不新增站点模板或依赖。

## 协议核对

HappyCoding 的公开 `/api/status` 与 `/api/user/self` 响应头均报告 `v1.0.0-rc.40`，LinuxDO 和签到已启用。匿名用户信息请求返回 401、`AUTH_UNAUTHORIZED`。对照 New API 标签对应提交 `0aec08fee811ec6136828fda790551b49e410301`：

- [认证状态](https://github.com/QuantumNous/new-api/blob/0aec08fee811ec6136828fda790551b49e410301/web/src/stores/auth-store.ts)：用户身份和访问令牌保存在页面内存，登录响应使用 `data.user.id`。
- [认证续期](https://github.com/QuantumNous/new-api/blob/0aec08fee811ec6136828fda790551b49e410301/web/src/lib/auth-session.ts)：`POST /api/user/auth/refresh`，跨标签页使用 `new-api:auth-refresh` 浏览器锁。
- [会话 Cookie](https://github.com/QuantumNous/new-api/blob/0aec08fee811ec6136828fda790551b49e410301/service/auth_session.go)：`new_api_refresh` 为 HttpOnly，路径限制在 `/api/user/auth`。
- [用户接口](https://github.com/QuantumNous/new-api/blob/0aec08fee811ec6136828fda790551b49e410301/web/src/lib/api.ts)和[签到接口](https://github.com/QuantumNous/new-api/blob/0aec08fee811ec6136828fda790551b49e410301/web/src/features/profile/api.ts)仍使用 `/api/user/self`、`/api/user/checkin`。

旧驱动只读取 `localStorage.user`，以 Cookie/用户 ID 请求用户信息，无法使用新版内存令牌。这与“页面已登录，保存会话持续 401”的现象一致。本站只进行了匿名协议检查，没有使用真实账号授权、签到或验证奖励到账；功能回归使用本地模拟站点。

## 修改

新旧版本仍共用“New API（通用）”。旧 Cookie/用户 ID 流程保留；浏览器只对本站有效认证包、明确认证错误和实际存在的专用 Cookie 启用新协议，不按域名硬编码，也不向旧站探测刷新接口。新版请选择接口签到、浏览器执行、LinuxDO 登录；普通 HTTP 不自动管理新版刷新 Cookie。

认证包解析位于 `transport/auth.go`，浏览器缓存和续期位于 `browser/auth.go`。CDP 捕获登录/刷新响应，短期访问令牌仅存在内存中；快照保存原有加密 Cookie 结构，包括轮换后的值、路径和 HttpOnly 属性。新用户信息验证通过后才保存，身份不匹配保留原凭据。续期共享网站浏览器锁且可取消，用户信息最多复核一次，签到 POST 不因 401 重放。

API 类站点保存会话由“每次重试前采集，验证后再采集”改为验证通过后采集一次。有效令牌直接复用，现代认证无需反复读取旧 localStorage 身份，不增加定时续期。认证响应读取在同一账号所有标签页间最多四个，单次最多五秒，页面关闭时取消；慢页面不能无限增加读取协程。用户 ID 解析从 HTTP 实现移到共享模块，供浏览器和 HTTP 共用。

## 验证

- 全包 Go 测试开启真实 Chromium，通过；各包竞态检查通过，浏览器包最终执行 `go test -race ./internal/browser -count=1` 通过。
- `go vet ./...`、`go mod tidy -diff`、前端类型检查和生产构建通过；43 项 Playwright 回归全部通过。
- 新版覆盖 LinuxDO 入口到保存、无 localStorage 身份、HttpOnly 刷新 Cookie 轮换及重开、有效令牌复用、过期令牌在提交前续期、锁等待取消、撤销/限流/故障、无效认证包、错账号和签到不重放。
- 旧版密码登录、Cookie 复用和签到回归保持通过，并明确断言没有调用新版刷新接口；原有 AnyRouter、AgentRouter、薄荷及 OAuth 弹窗测试保持通过。
- 六个未完成认证响应同时存在时，最多四个读取任务；关闭会话后读取任务与活动名额归零。连续十二次新版会话恢复、快照、关闭只启动一个浏览器进程，每轮活动会话归零。一次本机测试 Go 堆由 746,384 字节变为 921,216 字节，包含初始化缓存；不是进程总内存，也不是多日运行的内存上限。
- `scripts/build.ps1 -SkipTests` 构建 Windows / Linux 1.0.10 压缩包，包含合并许可声明及校验和。GitHub 上的验证以对应提交的 Verify 工作流为准；本机未执行 Docker 引擎测试。

## 本地整理

两个 2026-10-25 的遗留 e2e 目录和两个 1.0.9 安装包已移至 Git/Docker 忽略的 `待手动清理/20261112/`，附清单，合计 18,797,358 字节。原递归删除被自动审批以 `blocked by policy` 拒绝，因此采用可恢复移动，未释放这部分磁盘空间。

账号数据库、密钥、仍在运行的程序及其旧可执行副本、工具链和有效验证摘要保留。源码没有为凑清理数量删除仍有引用的模块或历史文档。使用本机新程序时需先从托盘完全退出旧进程，再启动更新后的可执行文件。
