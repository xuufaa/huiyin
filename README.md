# 惠音（Huiyin）

惠音（Huiyin）是一个 Go + SQLite 的私密双向留言与轻量咨询/售后系统。当前仓库处于阶段七 MVP：包含访客初次提交、凭证一次性展示、私密查询与续聊、SQLite 持久化、Turnstile 服务端校验、Telegram 管理员回复/状态管理，以及只读 CSV/JSON 导出。凭证可通过浏览器打印或另存为 PDF；提供 systemd 服务模板、GitHub Actions Linux 发布流程和交互式安装脚本。永久删除与数据留存规则尚未实现或确认。

项目中文名为“惠音”，英文名为 Huiyin。访客页面支持简体中文、繁体中文和英语，可通过页面顶部的语言选择器切换；选择会保存在当前浏览器中，页脚提供项目托管链接。可选网页管理员后台位于 `/admin/`，提供留言搜索、状态筛选、会话查看、回复以及 CSV/JSON 导出。后台使用独立密码，不复用 Telegram 凭据；回复保存到 SQLite，访客下次凭编号与查询凭证查看。若没有 SMTP，不会主动邮件通知访客。

## 开发运行

需要 Go 1.26 或更新版本。首次使用需在 Cloudflare 配置 Turnstile，并创建 Telegram Bot；每位 Telegram 管理员需先主动打开 Bot 并发送 `/start`，Bot 才能向该管理员发送私聊通知。

```sh
cp .env.example .env
chmod 600 .env
# Fill the empty values in .env with a local editor, then:
set -a
. ./.env
set +a
go run ./cmd/huiyin serve
```

不要把真实密钥写入仓库、前端资源或命令历史；`.env` 已被 Git 忽略。上面的 `.env.example` 仅包含空值，真实密钥应通过权限受限的本地配置加载。生产环境的 systemd 凭据注入方式见下文。服务默认监听 `127.0.0.1:8080`，建议通过 Caddy/Nginx 提供 HTTPS 反向代理。应用只在 `TRUSTED_PROXY_CIDRS` 配置的可信代理发起请求时读取 `X-Forwarded-For`；不可信来源的转发头会被忽略。

可选配置：

| 环境变量 | 默认值 | 用途 |
|---|---|---|
| `HUIYIN_ADDR` | `127.0.0.1:8080` | HTTP 监听地址 |
| `HUIYIN_DB_PATH` | `data/huiyin.db` | SQLite 数据文件 |
| `HUIYIN_BRAND` | `惠音` | 页面品牌名称 |
| `HUIYIN_CHANNELS` | `default=默认` | 频道列表，逗号分隔的 `id=显示名`，例如 `default=咨询,support=售后` |
| `TRUSTED_PROXY_CIDRS` | 空 | 可信反向代理 CIDR，逗号分隔 |
| `SUBMISSION_RATE_LIMIT` | `5` | 每 IP 在限频窗口内允许的提交尝试数 |
| `SUBMISSION_RATE_WINDOW` | `10m` | 提交限频滑动窗口，Go duration 格式 |
| `CONVERSATION_RATE_LIMIT` | `20` | 每 IP + 留言编号在窗口内允许的查询/续聊次数 |
| `CONVERSATION_RATE_WINDOW` | `10m` | 查询/续聊限频窗口 |

本地开发时，秘密可通过对应环境变量提供；生产 systemd 服务应使用 `TURNSTILE_SECRET_KEY_FILE`、`TELEGRAM_BOT_TOKEN_FILE` 和 `TELEGRAM_WEBHOOK_SECRET_FILE` 指向 systemd credentials，不要在普通环境文件中存放秘密。

网页后台由 `HUIYIN_ADMIN_PASSWORD_HASH` 启用；生产 systemd 部署应改用 `HUIYIN_ADMIN_PASSWORD_HASH_FILE` 指向 Argon2id 哈希凭据文件。首次运行安装器时可选择启用并设置独立密码，也可选择不启用。安装后通过 HTTPS 打开 `https://你的域名/admin/`；更新时保留已有密码哈希。后台密码可通过交互命令 `huiyin hash-admin-password` 生成哈希，命令会在终端隐藏输入并要求确认。网页后台的登录会话保存在内存中，服务重启后需要重新登录。

限频默认值是本阶段的保守实现假设，需结合正式部署流量和防滥用策略复核。数据库以 WAL 模式运行；对运行中的数据库请使用下面的 `backup` 命令，不要只复制 `.db` 文件。

