#!/usr/bin/env python3
"""PyOtherSide bridge between Sailfish OS Silica QML and harbour-fishwhatsappd."""

import hashlib
import http.client
import json
import os
import pwd
import re
import shutil
import signal
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

try:
    import pyotherside
except ImportError:
    pyotherside = None

# === Daemon Connection & Thread-Local HTTP Client ===
# Configures the loopback daemon endpoint and maintains reusable keep-alive HTTP connections per thread.
BASE_URL = os.environ.get("FISHWHATSAPP_URL", "http://127.0.0.1:18745")
_PARSED_URL = urllib.parse.urlparse(BASE_URL)
_HTTP_HOST = _PARSED_URL.hostname or "127.0.0.1"
_HTTP_PORT = _PARSED_URL.port or 18745
DATA_DIR = os.path.expanduser("~/.local/share/harbour-fishwhatsapp")

_sse_started = False
_sse_lock = threading.Lock()
_http_local = threading.local()
_token_lock = threading.Lock()
_api_token_cache = ""
_rec_lock = threading.Lock()
_rec_proc = None
_rec_path = ""
_rec_started_at = 0.0
_cam_lock = threading.Lock()
_cam_stop_evt = None
_cam_session = None


def _read_api_token(force_reload=False):
    global _api_token_cache
    with _token_lock:
        if _api_token_cache and not force_reload:
            return _api_token_cache
        token_path = os.path.join(DATA_DIR, "api.token")
        try:
            with open(token_path, "r", encoding="utf-8") as fh:
                tok = fh.read().strip()
                if tok:
                    _api_token_cache = tok
                    return tok
        except OSError:
            pass
        return _api_token_cache


def get_api_token():
    return _read_api_token(force_reload=True)


def _emit(name, payload):
    if pyotherside is not None:
        pyotherside.send(name, payload)


def _get_conn(timeout):
    conn = getattr(_http_local, "conn", None)
    if conn is None:
        conn = http.client.HTTPConnection(_HTTP_HOST, _HTTP_PORT, timeout=timeout)
        _http_local.conn = conn
    else:
        conn.timeout = timeout
        if conn.sock is not None:
            try:
                conn.sock.settimeout(timeout)
            except Exception:
                pass
    return conn


def _reset_conn():
    conn = getattr(_http_local, "conn", None)
    if conn is not None:
        try:
            conn.close()
        except Exception:
            pass
        _http_local.conn = None


def _request(method, path, payload=None, timeout=20):
    data = None
    base_headers = {"Accept": "application/json", "Connection": "keep-alive"}
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        base_headers["Content-Type"] = "application/json"

    for attempt in range(2):
        try:
            headers = dict(base_headers)
            tok = _read_api_token(force_reload=(attempt > 0))
            if tok:
                headers["X-FishWhatsApp-Token"] = tok
            conn = _get_conn(timeout)
            conn.request(method, path, body=data, headers=headers)
            resp = conn.getresponse()
            raw = resp.read().decode("utf-8")
            if resp.status == 401 and attempt == 0:
                _reset_conn()
                continue
            if resp.status >= 400:
                try:
                    err_body = json.loads(raw)
                    if isinstance(err_body, dict):
                        err_body.setdefault("ok", False)
                        return err_body
                except Exception:
                    pass
                return {"ok": False, "error": f"HTTP {resp.status}: {resp.reason}"}
            if not raw:
                return {"ok": True}
            return json.loads(raw)
        except Exception as e:
            _reset_conn()
            if attempt == 0:
                continue
            return {"ok": False, "error": str(e)}


def get_data_dir():
    return DATA_DIR


# === System Locale Detection ===
# Resolves the active Sailfish OS language and country from environment variables or locale.conf files.
_DEFAULT_COUNTRY = {
    "pl": "PL", "en": "US", "de": "DE", "fr": "FR", "es": "ES",
    "it": "IT", "fi": "FI", "sv": "SE", "cs": "CZ", "sk": "SK",
    "nl": "NL", "pt": "PT", "ru": "RU", "uk": "UA", "no": "NO",
    "da": "DK", "hu": "HU", "ro": "RO", "tr": "TR",
}


