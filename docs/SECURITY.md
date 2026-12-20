# 安全设计

## 查询凭证

查询凭证由密码学安全随机数生成，长度为 12 位，字符集排除容易混淆字符。明文只在提交成功响应中出现一次：

- SQLite 不保存明文或普通密码哈希。
- SQLite 保存带独立盐和参数版本的 Argon2id 哈希。
- 查询和续聊接口必须同时提供留言编号与凭证。
- 未知编号使用固定参数假哈希以降低时序差异。
- 错误凭证与不存在编号使用统一外部错误。

## 限频与锁定

提交按可信客户端 IP 限频；查询和续聊按 IP + 留言编号限频。滑动窗口和锁定状态持久化，不依赖进程重启。

只把由服务端密钥派生的限频 HMAC 作为数据标识；不要存储或记录原始 IP、明文凭证、Turnstile token 或 Telegram secret。

## 人机验证

每次提交都在服务端调用 Cloudflare Turnstile Siteverify。网络超时、无效、重复、过期或不符合站点配置的 token 均应拒绝提交。

前端只持有 Site Key。Secret Key、Bot Token 和 Webhook Secret 不得出现在 HTML、JavaScript、日志、URL 或公开构建产物中。

## 应用安全

- 限制请求体、字段长度和文本长度。
- 所有访客文本按纯文本或自动转义输出，不启用未净化的 HTML/Markdown。
- CSV 导出对公式注入字符加前缀保护。
- 验证 Telegram Secret Token、管理员白名单和 update 幂等性。
- Telegram 调用、Turnstile 调用和数据库写入使用超时与有界重试。
- 日志只记录请求 ID、操作、状态码和脱敏错误摘要。
- 反向代理只读取受信任 CIDR 提供的转发地址。

## 密钥存储

本地开发可使用权限为 `0600` 的 `.env`。生产 systemd 部署使用 `LoadCredential` 和只读权限的凭据文件。定期轮换 Turnstile、Telegram 和 Webhook secret，并更新部署环境。

## 网页管理员后台

- 后台通过独立密码启用；密码至少 16 字节，使用交互式 `huiyin hash-admin-password` 命令输入和确认，服务端仅保存 Argon2id 哈希。
- 登录尝试按客户端 IP 与后台哈希进行限频；Argon2id 验证并发有界。登录会话使用随机 token，服务端只在内存保存 token 的 SHA-256 摘要，最长 12 小时，重启服务后全部失效。
- 会话 Cookie 设置 `Secure`、`HttpOnly`、`SameSite=Strict`，路径限制为 `/admin`；修改操作要求同源 `Origin`。
- 所有管理 API 与页面响应禁止缓存。访客内容通过 `textContent` 呈现，不解释为 HTML；导出只允许已登录管理员访问。
- 网页回复仅保存到 SQLite，不经 Telegram 转发，也不会自动邮件通知访客；访客可用原编号和查询凭证再次查看。归档会话不能回复。
- CSV/JSON 导出可能包含邮箱和完整留言正文，需当作敏感个人数据保存与处置。系统不实现永久删除，导出和备份保留期仍由部署者管理。
