# 更新日志

格式参考 Keep a Changelog。发布版本使用语义化版本 `vMAJOR.MINOR.PATCH`。

## v1.2.1 - 2026-12-20

- 调整访客页字体并将语言下拉框改为“简体 / 繁體 / EN”文字切换样式，其他页面内容与功能保持不变。

## v1.2.0 - 2026-12-20

- 访客网页新增简体中文、繁体中文和英语界面切换，并在当前浏览器记住选择。

## v1.1.0 - 2026-12-20

- 新增可选网页管理员后台：独立密码登录、会话详情、搜索/筛选、网页回复、状态管理及 CSV/JSON 导出。
- 新增交互式密码哈希命令；管理员密码以 Argon2id 哈希和 systemd credential 保存，后台默认可关闭。
- 为管理员认证、同源保护、会话注销、回复、状态和导出增加自动化测试。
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
