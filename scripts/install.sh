#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

readonly REPOSITORY="xuufaa/huiyin"
readonly SERVICE_NAME="huiyin"
readonly BINARY_PATH="/usr/local/bin/huiyin"
readonly SERVICE_PATH="/etc/systemd/system/huiyin.service"
readonly CONFIG_DIR="/etc/huiyin"
readonly CONFIG_PATH="/etc/huiyin/huiyin.env"
readonly CREDENTIAL_DIR="/etc/huiyin/credentials"
readonly ADMIN_PASSWORD_HASH_PATH="/etc/huiyin/credentials/web-admin-password-hash"
readonly DATABASE_PATH="/var/lib/huiyin/huiyin.db"

RELEASE_VERSION="latest"

fail() {
  printf 'Huiyin installer: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: install.sh [--version vX.Y.Z] [--help]

Install the latest stable Huiyin release, or pin an exact release version.
Run as root on Ubuntu/Debian with systemd. The first install is interactive.
EOF
}

while (($# > 0)); do
  case "$1" in
    --version)
      (($# >= 2)) || fail "--version requires a release tag such as v1.2.3"
      RELEASE_VERSION="$2"
      shift 2
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *)
      fail "unknown argument: $1"
      ;;
  esac
done

if [[ "$RELEASE_VERSION" != "latest" && ! "$RELEASE_VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  fail "invalid version tag; expected vMAJOR.MINOR.PATCH"
fi

[[ "$EUID" -eq 0 ]] || fail "run with sudo or as root"
[[ "$(uname -s)" == "Linux" ]] || fail "only Linux is supported"
[[ -r /etc/os-release ]] || fail "cannot identify the Linux distribution"
# shellcheck disable=SC1091
. /etc/os-release
[[ "${ID:-}" == "ubuntu" || "${ID:-}" == "debian" ]] || fail "only Ubuntu and Debian are supported"
[[ -d /run/systemd/system ]] || fail "systemd is not running"
command -v systemctl >/dev/null 2>&1 || fail "systemctl is required"
systemd_version="$(systemctl --version | awk 'NR == 1 {print $2}')"
[[ "$systemd_version" =~ ^[0-9]+$ ]] || fail "cannot determine systemd version"
((systemd_version >= 247)) || fail "systemd 247 or newer is required for LoadCredential"

case "$(uname -m)" in
  x86_64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) fail "unsupported CPU architecture: $(uname -m)" ;;
esac

for utility in awk cat curl sha256sum tar mktemp install useradd groupadd getent id chown chmod od tr grep mv rm mkdir; do
  command -v "$utility" >/dev/null 2>&1 || fail "required utility not found: $utility"
done
[[ -x /usr/sbin/nologin ]] || [[ -x /sbin/nologin ]] || fail "cannot find nologin shell"

asset="huiyin_linux_${ARCH}.tar.gz"
if [[ "$RELEASE_VERSION" == "latest" ]]; then
  release_url="https://github.com/${REPOSITORY}/releases/latest/download"
else
  release_url="https://github.com/${REPOSITORY}/releases/download/${RELEASE_VERSION}"
fi
temp_dir="$(mktemp -d)"
trap 'rm -rf -- "$temp_dir"' EXIT
archive_path="${temp_dir}/${asset}"
checksums_path="${temp_dir}/SHA256SUMS"

curl --fail --location --silent --show-error --proto '=https' --proto-redir '=https' --tlsv1.2 \
  --retry 3 --retry-delay 2 --output "$archive_path" "${release_url}/${asset}" ||
  fail "failed to download ${asset} from ${release_url}"
curl --fail --location --silent --show-error --proto '=https' --proto-redir '=https' --tlsv1.2 \
  --retry 3 --retry-delay 2 --output "$checksums_path" "${release_url}/SHA256SUMS" ||
  fail "failed to download release checksums"

awk -v filename="$asset" '$2 == filename { print; found = 1 } END { if (!found) exit 1 }' \
  "$checksums_path" > "${temp_dir}/asset.sha256" ||
  fail "release checksum does not contain ${asset}"
(cd "$temp_dir" && sha256sum --check --status asset.sha256) ||
  fail "SHA-256 verification failed for ${asset}"

mapfile -t archive_entries < <(tar -tzf "$archive_path") ||
  fail "cannot list release archive"
[[ "${#archive_entries[@]}" -eq 3 ]] || fail "release archive contains unexpected files"
for expected in huiyin huiyin.service huiyin.env.example; do
  found=false
  for entry in "${archive_entries[@]}"; do
    [[ "$entry" == "$expected" ]] && found=true
  done
  [[ "$found" == true ]] || fail "release archive is missing ${expected}"
done
tar -xzf "$archive_path" -C "$temp_dir" --no-same-owner --no-same-permissions ||
  fail "cannot extract release archive"
[[ -f "${temp_dir}/huiyin" && ! -L "${temp_dir}/huiyin" ]] || fail "release binary is not a regular file"
[[ -f "${temp_dir}/huiyin.service" && ! -L "${temp_dir}/huiyin.service" ]] || fail "release service file is invalid"
[[ -f "${temp_dir}/huiyin.env.example" && ! -L "${temp_dir}/huiyin.env.example" ]] ||
  fail "release environment example is invalid"

if [[ -e "$SERVICE_PATH" || -e "$BINARY_PATH" || -e "$DATABASE_PATH" ]]; then
  cat >&2 <<EOF
An existing installation or database was found.
Back up the configured database and verify that backup before continuing.
The installer preserves configuration and credentials but replaces the binary
and service unit, then restarts Huiyin.
EOF
  read -r -p "Continue after backing up? [y/N] " answer
  [[ "$answer" == "y" || "$answer" == "Y" || "$answer" == "yes" || "$answer" == "YES" ]] ||
    fail "cancelled; no installation files were replaced"
fi

install -d -o root -g root -m 0700 "$CONFIG_DIR" "$CREDENTIAL_DIR"

config_exists=false
if [[ -e "$CONFIG_PATH" || -e "$CREDENTIAL_DIR/turnstile-secret" ||
  -e "$CREDENTIAL_DIR/telegram-token" || -e "$CREDENTIAL_DIR/telegram-webhook-secret" ]]; then
  config_exists=true
fi

if [[ "$config_exists" == true ]]; then
  [[ -f "$CONFIG_PATH" && ! -L "$CONFIG_PATH" ]] ||
    fail "existing configuration is incomplete or is a symlink; inspect it manually"
  for name in turnstile-secret telegram-token telegram-webhook-secret; do
    path="${CREDENTIAL_DIR}/${name}"
    [[ -f "$path" && ! -L "$path" && -s "$path" ]] ||
      fail "existing credential ${path} is missing or invalid; inspect it manually"
    chown root:root "$path"
    chmod 0600 "$path"
  done
  chown root:root "$CONFIG_PATH"
  chmod 0600 "$CONFIG_PATH"
  if awk -F= '
    /^(TURNSTILE_SECRET_KEY|TELEGRAM_BOT_TOKEN|TELEGRAM_WEBHOOK_SECRET)=/ {
      value = substr($0, index($0, "=") + 1)
      gsub(/^[[:space:]"]+|[[:space:]"]+$/, "", value)
      if (value != "") found = 1
    }
    END { exit (found ? 0 : 1) }
  ' "$CONFIG_PATH"; then
    fail "move inline secrets from ${CONFIG_PATH} to systemd credentials before updating"
  fi
else
  [[ -t 0 ]] || fail "first installation requires an interactive terminal"

  read -r -p "Turnstile Site Key: " site_key
  [[ "$site_key" =~ ^[A-Za-z0-9_-]+$ ]] || fail "Site Key must contain only letters, digits, '_' or '-'"
  read -r -p "Turnstile Hostname (for example example.com): " hostname
  [[ "$hostname" =~ ^[A-Za-z0-9.-]+$ ]] || fail "Hostname contains unsupported characters"
  read -r -p "Telegram administrator user IDs (comma-separated): " admin_ids
  [[ "$admin_ids" =~ ^[1-9][0-9]*(,[1-9][0-9]*)*$ ]] ||
    fail "administrator IDs must be positive integers separated by commas"

  read -r -s -p "Turnstile Secret Key: " turnstile_secret
  printf '\n' >&2
  read -r -s -p "Confirm Turnstile Secret Key: " turnstile_secret_confirm
  printf '\n' >&2
  [[ "$turnstile_secret" == "$turnstile_secret_confirm" ]] || fail "Turnstile secrets did not match"
  [[ "${#turnstile_secret}" -ge 16 ]] || fail "Turnstile Secret Key must be at least 16 characters"
  [[ "$turnstile_secret" =~ ^[A-Za-z0-9_-]+$ ]] || fail "Turnstile Secret Key contains unsupported characters"

  read -r -s -p "Telegram Bot Token: " telegram_token
  printf '\n' >&2
  read -r -s -p "Confirm Telegram Bot Token: " telegram_token_confirm
  printf '\n' >&2
  [[ "$telegram_token" == "$telegram_token_confirm" ]] || fail "Telegram Bot Tokens did not match"
  [[ "$telegram_token" =~ ^[0-9]+:[A-Za-z0-9_-]+$ ]] || fail "Telegram Bot Token format is invalid"

  read -r -p "Telegram updates: [w]ebhook or [p]olling (default w): " receive_mode
  receive_mode="${receive_mode:-w}"
  case "$receive_mode" in
    w|W|webhook|WEBHOOK)
      receive_mode="webhook"
      read -r -p "Public HTTPS URL ending in /webhooks/telegram: " webhook_url
      [[ "$webhook_url" =~ ^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?/webhooks/telegram$ ]] ||
        fail "Webhook URL must be an HTTPS host followed by /webhooks/telegram"
      ;;
    p|P|polling|POLLING)
      receive_mode="polling"
      webhook_url=""
      ;;
    *)
      fail "choose webhook or polling"
      ;;
  esac

  webhook_secret="$(od -An -N32 -tx1 /dev/urandom | tr -d '[:space:]')"
  [[ "${#webhook_secret}" -eq 64 ]] || fail "could not generate a Webhook Secret"
  env_temp="${temp_dir}/huiyin.env"
  (
    umask 077
    {
      printf 'HUIYIN_CHANNELS=default=默认\n'
      printf 'HUIYIN_BRAND=惠音\n'
      printf 'TRUSTED_PROXY_CIDRS=127.0.0.1/32\n'
      printf 'TURNSTILE_SITE_KEY=%s\n' "$site_key"
      printf 'TURNSTILE_HOSTNAME=%s\n' "$hostname"
      printf 'TELEGRAM_ADMIN_IDS=%s\n' "$admin_ids"
      printf 'TELEGRAM_WEBHOOK_URL=%s\n' "$webhook_url"
      if [[ "$receive_mode" == "polling" ]]; then
        printf 'TELEGRAM_POLLING=true\n'
      else
        printf 'TELEGRAM_POLLING=false\n'
      fi
      printf 'SUBMISSION_RATE_LIMIT=5\n'
      printf 'SUBMISSION_RATE_WINDOW=10m\n'
      printf 'CONVERSATION_RATE_LIMIT=20\n'
      printf 'CONVERSATION_RATE_WINDOW=10m\n'
    } > "$env_temp"
  )
  install -o root -g root -m 0600 "$env_temp" "$CONFIG_PATH"
  printf '%s\n' "$turnstile_secret" > "${CREDENTIAL_DIR}/turnstile-secret"
  printf '%s\n' "$telegram_token" > "${CREDENTIAL_DIR}/telegram-token"
  printf '%s\n' "$webhook_secret" > "${CREDENTIAL_DIR}/telegram-webhook-secret"
  chown root:root "${CREDENTIAL_DIR}/turnstile-secret" "${CREDENTIAL_DIR}/telegram-token" \
    "${CREDENTIAL_DIR}/telegram-webhook-secret"
  chmod 0600 "${CREDENTIAL_DIR}/turnstile-secret" "${CREDENTIAL_DIR}/telegram-token" \
    "${CREDENTIAL_DIR}/telegram-webhook-secret"
  unset turnstile_secret turnstile_secret_confirm telegram_token telegram_token_confirm webhook_secret
