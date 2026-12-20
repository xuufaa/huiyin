# 惠音（Huiyin）项目调研

> 调研日期：2026-12-20（UTC+8）
>
> 范围：阶段一，仅做项目、实现方式与许可证调研；本文不代表阶段二架构决策，也不授权开始业务实现。

## 1. 项目目标与已确定约束

惠音面向个人网站、工作室与小微企业，提供非公开、双向、多轮留言和轻量咨询/售后处理能力。它不是公开留言板、论坛或要求访客注册的客服 SaaS。既定方向是 Go 单二进制、SQLite、原生 HTML/CSS/JavaScript、Turnstile 服务端校验及 Telegram 管理；V1 以普通 Linux VPS、自助部署、数据易备份为目标。

以下要求来自项目需求，作为调研基线，不是本报告新作的决定：

- 留言编号与查询凭证分离。查询凭证固定为 12 位密码学安全随机字符，使用 A–Z、a–z、0–9 并排除易混字符；服务端只保存 Argon2id 哈希，明文只在提交成功时展示一次，不通过 Telegram 发送。
- 访客无需注册；查询、续聊均须同时提供留言编号和 12 位凭证。按 IP 与留言编号限频，并对连续失败锁定。
- Turnstile 必须在服务端验证；输入长度受限、输出转义、Webhook Secret 校验、日志脱敏、前端不含密钥。
- 通知/管理抽象为统一 Notifier；V1 Telegram Webhook 优先、长轮询作为回退；管理员 Telegram User ID 白名单。
- 默认 `default` 频道并可扩展，支持品牌配置、导出与归档清理；对外链只使用标准 HTTPS 和透明隐私说明，不做平台检测绕过或伪装跳转。

### 调研方法

- 使用 GitHub 仓库搜索覆盖关键词：`private guestbook`、`guestbook`、`telegram bot go`、`ticket system`、`lightweight ticket system sqlite go`、`go sqlite web turnstile` 与 `turnstile`。
- 对候选仓库使用 GitHub API 核验最近推送、归档状态、许可证 SPDX 标识和官方仓库地址；对源码和文档的结论以仓库 README、`go.mod`、LICENSE 和官方协议文档为依据。
- 只纳入与惠音至少有一个关键相似点、且能核验许可证或接口边界的项目。纯 Kubernetes 示例、演示留言簿、无许可证的旧仓库、纯命令行票务系统、外部验证码绕过项目或仅提供批量求解的项目不作为实现候选。
- 本报告不把搜索结果数量、Star 数、下载量或维护状态视为安全审计结论；缺少源码审计、许可证传递依赖检查或部署测试时，风险仍应另行评估。

## 2. 调研结论

本次核验的项目均只能作为局部参考，没有一个可以直接替代惠音的完整方案。最贴近领域的是 Remark42 的线程、通知和数据导出思路；Go Telegram Bot 可作为 Bot API 客户端候选；Memos 可用于观察 Go + SQLite（`modernc.org/sqlite`）项目的单机部署和数据目录做法。Mailform 展示的是表单转邮件，而不是持久化双向会话。FreeScout 的工单/会话工作流较成熟，但技术栈和部署规模不匹配。TicketD 的定位贴近，但维护历史太短且 SQLite 驱动依赖 CGO，当前证据不足以认定为成熟基础。现有 Go Turnstile 小库代码简单但多年没有代码推送，且实现有明显工程边界，不建议未经审查直接依赖。

在当前候选中，没有核验到一个同时满足“成熟、私密双向留言、Go 单二进制、SQLite、访客凭证查询、Telegram 管理”的项目。推荐借鉴成熟项目的局部交互和运维经验，惠音自身的数据模型与访问控制仍需阶段二设计。

## 3. 候选项目比较

维护状态是截至调研日读取 GitHub 仓库元数据中的最近推送时间和归档状态；这只是可观察信号，不等同于安全审计、质量保证或长期维护承诺。许可证名称以仓库许可证文件核对，另用 GitHub 元数据交叉检查。

