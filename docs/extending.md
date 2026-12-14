# 站点与适配器扩展

## 新增同类站点

界面选择“New API（通用）”，填写站点名称和 origin。WONG 等兼容站点也使用此模板。

旧 Cookie 认证与新版控制台认证共用该模板，无需维护版本专用模板。新版 `data.user` / Bearer / `new_api_refresh` 认证由浏览器驱动按实际响应识别；请使用接口签到与浏览器执行。扩展认证协议时优先完善独立的认证解析和浏览器会话模块，避免在应用服务、UI 或站点域名判断中复制逻辑。按实际协议调整：

```json
{
  "template_id": "newapi",
  "adapter": "newapi",
  "transport": "http",
  "base_url": "https://relay.example.com",
  "login_path": "/login",
  "login_api_path": "/api/user/login",
  "checkin_path": "/api/user/checkin",
  "user_info_path": "/api/user/self",
  "user_header": "New-Api-User",
  "quota_per_unit": 500000,
  "unit": "USD"
}
```

完整创建请求以 `GET /api/v1/templates` 返回的 `site` 为基础。AnyRouter 与普通 New API 共用 `/api/user/checkin` 状态查询及主动提交。AgentRouter 通过重新登录签到。相同协议的其他站点可以直接使用通用模板。

HTTP 模式使用独立 Cookie jar，生产入口通过 `transport.NewFactory` 共享有界连接池，退出时由 bootstrap 关闭。不要将凭据或 Cookie jar 放入共享 Transport。浏览器模式在当前账号的隔离上下文里执行同源请求；验证码和风控仍由站点决定。

## Sub2API 协议表

邮箱密码登录默认路径为 `/api/v1/auth/login`，用户信息路径为 `/api/v1/auth/me`。OAuth 账号使用隔离浏览器。`provider/sub2api.go` 依据 `adapter` 选定下列协议，禁止用一次失败作为切换协议再次提交的依据。

| 适配器 | GET 状态 | POST 签到 | 今日状态字段 | 奖励字段 |
| --- | --- | --- | --- | --- |
| `sub_user` | `/api/v1/user/checkin` | `/api/v1/user/checkin` | `claimed_today` | `amount` |
| `sub_redeem` | `/api/v1/redeem/checkin` | `/api/v1/redeem/checkin` | `checked_in` | `reward` |
| `sub_pro` | `/api/v1/redeem/checkin/status` | `/api/v1/redeem/checkin` | `checked_in_today` | `reward_amount` |

仅有奖励金额不足以证明签到完成。金额按六位小数换算为整数微单位，缺失与零分开处理。ArcaneAI 使用 `arcane` 和 `browser/embedded.go`，限定主站和内嵌页来源。点击前确认用户、页面及消费资格，回执缺失时不自动再次点击。

## 页面流程

选择“New API（通用）”中的“网页按钮签到”（`template_id=newapi`、`adapter=browser`、`transport=browser`），指定签到页面。选择器留空时自动匹配常见中英文签到按钮与明确签到提示；多个候选、复杂控件或非标准结果需要填写 CSS 选择器。填写结果选择器后仅使用配置标识，不再混用自动结果判断。成功选择器必须只在完成状态可见，不应选中永久显示的标题或普通容器。首次接入应使用一个账号验证“未签到、成功、已签到、失败、登录失效”几种状态。按钮模式使用网站自己的请求，不保存或重放猜测的接口。

页面流程可通过人工登录保存 Cookie/localStorage，不要求继承 New API 登录协议。程序等待按钮启用后点击；提交后响应丢失或结果缺失时标记为待核对，不自动重复点击。只有页面明确信号可以确认完成，未提供结构化奖励金额时保持未知。

## 新增特殊协议

1. 在 `internal/provider` 增加适配函数，通过 `port.Session` 访问站点，返回 `domain.Result`。
2. 在 `DefaultRegistry` 注册 `Adapter`，必要时设置 `RequiresFreshLogin`。注册表在启动后只读。
3. 在 `internal/domain/templates.go` 声明 `platform`、允许的 `methods`、`protocols`、可选 `earliest` 和默认站点。界面通过模板目录渲染选项。需要新字段或交互时同步更新领域校验、API 契约、前端类型、表单和备份策略。
4. 添加协议契约测试及本地 fixture，不向真实账号发送测试请求。

适配器不能直接读写 SQLite、操作托盘、发送界面事件或记录原始凭据。登录、会话、执行结果和进度写回由应用层统一编排。

新增适配器必须定义可信的身份确认方式，不要因一次身份不匹配就把响应中的用户 ID 保存为新的预期身份。已绑定用户 ID 的运行会话和人工登录快照必须保持一致；更新凭据的仓库方法还会复核身份。站点 origin 使用领域层默认端口归一化规则，避免在不同驱动里维护不同字符串规则。

## 结果契约

