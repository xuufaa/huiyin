# 配置说明

所有配置通过环境变量或受保护的环境文件读取。密钥不得提交到 Git。

| 环境变量 | 默认值 | 必要性 | 用途 |
|---|---:|---|---|
| `HUIYIN_ADDR` | `127.0.0.1:8080` | 否 | HTTP 监听地址 |
| `HUIYIN_DB_PATH` | `data/huiyin.db` | 否 | SQLite 数据库路径 |
| `HUIYIN_BRAND` | `回音` | 否 | 页面品牌名称 |
| `HUIYIN_CHANNELS` | `default=默认` | 否 | 频道配置，格式为逗号分隔的 `id=名称` |
| `TURNSTILE_SITE_KEY` | 空 | 是 | 浏览器 Widget Site Key |
| `TURNSTILE_SECRET_KEY` | 空 | 是 | 服务端验签密钥 |
| `TURNSTILE_HOSTNAME` | 空 | 否 | 允许的 Turnstile hostname |
| `TELEGRAM_BOT_TOKEN` | 空 | 是 | Telegram Bot Token |
| `TELEGRAM_ADMIN_IDS` | 空 | 是 | 管理员 Telegram User ID，逗号分隔 |
| `TELEGRAM_WEBHOOK_URL` | 空 | Webhook 模式必需 | 公网 HTTPS Webhook 地址 |
| `TELEGRAM_WEBHOOK_SECRET` | 空 | Webhook 模式必需 | 至少 32 字符随机密钥 |
| `TELEGRAM_POLLING` | `false` | 否 | 启用长轮询；不能同时启用 Webhook |
| `TRUSTED_PROXY_CIDRS` | 空 | 否 | 可读取转发地址头的代理 CIDR |
| `SUBMISSION_RATE_LIMIT` | `5` | 否 | 提交限频窗口内最大尝试次数 |
| `SUBMISSION_RATE_WINDOW` | `10m` | 否 | 提交限频窗口 |
| `CONVERSATION_RATE_LIMIT` | `20` | 否 | 查询/续聊限频窗口内最大次数 |
| `CONVERSATION_RATE_WINDOW` | `10m` | 否 | 查询/续聊限频窗口 |

生产 systemd 部署应使用以下文件形式，避免普通环境文件保存明文密钥：

```text
TURNSTILE_SECRET_KEY_FILE=/run/credentials/huiyin/turnstile-secret
TELEGRAM_BOT_TOKEN_FILE=/run/credentials/huiyin/telegram-token
TELEGRAM_WEBHOOK_SECRET_FILE=/run/credentials/huiyin/telegram-webhook-secret
```

应用启动时会校验必需配置；配置缺失或数据库迁移失败时应退出，不提供降级管理员登录或关闭验证码。
