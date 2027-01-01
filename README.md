# FishWhatsApp (`harbour-fishwhatsapp`)

Native WhatsApp client for **Sailfish OS** (`aarch64`, tested on Fairphone 5) with full messaging, media, statuses, group chats, and encrypted **VoIP audio & video calling** (MLow 16 kHz + H.264) — running natively without Android AppSupport.

## Screenshots

| Chats | Conversation | VoIP Call | Settings |
| :---: | :---: | :---: | :---: |
| ![Chats](screenshots/01-chats.png) | ![Conversation](screenshots/02-conversation.png) | ![VoIP Call](screenshots/03-voip-call.png) | ![Settings](screenshots/04-settings.png) |

## What's New

### `v0.1.10` — Direct Camera Capture (`+` Menu), Wi-Fi VoIP Earpiece Fix & Local API Hardening

- **New `+` Composer Menu & Direct Sailfish OS Camera Integration (`ConversationPage.qml`, `fishwhatsapp_bridge.py`, `daemon/wa.go`):**
  - Replaced the paperclip icon in conversations with a **`+`** action drawer providing **Insert attachment** (existing file picker with microSD support), **Take photo (rear camera)** (`com.jolla.camera.ui.showViewfinder`), and **Take photo (front camera)** (`com.jolla.camera.ui.showFrontViewfinder(true)`).
  - Automatically detects the newly snapped photo from the default Sailfish OS Camera app (`~/Pictures/Camera` and mounted microSD camera folders), returns to FishWhatsApp with a thumbnail preview and optional caption, keeps the sent photo visible inside the chat bubble, and immediately deletes the original camera capture from `~/Pictures/Camera` along with any freedesktop/Sailfish Gallery thumbnail cache entries (`0600` private app media storage, QML `cache: false`).
- **Wi-Fi VoIP Earpiece Audio Routing Fix (`daemon/voip.go`, `daemon/notify.go`, `daemon/wa.go`):**
  - Added an event-driven PulseAudio route guard (`pactl subscribe` active only during calls/ringback, 80 ms debounce) and active-port verification after stream startup so Sailfish OHM / `module-policy-enforcement` (`ihf` `delayed_port_change` triggered on fast Wi-Fi call setup, ringtone teardown, or system sounds) can no longer leave `sink.primary_output` stuck on `output-speaker` when in earpiece mode.
  - Suppressed audible NGFD IM notification feedback during active VoIP calls (`NotifyMessageSilentWithCount`) so incoming messages mid-call never hijack the handset earpiece back to speakerphone.
- **Zero-Friction Local API & Process Hardening (`daemon/api.go`, `daemon/main.go`, `daemon/hardening_linux.go`):**
  - Enforced a random 256-bit per-session loopback auth token (`api.token`, `0600`) via `X-FishWhatsApp-Token` across REST, SSE, and media endpoints, blocked non-loopback `Host` headers and cross-origin `Origin` headers, tightened app data directory permissions to `0700`/`0600`, and enabled Linux `prctl(PR_SET_DUMPABLE, 0)` on the daemon process.

### `v0.1.9` — microSD Card File Reading Support & Group Chat Names, Usernames & Mentions

- **microSD Card Support for Reading & Attaching Files:** Added automatic detection of mounted Sailfish OS microSD volumes (`/proc/mounts`, `/run/media/<user>/...`, `/media/sdcard/...`) in `python/fishwhatsapp_bridge.py` (`os.scandir` for fast directory browsing and symlink deduplication) and added a quick storage switcher bar (**Internal** / **microSD**), one-tap parent folder (`..`) navigation, and expanded media format filters in `SafeFilePickerPage.qml` so photos, videos, audio, and documents can be picked and sent directly from microSD cards.
- **Individual Sender Names & Usernames on Chat List and Inside Group Chats:**
  - **Chat list (`MainPage.qml`):** Group chat previews now display the individual sender name (`Name: message`) and show who is typing/recording (`Name typing…`), while unnamed groups automatically display their members' names / `@usernames` instead of a generic `WhatsApp Group` label.
  - **Inside group chats (`ConversationPage.qml`, `daemon/wa.go`, `daemon/store.go`):** Fixed `HistorySync` participant extraction (`WebMessageInfo.Participant`), prevented placeholder `WhatsApp Contact` labels from discarding `PushName` on `@lid` senders, added automatic `LID ↔ PN` and `@username` ingestion from group participant rosters, resolved raw `@<id>` mentions to `@Name` / `@username` in messages, captions, and quoted replies, added a group member summary subtitle in the conversation header, and improved per-sender color-coded labels inside message bubbles.