def detect_system_locale():
    """Detect active Sailfish OS language (env vars -> ~/.config/locale.conf -> /etc/locale.conf)."""
    raw = ""
    for var in ("LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"):
        val = (os.environ.get(var) or "").strip()
        if val and val.lower() not in ("c", "posix", "c.utf-8", "c.utf8"):
            raw = val.split(":")[0].strip()
            break
    if not raw:
        for path in (os.path.expanduser("~/.config/locale.conf"), "/etc/locale.conf"):
            if not os.path.isfile(path):
                continue
            try:
                found = {}
                with open(path, "r", encoding="utf-8", errors="ignore") as f:
                    for line in f:
                        line = line.strip()
                        if not line or line.startswith("#") or "=" not in line:
                            continue
                        k, v = line.split("=", 1)
                        v = v.strip().strip('"').strip("'")
                        if v and v.lower() not in ("c", "posix", "c.utf-8", "c.utf8"):
                            found[k.strip()] = v
                for key in ("LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"):
                    if key in found:
                        raw = found[key].split(":")[0].strip()
                        break
                if raw:
                    break
            except OSError:
                pass
    if not raw:
        raw = "en_US.UTF-8"

    base = re.split(r"[.@]", raw)[0]
    parts = re.split(r"[_-]", base)
    lang = parts[0].lower() if parts and len(parts[0]) == 2 and parts[0].isalpha() else "en"
    country = (
        parts[1].upper()
        if len(parts) > 1 and len(parts[1]) == 2 and parts[1].isalpha()
        else _DEFAULT_COUNTRY.get(lang, "US")
    )
    ui_lang = "pl" if lang == "pl" else "en"
    return {
        "lang": ui_lang,
        "system_lang": lang,
        "country": country,
        "bcp47": f"{lang}-{country}",
        "raw": raw,
    }


def _py_tr(en_str, pl_str):
    return pl_str if detect_system_locale()["lang"] == "pl" else en_str


# === Daemon Lifecycle & SSE Event Stream ===
# Ensures harbour-fishwhatsappd is running and subscribes to its Server-Sent Events stream for QML.
def _read_daemon_log_hint():
    """Return the last non-empty diagnostic line from daemon.log (tail-read only)."""
    log_path = os.path.join(DATA_DIR, "daemon.log")
    try:
        if not os.path.isfile(log_path):
            return ""
        size = os.path.getsize(log_path)
        read_len = min(size, 4096)
        with open(log_path, "rb") as fh:
            if size > read_len:
                fh.seek(size - read_len)
            chunk = fh.read(read_len).decode("utf-8", errors="replace")
        for line in reversed(chunk.splitlines()):
            cleaned = line.strip()
            if cleaned:
                return cleaned[-180:]
    except OSError:
        pass
    return ""


def ensure_daemon():
    """Ensure harbour-fishwhatsappd is running locally."""
    res = _request("GET", "/api/health", timeout=2)
    if res.get("ok"):
        return res

    # Try systemd --user first
    try:
        subprocess.run(
            ["systemctl", "--user", "start", "harbour-fishwhatsappd.service"],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=4,
            check=False,
        )
    except Exception:
        pass

    for _ in range(10):
        time.sleep(0.3)
        res = _request("GET", "/api/health", timeout=2)
        if res.get("ok"):
            return res

    # Direct fallback launch
    daemon_bin = "/usr/bin/harbour-fishwhatsappd"
    if not os.path.exists(daemon_bin):
        return {
            "ok": False,
            "error": _py_tr(
                f"Daemon binary missing ({daemon_bin}). Please reinstall FishWhatsApp.",
                f"Brak pliku binarnego demona ({daemon_bin}). Zainstaluj FishWhatsApp ponownie.",
            ),
        }

    proc = None
    try:
        os.makedirs(DATA_DIR, exist_ok=True)
        with open(os.path.join(DATA_DIR, "daemon.log"), "a", encoding="utf-8") as log_file:
            proc = subprocess.Popen(
                [daemon_bin],
                stdout=log_file,
                stderr=log_file,
                start_new_session=True,
            )
    except Exception as e:
        return {"ok": False, "error": _py_tr(f"Failed to start daemon: {e}", f"Nie udało się uruchomić demona: {e}")}

    # Wait up to ~10.5s (handles slower first-boot SQLite migrations) while aborting early on immediate crash
    for _ in range(30):
        time.sleep(0.35)
        res = _request("GET", "/api/health", timeout=2)
        if res.get("ok"):
            return res
        if proc is not None and proc.poll() is not None:
            break

    hint = _read_daemon_log_hint()
    exit_note = f" (exit {proc.returncode})" if (proc is not None and proc.returncode is not None) else ""
    base_err = _py_tr(
        f"Daemon harbour-fishwhatsappd is not responding{exit_note}",
        f"Demon harbour-fishwhatsappd nie odpowiada{exit_note}",
    )
    if hint:
        base_err = f"{base_err}: {hint}"
    return {"ok": False, "error": base_err}