Telegram 管理需要 `TELEGRAM_BOT_TOKEN` 和逗号分隔的 `TELEGRAM_ADMIN_IDS`。默认使用 Webhook：配置 `TELEGRAM_WEBHOOK_URL=https://你的域名/webhooks/telegram` 及至少 32 位随机 `TELEGRAM_WEBHOOK_SECRET`；服务启动时会向 Telegram 注册该 Webhook，URL 必须公网 HTTPS 可达。若部署环境无法接收 Webhook，可设 `TELEGRAM_POLLING=true` 使用长轮询；启动时会删除现有 Webhook 并保留待处理更新。Webhook 和长轮询只能选一种。

安装器会在首次安装时交互询问是否启用网页管理员后台；该密码独立于 Telegram，并通过 Argon2id 哈希和 systemd credentials 保存。若选择不启用，后续更新不会反复询问；删除 `/etc/huiyin/credentials/web-admin-password-hash` 后再次运行安装器可重新设置。

### Linux systemd 部署

一键安装脚本面向 Ubuntu/Debian、systemd 247+、Linux amd64/arm64。需要先准备指向服务器的域名与 HTTPS 反向代理（转发到 `127.0.0.1:8080`）；脚本不会安装/配置 Caddy、Nginx、防火墙或 DNS，也不会通过包管理器安装依赖。首次运行会交互式收集 Turnstile/Telegram 配置，秘密输入不回显并以 root-only 文件保存。

```sh
curl --fail --location --output huiyin-install.sh \
  https://github.com/xuufaa/huiyin/releases/latest/download/huiyin-install.sh
curl --fail --location --output SHA256SUMS \
  https://github.com/xuufaa/huiyin/releases/latest/download/SHA256SUMS
awk '$2 == "huiyin-install.sh" { print }' SHA256SUMS | sha256sum --check
less huiyin-install.sh
sudo bash huiyin-install.sh
```

指定版本安装：`sudo bash huiyin-install.sh --version v1.2.3`。安装器先下载发布包和 `SHA256SUMS` 并校验哈希，再安装服务；更新时会要求操作者先创建并确认数据库备份，并保留现有环境配置和凭据。若从旧的手动部署升级，需先把环境文件中的 inline secrets 迁移到三个 systemd credentials 文件；安装器不会自动搬运秘密，发现配置不完整时会停止。SHA-256 清单与发布包来自同一 GitHub Release，可检查传输完整性，但不是独立签名，不能防范 GitHub 账号或发行资产遭到入侵。安装器不会删除数据库或自动清理旧备份。

服务通过 `StateDirectory=huiyin` 将 SQLite 数据保存在 `/var/lib/huiyin`，并以受限的 `huiyin` 用户运行。安装器会为 Webhook 模式生成随机密钥；选择长轮询时该密钥不会被应用使用。手动部署若使用长轮询，可删除服务单元中的 Webhook Secret 凭据配置。若首次安装用交互提示，请确认每位 Telegram 管理员已向 Bot 发送 `/start`。

### CI 与发布

本地检查和构建当前主机版本：

```sh
go test ./...
go test -race ./...
go vet ./...
mkdir -p dist
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o dist/huiyin ./cmd/huiyin
./dist/huiyin version
```

推送分支或创建 Pull Request 时，GitHub Actions 会运行 Go 测试、race 测试、`go vet`、构建和安装脚本语法检查。将改动合并到 `main` 后，在该提交创建并推送版本标签即可触发 Linux 多架构发布：

```sh
git checkout main
git pull --ff-only
git tag -a v1.2.3 -m "Huiyin v1.2.3"
git push origin v1.2.3
```

Release workflow 会在验证通过后为 Linux amd64 和 arm64 构建无 CGO 二进制包、生成 `SHA256SUMS`，并发布 `huiyin-install.sh`。发布完成后，用户按上方命令下载并执行安装器。发布标签必须使用 `vMAJOR.MINOR.PATCH` 格式。

## 命令

```sh
go run ./cmd/huiyin version
go run ./cmd/huiyin migrate
go run ./cmd/huiyin backup --output ./backups/huiyin-2026-12-20.db
go run ./cmd/huiyin export --format json --output ./exports/huiyin-2026-12-20.json
go run ./cmd/huiyin export --format csv --output ./exports/huiyin-2026-12-20.csv
go run ./cmd/huiyin serve
```

`backup --output` 仅创建新的备份文件，不覆盖已有文件；备份包含私密留言数据，应限制文件权限并纳入隐私数据保留策略。

