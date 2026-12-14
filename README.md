# Auto Check-In

在 Windows 桌面、独立服务或 Docker 中管理多个站点和账号的每日签到。Go 服务负责计划、执行、SQLite 存储和浏览器会话，Vue 管理界面随程序一起分发。当前源码版本见 [VERSION](internal/buildinfo/VERSION)，下载成品请查看 [GitHub Releases](https://github.com/sck03/auto-check-in/releases)。

## 快速开始

- **Windows**　将 Windows ZIP 解压到个人可写目录，安装 Edge 或 Chrome，运行 `AutoCheckIn.exe`。关闭管理窗口默认仍会留在托盘，彻底停止请从托盘退出。
- **独立服务**　Windows 运行 `checkin-server.exe -open`，Linux 运行 `./checkin-server -data ./data`。浏览器任务需要本机有 Chromium、Chrome 或 Edge。
- **Docker**　在仓库根目录运行 `docker compose up -d --build`。默认仅发布到本机，命名卷挂载在 `/data`，容器已包含 Chromium。

服务管理页默认地址为 `http://127.0.0.1:18990`。首次启动从数据目录的 `access.token` 读取管理令牌，或使用已配置的 `CHECKIN_ACCESS_TOKEN`。请勿公开令牌、数据库、主密钥或浏览器会话。

## 选择站点与登录方式

在「站点管理」添加站点，地址填写站点根地址，页面路径单独配置。在「账号签到」添加账号，按网站实际提供的方式登录。首次使用 OAuth 时点击「浏览器登录」，完成授权后回到管理界面保存会话。先用一个账号核对签到结果，再启用自动计划。

| 模板 | 登录方式 | 签到规则 |
| --- | --- | --- |
| New API（通用） | 会话、密码、Linux.do、GitHub | 默认先查状态再调用接口。只有网页按钮时选择浏览器并指定页面 |
| Sub2API（通用） | 邮箱密码、Linux.do、GitHub | 选择用户签到（星驰 API）、兑换签到（大肥鱼）或兑换签到（Sub2API Pro） |
| ArcaneAI | 邮箱密码、Linux.do、GitHub | 使用专用模板从主站进入内嵌签到页，按站点资格领取 |
| AnyRouter | 会话、密码、Linux.do、GitHub | 北京时间 08:00 起主动签到 |
| AgentRouter | 密码、Linux.do、GitHub | 北京时间 08:00 起重新登录触发 |
| 薄荷 API | 浏览器会话 / Cookie | 在站点完成 LinuxDO 登录后保存会话，执行免费抽奖 |

**接口签到也可以用 Linux.do 登录。** 站点可保留默认 HTTP 执行，Linux.do 与 GitHub 账号单独使用隔离浏览器。同站密码账号仍可用 HTTP。实际可用的登录入口、二次验证和领取资格由站点决定。

New API 的接口签到账户不依赖当前打开哪个页面。Sub2API 衍生站可能使用不同的状态字段或内嵌应用，不能仅凭页面外观选协议。详见[站点配置与排障](docs/operations.md)。

## 执行和数据

- 北京时间每天默认在 08:00–09:00 内为每个账号安排一次执行。已确认今日完成的账号不会再提交。明确临时失败受补签窗口、次数和站点限流约束。
- 状态不明、接口返回 404/405 或身份不符时停止提交。回执不明时只读复核，仍无法确认时显示「待核对」。先在站点检查结果，再决定是否手动重试。
- 默认数据目录在可执行文件旁的 `data`。同一目录只能由一个实例使用。支持新建库和重开 SQLite v6，其他版本请使用新目录。备份 v1 需通过当前校验，恢复到空实例后计划默认暂停。
- 只在有授权且站点允许的账号上使用。验证码和二步验证由用户完成。自动化测试使用本地模拟站点，外站的实际可用性请按[验收说明](docs/testing.md)核对。

## 开发与打包

项目构建使用 Go 1.27.5、Node.js 24.18.0 和 npm。先构建前端，再编译 Go 程序以嵌入界面。

```sh
npm --prefix web ci
npm --prefix web run build
go test ./...
go vet ./...
go run ./cmd/server -data ./data/dev
```

Windows PowerShell 运行 `./scripts/build.ps1` 生成 Windows ZIP、Linux amd64 tar.gz、`SHA256SUMS.txt` 及供本地测试使用的 Windows 可执行文件。输出位于 `dist/`，不要把正在使用的安装目录作为构建目录。

## 文档

[运行维护](docs/operations.md) · [架构设计](docs/architecture.md) · [接口契约](docs/api.md) · [扩展协议](docs/extending.md) · [测试](docs/testing.md) · [验收范围](docs/progress.md) · [构建与发布](docs/github-release.md) · [方案研究](docs/research.md) · [第三方声明](THIRD_PARTY_NOTICES.md)