def _sse_loop():
    while True:
        try:
            headers = {"Accept": "text/event-stream"}
            tok = _read_api_token(force_reload=True)
            if tok:
                headers["X-FishWhatsApp-Token"] = tok
            req = urllib.request.Request(
                BASE_URL + "/api/events",
                headers=headers,
            )
            with urllib.request.urlopen(req, timeout=None) as resp:
                for raw_line in resp:
                    line = raw_line.decode("utf-8", errors="ignore").strip()
                    if not line.startswith("data:"):
                        continue
                    data_str = line[5:].strip()
                    if not data_str:
                        continue
                    try:
                        evt = json.loads(data_str)
                        _emit("wa_event", evt)
                    except Exception:
                        pass
        except Exception:
            time.sleep(1.5)


def init_bridge():
    global _sse_started
    health = ensure_daemon()
    tok = _read_api_token(force_reload=True)
    if isinstance(health, dict):
        if health.get("ok") and "state" not in health and tok:
            # Reload full authenticated health snapshot once token is read
            auth_health = _request("GET", "/api/health", timeout=3)
            if isinstance(auth_health, dict) and auth_health.get("ok"):
                health = auth_health
        health["locale"] = detect_system_locale()
        health["data_dir"] = DATA_DIR
        health["api_token"] = tok
    with _sse_lock:
        if not _sse_started:
            _sse_started = True
            t = threading.Thread(target=_sse_loop, daemon=True)
            t.start()
    return health


# === Session, Pairing & Presence API ===
# Proxies health checks, QR/phone pairing, connection state, presence, and VoIP toggle calls to the daemon.
# --- Session & Pairing ---

def get_health():
    return _request("GET", "/api/health", timeout=4)


def get_state():
    return _request("GET", "/api/state", timeout=5)


def start_qr():
    res = _request("POST", "/api/pair/qr", {})
    if res.get("ok"):
        return res
    # Auto-recover if the daemon was not running or still starting up
    health = ensure_daemon()
    if not health.get("ok"):
        return health
    return _request("POST", "/api/pair/qr", {})


def pair_phone(phone):
    res = _request("POST", "/api/pair/phone", {"phone": str(phone)}, timeout=30)
    if res.get("ok"):
        return res
    health = _request("GET", "/api/health", timeout=2)
    if not health.get("ok"):
        health = ensure_daemon()
        if not health.get("ok"):
            return health
        return _request("POST", "/api/pair/phone", {"phone": str(phone)}, timeout=30)
    return res


def reconnect():
    return _request("POST", "/api/reconnect", {})


def logout():
    return _request("POST", "/api/logout", {}, timeout=15)


def reset_all_data():
    return _request("POST", "/api/reset", {}, timeout=20)


def set_app_active(active):
    return _request("POST", "/api/presence", {"active": bool(active)}, timeout=5)


def set_voip_enabled(enabled):
    return _request("POST", "/api/settings/voip", {"enabled": bool(enabled)}, timeout=5)


def manual_sync():
    return _request("POST", "/api/sync", {}, timeout=10)


# === Chats, Contacts & Group Management API ===
# Lists chats and contacts, updates chat flags, sends typing indicators, and creates WhatsApp groups.
# --- Chats & Contacts ---

def list_chats(archived=False, query=""):
    qs = urllib.parse.urlencode({"archived": "1" if archived else "0", "q": query or ""})
    return _request("GET", f"/api/chats?{qs}")


def get_chat_info(jid):
    qs = urllib.parse.urlencode({"jid": jid})
    return _request("GET", f"/api/chat/info?{qs}")


def set_chat_flags(jid, archived=None, pinned=None, muted_until=None):
    body = {"jid": jid}
    if archived is not None:
        body["archived"] = bool(archived)
    if pinned is not None:
        body["pinned"] = bool(pinned)
    if muted_until is not None:
        body["muted_until"] = int(muted_until)
    return _request("POST", "/api/chat/flags", body)


def mark_read(jid):
    return _request("POST", "/api/chat/read", {"jid": jid})


def send_typing(jid, state):
    return _request("POST", "/api/chat/typing", {"jid": jid, "state": state}, timeout=5)


def list_contacts(query=""):
    qs = urllib.parse.urlencode({"q": query or ""})
    return _request("GET", f"/api/contacts?{qs}")


def create_group(name, participants):
    return _request("POST", "/api/groups/create", {"name": name, "participants": list(participants)}, timeout=20)


# === Messages, Media Transfer & Gallery Export ===
# Sends/edits/reacts/revokes messages, downloads attachments, and copies downloaded media to user folders.
# --- Messages & Media ---