`export` 将全部频道、状态（包含已归档）和往返消息导出；JSON 按会话分组，CSV 每条消息一行并包含会话字段；若数据库中有无消息会话，CSV 会保留会话字段并将消息列留空。导出会包含可选邮箱和留言正文，但不包含查询凭证哈希、限频键或 Telegram 凭据。CSV 会对可能被表格软件解释为公式的字段加前缀保护。输出目录需预先存在；输出文件使用 `0600` 权限并且不会覆盖已有路径。请将导出视作敏感个人数据，妥善保存和按适用规则处置。命令不会清理或删除数据库记录。

## 当前安全边界

- 查询凭证为 12 位 CSPRNG 随机字符串，排除易混淆字符；SQLite 仅保存 Argon2id 哈希。明文只出现在一次成功提交响应中，不进入 Telegram 通知。
- 网页管理员后台使用独立 Argon2id 密码哈希、短期内存会话、Secure/HttpOnly/SameSite Strict Cookie、同源校验和登录限频。管理员可搜索、查看、回复、修改状态及导出；归档留言不可回复。导出文件包含留言个人数据，应按敏感数据保护。
- 成功提交后可用浏览器打印对话框打印或保存凭证卡片为 PDF；PDF 在当前设备生成，惠音服务不上传或托管 PDF 文件，也不提供凭证恢复。
- CSV/JSON 导出包含会话消息与可选邮箱等个人数据，但排除查询凭证哈希；CSV 使用公式注入缓解，导出文件以 `0600` 新建且不覆盖。
- 访客查询和续聊都必须同时提供留言编号与完整凭证；凭证不放入 URL，不写入浏览器持久存储。不存在的编号与错误凭证返回相同响应，并共享 Argon2id 假哈希路径；会话读取与续聊均受 SQLite 持久化的 IP + 编号限频保护。
- 访客提交必须通过 Cloudflare Siteverify 服务端校验；缺少密钥、Siteverify 失败或 token 无效时不会保存会话。
- 限频用 IP 只在进程中处理，SQLite 中保存由 Turnstile Secret 派生的 HMAC 键，不将原始 IP 发送给 Cloudflare。轮换 Turnstile Secret 会清空短期有效的 IP 限频窗口。
- Telegram 通知先写入 SQLite outbox，再异步发送；临时发送失败会重试。进程可能在 Telegram 已接收但本地尚未标记成功时崩溃，因此通知语义为至少一次，极端情况下管理员可能收到重复通知。
- Telegram Webhook 验证 Secret Token，只处理白名单用户的私聊更新；`update_id` 去重，回复仅通过已发送的 Telegram 消息绑定到会话。

## Telegram 管理

- 管理员在 Bot 私聊中回复惠音的留言通知即可将回复写入会话；访客下次用凭证查询时可看到。
- 回复惠音消息并发送 `/show` 可查看最近最多 25 条消息；回复并发送 `/status pending`、`/status in_progress`、`/status completed` 或 `/status archived` 可更新状态。
- 已归档会话仍可查询，但访客不能继续留言；访客向“已完结”会话追加留言时状态自动重开为待处理，管理员回复未归档会话时状态转为处理中。
- 当前没有永久删除操作；软删除/永久删除策略与数据保留期限尚待确认。

## 本阶段实现假设

以下是为完成阶段三至七而采用的可替换默认值，尚未取代 `docs/ARCHITECTURE.md` 中待确认的架构决策：

- Go 内嵌前端资源；当前部署为单进程、单实例。
- SQLite 使用无 CGO 驱动；构建要求以 `go.mod` 声明的 Go 版本为准。
- 展示编号暂为 `MYYYYMMDD-XXXXXXXX`（日期 + 随机八位无易混字符）；查询凭证与编号独立。
- `HUIYIN_CHANNELS` 定义访客可选频道；全部频道暂共用 Telegram 管理员和全局品牌。
- 可选邮箱只保存供后续管理员查看，不通过 SMTP 外发；消息与 IP 限频事件的保留时长仍待确认。
- 提交限频默认每 IP 10 分钟 5 次；管理员可通过环境变量调整。
- 查询凭证使用 Argon2id（当前参数：64 MiB、3 次迭代、并行度 1；最多并发哈希 2 个请求），后续应以目标 VPS 基准复核。
- systemd 服务单元使用 systemd credentials 提供 Turnstile Secret、Telegram Bot Token 和 Webhook Secret；本地开发仍可用对应的直接环境变量。

## 验证

```sh
go test ./...
go vet ./...
```

集成 Turnstile/Telegram 前需使用测试凭证和测试 Bot，避免将真实访客内容发送到非预期管理员。当前自动测试使用模拟服务，尚未使用真实 Cloudflare 或 Telegram 凭据做联调。