| 状态 | 使用条件 |
| --- | --- |
| `succeeded` | 业务字段或可靠页面结果明确确认签到 |
| `already_done` | 站点明确表示已签到，或只读状态复核确认 |
| `needs_attention` | 凭据错误、验证挑战、配置缺失 |
| `unverified` | 请求可能生效，但缺少可信结果 |
| `failed` + `retryable=true` | 明确的暂时性故障，允许受预算与窗口约束的重试 |
| `failed` + `retryable=false` | 明确业务拒绝，不重试当前周期 |

奖励使用整数原始额度和可选指针，缺失与 0 必须区分。余额前后快照分开记录。不要通过“HTTP 200”“HTML 包含 success”“余额上升”推断奖励。

## 替换浏览器驱动

实现 `port.SessionFactory`、`port.Session`，需要人工操作时再实现 `port.BrowserFactory` / `port.InteractiveSession`。浏览器驱动负责进程、上下文、Cookie 域和生命周期，平台适配器只看到协议接口。

网页会话可实现可选的 `port.PageSession.PreparePageCheckIn`：只读识别可操作的签到状态或明确登录表单，返回是否能复用当前页面。无法确认应返回错误，不因缺少按钮、维护页或错误选择器提交密码。已准备页面仍会在点击前复核状态和已绑定用户 ID；响应丢失不重放点击。扩展能力不强迫 HTTP 驱动依赖 DOM。

当前 chromedp 0.21 使用泛型动作与默认管道传输。项目在 `internal/browser/cdp.go` 集中处理动作调用、JSON 解码与操作取消。显式调试端口必须配套 `remote.WebSocket`，不要把测试连接配置复制为生产开放端口。

请求生命周期集中在 `internal/browser/request.go` 与 `request.js`。替换驱动时，取消等待还必须终止页面中的 fetch 和流式读取，不能只让 Go 方法返回；取消可能已送达的 POST 仍是不确定结果。OAuth 流程判断“已回到本站”应检查当前授权页，不能因为保留的原始登录页仍在本站就反复查询接口。新页面暂停后需覆盖附加失败、超时和取消的释放路径，不通过网站专用逻辑管理浏览器进程。

## 调度与存储实现

`Repository.Claim(ctx, domain.ClaimOptions)` 的 `ExcludedOrigins` 和 `ExcludedTransports` 表示当前不能执行的资源范围。替换仓库时须在领取事务中跳过它们，保持原任务 queued，并保证账号只有一个活跃操作。可选 `port.CapacitySource` 返回容量快照及变化广播；有稀缺资源的驱动还应报告 `LimitedTransports` 并实现 `port.TransportReserver.TryReserveTransport`。预留在领取前完成，选中的 `TransportReservation.Bind` 经 context 传给驱动消费；`Release` 必须幂等，覆盖未打开、失败、取消与正常关闭。未绑定的临时预留取得及归还不广播，避免多个空闲 worker 相互唤醒；已绑定任务的释放必须广播，即使驱动尚未打开。应用归还未用预留后重新检查可用性、订阅最新广播。执行器不负责同站点等待、数据库重试或界面刷新。

仓库的 `Run(ctx,id)` 提供单条详情读取，不能依赖当前列表过滤；不存在返回 `domain.ErrNotFound`。取消未开始手动任务保留原计划和人工暂停，领取任务才按实际开始日确定 `Attempt`。系统时间通知调用 `Engine.TimeChanged`，重新核对活动自动窗口并唤醒排队计划。

网页驱动必须将绑定身份与当前读取结果分开。绑定了用户 ID 的账号遇到空身份时须停止提交和会话保存，不能复用旧字段通过比较。只读页面等待使用有界、可取消的单次读取；Go 取消 CDP 等待并不会自动终止浏览器中的无限 JS 定时器。HTTP 写操作在取得连接后出错应保守保留不确定性，拨号失败等明确未发送情况才允许普通重试。

会话驱动需遵守 1 MiB 响应读取上限、2 MiB 会话数据及 2048 个存储项预算；流式读取应在超限时取消。超限的已提交操作仍返回不确定结果。通过 `transport.ParseRetryAfter` 统一解析限流截止时间，不在各驱动内维护另一套规则。接口状态读取失败不能简化为“未签到”，也不能从错误提示中的签到词片段确认完成。

`Finish` / `FinishLogin` 对已经提交的终态幂等。应用层结果恢复只重新提交本地结束记录，不允许再次调用站点。不要按简单“运行时间过长”规则抢回尚在执行的任务，以免旧执行与重试同时产生站点副作用。

`domain/limits.go` 集中维护创建、备份和 Retry-After 预算。`store/schema.go` 负责事务建库和版本检查，`store/planning.go` 管理补签和冷却。替换仓库必须在入队、领取及重排时保留 `Account.RetryNotBefore`。队列筛选与调度使用 `Site.ForAccount` 决定实际执行方式，列表返回后端计算的 `execution`。

若 `Claim` 会隐式取消过期队列并更新计划，应实现可选 `port.QueueRevisionSource`，只在相关事务提交后增加代次。执行器比较领取前后的代次并广播唤醒，避免计划已经提前到当日而调度器仍等待旧定时器。