def list_messages(jid, limit=80, before=0):
    qs = urllib.parse.urlencode({"jid": jid, "limit": int(limit), "before": int(before)})
    return _request("GET", f"/api/messages?{qs}")


def search_messages(query):
    qs = urllib.parse.urlencode({"q": query or ""})
    return _request("GET", f"/api/messages/search?{qs}")


def send_text(jid, text, quote_id=""):
    return _request("POST", "/api/messages/send", {"jid": jid, "text": text, "quote_id": quote_id or ""}, timeout=25)


def send_media(jid, file_path, media_kind="", caption="", duration_sec=0, ptt=False, delete_source=False):
    res = _request(
        "POST",
        "/api/messages/send_media",
        {
            "jid": jid,
            "file_path": file_path,
            "media_kind": media_kind or "",
            "caption": caption or "",
            "duration_sec": int(duration_sec or 0),
            "ptt": bool(ptt),
            "delete_source": bool(delete_source),
        },
        timeout=90,
    )
    if delete_source and isinstance(res, dict) and res.get("ok"):
        cleanup_ephemeral_photo(file_path)
    return res


def edit_message(jid, msg_id, text):
    return _request("POST", "/api/messages/edit", {"jid": jid, "msg_id": msg_id, "text": text})


def revoke_message(jid, msg_id):
    return _request("POST", "/api/messages/revoke", {"jid": jid, "msg_id": msg_id})


def react_message(jid, msg_id, emoji):
    return _request("POST", "/api/messages/react", {"jid": jid, "msg_id": msg_id, "emoji": emoji})


def download_media(jid, msg_id):
    return _request("POST", "/api/messages/download", {"jid": jid, "msg_id": msg_id}, timeout=90)


def save_media_to_gallery(rel_path, media_type="image"):
    src = os.path.join(DATA_DIR, "media", os.path.basename(rel_path))
    if not os.path.exists(src):
        return {"ok": False, "error": _py_tr("File not downloaded yet", "Plik nie został jeszcze pobrany")}
    if media_type == "image":
        dst_dir = os.path.expanduser("~/Pictures/FishWhatsApp")
    elif media_type == "video":
        dst_dir = os.path.expanduser("~/Videos/FishWhatsApp")
    else:
        dst_dir = os.path.expanduser("~/Downloads/FishWhatsApp")
    os.makedirs(dst_dir, exist_ok=True)
    dst = os.path.join(dst_dir, os.path.basename(src))
    shutil.copy2(src, dst)
    return {"ok": True, "path": dst}


# === WhatsApp Statuses & VoIP Call Control API ===
# Exposes status viewing/posting and full 1:1 or group VoIP call controls (answer, mute, route, video, reactions).
# --- Statuses ---

def list_statuses():
    return _request("GET", "/api/statuses")


def post_status(text="", file_path="", bg_color="#128C7E"):
    return _request(
        "POST",
        "/api/statuses/post",
        {"text": text or "", "file_path": file_path or "", "bg_color": bg_color or "#128C7E"},
        timeout=60,
    )


def mark_status_viewed(status_id):
    return _request("POST", "/api/statuses/view", {"id": status_id})


# --- VoIP Calls ---

def list_calls():
    return _request("GET", "/api/calls")


def get_call_state():
    return _request("GET", "/api/call/state")


def start_call(target, video=False):
    return _request("POST", "/api/call/start", {"target": target, "video": bool(video)}, timeout=25)


def start_group_call(group_jid="", targets=None, video=False):
    return _request(
        "POST",
        "/api/call/start",
        {"group_jid": group_jid or "", "targets": list(targets or []), "video": bool(video)},
        timeout=25,
    )


def answer_call():
    return _request("POST", "/api/call/answer", {})


def reject_call():
    return _request("POST", "/api/call/reject", {})


def hangup_call():
    return _request("POST", "/api/call/hangup", {})


def set_call_muted(muted):
    return _request("POST", "/api/call/mute", {"muted": bool(muted)})


def set_call_route(route):
    return _request("POST", "/api/call/route", {"route": route})


def set_call_volume(volume):
    return _request("POST", "/api/call/volume", {"volume": int(volume)})


def set_call_video(enabled=True, accept=False):
    return _request("POST", "/api/call/video", {"enabled": bool(enabled), "accept": bool(accept)})


def send_call_reaction(emoji):
    return _request("POST", "/api/call/react", {"emoji": emoji})


def set_call_hand(raised):
    return _request("POST", "/api/call/hand", {"raised": bool(raised)})


def add_call_participant(target):
    return _request("POST", "/api/call/add_participant", {"target": target})


