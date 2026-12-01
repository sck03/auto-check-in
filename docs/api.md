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

`GET /templates` 返回四种模板，显示名称统一读取 `site.name`：`anyrouter`（AnyRouter）、`agentrouter`（AgentRouter）、`x666`（薄荷 API）、`newapi`（New API（通用））。前三种为专用站点，后一种为通用模板。

AnyRouter 模板默认 `checkin_path=/api/user/checkin`、`transport=browser`，执行 GET 今日状态和一次 POST 签到。历史空路径在启动、校验和恢复时归一化，显式自定义路径保持不变。启动更新配置会递增站点 `version`；修改前应重新读取站点。旧版 `authenticated_visit` 记录仍可查询，但不再阻止当天真正签到。`checkin_disabled` 表示站点关闭签到，`invalid_config` 表示签到路径无效，两者均未提交请求。

`template_id` 必填并保存所选模板，`adapter` 决定签到方式，`transport` 决定 HTTP 或浏览器执行。通用模板允许 `adapter=newapi`（接口签到，含 WONG）和 `adapter=browser`（网页按钮签到，必须 `transport=browser`）；专用模板只允许对应适配器。网页签到的 `selectors.checkin` 留空时自动识别常见按钮；`selectors.success` / `selectors.already` 均留空时识别明确签到提示，填写其中任一项后仅使用配置的结果标识。多个按钮候选或无效 CSS 返回需要处理；点击后缺少结果返回 `unverified`。不匹配、空模板、已移除的 `wong` / `browser` 模板均拒绝保存。不再接受无用的 `logout_path` 字段。

数据库版本为 6，支持新建、同版本重开及 v5 事务升级；更早或更高未知版本拒绝打开。备份信封与内容格式仍为 v1，账号增加可选的运行状态 `retry_not_before`；旧 v1 备份可恢复，仍有效的限流也会从结束记录恢复。该字段不属于账号写入补丁。

站点地址按浏览器 origin 规范化：域名使用 IDNA，端口按十进制去前导零并移除默认端口，IPv4 / IPv6 使用浏览器等价表示；无效主机或端口拒绝保存。重开数据时同步归一化等价地址，读取凭据时兼容旧 localStorage origin 键。

有账号引用时不能更换地址、适配器或平台模板；存在 OAuth 账号时不能切换到 HTTP。账号保存会在事务中再次检查当前站点配置，避免并发修改导致 OAuth 账号失去浏览器执行方式。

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

`credentials` 为写入补丁。省略字段保留旧值，显式空字符串可清空；设置 `cookie_header` 会替换旧 Cookie 并清除旧浏览器存储。读取账号仅返回 `auth` 摘要，不返回密码、Cookie、Token。更新时携带读取到的 `version`；创建为 0。正在排队、执行或人工登录的账号禁止编辑和删除。

账号和站点名称去掉首尾空白后须为 1–120 个 UTF-8 字节，常见中文通常最多 40 字；界面与后端使用相同规则。

创建与备份共用容量策略：最多 1000 个站点、10000 个账号；备份最多 100000 条结束记录、32 MiB 明文、48 MiB 文件。导出前校验口令、记录数量和完整恢复契约，采集期间按序列化大小停止超量读取。超限返回明确错误，不截断凭据或静默遗漏记录。

恢复请求体上限为 Base64 编码后的 48 MiB 文件加 16 KiB JSON 余量；解码后仍执行 48 MiB 文件限制。恢复目的地必须没有账号及历史，且只能包含未修改的默认种子站点；自定义或修改过的站点会导致 409，事务不会覆盖它们。恢复后自动计划暂停。

`GET /accounts`、`/sites`、`/settings` 返回 ETag，支持 `If-None-Match` 和无正文的 304；鉴权及来源校验始终先执行，响应保持 `Cache-Control: no-store`。账号 ETag 包含北京时间日期，避免跨日的“今日完成”显示停留在旧值。客户端快照只存在当前登录内存中，退出或切换令牌后清空；列表结构与无条件读取保持兼容。

界面的“清除旧会话”同时清空 Cookie、Token 和旧用户 ID，保留用户名与密码供重新登录；同次填写的新凭据优先保留。仅有 localStorage 的页面登录也计为已保存会话。

登录会话描述包含 `native_window`。为 true 时，客户端显示独立窗口的操作说明，不轮询截图；`focus` 用于显示当前登录窗口。取消会先中断正在等待的浏览器操作；关闭独立浏览器后，服务会结束会话并释放容量。

网页对话框读取 `/meta.server_time`，按 `expires_at - server_time` 设置相对过期计时，不用客户端日期判断服务端是否过期；元信息读取失败时依赖截图、输入或保存的 404 反馈结束会话。服务端的会话截止始终为准。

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
