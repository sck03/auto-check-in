# HTTP API 契约

前缀 `/api/v1`。所有 API 使用 `Authorization: Bearer <管理令牌>`；令牌不接受查询参数传递。写入 JSON 使用 `Content-Type: application/json`。未知字段、额外 JSON 文本和超限请求会被拒绝。

错误格式：

```json
{"error":{"code":"conflict","message":"记录已变更或正在使用，请刷新后重试"}}
```

状态码：401 认证失败，403 来源拒绝，404 不存在，409 版本/运行冲突，400 输入或操作错误，503 浏览器不可用/繁忙。

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| GET | `/healthz`（无前缀） | 最小健康检查，无账号数据 |
| GET | `/meta`、`/templates` | 程序版本、Go 版本、浏览器状态、实际 `data_dir` 绝对路径、站点模板 |
| GET / POST | `/sites` | 列出 / 创建站点 |
| PUT / DELETE | `/sites/{id}` | 更新 / 删除站点 |
| GET / POST | `/accounts` | 列出 / 创建账号 |
| PUT / DELETE | `/accounts/{id}` | 更新 / 删除账号 |
| GET / PUT | `/settings` | 调度与保留设置 |
| POST | `/runs` | 入队；返回逐账号接受/跳过结果 |
| GET | `/runs` | 支持 account_id、status、action、limit、offset |
| GET | `/runs/{id}` | 单条执行详情；独立于列表筛选和分页，不存在返回 404 |
| DELETE | `/runs/{id}` | 取消尚未开始的任务 |
| POST | `/accounts/{id}/login` | 创建人工登录会话 |
| GET | `/sessions/{id}` | 登录会话描述与过期时间 |
| GET | `/sessions/{id}/screenshot` | 受鉴权保护的 JPEG，主要用于网页预览 |
| POST | `/sessions/{id}/input` | click / text / key / scroll / reload / focus |
| POST / DELETE | `/sessions/{id}/save` / `/sessions/{id}` | 保存 / 取消登录 |
| POST | `/backup/export` | `{"password":"..."}`，返回加密二进制文件 |
| POST | `/backup/restore` | `{"password":"...","archive":"Base64 文件内容"}` |
| GET / PUT | `/desktop` | Windows 偏好、托盘状态、菜单描述 |
| POST | `/desktop/action` | show / hide / minimize / quit / run_all / pause / open_data |
| GET | `/diagnostics` | Go 堆、goroutine、浏览器池、profile 回收计数及结果写回状态；不包含凭据 |

## 站点模板

`GET /templates` 返回 `anyrouter`、`agentrouter`、`newapi`、`x666`、`sub2api`、`arcane` 六个模板。创建站点时复制 `site`，以 `site.name` 作默认名称，使用 `schedule` 作为账号计划初值。`platform` 指定协议族，`methods` 列出账号允许的登录方式，`earliest` 为可选的北京时间最早执行时刻。

每项 `protocols[]` 提供 `id`、`name`、`path`、`browser_only`。将所选 `id` 写入 `adapter`。`browser_only=true` 必须配合 `transport=browser`。`transport` 是站点默认值，`linuxdo` 和 `github` 账号单独使用浏览器，密码账号遵循默认值。站点仅允许模板列出的协议。

`template_id` 必填。New API 支持 `newapi` 接口与 `browser` 网页按钮。接口签到和 AnyRouter 默认先 GET `/api/user/checkin`，仅在状态明确允许时 POST 一次。404/405、验证页、状态矛盾或缺失都不提交。网页签到的 `checkin_path` 是页面相对路径。`selectors.checkin` 留空时自动识别常见按钮，`selectors.success` 和 `selectors.already` 都留空时识别明确提示，填写任一项后仅使用配置的结果标识。多个候选或无效 CSS 需人工处理，点击后缺少回执返回 `unverified`。

`sub2api` 可选 `sub_user`、`sub_redeem`、`sub_pro`，`arcane` 使用固定主站及内嵌页面。两者的 `checkin_path` 必须等于所选协议路径，`user_header` 为空，`quota_per_unit=1000000`。两种兑换协议的提交路径相同，读取状态路径和字段不同，详见[协议表](extending.md)。

数据库支持新建、同版本 v6 重开。备份信封和内容格式为 v1，恢复时按当前站点、账号、计划和凭据规则校验。`retry_not_before` 是持久化的运行状态，不属于账号写入补丁。

提交站点地址时按浏览器 origin 规范化。域名使用 IDNA，端口按十进制去前导零并移除默认端口，IPv4 / IPv6 使用浏览器等价表示。读取凭据时归一化 localStorage origin 键。

有账号引用时不能更换地址、适配器或平台模板。若协议允许，可以变更站点默认执行方式。账号保存会在事务中检查当前站点配置。

## 账号写入

```json
{
  "name": "主账号",
  "site_id": "anyrouter",
  "enabled": true,
  "schedule": {
    "timezone": "Asia/Shanghai",
    "window_start": "08:00",
    "window_end": "09:00",
    "retry_until": "09:00"
  },
  "version": 0,
  "credentials": {
    "method": "cookie",
    "api_user": "12345",
    "cookie_header": "session=..."
  }
}
```

`credentials` 为写入补丁。省略字段保留旧值，显式空字符串可清空。设置 `cookie_header` 会替换旧 Cookie 并清除旧浏览器存储。仅修改名称、计划、开关时省略凭据补丁，后端保留原密文。读取账号仅返回 `auth` 摘要，不返回密码、Cookie、Token。更新携带读取到的 `version`，创建为 0。正在排队、执行或人工登录的账号禁止编辑和删除。

