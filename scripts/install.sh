#!/bin/bash
set -euo pipefail

REPO="sahithvibudhi/flightdeck"

if [ "$(id -u)" -ne 0 ]; then
  echo "This script must be run as root (try: sudo bash)."
  exit 1
fi

if ! command -v curl >/dev/null 2>&1; then
  echo "curl is required. Install it first (e.g. apt install curl) and re-run."
  exit 1
fi

ARCH=$(uname -m)
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
VERSION="${1:-latest}"

case "$ARCH" in
  x86_64)  ARCH="amd64" ;;
  aarch64) ARCH="arm64" ;;
  arm64)   ARCH="arm64" ;;
  *)       echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

if [ "$OS" != "linux" ]; then
  echo "flightdeck runs on Linux servers. Detected: $OS"
  exit 1
fi

ASSET="flightdeck-${OS}-${ARCH}"
if [ "$VERSION" = "latest" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

echo "Installing flightdeck (${VERSION}, ${OS}/${ARCH})..."

TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT

if ! curl -fsSL "${BASE_URL}/${ASSET}" -o "${TMP_DIR}/flightdeck"; then
  echo ""
  echo "Download failed: ${BASE_URL}/${ASSET}"
  echo "No published release may exist yet. You can build from source instead:"
  echo ""
  echo "  git clone https://github.com/${REPO}.git && cd flightdeck && make build"
  echo ""
  exit 1
fi

if curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt" 2>/dev/null; then
  (cd "$TMP_DIR" && grep " ${ASSET}\$" checksums.txt | sed "s| ${ASSET}| flightdeck|" | sha256sum -c -) \
    || { echo "Checksum verification failed."; exit 1; }
else
  echo "Warning: checksums.txt not found in release; skipping verification."
fi

chmod +x "${TMP_DIR}/flightdeck"
mv "${TMP_DIR}/flightdeck" /usr/local/bin/flightdeck

# Only root may look inside: the data includes secrets and app env vars.
mkdir -p /var/flightdeck/apps
chmod 700 /var/flightdeck
mkdir -p /var/flightdeck/caddy

# Best-effort dependencies: git (for GitHub deploys) and Caddy (for
# domains + automatic SSL). Failures are not fatal — both can be
# installed later from the Server page.
if ! command -v git >/dev/null 2>&1; then
  echo "Installing git..."
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq git >/dev/null 2>&1 || echo "  git install failed — install it later from the Server page."
  elif command -v yum >/dev/null 2>&1; then
    yum install -y -q git || echo "  git install failed — install it later from the Server page."
  elif command -v apk >/dev/null 2>&1; then
    apk add --quiet git || echo "  git install failed — install it later from the Server page."
  else
    echo "  No supported package manager found — install git later from the Server page."
  fi
fi

if ! command -v caddy >/dev/null 2>&1; then
  echo "Installing Caddy (for domains + automatic SSL)..."
  if curl -fsSL "https://caddyserver.com/api/download?os=linux&arch=${ARCH}" -o /usr/local/bin/caddy; then
    chmod +x /usr/local/bin/caddy
    echo "  Installed $(caddy version 2>/dev/null | head -c 40)"
  else
    rm -f /usr/local/bin/caddy
    echo "  Caddy download failed — install it later from the Server page."
  fi
fi

WAIT=20
[ -f /var/flightdeck/flightdeck.db ] && WAIT=2

cat > /etc/systemd/system/flightdeck.service <<EOF
[Unit]
Description=flightdeck
After=network.target

[Service]
ExecStart=/usr/local/bin/flightdeck
Restart=always
RestartSec=5
WorkingDirectory=/var/flightdeck
Environment=FLIGHTDECK_DATA_DIR=/var/flightdeck
Environment=HOME=/root
# Apps and Caddy are children of this service. Signal only flightdeck
# itself, so stopping, crashing, or upgrading it never takes them down.
KillMode=process

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable flightdeck
systemctl restart flightdeck

IP=$(hostname -I 2>/dev/null | awk '{print $1}')

# flightdeck writes a one-time setup code on first start; the browser
# setup page asks for it so nobody else can claim a fresh server.
# On a reinstall there is no code to wait for.
CODE=""
for _ in $(seq 1 "$WAIT"); do
  if [ -s /var/flightdeck/setup-code ]; then
    CODE=$(cat /var/flightdeck/setup-code)
    break
  fi
  sleep 0.5
done

echo ""
echo "flightdeck is installed and running."
echo ""
if [ -n "$CODE" ]; then
  echo "Open this link to finish (it contains your one-time setup code):"
  echo ""
  echo "  http://${IP:-<your-server-ip>}:3000/setup#${CODE}"
else
  echo "Open the dashboard:"
  echo ""
  echo "  http://${IP:-<your-server-ip>}:3000"
fi
echo ""
case "$IP" in
  10.*|192.168.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*)
    echo "($IP is a private address. From outside this network, use the server's public IP.)"
    echo ""
    ;;
esac