fi

admin_password_hash_configured=false
if [[ -e "$ADMIN_PASSWORD_HASH_PATH" || -L "$ADMIN_PASSWORD_HASH_PATH" ]]; then
  [[ -f "$ADMIN_PASSWORD_HASH_PATH" && ! -L "$ADMIN_PASSWORD_HASH_PATH" ]] ||
    fail "web admin password hash path is not a regular file"
  chown root:root "$ADMIN_PASSWORD_HASH_PATH"
  chmod 0600 "$ADMIN_PASSWORD_HASH_PATH"
  admin_password_hash_configured=true
fi

if [[ "$admin_password_hash_configured" == false ]]; then
  read -r -p "Enable the web admin dashboard with a separate password? [Y/n] " enable_web_admin
  enable_web_admin="${enable_web_admin:-y}"
  case "$enable_web_admin" in
    y|Y|yes|YES)
      web_admin_hash="$("${temp_dir}/huiyin" hash-admin-password)" ||
        fail "could not create the web admin password hash"
      [[ "$web_admin_hash" == argon2id\$* ]] || fail "generated web admin password hash is invalid"
      hash_temp="${temp_dir}/web-admin-password-hash"
      printf '%s\n' "$web_admin_hash" > "$hash_temp"
      install -o root -g root -m 0600 "$hash_temp" "$ADMIN_PASSWORD_HASH_PATH"
      unset web_admin_hash
      ;;
    n|N|no|NO)
      : > "$ADMIN_PASSWORD_HASH_PATH"
      chown root:root "$ADMIN_PASSWORD_HASH_PATH"
      chmod 0600 "$ADMIN_PASSWORD_HASH_PATH"
      ;;
    *)
      fail "choose yes or no for the web admin dashboard"
      ;;
  esac
