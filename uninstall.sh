#!/bin/sh
# SPDX-License-Identifier: MIT
# uninstall.sh - Complete, clean uninstaller for FishWhatsApp (harbour-fishwhatsapp)
#
# By default, performs a COMPLETE clean uninstall: stops and disables the
# harbour-fishwhatsappd systemd user daemon, removes all system files
# (/usr/share, /usr/bin/harbour-fishwhatsappd, PulseAudio policy, desktop entry,
# icons) AND purges all per-user WhatsApp session data (whatsmeow.db), local
# chat history (app.db), downloaded media, avatars, logs, config, and cache.
#
# Usage:
#   Directly on phone (complete clean uninstall):
#     devel-su sh uninstall.sh
#     devel-su sh /usr/share/harbour-fishwhatsapp/uninstall.sh
#
#   Keep paired WhatsApp session, chat history & media:
#     devel-su sh uninstall.sh --keep-data
#
#   From PC over SSH:
#     sh uninstall.sh defaultuser@192.168.2.15
#     sh uninstall.sh root@192.168.100.121 --keep-data
set -eu

APP_NAME="harbour-fishwhatsapp"
DAEMON_NAME="harbour-fishwhatsappd"
APP_TITLE="FishWhatsApp"
LOCAL_MODE=0
KEEP_DATA=0
REMOTE=""

# === Argument Parsing ===
# Parses CLI flags for local execution, remote SSH target, and optional user-data retention.
for arg in "$@"; do
    case "$arg" in
        --local)      LOCAL_MODE=1 ;;
        --keep-data)  KEEP_DATA=1 ;;
        --purge|-y|--yes) ;;
        -h|--help)
            sed -n '3,22p' "$0"
            exit 0
            ;;
        *)
            if [ -z "$REMOTE" ]; then
                REMOTE="$arg"
            else
                echo "Unknown argument: $arg" >&2
                exit 1
            fi
            ;;
    esac
done

# === Remote SSH Uninstallation ===
# Uploads the uninstaller script to the target device and invokes it remotely as root.
# Remote SSH mode
if [ "$LOCAL_MODE" -eq 0 ] && [ -n "$REMOTE" ]; then
    case "$REMOTE" in
        *@*) ;;
        *)   REMOTE="defaultuser@${REMOTE}" ;;
    esac
    REMOTE_USER="${REMOTE%@*}"
    EXTRA="--local"
    [ "$KEEP_DATA" -eq 1 ] && EXTRA="$EXTRA --keep-data"

    echo "[1/3] Uploading ${APP_TITLE} uninstaller to ${REMOTE}..."
    ssh "$REMOTE" "cat > /tmp/${APP_NAME}-uninstall.sh && chmod 0755 /tmp/${APP_NAME}-uninstall.sh" < "$0"

    echo "[2/3] Running uninstaller on device..."
    if [ "$REMOTE_USER" = "root" ]; then
        ssh "$REMOTE" "sh /tmp/${APP_NAME}-uninstall.sh ${EXTRA}"
    else
        echo "      (Enter your Sailfish OS Developer Mode password when prompted by devel-su)"
        ssh -t "$REMOTE" "devel-su sh /tmp/${APP_NAME}-uninstall.sh ${EXTRA}"
    fi

    echo "[3/3] Cleaning up temporary files..."
    ssh "$REMOTE" "rm -f /tmp/${APP_NAME}-uninstall.sh" >/dev/null 2>&1 || true
    exit 0
fi

# === Privilege Elevation & Self-Relocation ===
# Elevates via devel-su when needed and copies itself to /tmp before removing /usr/share files.
# Auto-elevate with devel-su on device
if [ "$(id -u)" -ne 0 ]; then
    if command -v devel-su >/dev/null 2>&1; then
        echo "Elevating with devel-su (enter your Sailfish OS Developer Mode password)..."
        if [ "$KEEP_DATA" -eq 1 ]; then
            exec devel-su sh "$0" --local --keep-data
        else
            exec devel-su sh "$0" --local
        fi
    fi
    echo "ERROR: Please run as root (devel-su sh uninstall.sh)" >&2
    exit 1
