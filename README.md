# FishWhatsApp (`harbour-fishwhatsapp`)

Native WhatsApp client for **Sailfish OS** (`aarch64`, tested on Fairphone 5) with full messaging, media, statuses, group chats, and encrypted **VoIP audio & video calling** (MLow 16 kHz + H.264) — running natively without Android AppSupport.

## Screenshots

| Chats | Conversation | VoIP Call | Settings |
| :---: | :---: | :---: | :---: |
| ![Chats](screenshots/01-chats.png) | ![Conversation](screenshots/02-conversation.png) | ![VoIP Call](screenshots/03-voip-call.png) | ![Settings](screenshots/04-settings.png) |

## Architecture

- **`daemon/` (`harbour-fishwhatsappd`)** — pure-Go (`Go 1.26`, `CGO_ENABLED=0`) background daemon running as a `systemd --user` service:
  - WhatsApp Multi-Device protocol via `github.com/polymorfa/hypermeow`,
  - Native VoIP engine (1:1 audio/video, audio-to-video upgrade, reactions, group calls, pure-Go **MLow** codec) via `github.com/purpshell/meowcaller`,
  - Full-duplex audio over PulseAudio (`parec`/`pacat` 16 kHz with earpiece / speaker / Bluetooth SCO port routing via `pactl`),
  - H.264 Annex-B video via `gst-launch-1.0` (`droidcamsrc`/`droidvenc` + `avdec_h264`),
  - Local SQLite store (`modernc.org/sqlite`) + native Sailfish OS D-Bus notifications & NGFD ringtones,
  - Local HTTP + Server-Sent Events API bound to `127.0.0.1:18745`.
- **`python/fishwhatsapp_bridge.py`** — lightweight PyOtherSide bridge (SSE → QML, OGG/Opus voice-note recording, safe file picker).
- **`qml/`** — native Sailfish OS Silica UI (Chats, Statuses, Calls, VoIP Call screen, QR & 8-digit phone-number pairing, Cover Page).

## Security Hardening (`v0.1.0`)

- **Kernel-enforced media & avatar confinement (`os.OpenRoot`):** `/api/media/` and `/api/avatars/` use Go 1.26 `os.OpenRoot` + `http.ServeFileFS` with strict filename validation and regular-file checks, blocking path traversal and symlink escapes out of the data directories (covered by unit tests in `daemon/api_security_test.go`).
- **Memory-safe daemon & reproducible flags:** Built with Go 1.26 (`CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`), preserving Go 1.26's default hybrid post-quantum TLS 1.3 key exchange (`X25519MLKEM768`).
- **End-to-End Encryption:** Messages and calls use WhatsApp/Signal protocol E2EE locally inside the companion daemon.

## Installation

### Option 1: From GitHub Release (on-device, no Go required)

Download `FishWhatsApp-v0.1.0.tar.gz` and `FishWhatsApp-v0.1.0.tar.gz.sha256` from the Releases page, verify the checksum, and install:

```bash
sha256sum -c FishWhatsApp-v0.1.0.tar.gz.sha256
tar -xzf FishWhatsApp-v0.1.0.tar.gz
cd FishWhatsApp-v0.1.0
devel-su ./install.sh --local
```

### Option 2: Build & deploy from source over SSH

```bash
./install.sh root@<PHONE_IP>
```

## On-Device Diagnostics

```bash
systemctl --user status harbour-fishwhatsappd
curl -s http://127.0.0.1:18745/api/health
```