fi

if ! getent group huiyin >/dev/null 2>&1; then
  groupadd --system huiyin
fi
if ! id -u huiyin >/dev/null 2>&1; then
  if [[ -x /usr/sbin/nologin ]]; then
    nologin_shell="/usr/sbin/nologin"
  else
    nologin_shell="/sbin/nologin"
  fi
  useradd --system --gid huiyin --no-create-home --home-dir /var/lib/huiyin --shell "$nologin_shell" huiyin
fi

install -d -o root -g root -m 0755 /usr/local/bin
install -d -o root -g root -m 0755 /opt/huiyin
install -d -o huiyin -g huiyin -m 0750 /var/lib/huiyin
install -o root -g root -m 0755 "${temp_dir}/huiyin" "${BINARY_PATH}.new"
mv -f "${BINARY_PATH}.new" "$BINARY_PATH"
install -o root -g root -m 0644 "${temp_dir}/huiyin.service" "${SERVICE_PATH}.new"
mv -f "${SERVICE_PATH}.new" "$SERVICE_PATH"
install -o root -g root -m 0644 "${temp_dir}/huiyin.env.example" "${CONFIG_DIR}/huiyin.env.example"

systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
if systemctl is-active --quiet "$SERVICE_NAME"; then
  systemctl restart "$SERVICE_NAME" || fail "service restart failed; inspect journalctl -u huiyin"
else
  systemctl start "$SERVICE_NAME" || fail "service start failed; inspect journalctl -u huiyin"
fi
systemctl is-active --quiet "$SERVICE_NAME" || fail "service is not active; inspect journalctl -u huiyin"

binary_version="$("$BINARY_PATH" version)"
printf 'Huiyin is installed and active (%s; %s, linux/%s).\n' "$RELEASE_VERSION" "$binary_version" "$ARCH"
printf 'Configuration: %s\n' "$CONFIG_PATH"
printf 'Database: %s\n' "$DATABASE_PATH"
printf 'Check logs with: journalctl -u huiyin -n 100 --no-pager\n'
printf 'Configure an HTTPS reverse proxy to 127.0.0.1:8080 before accepting public traffic.\n'