### `v0.1.8` — Duplicate Conversation Deduplication & Full Local Data Reset

- **Automatic LID / Phone-Number Conversation Deduplication:** Canonicalizes 1:1 WhatsApp JIDs (`@lid`, legacy `@c.us`, and `:device` suffixes) to a single canonical `@s.whatsapp.net` thread across history sync, incoming/outgoing messages, receipts, typing indicators, and avatars, and automatically merges any pre-existing duplicate conversations in `app.db` without losing messages, media, or contact names.
- **Clean Logout & In-App Full Data Reset:** Logging out now cleanly clears local chats, messages, contacts, media, avatars, and cached WhatsApp session/LID tables instead of leaving stale threads behind. Added a dedicated **Clear all local data & reset** button (with Sailfish OS `RemorsePopup` confirmation) in **Settings** (`POST /api/reset`) so users can start completely fresh without touching the terminal.

### `v0.1.7` — Stability Improvements & Bug Fixes

- **General stability improvements and fixes for reported issues:** Improved background daemon startup reliability across Sailfish OS user environments (`defaultuser` and `nemo`), added automatic daemon recovery when generating a QR code or pairing code, and surfaced clearer diagnostic feedback when the daemon fails to start.

### `v0.1.6` — Light Ambience Contrast, Brighter Composer & Cleaner Updates

- **Light Ambience (Snow White / Airy) & Dark Ambience Contrast:** Updated the conversation screen, message composer bar, text input field, and adjacent attachment/microphone/send buttons to adapt cleanly to Sailfish OS light (`Theme.DarkOnLight`) and dark ambiences with crisp, readable icons and text.
- **Consistent Contrast Across Chat, VoIP & Status Screens:** Added explicit icon and label contrast on chat headers, dark message bubbles (quotes, voice note controls, reactions), VoIP call buttons (including active mute state), and status background swatches.
- **Automatic UI Reload on Upgrade:** Updated `install.sh` to close any running FishWhatsApp UI instance during installation so updated QML layouts take effect immediately on next launch.

### `v0.1.5` — Reliable Sailfish OS Events View Notifications, Audible NGFD IM Alerts, VoIP Mic Fix & RPM Packaging

- **Fixed silent IM notifications (`x-nemo-feedback = "chat_exists,chat"`):** On Sailfish OS NGFD (`/usr/share/ngfd/events.d/chat.ini`), overriding `x-nemo.messaging.im` with `"chat"` alone only triggered silent haptic vibration without sound. Switching to `"chat_exists,chat"` restores the native Sailfish OS IM alert tone (`im.alert.tone`), LED pulse (`PatternCommunicationIM`), and haptic vibration on every incoming message.
- **Fixed missing/disappearing notifications in the Sailfish OS Events View (pull-out side panel):** Changed `expire_timeout` from `5000` ms to `-1` (persistent) and added full Sailfish OS Lipstick hints (`x-nemo-display-on`, `x-nemo-priority=120`, `x-nemo-timestamp`, `x-nemo-item-count`, `x-nemo-user-removable`). Incoming messages now group cleanly per chat, always wake the banner & sound on new messages, and automatically clear from Events View when you open/read the chat (`MarkChatRead` → `ClearChat`).
- **Automatic D-Bus reconnect & Lipstick startup ordering:** Added `Connected()` checks and automatic D-Bus session/system reconnect with retry in `daemon/notify.go` (covered by `daemon/notify_test.go`), plus `After=lipstick.service` in `harbour-fishwhatsappd.service`.
- **VoIP Microphone Routing Fix:** Updated QML `Nemo.Policy` audio focus class to `"player"` (preventing Sailfish OHM from forcing `source.primary_input` onto silent cellular modem `input-voice_call`) alongside improved VoIP audio routing in `daemon/voip.go`.
- **Official Sailfish OS `aarch64` RPM Packaging & GitHub Releases:** Added `rpm/harbour-fishwhatsapp.spec` and automated `.github/workflows/build-rpm.yml` building and attaching `.rpm` + `.sha256` packages to GitHub Releases.

