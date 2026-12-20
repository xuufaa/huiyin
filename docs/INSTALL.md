# 安装部署

## 支持范围

惠音（Huiyin）目前支持 Ubuntu/Debian、systemd 247+、Linux amd64/arm64。生产部署需要：

- 指向服务器公网地址的域名。
- Cloudflare Turnstile Site Key 和 Secret Key。
- Telegram Bot Token 和至少一位管理员 Telegram User ID。
- 可转发 HTTPS 到 `127.0.0.1:8080` 的 Caddy/Nginx。
- VPS 上具备 root 权限。

## 手动开发部署

```sh
cp .env.example .env
chmod 600 .env
# 编辑 .env，填入测试密钥
set -a
. ./.env
set +a
go run ./cmd/huiyin migrate
go run ./cmd/huiyin serve
```

服务监听地址和数据库路径可在环境变量中配置。生产环境不要通过命令行参数传入密钥。

## 一键安装

先下载脚本和校验清单，并核对脚本内容：

```sh
curl --fail --location --output huiyin-install.sh \
  https://github.com/xuufaa/huiyin/releases/latest/download/huiyin-install.sh
curl --fail --location --output SHA256SUMS \
  https://github.com/xuufaa/huiyin/releases/latest/download/SHA256SUMS
awk '$2 == "huiyin-install.sh" { print }' SHA256SUMS | sha256sum --check
less huiyin-install.sh
sudo bash huiyin-install.sh
```

指定版本：

```sh
sudo bash huiyin-install.sh --version v1.2.3
```

安装器会校验 Linux 发布包的 SHA-256 清单、创建受限服务用户、安装二进制和 systemd 单元，并交互收集必要配置。首次安装必须在交互终端中进行。安装过程中可选择启用网页管理员后台并设置独立密码（输入不回显，至少 16 字节）；哈希以 root-only 文件保存并通过 systemd credential 提供给服务。可在安装后访问 `https://你的域名/admin/`。

若首次安装时禁用了后台，之后可删除 `/etc/huiyin/credentials/web-admin-password-hash` 并重新运行安装器来设置密码；后台登录会话保存在内存中，服务重启后需要重新登录。

安装器不会自动配置 DNS、域名证书、Caddy/Nginx、防火墙、包管理器或数据轮换。部署完成后，可查看状态：

```sh
sudo systemctl status huiyin
sudo journalctl -u huiyin --no-pager -n 100
sudo curl --fail http://127.0.0.1:8080/healthz
```

## HTTPS

应用只监听回环地址时，应由反向代理终止 TLS，并转发到 `127.0.0.1:8080`。只允许回环代理通过 `TRUSTED_PROXY_CIDRS=127.0.0.1/32` 读取转发地址头。

Telegram Webhook 模式要求公网可访问的：

```text
https://example.com/webhooks/telegram
```