| 方向 / 项目 | 核验到的维护与能力 | 可借鉴 | 不应直接套用 |
|---|---|---|---|
| **Private Guestbook — [Remark42](https://github.com/umputun/remark42)** | 非公开留言箱的邻近参照，而非严格意义的私密工单。自托管、轻量评论引擎，支持嵌套讨论、匿名/登录、管理员审核、Telegram/邮件通知、JSON 导出和单数据文件；仓库非归档，最近推送 2026-12-18。许可证：MIT，见 [LICENSE](https://github.com/umputun/remark42/blob/master/LICENSE)。 | 可参考回复串呈现、管理员审核/删除、回复通知和导出的用户体验。 | 评论系统围绕文章/公开讨论设计，不能视为凭编号和秘密凭证保护的双向私信；不要照搬用户体系、开放评论能力或假定数据文件具备加密/凭证哈希保护。 |
| **Contact Form — [Mailform](https://github.com/Feuerhamster/mailform)** | 自托管表单到邮件服务，使用 Express/TypeScript/Nodemailer；支持按 target 配置 SMTP、Origin/CORS 限制、速率限制、可选 API key 和 reCAPTCHA/hCaptcha。README 还记录了 JSON 请求与附件相关的问题及重写计划；非归档，最近推送 2026-02-07。许可证：Apache-2.0，见 [license.txt](https://github.com/Feuerhamster/mailform/blob/master/license.txt)。 | 可参考 target 级来源域限制、节流配置和服务端验证码的配置边界。 | 其主流程是发邮件，README 未描述持久化会话、访客凭证查询或 Telegram 闭环；验证码提供者不是 Turnstile。配置中的 SMTP/验证码密钥也不能转化为仓库硬编码密钥。 |
| **Telegram Bot Go — [go-telegram/bot](https://github.com/go-telegram/bot)** | Go Telegram Bot API 框架；README 说明零依赖，提供 `Start`、Webhook handler、`StartWebhook` 和 `WithWebhookSecretToken`。非归档，最近推送 2026-12-14。许可证：MIT，见 [LICENSE](https://github.com/go-telegram/bot/blob/main/LICENSE)。 | 可作为 Bot API 客户端候选，复用其更新处理、Webhook/长轮询接口和 Secret Token 配置能力；实际集成仍需自行做管理员白名单、消息与会话绑定、错误重试及脱敏。 | 框架不会替惠音保证 SQLite 事务、权限规则或可靠通知；不能把 Telegram 消息当数据库，也不能把查询凭证发到聊天中。Telegram 文本长度/格式与 API 发送限制需在实现阶段验证。 |
| **Go SQLite Web — [Memos](https://github.com/usememos/memos)** | Go 自托管笔记 Web 应用，支持私有/分享/公开内容；README 提供 Docker 与单目录备份方式。`go.mod` 明确列出 `modernc.org/sqlite`；非归档，最近推送 2026-12-19。许可证：MIT，见 [LICENSE](https://github.com/usememos/memos/blob/main/LICENSE)。 | 可参考 Go + SQLite 的目录/备份说明、单机部署，以及明确区分私有与分享内容的产品表达。 | 笔记和分享权限模型不是双向留言/工单权限模型。不能因其使用 SQLite 就假定事务、迁移、并发、备份锁定和恢复流程可直接复用；应单独验证本项目的 WAL 备份一致性。 |
| **Lightweight Ticket System — [TicketD](https://github.com/kubenest-cloud/ticketd)** | 自称 Go、单二进制、SQLite 的表单/工单系统，README 描述管理员 UI、表单类型和状态管理；`go.mod` 使用 `github.com/mattn/go-sqlite3`（CGO）。仓库非归档，最近推送 2026-01-11；仓库创建于 2026-01-09，维护历史很短，不能据此称为成熟项目。许可证：MIT，见 [LICENSE](https://github.com/kubenest-cloud/ticketd/blob/main/LICENSE)。 | 作为领域词汇和小型管理 UI 的早期参照，可观察其表单与状态边界。 | 尚无足够维护/使用证据，不推荐作为生产基础；CGO 与“优先无 CGO”目标不符。README 提供 `TICKETD_DISABLE_AUTH` 选项，不能照搬其默认配置为上线安全结论；未核验到 12 位凭证、Turnstile、Telegram 或多轮私密访客会话能力。 |
| **成熟工单对照 — [FreeScout](https://github.com/freescout-help-desk/freescout)** | 成熟的自托管共享收件箱/帮助台，README 描述会话、内部备注、状态、分配、搜索和多渠道；但它是 PHP/Laravel，依赖 MySQL/PostgreSQL 等，不符合 Go + SQLite 单二进制。非归档，最近推送 2026-12-20。许可证：GNU AGPL-3.0，见 [LICENSE](https://github.com/freescout-help-desk/freescout/blob/dist/LICENSE)。 | 可参考“会话为中心”的处理流程、内部处理记录、状态与分配概念。 | 规模、部署依赖和产品面明显超出惠音 V1；AGPL-3.0 有网络服务相关义务，未完成法律评估前不复制或引入其代码。 |
| **Turnstile Go — [meyskens/go-turnstile](https://github.com/meyskens/go-turnstile)** | Go Siteverify 客户端，代码通过 `POST` 校验 token，并可传 `remoteip`。许可证：MIT，见 [LICENSE](https://github.com/meyskens/go-turnstile/blob/main/LICENSE)。仓库非归档，但代码最近推送为 2023-06-22；维护活跃度不足。 | 可快速理解 Siteverify 请求/响应字段。 | 当前实现没有配置 HTTP 超时、没有关闭响应体、没有检查 HTTP 状态码或限制响应体读取；没有把 `idempotency_key` 暴露为参数。不要未经修补和审查直接依赖。优先以 Cloudflare 官方协议和 Go `net/http` 写窄小客户端。 |

### Turnstile 官方约束

[Cloudflare 服务端校验文档](https://developers.cloudflare.com/turnstile/get-started/server-side-validation/)明确要求服务端调用 Siteverify，前端 Widget 单独使用不能完成保护。标准端点为 `POST https://challenges.cloudflare.com/turnstile/v0/siteverify`；token 有效期为 300 秒且设计为单次使用，支持可选 `remoteip` 和 `idempotency_key`。惠音应在服务端校验成功后才接受提交，并处理无效、过期、重复 token、网络超时及 Cloudflare 不可用等失败路径；不得仅凭前端结果通过验证。

## 4. 许可证与复用边界

“可以参考产品思路”与“可以复制代码或引入依赖”是两件事。读 README、观察公开交互、归纳通用设计，不等于获得复制源码的授权；复制实现、改写源代码或加入依赖时，必须遵守对应许可证及依赖自身许可证。调研到的许可证状态如下：

| 项目 | 仓库许可证文件核验 | 复制代码 / 依赖使用的注意事项 |
|---|---|---|
| Remark42 | MIT | MIT 允许使用、修改、分发和再许可，分发时保留版权与许可声明及免责声明。 |
| Mailform | Apache License 2.0 | 允许使用和分发；应保留许可证/版权声明并遵守适用的 NOTICE、专利及贡献者条款。 |
| go-telegram/bot | MIT | 保留版权与许可证声明；同时核对传递依赖各自许可证。 |
| Memos | MIT | 保留版权与许可证声明；Memos 的整体应用并不因此自动成为适合嵌入的库。 |
| TicketD | MIT | 许可证文件存在，但许可证宽松不等于代码成熟或安全；额外注意 CGO 及其依赖许可证。 |
| FreeScout | GNU AGPL-3.0 | 强 copyleft 许可证；网络服务和分发场景的义务需由项目维护者/法律顾问评估，不建议把其代码作为实现基础。 |
| meyskens/go-turnstile | MIT | 许可证允许复用，但代码质量、维护状态和安全边界仍需独立审查；许可不是安全背书。 |

本表只确认上述仓库的主许可证文件，不构成法律意见，也不覆盖传递依赖、素材、商标或各文件可能存在的单独版权声明。引入任何依赖前，应检查其当前版本、维护状态、传递依赖与许可证。

## 5. 对惠音的研究建议（待阶段二确认）

1. **以私密会话而非公开帖子为核心。** SQLite 应记录会话及其往返消息；留言编号用于定位记录，12 位查询凭证负责证明访问权。后台只保存 Argon2id 哈希，比较过程需常量时间；响应应避免泄露编号存在与否。
2. **通知不应成为数据写入的前置条件。** 先持久化访客提交，再发送 Telegram 通知；通知失败应可观测并有后续补偿路径，但不能导致已提交内容丢失。Telegram update 需经 Secret Token 校验，并将管理员身份白名单作为独立授权检查。
3. **V1 优先考虑 `modernc.org/sqlite`。** Memos 是实际 Go 项目使用该驱动的旁证，TicketD 则展示了 `mattn/go-sqlite3` 的 CGO 取舍。仍需阶段二比较目标平台、性能、备份兼容性与发行流程；不要把单一项目的用法当作基准测试。
4. **Turnstile 用官方接口做窄封装。** 设置明确的 HTTP 超时、响应体上限和关闭逻辑，校验 HTTP/JSON 错误与 `success` 字段；按业务需要校验返回的 hostname/action，避免记录 secret/token。提交接口应将验证码失败与数据库事务分开处理，且避免重复副作用。
5. **威胁模型要覆盖凭证泄露与滥用。** 12 位凭证虽有高熵，但仍须实现按 IP 与编号的滑动窗口和连续失败锁定；只从可信反向代理读取转发 IP。日志不要记录留言正文、明文凭证、Turnstile token、Bot token 或 Webhook secret。HTML 渲染用户输入必须转义，导出与 PDF 也要避免公式注入/内容主动执行。
6. **运营数据生命周期需先定规则。** SQLite/WAL 需要可验证的一致性备份/恢复流程；导出、归档和删除对个人信息留存的影响应进入隐私声明。提交成功后只展示一次明文查询凭证，客服流程不得要求访客把凭证发给管理员。

## 6. 主要风险与待用户确认

| 待确认事项 | 当前可作的研究建议 | 需要确认的决策 |
|---|---|---|
| SQLite 驱动 | 优先评估 `modernc.org/sqlite`，减少 CGO 与目标机器编译器依赖。 | 是否将“无 CGO”作为 V1 硬约束；若是，阶段二按此收敛驱动与构建矩阵。 |
| 前端托管方式 | Go `embed` 可简化单二进制安装；反向代理托管可独立更新静态资源。 | V1 默认采用 Go 内嵌前端，还是由 Nginx/Caddy 提供静态文件？ |
| 频道边界 | 频道可用于留言分类；若需要隔离品牌或业务线，配置可能还涉及通知目标、访问策略、导出和留存。 | V1 每个频道是否需要独立管理员/通知目标与数据保留策略，还是只做标签分类、共用全局管理员？ |
| 可选邮箱用途 | 邮箱可作为访客提供的联系方式，但系统当前明示的管理员通知通道是 Telegram。 | V1 是否只保存邮箱供管理员线下回复，还是需要系统向访客发送邮件/回复？ |
| 留存与删除 | 需求提出归档清理，但具体时间和删除语义尚未定；此项会影响隐私说明、备份和恢复。 | 留言、IP 限频记录、归档数据分别保留多久；管理员“删除”是软删除还是立即永久删除？ |
| 访问日志与隐私 | IP 是强制限频输入，日志又要求脱敏，二者并不要求长期保留原始 IP。 | 限频所需 IP 是否只存短期/哈希化；应用日志与安全事件需保留多久？ |

Webhook 优先、长轮询回退，Telegram User ID 白名单、固定 12 位凭证、凭证不经 Telegram 发送，以及用户注册/公开论坛排除，均为已给定约束，未列为待确认项。

## 7. 来源清单

以下均为项目官方仓库或官方文档。仓库 README、许可证文件、`go.mod` 和 GitHub 仓库元数据于 2026-12-20 核验。

- Remark42：[仓库](https://github.com/umputun/remark42) · [README](https://github.com/umputun/remark42/blob/master/README.md) · [MIT LICENSE](https://github.com/umputun/remark42/blob/master/LICENSE) · [仓库状态 API](https://api.github.com/repos/umputun/remark42)
- Mailform：[仓库](https://github.com/Feuerhamster/mailform) · [README](https://github.com/Feuerhamster/mailform/blob/master/README.md) · [Apache-2.0 license.txt](https://github.com/Feuerhamster/mailform/blob/master/license.txt) · [仓库状态 API](https://api.github.com/repos/Feuerhamster/mailform)
- go-telegram/bot：[仓库](https://github.com/go-telegram/bot) · [README](https://github.com/go-telegram/bot/blob/main/README.md) · [MIT LICENSE](https://github.com/go-telegram/bot/blob/main/LICENSE) · [仓库状态 API](https://api.github.com/repos/go-telegram/bot)
- Memos：[仓库](https://github.com/usememos/memos) · [README](https://github.com/usememos/memos/blob/main/README.md) · [go.mod](https://github.com/usememos/memos/blob/main/go.mod) · [MIT LICENSE](https://github.com/usememos/memos/blob/main/LICENSE) · [仓库状态 API](https://api.github.com/repos/usememos/memos)
- TicketD：[仓库](https://github.com/kubenest-cloud/ticketd) · [README](https://github.com/kubenest-cloud/ticketd/blob/main/README.md) · [go.mod](https://github.com/kubenest-cloud/ticketd/blob/main/go.mod) · [MIT LICENSE](https://github.com/kubenest-cloud/ticketd/blob/main/LICENSE) · [仓库状态 API](https://api.github.com/repos/kubenest-cloud/ticketd)
- FreeScout：[仓库](https://github.com/freescout-help-desk/freescout) · [README](https://github.com/freescout-help-desk/freescout/blob/dist/README.md) · [AGPL-3.0 LICENSE](https://github.com/freescout-help-desk/freescout/blob/dist/LICENSE) · [仓库状态 API](https://api.github.com/repos/freescout-help-desk/freescout)
- meyskens/go-turnstile：[仓库](https://github.com/meyskens/go-turnstile) · [README](https://github.com/meyskens/go-turnstile/blob/main/README.md) · [MIT LICENSE](https://github.com/meyskens/go-turnstile/blob/main/LICENSE) · [实现源码](https://github.com/meyskens/go-turnstile/blob/main/turnstile.go) · [仓库状态 API](https://api.github.com/repos/meyskens/go-turnstile)
- Cloudflare：[Turnstile 服务端校验](https://developers.cloudflare.com/turnstile/get-started/server-side-validation/)
