#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# install.sh - Build (linux/arm64) and install FishWhatsApp on Sailfish OS
#
# Usage:
#   From PC over SSH:   ./install.sh fp5-wifi
#   Directly on phone:  devel-su ./install.sh --local
set -euo pipefail

APP_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
APP_NAME="harbour-fishwhatsapp"
DAEMON_NAME="harbour-fishwhatsappd"

# === Remote Cross-Compilation & SSH Deployment ===
# Cross-compiles the Go daemon for linux/arm64, uploads the bundle over SSH, and runs local setup.
if [ $# -ge 1 ] && [ "$1" != "--local" ]; then
    REMOTE="$1"
    GO_BIN="${GO_BIN:-$(command -v go || echo "$HOME/.local/bin/go")}"
    echo "[1/4] Building ${DAEMON_NAME} (CGO_ENABLED=0 linux/arm64)..."
    mkdir -p "${APP_DIR}/build"
    (cd "${APP_DIR}/daemon" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 "${GO_BIN}" build -trimpath -ldflags="-s -w" -o "${APP_DIR}/build/${DAEMON_NAME}" .)

    echo "[2/4] Uploading FishWhatsApp to ${REMOTE}..."
    ssh "$REMOTE" "rm -rf /tmp/${APP_NAME}-install && mkdir -p /tmp/${APP_NAME}-install"
    tar -cf - --exclude='.git' --exclude='daemon' --exclude='__pycache__' --exclude='*.pyc' -C "${APP_DIR}" . \
        | ssh "$REMOTE" "tar -xf - -C /tmp/${APP_NAME}-install"

    echo "[3/4] Running installer on device..."
    ssh "$REMOTE" "chmod +x /tmp/${APP_NAME}-install/install.sh && /tmp/${APP_NAME}-install/install.sh --local"

    echo "[4/4] Cleaning up temporary files..."
    ssh "$REMOTE" "rm -rf /tmp/${APP_NAME}-install"
    exit 0
fi

# === Privilege Check & Daemon Shutdown ===
# Verifies root privileges and stops any active harbour-fishwhatsappd instance before replacing binaries.
if [ "$(id -u)" -ne 0 ]; then
    echo "ERROR: Please run as root (devel-su ./install.sh --local)" >&2
    exit 1
fi

DEF_USER="defaultuser"
[ -d /home/defaultuser ] || DEF_USER="nemo"
UID_NUM="$(id -u "${DEF_USER}")"

echo "Stopping existing ${DAEMON_NAME} and GUI if running..."
su - "${DEF_USER}" -c "XDG_RUNTIME_DIR=/run/user/${UID_NUM} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${UID_NUM}/dbus/user_bus_socket systemctl --user stop ${DAEMON_NAME}.service" 2>/dev/null || true
pkill -f "[s]ailfish-qml ${APP_NAME}" 2>/dev/null || true
pkill -x "${DAEMON_NAME}" 2>/dev/null || true
sleep 0.5

# === File, Audio Policy & Icon Installation ===
# Installs QML/Python assets, daemon binary, systemd unit, PulseAudio VoIP routing policy, and icons.
echo "Installing FishWhatsApp into /usr/share/${APP_NAME} and /usr/bin/${DAEMON_NAME}..."
mkdir -p \
    "/usr/share/${APP_NAME}/qml/pages" \
    "/usr/share/${APP_NAME}/qml/cover" \
    "/usr/share/${APP_NAME}/python" \
    /usr/share/applications \
    /usr/lib/systemd/user

cp -a "${APP_DIR}/qml/"* "/usr/share/${APP_NAME}/qml/"
cp -a "${APP_DIR}/python/"* "/usr/share/${APP_NAME}/python/"
cp -a "${APP_DIR}/VERSION" "/usr/share/${APP_NAME}/VERSION"
if [ -f "${APP_DIR}/uninstall.sh" ]; then
    cp -a "${APP_DIR}/uninstall.sh" "/usr/share/${APP_NAME}/uninstall.sh"
fi
cp -a "${APP_DIR}/${APP_NAME}.desktop" "/usr/share/applications/${APP_NAME}.desktop"
cp -a "${APP_DIR}/${DAEMON_NAME}.service" "/usr/lib/systemd/user/${DAEMON_NAME}.service"

if [ -f "${APP_DIR}/pulse/60-fishwhatsapp.conf" ] && [ -d /etc/pulse/xpolicy.conf.d ]; then
    install -m 0644 "${APP_DIR}/pulse/60-fishwhatsapp.conf" /etc/pulse/xpolicy.conf.d/60-fishwhatsapp.conf
fi
if [ -x /usr/bin/pacat ]; then
    rm -f /usr/bin/fishwhatsapp-audio
    ln /usr/bin/pacat /usr/bin/fishwhatsapp-audio 2>/dev/null || install -m 0755 /usr/bin/pacat /usr/bin/fishwhatsapp-audio
fi

if [ -f "${APP_DIR}/build/${DAEMON_NAME}" ]; then
    install -m 0755 "${APP_DIR}/build/${DAEMON_NAME}" "/usr/bin/${DAEMON_NAME}"
fi

for sz in 86 108 128 172; do
    if [ -f "${APP_DIR}/icons/${APP_NAME}-${sz}.png" ]; then
        mkdir -p "/usr/share/icons/hicolor/${sz}x${sz}/apps"
        cp -a "${APP_DIR}/icons/${APP_NAME}-${sz}.png" \
              "/usr/share/icons/hicolor/${sz}x${sz}/apps/${APP_NAME}.png"
        chmod 0644 "/usr/share/icons/hicolor/${sz}x${sz}/apps/${APP_NAME}.png"
    fi
done

# === Permissions, User Service Activation & Cache Refresh ===
# Normalizes file ownership, enables and starts the systemd user daemon, and refreshes desktop entries.
find "/usr/share/${APP_NAME}" -type d -exec chmod 0755 {} +
find "/usr/share/${APP_NAME}" -type f -exec chmod 0644 {} +
[ -f "/usr/share/${APP_NAME}/uninstall.sh" ] && chmod 0755 "/usr/share/${APP_NAME}/uninstall.sh"
chown -R root:root "/usr/share/${APP_NAME}"
chmod 0644 "/usr/share/applications/${APP_NAME}.desktop"
chown root:root "/usr/share/applications/${APP_NAME}.desktop"
chmod 0644 "/usr/lib/systemd/user/${DAEMON_NAME}.service"
chown root:root "/usr/lib/systemd/user/${DAEMON_NAME}.service"

echo "Enabling and starting ${DAEMON_NAME}.service for ${DEF_USER}..."
su - "${DEF_USER}" -c "XDG_RUNTIME_DIR=/run/user/${UID_NUM} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${UID_NUM}/dbus/user_bus_socket systemctl --user daemon-reload" || true
su - "${DEF_USER}" -c "XDG_RUNTIME_DIR=/run/user/${UID_NUM} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${UID_NUM}/dbus/user_bus_socket systemctl --user enable --now ${DAEMON_NAME}.service" || true

update-desktop-database /usr/share/applications 2>/dev/null || true
echo "FishWhatsApp installed successfully!"
