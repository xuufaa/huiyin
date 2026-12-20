# 更新日志

格式参考 Keep a Changelog。发布版本使用语义化版本 `vMAJOR.MINOR.PATCH`。

## 未发布

- 补齐阶段二架构及阶段五至七中文运维文档。
- 修复安装器加载 `/etc/os-release` 时覆盖所选发布版本的问题。
- 保留阶段七 MVP 行为：访客提交、凭证查询、多轮互动、Telegram 管理和只读导出。

## 阶段七 MVP

### 已实现

- Go 单二进制，`modernc.org/sqlite`，原生 HTML/CSS/JavaScript。
- 留言编号与 12 位查询凭证，凭证仅存 Argon2id 哈希。
- Cloudflare Turnstile 服务端验证、提交和查询限频。
- 访客提交、凭证一次性展示、私密查询、续聊。
- Telegram Webhook 与长轮询、管理员白名单、回复绑定、状态修改及幂等处理。
- SQLite 迁移、备份、JSON/CSV 导出和 formula 注入保护。
- systemd 部署模板和交互式 Ubuntu/Debian 安装器。
- GitHub Actions 测试、race、vet、构建和发布流程。

### 明确未实现

- 永久删除与软删除管理。
- 数据保留期的自动清理。
- SMTP 邮件通知。
- 服务端 PDF 二进制生成。
- 用户注册、公开留言板或第三方社交登录。

真实 Cloudflare、Telegram 和 Ubuntu/Debian VPS 联调需在拥有真实凭据和服务器的环境中执行。