`GET /accounts` 为每个账号附加 `execution`。`completed` 表示北京时间今日已完成，`attempted` 表示今日已有计数的尝试，`retry` 表示本次需要明确手动重试，`cooling` 表示限流中。存在 `blocked` 时禁止手动提交并显示原因。该对象只用于列表展示，不写入配置或备份。服务端仍会在入队时复核。

账号和站点名称去掉首尾空白后须为 1–120 个 UTF-8 字节，常见中文通常最多 40 字；界面与后端使用相同规则。

创建与备份共用容量策略：最多 1000 个站点、10000 个账号；备份最多 100000 条结束记录、32 MiB 明文、48 MiB 文件。导出前校验口令、记录数量和完整恢复契约，采集期间按序列化大小停止超量读取。超限返回明确错误，不截断凭据或静默遗漏记录。

恢复请求体上限为 Base64 编码后的 48 MiB 文件加 16 KiB JSON 余量；解码后仍执行 48 MiB 文件限制。恢复目的地必须没有账号及历史，且只能包含未修改的默认种子站点；自定义或修改过的站点会导致 409，事务不会覆盖它们。恢复后自动计划暂停。

`GET /accounts`、`/sites`、`/settings` 返回 ETag，支持 `If-None-Match` 和无正文的 304。鉴权及来源校验始终先执行，响应保持 `Cache-Control: no-store`。账号列表可在数据版本和时间范围均有效时直接返回 304。跨日、冷却到期或时间回拨需要重新读取。客户端快照只存在当前登录内存中，退出或切换令牌后清空。

界面的“清除旧会话”同时清空 Cookie、Token 和旧用户 ID，保留用户名与密码供重新登录；同次填写的新凭据优先保留。仅有 localStorage 的页面登录也计为已保存会话。

登录会话描述包含 `native_window`。为 true 时，客户端显示独立窗口的操作说明，不轮询截图；`focus` 用于显示当前登录窗口。取消会先中断正在等待的浏览器操作；关闭独立浏览器后，服务会结束会话并释放容量。

网页对话框读取 `/meta.server_time`，按 `expires_at - server_time` 设置相对过期计时，不用客户端日期判断服务端是否过期；元信息读取失败时依赖截图、输入或保存的 404 反馈结束会话。服务端的会话截止始终为准。

保存成功后服务端立即释放登录会话，原截图地址可能先于保存响应返回 `404`。客户端保存时暂停预览，以 `/save` 的响应为准：`204` 表示已保存，`404` 表示会话已结束。等待响应期间本地倒计时到期不会取消保存。验证未通过且会话仍有效时，恢复预览供用户继续操作。

已绑定 `api_user` 的账号在运行和保存登录期间不能改变用户身份；身份不符或网页流程缺少当前用户 ID 时返回错误并保留原凭据。历史 ID 不能作为当前页面身份的证据。更换身份需明确编辑账号、清除旧会话。保存登录可在两秒内对 401 做只读复核，总验证超时仍为十二秒，不会重复提交登录。New API 浏览器会话识别到专用刷新 Cookie 和新版认证错误后，可续期并复核用户信息；身份验证通过后只采集一次完整会话。短期访问令牌不写入公开 API 或 localStorage，账号接口及备份格式保持兼容。

`GET /diagnostics` 增加 `engine.pending_results` / `engine.save_failures`，分别为待恢复的本地结束记录数和本次进程结果写入失败次数。`browser_pool.profile_cleanup` 包含启动回收的 `removed` / `failed` 计数。结果保存故障后的恢复只写本地记录；`persistence_error` 表示需核对站点的未知状态。

`profile_cleanup.runtime_failed` 是运行期目录回收失败累计数，`pending` 是尚未回收的目录数，有限重试成功后 pending 归零。账号 Cookie 与 localStorage 的文本数据合计上限为 2 MiB，localStorage 最多 2048 项；超限拒绝新快照及备份恢复，已有凭据仍可读取。`invalid_status` 表示状态接口缺少可信的今日结果，未提交签到；对应阶段是 `status_check`。HTTP 与浏览器请求都支持数字及 HTTP 日期形式的 Retry-After。

## 执行与人工重试

```json
{"account_ids":["account-id"],"retry":false}
```

空列表表示所有启用账号。再次手动执行使用 `retry:true`，且必须一次只指定一个账号；已经确认当天完成仍会拒绝。自动失败重试由后端按类型、次数和窗口决定，不由前端定时触发。

取消未开始的手动任务保留原来的计划及待核对暂停；取消到点的自动任务会避免立即重新入队。`attempt` 在领取时按实际开始日重新计算，跨午夜的排队不继承旧日预算。浏览器任务先取得容量预留再领取，等待名额不占用 worker 和执行超时。系统时间变化或恢复会重新检查活动自动窗口，越界中断依据为 `window_changed`；已确认成功和已有不确定结果仍保留其证据。

`retry_not_before` 保存站点 Retry-After 的绝对截止时间。未到期的手动签到返回逐账号拒绝结果；自动计划会投影到不早于该时间的首次窗口。领取时再次检查，时钟回拨也不会提前开始。排队记录被冷却限制取消时依据为 `rate_limit_deferred`。

## Windows 偏好

```json
{"autostart":false,"minimize_to_tray":true,"close_to_tray":true,"version":1}
```

只有桌面进程注入 `DesktopIntegration` 时提供此接口。服务版/Docker 返回 404。后台业务不依赖 Windows 实现，前端也不直接调用系统 API。
