# 开发指南

## 环境

需要 Go 1.26 或更新版本，以及可选的 Node.js（用于检查浏览器 JavaScript）。

```sh
cp .env.example .env
chmod 600 .env
set -a
. ./.env
set +a

go test ./...
go test -race ./...
go vet ./...
node --check internal/web/assets/app.js
bash -n scripts/install.sh
```

集成 Turnstile 和 Telegram 前应使用测试凭证和测试 Bot，不要把真实访客数据发送到开发管理员。

## 最小构建

```sh
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -o dist/huiyin ./cmd/huiyin
./dist/huiyin version
./dist/huiyin migrate
./dist/huiyin serve
```

生产发布构建禁止依赖 CGO。

## 测试边界

当前自动化测试覆盖配置、凭证生成、SQLite、HTTP、Turnstile HTTP mock、Telegram 处理和导出。真实 Cloudflare 或 Telegram API 的联调必须使用独立测试凭据并明确标记为未自动执行。

新增接口时应至少覆盖：

- 合法与非法请求。
- 凭证不存在、错误和正确的情况。
- 限频窗口、失败锁定和重置。
- 白名单外用户、错误 Webhook secret 和重复 update。
- SQLite 事务失败、迁移失败和备份恢复。
- HTML 转义和 CSV公式注入。

## 目录约定

- `cmd/huiyin`：命令入口。
- `internal/config`：配置加载与校验。
- `internal/store`：SQLite 迁移和持久化。
- `internal/security`：编号、凭证和限频标识。
- `internal/web`：HTTP 和原生前端。
- `internal/turnstile`：服务端 Turnstile 校验。
- `internal/notify` 和 `internal/telegrambot`：通知与管理员操作。
- `scripts/install.sh`：Linux 安装与更新入口。
- `deploy/systemd`：受限 systemd 部署模板。

业务代码不得在 HTTP handler 中直接拼接完整 SQLite 逻辑；敏感配置不得进入仓库和日志。
