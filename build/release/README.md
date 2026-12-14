# Auto Check-In @VERSION@

Windows 解压至个人可写目录，安装 Edge 或 Chrome，运行 `AutoCheckIn.exe`。关窗默认收起到托盘，结束程序请从托盘退出。Windows 服务版可运行 `checkin-server.exe -open`，Linux 运行 `./checkin-server -data ./data`，浏览器任务需要 Chromium 或 Chrome。

服务版默认访问 `http://127.0.0.1:18990`，使用数据目录中的 `access.token` 或自设的 `CHECKIN_ACCESS_TOKEN`。数据默认保存在可执行文件旁的 `data`。不要让多个实例共用一个目录。请保护数据库和 `master.key`，换设备可从设置页导出加密备份。

## 配置

1. 添加站点。New API 可选接口或网页按钮。Sub2API 选择星驰 API、大肥鱼或 Sub2API Pro 对应的协议。ArcaneAI 选择独立模板。
2. 添加账号。Linux.do 与 GitHub 授权使用独立浏览器，完成首次授权后返回保存，即使站点默认使用 HTTP 也适用。验证码、二步验证需要本人完成。
3. 核对执行记录。默认按北京时间 08:00–09:00 分散执行。状态不明时不提交，结果待核对时请先检查站点。AnyRouter 主动签到，AgentRouter 重新登录触发，薄荷 API 使用已保存会话抽奖。

数据库支持新建和重开 v6。备份 v1 必须通过当前校验，恢复到没有账号、历史和自定义站点的实例后，请核对配置再开启计划。成品未签名。

[运行与备份](https://github.com/sck03/auto-check-in/blob/main/docs/operations.md) · [测试与限制](https://github.com/sck03/auto-check-in/blob/main/docs/testing.md) · [发布与校验和](https://github.com/sck03/auto-check-in/releases)

随包 `THIRD_PARTY_NOTICES.md` 含第三方版本和许可文本。
