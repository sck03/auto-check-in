# 签到台 · Auto Check-In @VERSION@

## Windows

解压后双击 `AutoCheckIn.exe`。需要已安装 Edge 或 Chrome，无需安装 Go 或 Node。

在“站点管理”确认地址，在“账号签到”添加账号。“浏览器登录”会打开独立浏览器窗口，完成登录/授权后回到程序保存会话；登录方式应与实际使用的密码、GitHub 或 LinuxDo 一致。手动签到一次核对结果后保留自动计划。设置页和托盘右键菜单可控制最小化到托盘、关闭窗口后继续运行及开机运行。

LinuxDO 若一直显示“连接中”或反复真人验证，请在日常浏览器从 AgentRouter 打开相同授权入口对照，并检查网络、代理及浏览器路径。未完成时取消登录释放窗口；具体排障与当前验证限制见下方运行文档。

默认数据目录为程序旁的 `data`，数据库是 `data/checkin.db`；设置页显示实际路径。新安装请解压到有写权限的目录。已有 v5 数据升级无需重新添加账号。

数据库格式为 v6；已有 v5 数据在事务内升级，保留账号、凭据与历史，升级失败整体回滚。更早或更高未知格式拒绝打开，不从旧缓存目录自动导入。升级后的数据目录需使用支持 v6 的程序；迁移设备可导出加密备份。

平台模板为 AnyRouter、AgentRouter、薄荷 API 和 New API（通用）。WONG 选择通用模板的接口签到；网页按钮签到也在通用模板内配置。

默认自动签到与重试均在北京时间 08:00–09:00 内进行，成功后当天停止。保存会话或结束签到后，账号浏览器窗口会关闭。

Retry-After 冷却时间跨日和重启保留，自动与手动签到均不能提前访问。站点 / 账号上限为 1000 / 10000，备份最多 100000 条结束记录及 32 MiB 明文；导出时会明确拒绝无法恢复的超量数据。

身份不匹配不会覆盖原凭据。写入故障期间只恢复本地记录，不重新签到；待核对状态需先确认站点结果再手动重试。程序启动时会回收已知格式的残留浏览器临时目录。

已有用户 ID 绑定的网页账号缺少当前身份时也会停止操作。取消未开始的手动任务保留原计划及待核对暂停；浏览器等待名额时保持排队。恢复备份请使用没有账号、历史和自定义站点的新目录，原始默认站点可以保留。

`checkin-server.exe` 是可选的常驻服务程序，使用 `.\checkin-server.exe -open` 启动。桌面程序与服务程序不能同时使用同一数据目录。

## Linux 服务

安装 Chromium 或 Chrome 后运行 `./checkin-server -data ./data`，访问 `http://127.0.0.1:18990`。其他配置见下方运行说明；容器用户可从发布页面下载已包含 Chromium 的 Docker 镜像。

## 在线文档

- [运行、配置、备份与故障处理](https://github.com/sck03/auto-check-in/blob/main/docs/operations.md)
- [架构与模块设计](https://github.com/sck03/auto-check-in/blob/main/docs/architecture.md)
- [完成进度与验收范围](https://github.com/sck03/auto-check-in/blob/main/docs/progress.md)
- [已发布版本与校验和](https://github.com/sck03/auto-check-in/releases)

本包中的 `THIRD_PARTY_NOTICES.md` 合并保留参考项目、Go 和应用依赖的版本及完整许可文本。