### `v0.1.4` — Native Sailfish OS Phone Call Audio Profile (`voicecall` / `policy.group = call`) & Calibrated Earpiece Volume

- **Exact Sailfish OS cellular voice-call audio routing (`voicecall` profile + `policy.group = call`):** Switches `droid_card.primary` to the exact `voicecall` profile used by native Sailfish OS phone calls (`earpieceforcall`), forces `sink.primary_output` strictly onto `output-earpiece` (hardware `Receiver` amplifier only, bottom loudspeaker powered off) and `source.primary_input` onto `input-builtin_mic`, and installs a dedicated PulseAudio policy rule (`/etc/pulse/xpolicy.conf.d/60-fishwhatsapp.conf` + hardlinked `/usr/bin/fishwhatsapp-audio`) so FishWhatsApp call streams enter Sailfish OS's native `policy.group = call` on `sink.primary_output` from millisecond zero instead of being hijacked into the `player` / `sink.deep_buffer` media group.
- **Native Sailfish OHM `call` audio resource (`Nemo.Policy`):** Acquires `applicationClass: "call"` (`AudioPlayback` + `AudioRecorder`) while a call is active, corking background media and integrating cleanly with Sailfish OS call audio policy.
- **Calibrated separate Earpiece & Speaker call volumes + hardware Volume keys:** Applies natural handset earpiece gain (`42%` default + `-5.2 dB` earpiece headroom) separately from hands-free speaker volume (`78%` default), persisted across calls, with live control via both the phone's physical Volume Up/Down keys (`Resource.ScaleButton`) and an on-screen in-call volume slider (`POST /api/call/volume`).

### `v0.1.3` — Automatic System Language Detection & Full Bilingual UI (EN / PL)

- **Automatic Sailfish OS locale detection across all layers:** FishWhatsApp now automatically detects the active Sailfish OS system language (`LC_ALL` / `LC_MESSAGES` / `LANG` / `LANGUAGE` → `~/.config/locale.conf` → `/etc/locale.conf` → `Qt.locale().name`) across the QML UI, PyOtherSide bridge, and Go background daemon (`daemon/locale.go`, covered by unit tests in `daemon/locale_test.go`).
- **Complete English & Polish localization:** All screens (Chats, Conversation, VoIP Call, Statuses, Pairing, New Chat / Group, Chat Info, Media Viewer, File Picker, Settings, Cover Page), D-Bus incoming call notifications, chat list media previews, and bridge error messages now adapt automatically — displaying native Polish on `pl` systems and clean English on all other Sailfish OS locales.
- **Dynamic WhatsApp client locale identity:** `harbour-fishwhatsappd` now reports the detected system ISO 639-1 language and ISO 3166-1 country (`LocaleLanguageIso6391` / `LocaleCountryIso31661Alpha2`) instead of a hardcoded `pl-PL` identity, and displays the active detected language in Settings.

### `v0.1.2` — Hardware Earpiece Mode (`communication` Profile) & Incoming Ringtone D-Bus Fix