# === Voice Note (PTT) Recording ===
# Captures push-to-talk audio via GStreamer Opus or parec WAV for voice message attachments.
# --- Voice Note (PTT) Recording ---

def start_voice_record():
    global _rec_proc, _rec_path, _rec_started_at
    with _rec_lock:
        if _rec_proc is not None:
            return {"ok": False, "error": "Nagrywanie już trwa"}
        tmp_dir = os.path.join(DATA_DIR, "tmp")
        os.makedirs(tmp_dir, exist_ok=True)
        ts = int(time.time() * 1000)

        gst = shutil.which("gst-launch-1.0")
        parec = shutil.which("parec")
        if gst:
            out_path = os.path.join(tmp_dir, f"ptt_{ts}.ogg")
            cmd = [
                gst, "-e", "-q",
                "pulsesrc", "device=source.primary_input", "!",
                "audioconvert", "!", "audioresample", "!",
                "opusenc", "bitrate=24000", "!",
                "oggmux", "!",
                "filesink", f"location={out_path}",
            ]
        elif parec:
            out_path = os.path.join(tmp_dir, f"ptt_{ts}.wav")
            cmd = [
                parec,
                "--file-format=wav",
                "--rate=16000",
                "--channels=1",
                "-d", "source.primary_input",
                out_path,
            ]
        else:
            return {"ok": False, "error": _py_tr("Missing gst-launch-1.0 and parec for voice recording", "Brak gst-launch-1.0 oraz parec do nagrywania")}

        try:
            _rec_proc = subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            _rec_path = out_path
            _rec_started_at = time.time()
            return {"ok": True, "path": out_path}
        except Exception as e:
            _rec_proc = None
            return {"ok": False, "error": str(e)}


def stop_voice_record():
    global _rec_proc, _rec_path, _rec_started_at
    with _rec_lock:
        proc = _rec_proc
        path = _rec_path
        dur = max(1, int(round(time.time() - _rec_started_at))) if _rec_started_at else 1
        _rec_proc = None
        _rec_path = ""
        _rec_started_at = 0.0

    if proc is None:
        return {"ok": False, "error": _py_tr("No active voice recording", "Brak aktywnego nagrania")}
    try:
        proc.send_signal(signal.SIGINT)
        proc.wait(timeout=3)
    except Exception:
        try:
            proc.terminate()
            proc.wait(timeout=2)
        except Exception:
            proc.kill()
    if not path or not os.path.exists(path) or os.path.getsize(path) < 100:
        return {"ok": False, "error": "Nagranie jest puste"}
    return {"ok": True, "path": path, "duration": dur}


def cancel_voice_record():
    res = stop_voice_record()
    p = res.get("path", "")
    if p and os.path.exists(p):
        try:
            os.remove(p)
        except Exception:
            pass
    return {"ok": True}


# === Local Directory Browser & microSD Storage Detection ===
# Detects mounted Sailfish OS microSD volumes and lists visible folders/media for the QML file picker.
# --- Safe File Picker ---

_PSEUDO_FS_TYPES = frozenset({
    "autofs", "bpf", "cgroup", "cgroup2", "configfs", "debugfs", "devpts",
    "devtmpfs", "efivarfs", "fusectl", "hugetlbfs", "mqueue", "overlay",
    "proc", "pstore", "rpc_pipefs", "securityfs", "selinuxfs", "squashfs",
    "sysfs", "tmpfs", "tracefs",
})

