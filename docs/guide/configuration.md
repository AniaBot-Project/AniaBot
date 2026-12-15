# 配置详解

AniaBot 的全部配置存储在**数据库**中（持久化存储的 `ania_kv` 表），通过内置的 **Web 控制面板**查看与修改，不使用任何 yaml 配置文件。

- 首次启动时自动写入默认配置，并进入[首次设置向导](/guide/web-panel#首次设置向导)。
- 配置在面板中保存后**重启 Bot 生效**。
- 面板操作方式见 [Web 控制面板](/guide/web-panel)。

::: tip 键名约定
配置键为点分路径（大小写不敏感），如 `plugin.ai_chat_bot.model`。在面板的「配置编辑」页按键名查找并修改即可；本文各节列出所有键名、默认值与说明。
:::

## 引导配置（环境变量）

唯一不经过数据库的配置是**持久化存储本身的位置**（配置中心的载体，必须先于配置加载），通过环境变量设置：

| 变量 | 说明 | 默认值 |
| --- | --- | --- |
| `ANIABOT_STORE_DRIVER` | 持久化驱动：`sqlite` / `mysql` | `sqlite` |
| `ANIABOT_SQLITE_PATH` | SQLite 数据库文件路径 | `./data/aniabot.db` |
| `ANIABOT_MYSQL_DSN` | MySQL 标准 go-sql-driver DSN | 无（驱动为 mysql 时必填） |

其余所有配置（管理员、适配器、缓存、面板、插件）都在数据库中，通过面板编辑。

## 环境变量覆盖（ANIA 前缀）

数据库中的**任意配置键**都可以用环境变量临时覆盖（优先级高于数据库中的值，不写回数据库），适合容器部署或临时调试。命名规则：`ANIA_` + 配置键全大写、点与横线转为下划线：

| 配置键 | 环境变量 |
| --- | --- |
| `bot.admin_panel.listen` | `ANIA_BOT_ADMIN_PANEL_LISTEN` |
| `bot.adapter.ws.address` | `ANIA_BOT_ADAPTER_WS_ADDRESS` |
| `plugin.ai_chat_bot.api_key` | `ANIA_PLUGIN_AI_CHAT_BOT_API_KEY` |

非字符串类型（int / bool / 数组等）按 JSON 解析，如 `ANIA_BOT_MSG_EVENT_TIMEOUT_SEC=600`。覆盖生效时启动日志会打印 `环境变量覆盖配置 key=...`。

::: tip 典型用途：恢复被关闭的面板
如果在面板中误将 `bot.admin_panel.enable` 关闭导致面板无法访问，可用 `ANIA_BOT_ADMIN_PANEL_ENABLE=true` 启动临时拉起面板，改回后再正常启动。详见 [Web 控制面板](/guide/web-panel#启用与访问)。
:::

## bot —— 框架配置

面板位置：**配置编辑 → Bot 配置**

### admin_ids —— 管理员

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.admin_ids` | 空 | 管理员 ID 列表（每行一个，**可配置多个**）。QQ 为 `qq:QQ号`（如 `qq:123456789`），其他平台为带前缀的 ID（如飞书 `fs:ou_xxx`）。任一管理员均拥有最高权限：远程 `/exit` 退出、强制执行定时推送、查看全部定时任务、接收 panic 告警、审批 AI 配置修改等。旧版单值键 `bot.admin_id` 会在启动时自动迁移为列表 |
| `bot.msg_event_timeout_sec` | `300` | 单条**框架消息事件**（插件链处理）的最大执行时长（秒）：超时取消该插件本次调用的 `ctx`，各插件独立计时、互不影响；仅当某个插件确实需要更久时调大。0/负数回退默认值，上限 `86400`。AI 对话的 IM 回合已改为后台运行器执行，**不受该值约束**（回合自身的保护见 `plugin.ai_chat_bot.turn.*` / `llm.*`）；仍使用它的 AI 内层路径只有面板「试聊室」的单次生成 |
| `bot.restart_wait_timeout_sec` | `300` | 重启 Bot（面板重启、`/reboot`、自动更新、插件市场）时，等待正在处理的消息、AI 请求与后台任务完成的最长秒数；`0` 表示一直等到全部完成。超过后自动强制重启，等待期间面板可查看进行中的任务并随时「立即强制重启」或「取消重启」 |

### admin_panel —— Web 控制面板

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.admin_panel.enable` | `true` | 是否启用面板 |
| `bot.admin_panel.listen` | `127.0.0.1:7700` | 监听地址；改为 `0.0.0.0:7700` 可局域网访问（面板有密码保护） |
| `bot.admin_panel.media_direct` | `true` | 消息日志里的图片优先由浏览器直连平台 CDN，失败自动回退面板代理；关闭后全部经面板代理转发（改后刷新面板生效） |

首次启动会在控制台打印**随机初始密码**（仅显示一次），登录后可在面板右上角修改。详见 [Web 控制面板](/guide/web-panel)。

### platform —— 平台适配器开关

多平台并存，各自独立开关（`bot.platform.<name>.enable`）。默认仅启用 QQ，QQ 官方 / 飞书 / Telegram / Discord / 微信默认关闭：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.platform.napcat.enable` | `true` | 是否启用 QQ（NapCat）平台 |
| `bot.platform.luckylilia.enable` | `false` | 是否启用 QQ（Luckylilia/LLBot）平台（需同时配置下方 `bot.luckylilia.*`；与 NapCat 可并存，ID 前缀为 `lil:`） |
| `bot.platform.qqofficial.enable` | `false` | 是否启用 QQ 官方机器人平台（需同时配置下方 `bot.qqofficial.*`） |
| `bot.platform.feishu.enable` | `false` | 是否启用飞书平台（需同时配置下方 `bot.feishu.*`） |
| `bot.platform.telegram.enable` | `false` | 是否启用 Telegram 平台（需同时配置下方 `bot.telegram.*`） |
| `bot.platform.discord.enable` | `false` | 是否启用 Discord 平台（需同时配置下方 `bot.discord.*`） |
| `bot.platform.weixin.enable` | `false` | 是否启用微信平台（需同时配置下方 `bot.weixin.*`；首次连接在控制台扫码登录） |

勾选后**重启生效**。未来新增平台同样在此出现对应开关。

### qqofficial —— QQ 官方适配器

在 [QQ 开放平台](https://q.qq.com/) 注册并创建机器人，在管理端「开发 → 开发设置」拿到 **AppID / AppSecret**，并在「功能配置」的事件订阅中选择 **WebSocket 方式**、勾选群聊（@机器人）与单聊场景，然后在面板勾选启用 QQ 官方并填写。事件经官方 WebSocket 网关推送，**无需公网地址、无需部署协议端**（旧版 Token 鉴权已废弃，AniaBot 使用 Access Token 鉴权并自动刷新）。群聊订阅默认仅在 @机器人 时推送（`GROUP_AT_MESSAGE_CREATE`）；若在后台开启「接收所有消息」，群内每条消息都会推送（`GROUP_MESSAGE_CREATE`），AniaBot 两种模式都支持：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.qqofficial.app_id` | 空 | 机器人 AppID |
| `bot.qqofficial.app_secret` | 空 | 机器人 AppSecret（敏感字段），用于换取 access_token |
| `bot.qqofficial.sandbox` | `false` | 沙箱环境开关；机器人未上架前只能连接沙箱环境联调 |
| `bot.qqofficial.api_base` | `https://api.sgroup.qq.com` | OpenAPI 地址（沙箱开关优先于此配置） |
| `bot.qqofficial.auto_quote` | `false` | 回复时自动引用触发的提问消息（客户端显示为引用气泡）；默认关闭即直接发送 |
| `bot.qqofficial.markdown` | `false` | AI 文本回复以 Markdown 消息（msg_type=2）发送，富文本渲染；发送失败自动降级纯文本 |

::: tip QQ 官方能做什么 / 不能做什么
QQ 官方适配器覆盖**群聊 @机器人** 与 **单聊（C2C）** 两大场景：支持文本 / 图片 / 语音 / 视频 / 文件 / 引用回复，好友添加映射公共通知，机器人被拉群/移出/删除等走平台事件；入站消息自动注入 @机器人 的 at 段，群聊 @ 触发 AI 对话开箱即用。**平台限制**：
- 发消息以**被动回复**为主（携带事件的 msg_id，群聊 5 分钟内最多 5 次、单聊 60 分钟内最多 4 次），超限自动降级主动消息（受官方频控与每日配额限制）
- **不能 @ 群成员**（无对应 API）；需要「回复某条」的视觉语义时，可开启「自动引用触发消息」，回复会引用提问消息显示为引用气泡（默认关闭，直接回复）
- 无消息历史 / 单条消息查询 / 群资料 API：历史仅覆盖适配器运行期间的内存缓存（AI 会话历史不受影响，由持久化存储承载）
- 无消息编辑 API：不支持流式回复（自动退化一次性发送）
- 媒体（图片/视频/语音/文件）先经 `/files` 上传换取 file_info 再发送，URL 直传与本地字节分片上传都支持
- openid 为 per-AppID 身份：同一用户在群聊（member_openid）与单聊（user_openid）下 ID 不同，且与 NapCat 的 `qq:` QQ ID 完全无关
- 开启「接收所有消息」（全量模式）后，群内非 @ 消息也会像 NapCat 一样流经插件链（词云、计数、消息清理等插件可正常工作），AI 仍然只在被 @ 时响应；机器人自己发送的消息会被自动过滤，防止自我循环；消息正文中残留的 `<@openid>` 提及标记会自动剥离，不会污染 AI 输入
- 频道（guild）场景不在支持范围；合并转发、戳一戳、群签到、rkey 等 NapCat 专属能力 QQ 官方**没有**——依赖它们的插件（如防撤回）在本平台不生效
:::

### feishu —— 飞书适配器

在飞书开放平台创建企业自建应用，在「凭证与基础信息」拿到 App ID / Secret，并在「权限管理」开通 `im:message`、`im:message:send_as_bot`、`im:resource` 等权限，然后在面板勾选启用飞书并填写：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.feishu.app_id` | 空 | 应用 App ID |
| `bot.feishu.app_secret` | 空 | 应用 App Secret（敏感字段） |
| `bot.feishu.mode` | `ws` | 事件订阅方式：`ws`（WebSocket 长连接，推荐，**无需公网地址**）/ `webhook`（需公网 HTTPS 回调地址） |
| `bot.feishu.webhook.listen` | `127.0.0.1:7777` | webhook 模式本地监听地址 |
| `bot.feishu.webhook.path` | `/webhook/event` | webhook 模式回调路径，飞书后台填 `https://<公网地址><此路径>` |
| `bot.feishu.webhook.verification_token` | 空 | webhook 模式在飞书「事件订阅」页配置（ws 模式无需） |
| `bot.feishu.webhook.encrypt_key` | 空 | webhook 模式可选的事件加密密钥（ws 模式无需） |

::: tip 飞书能做什么 / 不能做什么
飞书适配器支持文本 / @提及 / 富文本 / 图片 / 文件 / 回复，撤回 / 表情回应 / 成员进出会映射到对应公共通知。合并转发、戳一戳、群签到、rkey 等 QQ 专属能力飞书**没有**——依赖它们的插件（如防撤回）在飞书不生效。
:::

### telegram —— Telegram 适配器

在 Telegram 中向 [@BotFather](https://t.me/BotFather) 发送 `/newbot` 创建机器人并获取 **Bot Token**，然后在面板勾选启用 Telegram 并填写。Telegram 采用 **Bot API 长轮询**（`getUpdates`）接收事件，**无需公网地址、无需部署协议端**：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.telegram.token` | 空 | Bot Token（敏感字段），形如 `123456:ABC-DEF...` |
| `bot.telegram.api_base` | `https://api.telegram.org` | Bot API 地址；国内部署可填自建 Bot API 网关/反代地址 |
| `bot.telegram.proxy` | 空 | HTTP/SOCKS5 代理（`http://host:port` 或 `socks5://host:port`），留空直连 |
| `bot.telegram.polling.timeout` | `30` | `getUpdates` 长轮询等待秒数（建议 10-50） |

::: tip Telegram 能做什么 / 不能做什么
Telegram 适配器支持文本 / @提及 / 图片 / 文件 / 语音 / 视频 / 回复，成员进出、表情回应、机器人被拉群/移出会映射到对应公共通知与平台事件；群聊中 @机器人 触发 AI 对话。**平台限制**：@ 只能以 `@username` 形式（无按 ID @ 的 API）；仅当机器人是管理员或关闭隐私模式时才能收到其他成员的加入/离开消息与表情回应；Bot API 无消息历史端点，历史消息仅覆盖适配器运行期间的缓存（AI 会话历史不受影响，由持久化存储承载）；消息撤回、合并转发等 QQ 专属能力 Telegram **没有**。
:::

### discord —— Discord 适配器

在 [Discord Developer Portal](https://discord.com/developers/applications) 创建应用，在「Bot」页面获取 **Bot Token**，并**务必开启「Message Content Intent」**（特权意图，否则网关拒绝连接）；邀请机器人进服务器时使用 `bot` scope 并勾选 Send Messages / Read Message History / Add Reactions / Attach Files 等权限。然后在面板勾选启用 Discord 并填写。事件经 Gateway WebSocket 推送，**无需公网地址、无需部署协议端**：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.discord.token` | 空 | Bot Token（敏感字段），重置后旧 Token 立即失效 |
| `bot.discord.proxy` | 空 | HTTP/SOCKS5 代理（`http://host:port` 或 `socks5://host:port`），留空直连；REST 与 WebSocket 网关都走代理 |
| `bot.discord.member_events` | `false` | 接收服务器成员进出事件；需在 Developer Portal 同步开启 Server Members Intent，成员进出以平台事件投递 |

::: tip Discord 能做什么 / 不能做什么
Discord 适配器支持文本 / @提及 / @everyone / 图片 / 文件 / 语音 / 视频 / 引用回复（原生渲染 Markdown），消息删除映射撤回公共通知、表情回应映射群消息表情回应通知；机器人进/出服务器与成员进出走平台事件（`discord.bot_added` / `discord.bot_removed` / `discord.guild_member_add` / `discord.guild_member_remove`）；群聊中 @机器人 触发 AI 对话；历史消息经官方 API 拉取（单次最多 100 条，内存缓存兜底）。**平台限制**：
- Message Content 为特权意图，必须在 Developer Portal 开启，否则网关拒绝连接（close 4014）
- 附件超过约 25 MiB 无法上传（超限附件跳过不发送）；外部 URL 附件由 Bot 下载后重传（Discord 不抓取外链）
- 消息删除事件不携带删除者与原消息作者：作者从运行期缓存反查；删除者经审计日志尽力解析（**需为机器人勾选 View Audit Log 权限**——管理删除会落审计条目，本人自删不落，据「无匹配条目」推断自删；无权限或作者未入缓存时操作者留空）
- 成员进出事件携带服务器 ID 而非频道 ID，因此映射为平台事件而非公共进出通知
- 斜杠命令（Interactions）、合并转发、戳一戳等不在支持范围；QQ 专属能力（防撤回依赖的合并转发等）在本平台不生效
:::

### weixin —— 微信适配器

接入微信 **iLink bot** 通道（HTTP 长轮询收消息，**无需公网地址、无需部署任何协议端**）。与其他平台不同，微信没有静态 Token 可申请：**启用平台并重启后，在 Web 面板「配置」页顶部的「微信扫码登录」卡片点击扫码**（或直接看 Bot 控制台的二维码），用手机微信扫码、按提示输入手机上显示的配对数字并确认即可完成授权，登录凭据自动保存在状态目录（`bot.weixin.state_dir`，建议放在 data 卷，容器重建后不丢登录）。凭据失效（长时间未使用等）时适配器会重新进入扫码流程，在面板或控制台重新扫一次即可。如需**更换 bot 账号**，在面板卡片（或控制台）重新扫码授权即可，新凭据保存后自动热生效（最长约一个轮询周期），无需重启。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.weixin.token` | 空 | 登录凭据由控制台扫码后自动保存，一般无需填写；手动置入则跳过扫码（优先于状态文件） |
| `bot.weixin.api_base` | `https://ilinkai.weixin.qq.com` | iLink Bot API 地址；登录成功后自动记录服务端下发的专属地址 |
| `bot.weixin.cdn_base` | `https://novac2c.cdn.weixin.qq.com/c2c` | 微信媒体 CDN 地址（图片/文件上传下载） |
| `bot.weixin.state_dir` | `./data/weixin` | 登录凭据与长轮询游标的保存目录 |
| `bot.weixin.bot_type` | `3` | 扫码登录的 ilink bot 类型 |

::: tip 微信能做什么 / 不能做什么
微信适配器支持**一对一私聊**（bot ↔ 用户）：文本、图片 / 文件 / 视频（经微信 CDN 端侧 AES 加密中转）、语音（平台自带转写时 AI 直接可读）、引用消息（以「引用」摘要呈现上下文）；私聊直接触发 AI 对话。**平台限制**：
- 无群聊会话概念：插件看到的所有会话都是私聊（`message_type=private`）
- 无好友/群列表 API，面板通讯录不展示本平台；无消息历史 API，历史消息仅覆盖适配器运行期间的缓存（AI 会话历史不受影响，由持久化存储承载）
- 无 @、戳一戳、表情回应、撤回等事件；QQ 专属能力在本平台不生效
- 每个微信号只能作为「用户」扫码授权一个 bot 会话；「设置向导」中仅勾选启用（微信无需填写连接配置），重启后到配置页扫码
:::

### adapter —— QQ(NapCat) 协议适配器

WebSocket 与 HTTP **二选一**，由配置键 `bot.adapter.mode`（`ws` / `http`）决定。在[首次设置向导](/guide/web-panel#首次设置向导)中选择，也可在面板「配置编辑」中修改，**重启后生效**：

::: code-group

```text [WebSocket（推荐）]
bot.adapter.mode               = ws                    # 连接模式（默认）
bot.adapter.token              # 若 NapCat 端设置了 access token 则设置该键
bot.adapter.ws.address         = ws://localhost:4455   # NapCat WebSocket 服务端地址
bot.adapter.ws.worker_count    = 0                     # 事件处理线程数，0 = 按 CPU 自动调整
bot.adapter.ws.worker_queue_size = 1024                # 消息队列长度，超出则丢弃
```

```text [HTTP]
bot.adapter.mode               = http                  # 连接模式
bot.adapter.token              # 若 NapCat 端设置了 access token 则设置该键
bot.adapter.http.listen_port   = 6679                  # 本地监听端口，接收 NapCat 事件上报
bot.adapter.http.target_url    = http://localhost:6680 # NapCat HTTP 服务端地址
```

:::

两种模式还共用以下超时配置（单位：秒，`0` 或负数回退默认值，**重启后生效**）：

```text
bot.adapter.request_timeout_sec = 10    # 普通请求等待 NapCat 回包的超时
bot.adapter.upload_timeout_sec  = 120   # 发送文件/视频/语音等需先上传内容的消息时的等待超时，大文件或慢网络可调大
```

::: warning Docker 部署注意
HTTP 模式下 NapCat 向 `localhost` 上报会失败，请将 NapCat 的 HTTP Client 地址改为 AniaBot 所在机器的内网 IP。
:::

### luckylilia —— QQ(Luckylilia/LLBot) 协议适配器

接入 [Luckylilia（LLBot）](https://api.luckylillia.com/llms.txt) —— 一个与 NapCat 同类的 **OneBot v11** QQ 协议端。能力与 NapCat 适配器基本一致（文本/图片/合并转发/戳一戳/群签到/表情回应等），全部面向 QQ 插件生态的插件可直接生效。WebSocket 与 HTTP **二选一**，由配置键 `bot.luckylilia.mode`（`ws` / `http`）决定，在面板勾选启用 QQ（Luckylilia）并填写，**重启后生效**：

::: code-group

```text [WebSocket（推荐）]
bot.platform.luckylilia.enable    = true                  # 启用平台
bot.luckylilia.mode               = ws                    # 连接模式（默认）
bot.luckylilia.token              # 若 LLBot 端设置了 Token 则填写（Authorization: Bearer 携带）
bot.luckylilia.ws.address         = ws://localhost:3001   # LLBot WebSocket 正向服务地址
bot.luckylilia.ws.worker_count    = 0                     # 事件处理线程数，0 = 按 CPU 自动调整
bot.luckylilia.ws.worker_queue_size = 1024                # 消息队列长度，超出则丢弃
```

两种模式还共用以下超时配置（单位：秒，`0` 或负数回退默认值，**重启后生效**）：

```text
bot.luckylilia.request_timeout_sec = 10    # 普通请求等待 LLBot 回包的超时
bot.luckylilia.upload_timeout_sec  = 120   # 发送文件/视频/语音等需先上传内容的消息时的等待超时，大文件或慢网络可调大
```

```text [HTTP]
bot.platform.luckylilia.enable    = true                  # 启用平台
bot.luckylilia.mode               = http                  # 连接模式
bot.luckylilia.token              # 若 LLBot 端设置了 Token 则填写
bot.luckylilia.http.listen_port   = 6689                  # 本地监听端口，接收 LLBot 事件上报
bot.luckylilia.http.target_url    = http://localhost:6690 # LLBot HTTP 服务端地址
```

:::

::: tip 与 NapCat 并存
本平台的群号/好友号/消息 ID 统一带 `lil:` 前缀（NapCat 为 `qq:`），因此**两者可同时启用**（两个 QQ 账号各连一个协议端），消息互不串线；管理员等按 ID 判断的配置需填写带 `lil:` 前缀的 ID（如 `lil:123456`）。`nc_get_rkey`（防撤回依赖）为 NapCat 专属接口，LLBot 不支持时相关能力自动退化。
:::

### store.cache —— 缓存存储

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `bot.store.cache.driver` | `memory` | 缓存层（易失，支持 TTL 与列表语义）：`memory`（进程内，重启清空）/ `redis`（多实例共享） |
| `bot.store.cache.redis.address` | `localhost:6379` | Redis 地址（driver 为 redis 时生效） |
| `bot.store.cache.redis.password` | 空 | Redis 密码 |
| `bot.store.cache.redis.db` | `0` | Redis 数据库编号 |

持久化层的位置由上方[环境变量](#引导配置-环境变量)决定，不在面板中配置。

## plugin.ai_chat_bot —— AI 对话插件

面板位置：**配置编辑 → 插件配置**

### 基础配置

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.api_format` | `chat_completions` | LLM API 格式：`chat_completions`（OpenAI 兼容，DeepSeek 等）/ `responses`（OpenAI Responses API）/ `anthropic`（Anthropic Messages API，Claude） |
| `plugin.ai_chat_bot.base_url` | `https://api.deepseek.com` | API 地址；`anthropic` 格式填 `https://api.anthropic.com` |
| `plugin.ai_chat_bot.api_key` | 空（必填） | API 密钥 |
| `plugin.ai_chat_bot.model` | `deepseek-chat` | 主模型名称 |
| `plugin.ai_chat_bot.multimodal` | `false` | 主模型是否支持图片输入 |
| `plugin.ai_chat_bot.rate_limit` | `4` | 同时执行的 AI **对话回合**上限，超出后直接拒绝；会话本身空闲时清空该会话排队消息，会话自己的回合正在运行则消息保留、由插话注入消费；后台任务（子代理/交接）使用独立并发池，不占该名额 |
| `plugin.ai_chat_bot.headers` | `[]` | 自定义请求头，附加到全部 LLM 请求（主对话 / 子代理 / 定时任务 / 压缩器 / 备用识图 / 备用模型，以及启用向量检索时的 embedding 请求）；每行一个，格式 `Name: Value` 或 `Name=Value`，同名覆盖默认头（含 `User-Agent`），适合自建网关鉴权、路由标记等场景；值中支持 `${session}` / `${session_id}` / `${session_type}` 会话占位符；非法行跳过并记日志 |

::: tip 关于自定义请求头
配置示例（面板「自定义请求头」文本框每行一条）：

```
Authorization: Bearer your-gateway-token
X-Proxy-Route: team-a
```

请求头会原样下发，请只填写可信内容；值里有冒号时用 `=` 分隔（如 `X-Token=a:b`）更直观，反之亦然。修改后需重启 Bot 生效。
:::

::: tip 会话占位符
请求头的值支持按会话替换的占位符，主对话、子代理、定时任务、主动互动、面板试聊都会各自取对应的会话值（备用识图、向量检索等不属于任何会话的请求统一取 `global`）：

| 占位符 | 说明 | 示例 |
| --- | --- | --- |
| `${session}` | 会话实例标识，每个会话唯一；新建会话（`#新对话`、未 @ 自动清空、面板「清空上下文」）后换新，进程重启后重新生成 | `AniaBot-8f3a1c9e5b7d2046`（`AniaBot-` 为自行添加的前缀） |
| `${session_id}` | 会话目标 ID（群号 / 对方 ID，含平台前缀） | `qq:123456` / `fs:oc_xxx` |
| `${session_type}` | 会话类型 | `group` / `friend` / `panel`（面板试聊）/ `global`（无会话请求） |

例如让网关按会话区分请求与缓存：

```
X-OpenCode-Session: AniaBot-${session}
X-AniaBot-Session: ${session_type}-${session_id}
```

占位符区分大小写；未识别的 `${…}` 会原样下发，启动日志会给出告警。
:::

::: tip 关于 API 格式
三种格式的对话能力（工具调用、流式回复、token 统计、备用模型切换）行为一致。差异说明：

- `anthropic`：深度思考（`thinking.mode`）映射为 `budget_tokens`，思考块会随历史持久化并在多轮中原样回传；未开启思考时按模型 API 默认采样参数请求
- `responses`：与 `chat_completions` 行为一致，按模型 API 默认采样参数请求
- 上下文压缩器（`plugin.ai_chat_bot.compressor.api_format`）、备用模型（`plugin.ai_chat_bot.fallback.api_format`）可独立选择格式，留空跟随主模型；子代理与 Agent 团队成员固定跟随主模型格式
:::

### 会话管理

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.session.max_idle_minutes` | `120` | 闲置会话回收时间（分钟），超过未活动的会话被从内存淘汰；`0` 表示不按闲置淘汰 |
| `plugin.ai_chat_bot.session.max_sessions` | `128` | 最大驻留内存的会话数，超出时淘汰最久未活动的会话；`0` 表示不限制 |

淘汰只释放内存对象，对话历史已持久化，下次发言自动重建并回放。注意：会话内通过 `mcp_load` 动态加载的工具会随淘汰失效（等同重启），再次对话时需重新加载。

### 模型参数

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.max_context_tokens` | `128000` | 上下文 token 预算，超过 80% 自动压缩历史 |
| `plugin.ai_chat_bot.max_iterations` | `0` | 单次回复中工具调用循环的轮数上限；`0` 表示**不限制**（由重复调用提醒与无进展看门狗兜底，用户可用 `/stop` 停止）。设为正数时保留旧行为：到达上限后强制一轮无工具收尾。旧版本升级上来的库若已有值 100，会继续按 100 生效，可手动改为 `0` |
| `plugin.ai_chat_bot.thinking.enable` | `false` | 深度思考开关 |
| `plugin.ai_chat_bot.thinking.mode` | `auto` | `none` / `low` / `medium` / `high` / `auto` |
| `plugin.ai_chat_bot.prompt` | 内置场景化 system prompt，按工具场景选择并说明异常处理方式（完整默认值见 `bot/plugins/pluginaichat/config.go` 的 `defaultPrompt`） | 系统提示词（system prompt） |

采样参数（温度 / Top P / Top K / 最大输出 token）不再单独配置，统一使用模型 API 的默认值（anthropic 格式未指定 `max_tokens` 时按 8192 下发）。

::: tip 按群/按人定制人格（保存后立即生效，无需重启）
在面板的「文件编辑 → Prompt 覆盖」页（配置键 `files.prompt_json`，原 `aniabot.prompt.json`），可为特定群聊或好友覆盖 system prompt：

```json
{
  "groups": { "qq:123456": "你是这个群的管理助手..." },
  "friends": { "qq:7891011": "你是我的私人秘书..." }
}
```
:::

### Skill 系统

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.skills_dir` | `./skills` | Skill 目录（内置技能会物化到该目录下的 `.builtin`） |
| `plugin.ai_chat_bot.skills` | `[]` | 指定加载的外置 skill 名称，空 = 加载全部；内置 skill 始终加载 |
| `plugin.ai_chat_bot.skills_disabled` | `[]` | 被禁用的外置 skill（面板「技能管理」页开关维护）：禁用后描述不进入上下文、不可被 `skill_read` 读取；内置 skill 不可禁用 |
| `plugin.ai_chat_bot.skill_tool.enable` | `false` | 启用 AI Skill 管理工具（`skill_list` / `skill_install` / `skill_remove`），允许 AI 用内置 `web` 技能联网搜索技能资源后自行下载安装（zip 链接 / GitHub 仓库 / SKILL.md 直链），或直接撰写 SKILL.md 内容创建技能，安装后热重载立即生效 |

常驻的 `skill_reload` 工具（无需开关）用于 AI 直接编辑本地 skill 文件（如经 `bash`）后刷新缓存——面板/管理工具的安装删除会自动热重载，绕过管理器直接改文件则需调用它刷新。

内置 `web` 技能随二进制发布、不可删除/禁用，自带 `webctl.py` CLI：

```bash
python3 "<webctl.py 绝对路径>" providers                     # 查看哪些平台已配置 Key
python3 "<webctl.py 绝对路径>" search "查询词" [--count 8] [--content] [--<平台>]
python3 "<webctl.py 绝对路径>" fetch  "https://example.com/article" [--<平台>]
```

支持 DeepSeek、Tavily、Exa、Firecrawl、Jina AI 五个平台，分别读取环境变量 `DEEPSEEK_API_KEY` / `TAVILY_API_KEY` / `EXA_API_KEY` / `FIRECRAWL_API_KEY` / `JINA_API_KEY`（可在运行 AniaBot 的环境中配置，或在面板 bash 工具的「环境变量」中追加）。不指定 `--<平台>` 时脚本会自动检测已配置的 Key，按 Tavily → Exa → Firecrawl → Jina AI → DeepSeek 的顺序选择第一个可用平台；可用 `WEB_SEARCH_PROVIDER=<平台名>` 指定自动选择的优先平台。还需开启 `plugin.ai_chat_bot.bash.enable`。后续可在 CLI 的 `PROVIDERS` 注册表中扩展其他平台。

> CLI 本身不做输出截断/分页，搜索与抓取结果完整返回，长内容的展示与上下文控制由框架层的工具输出机制处理。
>
> 官方镜像已预装 Python 3，容器部署无需额外安装即可使用该技能；自行构建的精简镜像请确保存在 `python3`。

### OCR 备用识图

主模型不支持多模态时，可配置一个备用视觉模型把图片转述为文字：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.ocr.enable` | `false` | 是否启用 OCR 备用识图 |
| `plugin.ai_chat_bot.ocr.base_url` | `https://api.siliconflow.cn/v1` | 视觉模型 API 地址 |
| `plugin.ai_chat_bot.ocr.api_key` | 空 | API 密钥 |
| `plugin.ai_chat_bot.ocr.model` | `Qwen/Qwen3-VL-8B-Instruct` | 视觉模型名称 |
| `plugin.ai_chat_bot.ocr.temperature` | `0.6` | 采样温度 |
| `plugin.ai_chat_bot.ocr.top_p` | `0.95` | 核采样 |
| `plugin.ai_chat_bot.ocr.top_k` | `20` | Top-K 采样 |
| `plugin.ai_chat_bot.ocr.max_token` | `600` | 单次描述最大 token |
| `plugin.ai_chat_bot.ocr.prompt` | `你负责将看到的图片用markdown格式描述出来，不要有无关的其他对话` | 图片描述提示词 |

### 高危工具（默认关闭）

::: danger 安全提醒
以下工具允许 AI 直接操作宿主机，存在风险，**默认全部关闭**，请确认环境隔离后再开启。
:::

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.bash.enable` | `false` | 允许 AI 在宿主机执行 shell 命令 |
| `plugin.ai_chat_bot.bash.shell` | 空 | 命令解释器，留空使用系统默认（Linux/macOS 为 `sh`，Windows 为 `cmd`），可填 `/bin/bash`、`/bin/ash` 等 |
| `plugin.ai_chat_bot.bash.env` | `[]` | 环境变量，如 `["HOME=/root"]` |
| `plugin.ai_chat_bot.bash.whitelist` | `[]` | 命中这些正则的命令直接放行；黑白名单都不命中（含均未配置）时经工具审批确认后执行 |
| `plugin.ai_chat_bot.bash.blacklist` | `["config(\\.dev)?\\.(yaml|yml|json)", "^mkfs", "^shutdown", "^reboot"]` | 匹配这些正则的命令被禁止（优先于白名单） |
| `plugin.ai_chat_bot.bash.timeout_sec` | `300` | 单条命令最长执行时间（秒），超时终止并提示 |
| `plugin.ai_chat_bot.local_image.enable` | `false` | 允许 AI 读取宿主机本地图片 |
| `plugin.ai_chat_bot.computer_use.enable` | `false` | 电脑操作工具：AI 可截图查看宿主机屏幕并控制鼠标键盘（`screenshot` / `mouse_click` / `mousemove` / `mouse_scroll` / `keyboard_type` / `keyboard_press` / `active_window` / `list_windows`）；仅支持 Windows 宿主机。可把 `mouse_click` 等加入 `approval.tools` 实现每次操作人工确认，所有操作写入操作审计日志 |
| `plugin.ai_chat_bot.computer_use.max_width` | `1280` | 截图最大宽度（像素），超出时等比缩小以节省 token，`0` 表示不缩放 |

### 工具结果长度治理（tool_result）

所有工具回填给 AI 的结果都经过同一道长度治理：成功结果超过内联上限时，完整内容写入会话临时文件，AI 收到「预览 + handle」并可用 `read_tool_output` 按需读取；落盘失败、功能关闭或错误结果则退化为头尾截断。默认落盘目录为 `./data/tool-outputs`（Docker 中位于 `./data` 挂载卷内），文件默认保留 24 小时。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.tool_result.enable` | `true` | 超长工具结果落盘；关闭后超长结果直接头尾截断（仍防上下文爆炸，但不保留完整内容） |
| `plugin.ai_chat_bot.tool_result.max_inline_runes` | `16000` | 内联字符上限（rune），超过则落盘/截断；建议 8000~30000 |
| `plugin.ai_chat_bot.tool_result.preview_runes` | `4000` | 落盘后回填的预览总长度（头 3/4 + 尾 1/4），另加固定读取提示 |
| `plugin.ai_chat_bot.tool_result.dir` | 空 | 落盘目录；留空使用 `./data/tool-outputs`，创建失败自动回退系统临时目录 |
| `plugin.ai_chat_bot.tool_result.max_file_mb` | `16` | 单个落盘文件体积上限，超出时文件内保留头尾并标注省略 |
| `plugin.ai_chat_bot.tool_result.retention_hours` | `24` | 落盘文件保留时长，过期由后台清理删除 |
| `plugin.ai_chat_bot.tool_result.max_total_mb` | `512` | 落盘目录总容量上限，超出时优先删除最旧文件 |

### 任务清单（todo）

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.todo.enable` | `true` | 启用后 AI 可用 `todo_write` 维护当前会话的任务清单（内存态），复杂多步任务逐项推进；有未完成项时后续对话自动注入提醒 |

### 工具审批（approval）

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.approval.enable` | `false` | 启用后下列工具执行前需人工确认（请求发送者或管理员回复「允许/拒绝」）；同时作为 bash 未列名命令的审批通道（关闭时 bash 未列名命令默认放行，只认黑名单）。配置修改类工具（`config_set`/`config_file_set`）恒需管理员审批（提示私聊发给管理员），与此开关无关 |
| `plugin.ai_chat_bot.approval.tools` | `file` | 需审批的工具名（逗号分隔）；bash 有命令级黑白名单 + 审批三段式，无需列入；配置修改类工具恒需管理员审批，无需列入。启用电脑操作工具后建议把 `mouse_click`、`keyboard_type` 等列入，实现每次操作人工确认 |
| `plugin.ai_chat_bot.approval.timeout_sec` | `120` | 审批超时（秒），超时无回复自动拒绝；范围 10~240 |

### AI 钩子（hooks）

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.hooks.enable` | `false` | 启用后按 `files.hooks_json`（面板「配置管理 → 扩展配置」编辑）在会话事件上执行 shell 命令；钩子在宿主机执行，请仅配置可信命令 |
| `plugin.ai_chat_bot.hooks.timeout_sec` | `10` | 单个钩子默认超时（秒），可在 JSON 中按条覆盖，上限 60 |

钩子事件：`SessionStart` / `UserPromptSubmit` / `PreToolUse` / `PostToolUse` / `Stop` / `SubagentStop` / `PreCompact`；其中 `UserPromptSubmit` 与 `PreToolUse` 可阻断（退出码 2）。`PreToolUse` 挂在高频工具上会按轮放大延迟，请谨慎配置。语义详见 [AI 引擎（三）](/internals/agent-tools#钩子系统-hooks)。

### AI 定时任务（clock）

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.clock.enable` | `true` | 启用后 AI 可自主创建定时任务 |
| `plugin.ai_chat_bot.clock.default_timeout_sec` | `120` | 单次触发默认超时（秒）；`0` 表示不限制（仅 `skip_output`、取消与进程关闭可停） |

与框架的 `StartCron` 静态任务不同，clock 任务由 AI / 用户**动态创建**、持久化保存、重启不丢。执行日志全量保留（不滚动淘汰），可在面板「AI 定时任务」页查看、导出或清除。详见 [AI 对话插件](/guide/builtin-plugins#ai-对话插件)。

### AI 主动互动（proactive）

让 AI 在冷场或有未说完的事时主动开口。与定时任务「到点必发」不同，主动互动只是一条**意图**：需要 SQL 持久化后端（意图存于 `ania_intention` 表），到点后还要过闸门（免打扰、每日上限、最小间隔、现场是否已活跃），AI 也可以在执行时用 `skip_output` 放弃。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.proactive.enable` | `false` | 总开关；开启后还需按会话启用（下方白名单，或管理员在会话内发送 `/proactive on`） |
| `plugin.ai_chat_bot.proactive.activity` | `50` | 活跃度滑条（`0`~`100`，从「冷淡」到「活跃」）：控制冷场阈值、发言最小间隔、单会话/全局每日上限与冷却。`50` 为「均衡」，与旧版默认值一致；会话里发 `/proactive` 可查看换算后的数值 |
| `plugin.ai_chat_bot.proactive.scopes` | 空 | 启用会话白名单，每行一个 `g:会话ID` / `f:用户ID`；`/proactive on|off` 直接改写这里（群聊需先 @ 机器人） |
| `plugin.ai_chat_bot.proactive.quiet_hours` | `23:00-08:00` | 免打扰时段（支持跨午夜），时段内的意图顺延到结束，撑不过有效期则作废；留空不限制 |
| `plugin.ai_chat_bot.proactive.timeout_sec` | `120` | 单次生成超时（秒） |
| `plugin.ai_chat_bot.proactive.max_context_messages` | `30` | 每会话保留的现场消息条数（作为主动开口时的参考） |

活跃度的 5 个档位（`0` / `25` / `50` / `75` / `100`）分别为冷淡、克制、均衡、活跃、话痨，中间取值在相邻档位之间线性插值。旧的逐项节奏配置（`idle_minutes`、`min_gap_minutes`、`daily_limit`、`global_daily_limit`、`expire_minutes`、`outcome_minutes`、`cooldown_minutes`、`strike_limit`）已并入活跃度，留在数据库里不再生效。

AI 也可以用 `proactive_create` / `proactive_list` / `proactive_cancel` 自行预约与取消意图（只能作用于当前会话）。`/proactive log` 可查看每次「说了什么、为什么没说」。详见 [AI 对话插件](/guide/builtin-plugins#主动互动proactive)。

### AI 长期记忆（memory）

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.memory.enable` | `true` | 启用后 AI 可通过 `memory_save` / `memory_search` / `memory_forget` 工具管理长期记忆 |
| `plugin.ai_chat_bot.memory.max_entries` | `200` | 单个会话（群/好友）的记忆条数上限 |

记忆按群聊 / 好友隔离、持久化保存、重启不丢。详见 [AI 对话插件](/guide/builtin-plugins#ai-对话插件)。

### AI 回合与请求保护（turn / llm）

AI 回复不再有"5 分钟一刀切"的总超时：框架的 `bot.msg_event_timeout_sec` 只管消息入口，IM 回合由后台会话运行器执行（消息入队后入口立即返回，同一会话串行、跨会话受 `rate_limit` 限制）。回合自身的保护分三级：软截止只提醒、硬截止才取消、看门狗负责死循环。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.turn.soft_timeout_sec` | `600` | 软截止（秒）：到达后向模型注入一次「收尾或转后台」提醒，**不取消**回合；主会话的提醒点名 `task_handoff`，没有该工具的会话用通用收尾措辞；`0` 关闭 |
| `plugin.ai_chat_bot.turn.hard_timeout_sec` | `14400` | 硬截止（秒）：最终兜底，超时取消当前回合并向用户说明原因；`0` 表示不限制（仅 `/stop` 与进程关闭可停）。默认 4 小时 |
| `plugin.ai_chat_bot.turn.progress_reminder_after` | `6` | 同一回合内工具轮数达到该值时提醒模型「可把独立部分交给 `subagent_run`」；子代理自身、主动互动、面板试聊等没有该工具的会话改用通用收尾提醒；`0` 关闭 |
| `plugin.ai_chat_bot.turn.repeat_tool_warn` | `3,5,8` | 相同工具 + 相同参数连续重复达到这些次数时各提醒一次「换方案/收尾」；留空关闭 |
| `plugin.ai_chat_bot.turn.no_progress_limit` | `12` | 相同工具 + 相同参数连续重复达到该次数时**终止回合**并回报原因（防死循环烧 token）；`0` 表示只提醒不终止 |
| `plugin.ai_chat_bot.llm.request_timeout_sec` | `600` | 单次 LLM HTTP 请求（含流式）的总超时（秒），每次重试/备用模型切换独立计时；超时按可重试错误处理；`0` 不限制（不推荐） |
| `plugin.ai_chat_bot.llm.stream_idle_timeout_sec` | `120` | 流式响应超过该时长没有新内容时中断本次请求并重试，防止上游半挂；`0` 不限制 |

工具结果还会在**单个请求内部**兜底：当某一步的 prompt token 超过上下文窗口的 85% 时，较旧的大工具结果会被裁剪为头尾摘要（保留最近 6 条消息与 tool_call 配对），避免长工具循环把窗口撑爆。这是窗口级压缩之外的回合内保护，无独立配置项。

### AI 子代理（subagent）

子代理默认启用：AI 通过 `subagent_run` 把复杂/耗时的子任务委派给一次性子代理执行。子代理以全新上下文运行（看不到当前对话，任务描述必须自包含）、拥有与主 AI 一致的工具能力，但**不能再委派子代理**（深度固定为 1，没有对应配置项）。委派是**异步**的：工具立即返回任务 ID，子代理在后台执行，完成后结果作为一条消息回到会话并触发主 AI 继续处理。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.subagent.enable` | `true` | 是否启用子代理；关闭后不注册 `subagent_run/list/followup/send/cancel`、`task_handoff` 与 `workflow_run` 工具，主 AI 无法委派 |
| `plugin.ai_chat_bot.subagent.default_timeout_sec` | `0` | 子代理单次执行默认超时（秒）；`0`（默认）表示不限制，由 token 配额与 `/stop` 兜底。**不再跟随** `bot.msg_event_timeout_sec` |
| `plugin.ai_chat_bot.subagent.max_timeout_sec` | `0` | 模型单次调用 `timeout_sec` 的业务上限（秒）；`0` 表示不限制 |
| `plugin.ai_chat_bot.subagent.max_concurrent_per_session` | `4` | 同一会话同时运行的后台子代理上限，超出时直接拒绝并提示（不静默排队） |
| `plugin.ai_chat_bot.subagent.max_concurrent_global` | `8` | 所有会话合计的后台子代理上限，与对话回合的 `rate_limit` **分开计算**，后台任务不挤占正常对话 |
| `plugin.ai_chat_bot.subagent.result_inline_runes` | `8000` | 异步子代理结果的内联上限（字符）；超过时完整结果落盘为会话私有文件，主 AI 收到摘要 + handle，可用 `read_tool_output` 按需读取；`0` 不限制 |
| `plugin.ai_chat_bot.subagent.finished_ttl_min` | `30` | 子代理/团队成员完成后的追问窗口（分钟）；窗口内可用 `subagent_followup` 基于原任务与原结果继续追问；`0` 表示完成后立即丢弃、不可追问 |
| `plugin.ai_chat_bot.subagent.max_followups_per_task` | `3` | 同一个原始任务最多可追问的次数（按追问链根任务统计），防止对同一任务无限续问；`0` 表示不限制 |

执行参数全部跟随主模型：模型与 API 格式、生成参数（深度思考等）取「AI 对话 · 模型」配置，工具轮数与 `max_iterations` 一致。若父回合确实带硬截止，子代理超时会收缩到父回合剩余预算（预留 30 秒收尾，最少 10 秒），保证以工具结果优雅返回。

子代理 2.0：`subagent_run` 可传 `name`（1~32 位、小写字母开头，只含小写字母/数字/连字符，同一会话运行中不可重名）便于引用；`subagent_send(id 或名字, message)` 给运行中的子代理追加指令（它在下一个 LLM 请求前以 `[追加指令]` 注入，不打断当前工具批），`subagent_cancel` 与 `/stop <ID 或名字>` 支持 ID 或名字。完成通知首行是结构化的 `【子代理执行完成】状态=completed`（失败/超时为 `状态=failed` / `状态=timeout`），并附任务 ID 与名称；被 `/stop` 取消的不回灌。完成后在 `subagent.finished_ttl_min` 内可 `subagent_followup(id, message, timeout_sec?)`（也可直接 `subagent_send`）基于原任务与上一轮结果继续追问，`subagent_list(include_finished=true)` 可查看可追问条目与剩余时间；追问任务行类型为 `followup` 且 `parent_id` 指向原任务。`#新对话` 与面板清空上下文会丢弃追问窗口。详见 [AI 对话插件](/guide/builtin-plugins#ai-子代理-subagent)。

### AI 任务记录与后台接管（task）

后台子代理与交接任务、追问、Agent 团队运行与团队成员、工作流与团队任务板都会在 SQL 表 `ania_agent_task` 里落一条任务记录（状态、结果、停止原因、token、时间戳；团队/子代理记录另含任务指令、耗时与工具调用步骤），用于 `/tasks` 查看与重启后恢复。普通回合不再写入任务表（完整过程由 Query 日志记录，`/tasks` 的「最近回合」只保留本进程最近几条摘要）；进程启动时会把上次遗留的"运行中"后台任务标记为 `interrupted`；用户发送 `/resume <任务ID>` 可把本会话被中断的子代理/交接任务重新入队，由主 AI 带着会话历史继续。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.task.retention_days` | `7` | 已结束任务记录的保留天数，后台每 6 小时清理一次；`0` 表示不清理 |

任务表建不起来（SQL 探测/建表失败）时降级为不持久化，`/tasks` 仍可看内存中运行中的子代理与最近回合，不影响对话。面板「AI 运行记录 → 后台任务」可按当前筛选条件导出完整任务记录（JSON）或清除已结束记录（运行中、排队中的任务保留）；任务指令、结果、错误与工具调用参数/结果都完整保存、不截断。会话内命令：`/tasks` 查看本会话运行中/最近后台任务与最近回合，`/stop` 取消当前回合并清空该会话排队消息，`/stop <任务ID>` 只取消指定后台子代理，`/resume <任务ID>` 恢复被中断任务（仅限本会话、仅 `interrupted` 状态）；`#新对话` 会先停止本会话运行中的子代理/工作流与团队运行，并暂停进行中的长任务目标（可用 `/goal resume` 恢复），再清空上下文。<br>
`task_handoff` 工具（`subagent.enable=true` 时注册）用于「优雅收口」：软截止提醒会引导模型把「已完成摘要 + 剩余工作 + 验收标准」交给后台子代理继续，当前回合立即结束，完成后结果回到会话。

### 长任务目标（goal）

跨回合自动续跑的长目标：AI 用 `goal_create` 登记一个需要多轮推进的目标（迁移、持续调研、多阶段改造等），之后每个回合正常结束、且会话没有排队消息与运行中的子代理时，运行器会自动开启下一轮继续推进，直到目标完成、被阻塞或达到轮数上限。单轮可完成的任务不要建目标。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.goal.enable` | `true` | 是否启用目标续跑；关闭后不注册 `goal_create`/`goal_update`/`goal_status` 工具，也不会续跑 |
| `plugin.ai_chat_bot.goal.max_rounds` | `64` | 单个目标默认最多自动续跑的轮数（AI 建目标时可传 `max_rounds` 覆盖，硬上限 500）；达到后目标自动标记为 `blocked`（原因 `round-limit`）并通知会话 |

目标状态存在 SQL 表 `ania_agent_goal`（每个会话同一时刻最多一个目标），只在 SQL 持久化可用时启用；建表失败时目标功能自动降级关闭。工具与命令：

- AI 侧：`goal_create(objective, max_rounds?)` / `goal_update(action=complete|blocked|pause|resume|clear, reason?, evidence?)` / `goal_status`。
- 用户侧：`/goal`（查看状态）、`/goal pause`、`/goal resume`、`/goal clear`（群聊需 @ 机器人）。
- `/stop` 会暂停当前目标，避免被自动续跑立刻顶回来；用户显式 `/goal resume` 后才继续。
- **进程重启后目标保持 active 但不会自动续跑**（续跑武装状态只存在进程内，避免升级重启后自动烧 token），需要用户发 `/goal resume` 重新开启。
- `blocked` 语义做了简化：AI 调用 `goal_update action=blocked` 并说明原因即可停止续跑，没有「同一阻塞条件连续多轮」之类的额外门槛。
- 计划模式下 `goal_create` / `goal_update` 会被阻断，`goal_status` 放行。

### AI 工作流（workflow）

`workflow_run` 把一个复杂任务拆成 1~8 个有依赖关系的步骤（DAG），交给多个子代理按依赖顺序**并行**执行，全部结束后把「每步状态 + 结果摘要」回灌当前会话并唤醒主 AI。没有独立配置项，仅在 `plugin.ai_chat_bot.subagent.enable=true` 时注册（步骤执行的就是后台子代理）。

- 参数：`steps`（每步 `id` / `task` / `depends_on`）；步骤 ID 1~32 位字母/数字/下划线/连字符且唯一；依赖必须存在且无环；`concurrency` 为同时执行的步骤数（1~4，默认 2），`goal` 为整体目标（可选，作为每步背景上下文）。
- 后台执行、立即返回任务 ID；不要等待或轮询。单步失败时其后续依赖步骤标记为 `skipped`，无关分支继续执行。
- 工作流以任务类型 `workflow` 记入后台任务表，`/stop` 可取消，计划模式阻断。

### 团队任务板（team_task）

AI 用 `team_task_create` / `team_task_list` / `team_task_claim` / `team_task_complete` 维护一份**会话级**的持久任务板，把多步骤工作拆成可认领的任务（含 `blocked_by` 依赖与建议性的 `write_scopes` 写作用域），适合多人/多代理分工协作。同样没有独立配置项，需要 SQL 持久化（复用任务表 `ania_agent_task`，任务类型 `team_task`）。

- 任务在依赖未全部完成前不能认领；完成一个任务会返回因此解除阻塞的后续任务 ID。
- `write_scopes` 只记录并在任务板展示，用于提醒各成员避免改动冲突，**不做强制文件锁**。
- 每个会话最多同时存在 20 个未完成任务；列表默认只看未完成，`include_completed=true` 可连同已完成一起列出。
- 计划模式阻断 create / claim / complete，`team_task_list` 放行。

### AI 知识库（knowledge）

知识库让 AI 把完整资料（文章、URL 正文等）存入会话库或全局库，并在对话中按需检索引用：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.kb.enable` | `true` | 启用后 AI 可通过 `kb_add` / `kb_search` 工具管理知识库 |
| `plugin.ai_chat_bot.kb.max_docs` | `500` | 单个作用域（会话库 / 全局库）的文档条数上限 |
| `plugin.ai_chat_bot.kb.auto_inject` | `true` | 每次对话前自动按关键词检索相关文档并注入上下文（不走向量，避免每条消息产生 embedding 成本） |
| `plugin.ai_chat_bot.kb.embedding.enable` | `false` | 启用向量检索：入库时计算语义向量，检索时与关键词混合打分；provider 不支持时自动退回纯关键词 |
| `plugin.ai_chat_bot.kb.embedding.base_url` | 空 | Embedding API 地址，留空使用主模型 Base URL（主模型无 embedding 接口时可填 `https://api.jina.ai/v1` 等） |
| `plugin.ai_chat_bot.kb.embedding.api_key` | 空 | Embedding API 密钥，留空使用主模型 API Key（用 Jina 时可填 Jina AI Token） |
| `plugin.ai_chat_bot.kb.embedding.model` | `jina-embeddings-v3` | Embedding 模型，如 `text-embedding-3-small`、`BAAI/bge-large-zh-v1.5` |

长文档按 600 字符一块、60 字符重叠切片入库，检索命中块而非整篇，避免无关内容占用上下文。详见 [AI 对话插件](/guide/builtin-plugins#ai-对话插件)。

### Agent 团队（team）

多代理编排，默认启用、无独立配置项：主 AI 可组建团队，把子任务派发给多个带角色描述的成员代理**并行执行**，全部完成后汇总结果；团队定义可在会话内保存复用，也可在 Web 面板「Agent 团队」页管理。

每个成员复用子代理执行路径（独立一次性上下文），模型与执行参数同样跟随主模型（见上一节「AI 子代理」），**不能递归组建团队**；单次最多并行 5 个成员，成员结果完整汇总后回填（超过统一内联上限时落盘为预览 + handle）。每次 `team_run` 与每个成员都会登记到后台任务表（`team_run` / `team_member`），面板「AI 运行记录 → 后台任务」点击行可查看成员产出与工具调用步骤。详见 [AI 对话插件](/guide/builtin-plugins#ai-对话插件)。

### 每日 Token 配额（quota）

按「每会话每日」与「全局每日」两个维度限制 AI 消耗（含主对话、子代理、定时任务）：

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.quota.enable` | `false` | 启用每日配额限制 |
| `plugin.ai_chat_bot.quota.daily_tokens` | `0` | 每会话每日 token 上限；`0` 不限制，超出后该会话当日 AI 请求被拒绝 |
| `plugin.ai_chat_bot.quota.global_daily_tokens` | `0` | 全局每日 token 上限；`0` 不限制，所有会话合计超限后全部拒绝 |

计数按天持久化（键带日期天然过期），重启不丢；未设置上限时仍会记录用量，供面板「Token 用量 → 配额限制」展示。

### Query 日志（query_log）

Query 日志默认开启且无独立配置项，在面板记录每次 AI 回复的完整执行过程。日志全量保留（不做容量淘汰；工具调用明细记录的是统一长度治理后的结果文本，超长结果以预览 + handle 落盘，完整内容可在对话中由 AI 用 `read_tool_output` 读取），由管理员在「AI 运行记录 → 对话记录」页签按当前筛选条件**导出**（JSON）或**清除**；前端展示工具结果超过 1000 字符时默认折叠，点击可展开。

每条日志包含：触发会话、发送者、用户输入、LLM 轮数、工具调用明细（名称/参数/结果/耗时）、token 用量与最终回复，状态区分 `running` / `success` / `skipped`（主动互动中 AI 判断无需发言）/ `stopped` / `timeout` / `error`。普通对话回合还会记录**停止原因** `stop_reason`（`completed` 正常完成 / `aborted` 中止 / `max_tokens` 达到输出上限 / `error` 出错 / `watchdog` 循环保护终止 / `timeout` 超时 / `user_stop` 用户停止）；升级前的记录还可能带**任务 ID** `task_id`（关联当时的后台任务表 `ania_agent_task`，新版本普通回合已不再写任务表，因此新记录留空）。主动互动与面板试聊不填这两项。两者随 Query 日志 API 返回、导出 JSON 时也会带出，面板列表（异常停止原因）与详情（停止原因、关联任务跳转）均已展示；从后台任务页签跳转时可用 `task_id` 过滤。运行中插话会以 `【处理中插话】` 段落追加在用户输入之后（保留发送者信息，关键词筛选可命中）。子代理完成等后台消息触发的回合没有人类发送者，`senders` 会回退为目标会话 ID（群号 / 好友号），面板不会显示 `qq:0`。面板「AI 运行记录 → 对话记录」页签可筛选查看；主动互动的执行（来源标记为「主动互动」）也会记录在这里，以触发说明替代用户输入。

### 流式回复（stream）

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.stream.enable` | `true` | 平台支持「先发后改」时（飞书卡片 / Telegram / Discord 消息实时更新）逐字展示回复：全程只维持一条消息，工具轮的中间文本先展示、随后被下一轮文本整体覆盖，最终留下最后一轮的回复；不支持或出错时自动退化为一次性回复（只发最终回复，此时按 `|||` 分隔符拆分生效）。流式生效时只有一条消息，`|||` 显示为换行而不是拆成多条 |

### 回复拆分（reply）

回复可以按 `|||` 分隔符拆成多条消息发送：AI 在回复中用 `|||` 表示「下一条消息从这里开始」，始终生效，没有开关。代码块（``` 围栏）内的 `|||` 视为正文，不会被拆开；群聊拆分超过 3 条时改为一条合并转发消息（仅平台支持时，如 QQ），私聊仍逐条发送；只作用于非流式发送（平台不支持流式、流式已关闭或已退化时），流式生效时仍是单条消息，`|||` 显示为换行；也只发送最终回复，工具轮的中间文本不发送。空行只是普通换行，不再触发拆分。

### 重试、备用模型与压缩器

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.retry.max_attempts` | `3` | 应用层最大尝试次数；`0` 或 `1` 不重试。429 / 5xx / 网络错误时指数退避重试（SDK 已内置 429/5xx 重试，此为补充层） |
| `plugin.ai_chat_bot.retry.base_delay_sec` | `2` | 退避基准（秒），每次重试等待 `基准×2^n` 秒并带随机抖动，上限 30 秒 |
| `plugin.ai_chat_bot.fallback.base_url` | 空 | 备用模型 Base URL，留空使用主模型配置 |
| `plugin.ai_chat_bot.fallback.api_key` | 空 | 备用模型 API Key，留空使用主模型配置 |
| `plugin.ai_chat_bot.fallback.model` | 空 | 备用模型；主模型重试耗尽或遇到不可重试错误时自动切换重试一次（流式已输出首字节后不切换，避免重复输出） |
| `plugin.ai_chat_bot.fallback.api_format` | 空 | 备用模型 API 格式，留空跟随主模型 |
| `plugin.ai_chat_bot.compressor.base_url` | 空 | 上下文压缩器 Base URL，留空使用主模型 |
| `plugin.ai_chat_bot.compressor.api_key` | 空 | 上下文压缩器 API Key |
| `plugin.ai_chat_bot.compressor.model` | 空 | 压缩器模型，建议填更便宜的模型降低历史压缩成本 |
| `plugin.ai_chat_bot.compressor.api_format` | 空 | 压缩器 API 格式，留空跟随主模型 |

## plugin.interceptor —— 请求拦截插件

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.interceptor.enable` | `false` | 是否启用请求拦截，关闭时放行全部消息 |
| `plugin.interceptor.mode` | `blacklist` | 名单模式：`blacklist` 名单内屏蔽 / `whitelist` 仅名单内放行 |
| `plugin.interceptor.platforms` | 全选 | 可用平台（多选）：仅勾选平台进入名单判定，未勾选的平台直接拦截；单独屏蔽某平台时取消勾选它 |
| `plugin.interceptor.groups` | `[]` | 群 ID 名单，每行一个（QQ 为 `qq:群号`，其他平台为带前缀的群 ID，如 `fs:oc_xxx`） |
| `plugin.interceptor.friends` | `[]` | 用户 ID 名单，每行一个（QQ 为 `qq:QQ号`，其他平台带前缀），对私聊及群聊消息发送者均生效 |

被拦截的会话消息不再传播到后续插件（AI 对话插件收不到，不产生 AI 请求）。

::: warning `whitelist` 模式下的放行逻辑
群聊消息必须同时满足「群号在 `groups` 名单」且「发送者 QQ 在 `friends` 名单」才会放行；只填 `groups` 不会放行该群内其他成员的消息。`whitelist` 模式下名单留空会拦截所有会话。
:::

详见 [请求拦截插件](/guide/builtin-plugins#请求拦截插件)。

## plugin.repeat —— 复读机插件

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.repeat.enable` | `true` | 是否启用复读机，关闭后不再自动跟读；`/close repeat`、`/enable repeat` 命令会同步写回该键，重启后保持 |
| `plugin.repeat.trigger_count` | `3` | 同一条消息连续出现多少条时跟读一次；小于 `2` 按 `2` 处理 |

配置改动重启后生效。详见 [复读机插件](/guide/builtin-plugins#复读机插件)。

## plugin.dailyNews —— 每日新闻插件

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.dailyNews.api` | `https://60s.viki.moe/v2/60s?encoding=image-proxy` | 新闻图 API |
| `plugin.dailyNews.cron` | `0 18 * * *` | cron 表达式，默认每天 18:00 触发 |
| `plugin.dailyNews.groups` | `[qq:123456, qq:7891011]` | 接收推送的群 ID 列表（QQ 为 `qq:群号`，其他平台带前缀） |

## files.mcp_json —— MCP 服务定义

配置键 `files.mcp_json`（面板「文件编辑 → MCP 服务器」页，原 `aniabot.mcp.json`）定义 AI 可用的 MCP Server，内容为 JSON，支持 stdio / SSE / Streamable HTTP 三种传输：

```json
{
  "servers": [
    {
      "name": "my-server",
      "transport": "stdio",
      "command": "python",
      "args": ["-m", "mcp_server"],
      "env": { "API_KEY": "xxx" },
      "timeout": 30
    },
    {
      "name": "remote-server",
      "transport": "sse",
      "endpoint": "http://localhost:3000",
      "headers": { "Authorization": "Bearer token123" },
      "timeout": 30
    }
  ]
}
```

MCP 工具默认采用两阶段懒加载：AI 先通过发现工具查看有哪些 MCP 能力，按需加载到当前会话，避免工具描述撑爆上下文。

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `plugin.ai_chat_bot.mcp.lazy_load` | `true` | MCP 工具懒加载：开启时按需发现/加载（`mcp_discover` / `mcp_load`），节省上下文；但会话内动态加载会改变 tools 列表，可能降低上游 prompt 缓存命中率。关闭后启动时全量注册所有 MCP 工具（工具列表恒定、缓存友好，但工具较多时上下文开销大） |
| `plugin.ai_chat_bot.mcp_tool.enable` | `false` | 启用 AI MCP 管理工具（`mcp_list` / `mcp_add` / `mcp_remove` / `mcp_reconnect`），允许 AI 自行添加/删除/重连/查看 MCP 服务器；添加/删除写入 `files.mcp_json` 持久化并即时热注册/注销生效 |