- **True hardware handset earpiece mode (fixes loud speakerphone-like volume during calls):** Switches `droid_card.primary` to the `communication` profile (`AUDIO_MODE_IN_COMMUNICATION`) during active VoIP calls and bounces `sink.primary_output` through `output-parking` when applying the target port (`output-earpiece`, `output-speaker`, or `output-bluetooth_sco`). On dual-amplifier droid-hal devices (such as Fairphone 5), this forces the audio HAL to load the quiet handset `Receiver` amplifier profile and power off the bottom loudspeaker instead of staying stuck in stereo `Music` mode. Restores the `default` profile and `output-speaker` automatically when the call ends.
- **Incoming call ringtone D-Bus fix:** Connects to the **system** D-Bus for `com.nokia.NonGraphicFeedback1.Backend` (`voip_ringtone` with `ringtone` fallback) instead of the session bus, fixing incoming VoIP ringtone playback on Sailfish OS.

### `v0.1.1` — VoIP Outgoing Ringback & Sailfish OS PulseAudio Routing Fix

- **Outgoing VoIP ringback & call-end tones:** Added a pure-Go 16 kHz PCM tone synthesizer (`daemon/voip.go`) that plays a smooth 425 Hz outgoing ringback tone (1 s on / 3 s off) as soon as an outgoing call starts, stops immediately when the call is answered or ended, and plays a brief busy/rejected or remote-disconnect tone when the remote party declines or hangs up (covered by unit tests in `daemon/voip_audio_test.go`).
- **Sailfish OS PulseAudio VoIP sink routing fix:** On Sailfish OS, `module-policy-enforcement` assigns `pacat` streams to the `player` group and reroutes them from `sink.primary_output` to `sink.deep_buffer`, breaking earpiece/speaker port switching. The daemon now pins active VoIP and ringback `pacat` streams back to `sink.primary_output` (`pactl move-sink-input` with `LC_ALL=C` parsing) and applies the selected audio port (`output-earpiece`, `output-speaker`, or `output-bluetooth_sco`) live — both while ringing and during an active call.
- **Reproducible installer build flags:** Updated `install.sh` to pass `-trimpath` alongside `-ldflags="-s -w"`.

### `v0.1.0` — Initial Stable Release & Security Hardening

- **Kernel-enforced media & avatar confinement (`os.OpenRoot`):** `/api/media/` and `/api/avatars/` use Go 1.26 `os.OpenRoot` + `http.ServeFileFS` with strict filename validation and regular-file checks, blocking path traversal and symlink escapes out of the data directories (covered by unit tests in `daemon/api_security_test.go`).
- **Memory-safe daemon & reproducible flags:** Built with Go 1.26 (`CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`), preserving Go 1.26's default hybrid post-quantum TLS 1.3 key exchange (`X25519MLKEM768`).
- **End-to-End Encryption:** Messages and calls use WhatsApp/Signal protocol E2EE locally inside the companion daemon.

## Architecture

- **`daemon/` (`harbour-fishwhatsappd`)** — pure-Go (`Go 1.26`, `CGO_ENABLED=0`) background daemon running as a `systemd --user` service:
  - WhatsApp Multi-Device protocol via `github.com/polymorfa/hypermeow`,
  - Native VoIP engine (1:1 audio/video, audio-to-video upgrade, reactions, group calls, pure-Go **MLow** codec) via `github.com/purpshell/meowcaller`,
  - Full-duplex audio over PulseAudio (`parec`/`pacat` 16 kHz pinned to `sink.primary_output` with live earpiece / speaker / Bluetooth SCO port routing via `pactl`, plus local outgoing ringback and disconnect tones),
  - H.264 Annex-B video via `gst-launch-1.0` (`droidcamsrc`/`droidvenc` + `avdec_h264`),
  - Local SQLite store (`modernc.org/sqlite`) + native Sailfish OS D-Bus notifications & NGFD ringtones,
  - Local HTTP + Server-Sent Events API bound to `127.0.0.1:18745`.
- **`python/fishwhatsapp_bridge.py`** — lightweight PyOtherSide bridge (SSE → QML, OGG/Opus voice-note recording, safe file picker).
- **`qml/`** — native Sailfish OS Silica UI (Chats, Statuses, Calls, VoIP Call screen, QR & 8-digit phone-number pairing, Cover Page).

## Installation

### Option 1: Sailfish OS `aarch64` RPM Package (Recommended)