_IMG_EXTS = frozenset({".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".heic", ".heif"})
_VID_EXTS = frozenset({".mp4", ".mov", ".mkv", ".webm", ".3gp", ".avi", ".m4v"})
_AUD_EXTS = frozenset({".ogg", ".opus", ".mp3", ".m4a", ".wav", ".flac", ".aac", ".amr"})


def _unescape_mount_path(raw):
    """Unescape Linux /proc/mounts octal sequences such as \\040 (space)."""
    if "\\" not in raw:
        return raw
    return re.sub(r"\\([0-7]{3})", lambda m: chr(int(m.group(1), 8)), raw)


def _current_usernames():
    names = []
    try:
        names.append(pwd.getpwuid(os.getuid()).pw_name)
    except Exception:
        pass
    env_user = (os.environ.get("USER") or "").strip()
    if env_user and env_user not in names:
        names.append(env_user)
    for fallback in ("defaultuser", "nemo", str(os.getuid())):
        if fallback not in names:
            names.append(fallback)
    return names


def _is_removable_mount_path(mount_point, users):
    mp = mount_point.rstrip("/")
    if not mp:
        return False
    for u in users:
        prefix = f"/run/media/{u}/"
        if mp.startswith(prefix) and len(mp) > len(prefix):
            return True
    if mp == "/media/sdcard" or mp.startswith("/media/sdcard/"):
        return True
    if mp.startswith("/mnt/sdcard") or mp.startswith("/mnt/media_rw/"):
        return True
    return False


def _stat_storage_bytes(path):
    try:
        st = os.statvfs(path)
        return int(st.f_bavail * st.f_frsize), int(st.f_blocks * st.f_frsize)
    except OSError:
        return 0, 0


def detect_microsd_mounts(proc_mounts_path="/proc/mounts", scan_bases=None, include_stats=False):
    """Detect readable mounted microSD / external storage volumes on Sailfish OS."""
    users = _current_usernames()
    candidates = []

    if proc_mounts_path and os.path.isfile(proc_mounts_path):
        try:
            with open(proc_mounts_path, "r", encoding="utf-8", errors="ignore") as fh:
                for line in fh:
                    parts = line.split()
                    if len(parts) < 3:
                        continue
                    mount_point = _unescape_mount_path(parts[1])
                    fs_type = parts[2].lower()
                    if fs_type in _PSEUDO_FS_TYPES:
                        continue
                    if _is_removable_mount_path(mount_point, users):
                        candidates.append(mount_point)
        except OSError:
            pass

    if scan_bases is None:
        bases = [f"/run/media/{u}" for u in users] + ["/media/sdcard"]
        require_mount = True
    else:
        bases = list(scan_bases)
        require_mount = False

    for base in bases:
        if not base or not os.path.isdir(base):
            continue
        try:
            with os.scandir(base) as it:
                for entry in it:
                    if entry.name.startswith("."):
                        continue
                    try:
                        if not entry.is_dir(follow_symlinks=True):
                            continue
                    except OSError:
                        continue
                    full = entry.path
                    if require_mount and not os.path.ismount(full):
                        # Accept Sailfish /media/sdcard/<uuid> symlinks pointing to real mounts
                        real = os.path.realpath(full)
                        if not os.path.ismount(real):
                            continue
                    candidates.append(full)
        except OSError:
            continue

    seen_real = set()
    mounts = []
    for mp in candidates:
        abs_mp = os.path.abspath(mp)
        if not os.path.isdir(abs_mp) or not os.access(abs_mp, os.R_OK | os.X_OK):
            continue
        real_mp = os.path.realpath(abs_mp)
        if real_mp in seen_real:
            continue
        seen_real.add(real_mp)
        free_b, total_b = _stat_storage_bytes(abs_mp) if include_stats else (0, 0)
        label = os.path.basename(abs_mp.rstrip("/")) or "microSD"
        mounts.append({
            "name": label,
            "path": abs_mp,
            "free_bytes": free_b,
            "total_bytes": total_b,
        })

    mounts.sort(key=lambda item: item["name"].lower())
    return mounts


def list_storage_roots():
    return {
        "ok": True,
        "home": os.path.expanduser("~"),
        "sdcard_mounts": detect_microsd_mounts(include_stats=True),
    }


def list_directory(path="", mode="all"):
    sdcard_mounts = detect_microsd_mounts()
    sdcard_roots = {os.path.abspath(m["path"]) for m in sdcard_mounts}

    if path == "sdcard":
        if sdcard_mounts:
            path = sdcard_mounts[0]["path"]
        else:
            return {
                "ok": False,
                "error": _py_tr("No microSD card detected", "Nie wykryto karty microSD"),
                "path": "",
                "parent": "",
                "entries": [],
                "sdcard_mounts": sdcard_mounts,
            }

    if not path:
        if mode == "image":
            path = os.path.expanduser("~/Pictures")
        elif mode == "video":
            path = os.path.expanduser("~/Videos")
        elif mode == "audio":
            path = os.path.expanduser("~/Music")
        else:
            path = os.path.expanduser("~")
    path = os.path.abspath(os.path.expanduser(path))
    if not os.path.isdir(path):
        path = os.path.expanduser("~")

    entries = []
    try:
        with os.scandir(path) as it:
            for entry in it:
                name = entry.name
                if name.startswith("."):
                    continue
                try:
                    is_dir = entry.is_dir(follow_symlinks=True)
                except OSError:
                    continue
                if not is_dir:
                    ext = os.path.splitext(name)[1].lower()
                    if mode == "image" and ext not in _IMG_EXTS:
                        continue
                    if mode == "video" and ext not in _VID_EXTS:
                        continue
                    if mode == "audio" and ext not in _AUD_EXTS:
                        continue
                try:
                    st = entry.stat(follow_symlinks=True)
                    size = 0 if is_dir else int(st.st_size)
                    mtime = int(st.st_mtime)
                except OSError:
                    size = 0
                    mtime = 0
                entries.append({
                    "name": name,
                    "path": entry.path,
                    "is_dir": is_dir,
                    "size": size,
                    "mtime": mtime,
                })
    except Exception as e:
        return {
            "ok": False,
            "error": str(e),
            "path": path,
            "parent": os.path.dirname(path) if path != "/" else "",
            "entries": [],
            "sdcard_mounts": sdcard_mounts,
        }

    entries.sort(key=lambda x: (not x["is_dir"], -x["mtime"] if not x["is_dir"] else 0, x["name"].lower()))
    if path == "/" or path in sdcard_roots:
        parent = ""
    else:
        parent = os.path.dirname(path)
    return {
        "ok": True,
        "path": path,
        "parent": parent,
        "entries": entries,
        "sdcard_mounts": sdcard_mounts,
    }


# === Default Sailfish Camera Capture & Ephemeral Photo Cleanup ===
# Launches jolla-camera (rear or front), detects the newly snapped photo, and purges it plus thumbnails after sending.

def _camera_watch_dirs():
    dirs = [os.path.abspath(os.path.expanduser("~/Pictures/Camera"))]
    for m in detect_microsd_mounts(include_stats=False):
        base = m.get("path") or ""
        if not base:
            continue
        for sub in ("Pictures/Camera", "DCIM/Camera"):
            cand = os.path.abspath(os.path.join(base, sub))
            if cand not in dirs:
                dirs.append(cand)
    return dirs


def _snapshot_camera_dirs(dirs):
    snap = {}
    for d in dirs:
        names = set()
        if os.path.isdir(d):
            try:
                with os.scandir(d) as it:
                    for entry in it:
                        names.add(entry.name)
            except OSError:
                pass
        snap[d] = names
    return snap


def cleanup_ephemeral_photo(file_path):
    """Delete a captured camera photo from disk and purge any cached Sailfish/freedesktop thumbnails."""
    if not file_path:
        return {"ok": True, "deleted": False}
    abs_path = os.path.abspath(os.path.expanduser(str(file_path)))
    real_path = os.path.realpath(abs_path)
    deleted = False
    try:
        if os.path.isfile(abs_path):
            os.remove(abs_path)
            deleted = True
    except OSError:
        pass

    candidate_paths = [abs_path]
    if real_path and real_path != abs_path:
        candidate_paths.append(real_path)

    home = os.path.expanduser("~")
    thumb_dirs = (
        os.path.join(home, ".cache", "thumbnails", "normal"),
        os.path.join(home, ".cache", "thumbnails", "large"),
        os.path.join(home, ".cache", "thumbnails", "x-large"),
        os.path.join(home, ".cache", "thumbnails", "xx-large"),
        os.path.join(home, ".cache", "thumbnails", "fail", "gnome-thumbnail-factory"),
        os.path.join(home, ".cache", "org.nemomobile", "thumbnails"),
    )
    for cand in candidate_paths:
        uri = "file://" + urllib.parse.quote(cand, safe="/")
        digest = hashlib.md5(uri.encode("utf-8")).hexdigest() + ".png"
        for tdir in thumb_dirs:
            tpath = os.path.join(tdir, digest)
            try:
                if os.path.isfile(tpath):
                    os.remove(tpath)
            except OSError:
                pass
    return {"ok": True, "deleted": deleted}


def _launch_default_camera(facing="back"):
    dbus_send = shutil.which("dbus-send")
    if dbus_send:
        if facing == "front":
            cmd = [
                dbus_send, "--session", "--type=method_call",
                "--dest=com.jolla.camera", "/",
                "com.jolla.camera.ui.showFrontViewfinder",
                "boolean:true",
            ]
        else:
            cmd = [
                dbus_send, "--session", "--type=method_call",
                "--dest=com.jolla.camera", "/",
                "com.jolla.camera.ui.showViewfinder",
                "variant:string:",
            ]
        try:
            res = subprocess.run(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5, check=False)
            if res.returncode == 0:
                return True, ""
        except Exception:
            pass

    invoker = shutil.which("invoker")
    cam_bin = shutil.which("jolla-camera") or "/usr/bin/jolla-camera"
    if not os.path.exists(cam_bin):
        return False, _py_tr("Default camera app (jolla-camera) not found", "Nie znaleziono domyślnej aplikacji aparatu (jolla-camera)")
    try:
        if invoker:
            cmd = [invoker, "--type=silica-media,silica-qt5", "-A", "--", cam_bin]
        else:
            cmd = [cam_bin]
        subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
        return True, ""
    except Exception as e:
        return False, str(e)


def _find_new_camera_photo(session):
    best_path = ""
    best_mtime = 0.0
    best_size = 0
    started_at = session["started_at"]
    baseline = session["baseline"]
    for d in session["dirs"]:
        if not os.path.isdir(d):
            continue
        known = baseline.get(d) or set()
        try:
            with os.scandir(d) as it:
                for entry in it:
                    name = entry.name
                    if name.startswith(".") or name in known:
                        continue
                    ext = os.path.splitext(name)[1].lower()
                    if ext not in _IMG_EXTS:
                        continue
                    try:
                        st = entry.stat(follow_symlinks=False)
                    except OSError:
                        continue
                    if st.st_size < 512 or st.st_mtime < (started_at - 2.0):
                        continue
                    if st.st_mtime >= best_mtime:
                        best_mtime = st.st_mtime
                        best_path = entry.path
                        best_size = st.st_size
        except OSError:
            continue
    return best_path, best_size


def _wait_file_stable(path, initial_size, stop_evt):
    last_size = initial_size
    for _ in range(6):
        if stop_evt.wait(0.15):
            return False
        try:
            cur_size = os.path.getsize(path)
        except OSError:
            return False
        if cur_size > 512 and cur_size == last_size:
            return True
        last_size = cur_size
    return last_size > 512


def _finish_camera_session(session, photo_path):
    global _cam_session, _cam_stop_evt
    with _cam_lock:
        if _cam_session is not session or session.get("completed"):
            return False
        session["completed"] = True
        if _cam_stop_evt is not None:
            _cam_stop_evt.set()
        _cam_session = None
        _cam_stop_evt = None
    _emit("wa_event", {
        "type": "camera_photo_ready",
        "data": {"chat_jid": session["chat_jid"], "path": photo_path},
    })
    return True


def _camera_watch_loop(session, stop_evt):
    global _cam_session, _cam_stop_evt
    deadline = time.monotonic() + 180.0
    while not stop_evt.is_set() and time.monotonic() < deadline:
        path, size = _find_new_camera_photo(session)
        if path and _wait_file_stable(path, size, stop_evt):
            _finish_camera_session(session, path)
            return
        stop_evt.wait(0.5)
    with _cam_lock:
        if _cam_session is session:
            _cam_session = None
            _cam_stop_evt = None


def start_camera_capture(chat_jid, facing="back"):
    """Launch Sailfish OS default Camera (rear or front) and watch for the newly captured photo."""
    global _cam_session, _cam_stop_evt
    facing = "front" if str(facing).lower() == "front" else "back"
    dirs = _camera_watch_dirs()
    session = {
        "chat_jid": str(chat_jid or ""),
        "facing": facing,
        "dirs": dirs,
        "baseline": _snapshot_camera_dirs(dirs),
        "started_at": time.time(),
        "completed": False,
    }

    ok, err = _launch_default_camera(facing)
    if not ok:
        return {"ok": False, "error": err or _py_tr("Failed to open camera", "Nie udało się uruchomić aparatu")}

    stop_evt = threading.Event()
    with _cam_lock:
        if _cam_stop_evt is not None:
            _cam_stop_evt.set()
        _cam_stop_evt = stop_evt
        _cam_session = session

    t = threading.Thread(target=_camera_watch_loop, args=(session, stop_evt), daemon=True)
    t.start()
    return {"ok": True, "facing": facing, "dirs": dirs}


def check_camera_capture():
    """Immediately scan for a newly snapped camera photo when FishWhatsApp returns to the foreground."""
    with _cam_lock:
        session = _cam_session
        stop_evt = _cam_stop_evt
    if session is None or stop_evt is None or session.get("completed"):
        return {"ok": True, "active": False, "path": ""}
    path, size = _find_new_camera_photo(session)
    if path and _wait_file_stable(path, size, stop_evt):
        _finish_camera_session(session, path)
        return {"ok": True, "active": False, "path": path}
    return {"ok": True, "active": True, "path": ""}


def cancel_camera_capture(delete_path=""):
    """Stop waiting for a camera photo and optionally purge an unsent captured photo from disk/cache."""
    global _cam_session, _cam_stop_evt
    with _cam_lock:
        if _cam_stop_evt is not None:
            _cam_stop_evt.set()
        _cam_stop_evt = None
        _cam_session = None
    if delete_path:
        cleanup_ephemeral_photo(delete_path)
    return {"ok": True}