fi

# If invoked from inside /usr/share/${APP_NAME}, re-exec from /tmp so self-removal is clean
case "$0" in
    /usr/share/${APP_NAME}/*)
        TMP_SELF="/tmp/${APP_NAME}-uninstall-$$.sh"
        cp -f "$0" "$TMP_SELF"
        chmod 0755 "$TMP_SELF"
        if [ "$KEEP_DATA" -eq 1 ]; then
            exec sh "$TMP_SELF" --local --keep-data
        else
            exec sh "$TMP_SELF" --local
        fi
        ;;
    /tmp/${APP_NAME}-uninstall-*.sh)
        trap 'rm -f "$0"' EXIT INT TERM
        ;;
esac

DEF_USER="defaultuser"
[ -d /home/defaultuser ] || DEF_USER="nemo"
DEF_HOME="/home/${DEF_USER}"
DEF_UID="$(id -u "$DEF_USER" 2>/dev/null || echo 100000)"
USER_ENV="XDG_RUNTIME_DIR=/run/user/${DEF_UID} DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/${DEF_UID}/dbus/user_bus_socket"

# === Daemon Stop & System File Removal ===
# Disables harbour-fishwhatsappd, terminates UI/audio helpers, and removes binaries, units, and icons.
echo "Uninstalling ${APP_TITLE} (${APP_NAME})..."

# 1. Stop and disable background daemon + close running UI
echo "Stopping and disabling ${DAEMON_NAME}.service..."
su - "$DEF_USER" -c "${USER_ENV} systemctl --user disable --now ${DAEMON_NAME}.service" 2>/dev/null || true
pkill -x "${DAEMON_NAME}" 2>/dev/null || true
pkill -f "sailfish-qml.*${APP_NAME}" 2>/dev/null || true
pkill -x "fishwhatsapp-audio" 2>/dev/null || true
sleep 0.5

# 2. Remove system application files, daemon binary, systemd unit, PulseAudio policy, desktop entry, and icons
rm -rf "/usr/share/${APP_NAME}"
rm -f \
    "/usr/bin/${DAEMON_NAME}" \
    "/usr/bin/fishwhatsapp-audio" \
    "/usr/lib/systemd/user/${DAEMON_NAME}.service" \
    "/etc/pulse/xpolicy.conf.d/60-fishwhatsapp.conf" \
    "/usr/share/applications/${APP_NAME}.desktop"

for sz in 86 108 128 172; do
    rm -f "/usr/share/icons/hicolor/${sz}x${sz}/apps/${APP_NAME}.png"
done

su - "$DEF_USER" -c "${USER_ENV} systemctl --user daemon-reload" 2>/dev/null || true

# === User Data Purge & Cache Refresh ===
# Purges WhatsApp session/history/media unless --keep-data is passed, then updates desktop/icon caches.
# 3. Remove all per-user WhatsApp session, chat history, media, config, and cache (unless --keep-data)
if [ "$KEEP_DATA" -eq 0 ]; then
    echo "Purging all per-user ${APP_TITLE} data (session, chats, media, config, cache)..."
    rm -rf \
        "${DEF_HOME}/.local/share/${APP_NAME}" \
        "${DEF_HOME}/.local/share/org.fishwhatsapp" \
        "${DEF_HOME}/.config/${APP_NAME}" \
        "${DEF_HOME}/.config/org.fishwhatsapp" \
        "${DEF_HOME}/.cache/${APP_NAME}" \
        "${DEF_HOME}/.cache/org.fishwhatsapp"
else
    echo "Preserving per-user WhatsApp session, chats, and media (--keep-data)."
fi

# 4. Refresh Sailfish OS desktop & icon caches
update-desktop-database /usr/share/applications >/dev/null 2>&1 || true
gtk-update-icon-cache -f /usr/share/icons/hicolor >/dev/null 2>&1 || true

if [ "$KEEP_DATA" -eq 0 ]; then
    echo "Done! ${APP_TITLE}, its background daemon, and all local user data have been completely removed."
else
    echo "Done! ${APP_TITLE} system files removed (paired session & chat history preserved)."
fi