Download `harbour-fishwhatsapp-0.1.10-1.aarch64.rpm` and `harbour-fishwhatsapp-0.1.10-1.aarch64.rpm.sha256` from the [Releases](https://github.com/ihusky02/FishWhatsApp/releases) page, verify the checksum, and install:

```bash
sha256sum -c harbour-fishwhatsapp-0.1.10-1.aarch64.rpm.sha256
devel-su pkcon install-local harbour-fishwhatsapp-0.1.10-1.aarch64.rpm
```

### Option 2: From GitHub Release tarball (on-device, no Go required)

Download `FishWhatsApp-v0.1.4.tar.gz` and `FishWhatsApp-v0.1.4.tar.gz.sha256` from the Releases page, verify the checksum, and install:

```bash
sha256sum -c FishWhatsApp-v0.1.4.tar.gz.sha256
tar -xzf FishWhatsApp-v0.1.4.tar.gz
cd FishWhatsApp-v0.1.4
devel-su ./install.sh --local
```

### Option 3: Build & deploy from source over SSH

```bash
./install.sh root@<PHONE_IP>
```

## Updating

Updating preserves your paired WhatsApp session, chat history, contacts, call logs, and downloaded media (`~/.local/share/harbour-fishwhatsapp/`). The installer automatically stops the running daemon, replaces `/usr/bin/harbour-fishwhatsappd` and `/usr/share/harbour-fishwhatsapp/`, reloads systemd, and restarts `harbour-fishwhatsappd.service`.

### Option 1: Update directly on Sailfish OS (from GitHub Release)

1. Close the FishWhatsApp app if it is currently open.
2. Download the latest `FishWhatsApp-vX.Y.Z.tar.gz` and `FishWhatsApp-vX.Y.Z.tar.gz.sha256` from the [Releases](https://github.com/ihusky02/FishWhatsApp/releases) page to your phone.
3. Verify the checksum and run the local installer:

```bash
sha256sum -c FishWhatsApp-v0.1.4.tar.gz.sha256
tar -xzf FishWhatsApp-v0.1.4.tar.gz
cd FishWhatsApp-v0.1.4
devel-su ./install.sh --local
```

4. Reopen FishWhatsApp and verify the daemon is running (`systemctl --user status harbour-fishwhatsappd`).

### Option 2: Update from source over SSH

```bash
git pull --ff-only
./install.sh root@<PHONE_IP>
```

If FishWhatsApp was open on the phone during the update, close and reopen the app so the updated QML/Python UI files are loaded.

## On-Device Diagnostics

```bash
systemctl --user status harbour-fishwhatsappd
curl -s http://127.0.0.1:18745/api/health
```

## Complete Uninstall (`uninstall.sh`)

Every installation ships with a built-in clean uninstaller ([`uninstall.sh`](uninstall.sh)) installed to `/usr/share/harbour-fishwhatsapp/uninstall.sh`. By default it stops and disables `harbour-fishwhatsappd.service` and removes **everything** — `/usr/share/harbour-fishwhatsapp`, `/usr/bin/harbour-fishwhatsappd`, `/usr/bin/fishwhatsapp-audio`, PulseAudio call policy (`/etc/pulse/xpolicy.conf.d/60-fishwhatsapp.conf`), systemd user unit, desktop entry, icons, and all per-user WhatsApp session data (`whatsmeow.db`), local chat history (`app.db`), media, avatars, config, and cache (`~/.local/share/harbour-fishwhatsapp`, `~/.local/share/org.fishwhatsapp`, `~/.config/*`, `~/.cache/*`).

```bash
# Complete clean uninstall directly on Sailfish OS (removes app, daemon & all local session/chat data):
devel-su sh /usr/share/harbour-fishwhatsapp/uninstall.sh

# Or from the cloned repository (local or remote over SSH):
devel-su sh uninstall.sh
sh uninstall.sh defaultuser@192.168.2.15

# Remove only system files & daemon while keeping your paired WhatsApp session and chat history:
devel-su sh /usr/share/harbour-fishwhatsapp/uninstall.sh --keep-data
```
