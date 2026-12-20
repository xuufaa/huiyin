# Telegram 管理

## 初始化

1. 在 BotFather 创建 Bot并取得 Token。
2. 每位管理员先向 Bot发送 `/start`。
3. 通过 `getUpdates` 或 Telegram 管理员资料取得数字 User ID。
4. 在 `TELEGRAM_ADMIN_IDS` 中配置所有允许管理留言的数字 ID。

Telegram 私聊是管理员入口；未加入白名单的用户不能查看、回复或修改留言。

## 接收模式

### Webhook

配置：

```text
TELEGRAM_POLLING=false
TELEGRAM_WEBHOOK_URL=https://example.com/webhooks/telegram
TELEGRAM_WEBHOOK_SECRET=<随机密钥>
```

应用启动时会向 Telegram 注册 Webhook，并核验请求头中的 Secret Token。Secret 不需要放在 URL 中。

### 长轮询

无法接收公网 Webhook 时配置：

```text
TELEGRAM_POLLING=true
```

启动时应用会移除现有 Webhook，并从持久化的 update ID 后继续处理消息。

Webhook 和长轮询不要同时启用。

## 管理操作

- `/show <留言编号>`：查看最近 25 条消息。
- 回复一条已绑定的 Bot 通知：把管理员回复写入对应留言。
- `/status pending|in_progress|completed|archived <留言编号>`：修改状态。
- 管理员回复未归档留言时，留言会自动进入处理中。
- 访客回复已完结留言时，留言会自动重开为待处理。
- 已归档留言拒绝访客续聊。

Telegram 通知只包含留言编号、访客摘要和操作提示，不包含查询凭证。凭证不会通过 Bot API 发出。
