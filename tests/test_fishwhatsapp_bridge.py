#!/usr/bin/env python3
"""Unit tests for FishWhatsApp bridge daemon recovery, diagnostics, and portable service config."""

import importlib.util
import tempfile
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parent.parent


def _load_bridge():
    spec = importlib.util.spec_from_file_location("fishwhatsapp_bridge", str(ROOT / "python" / "fishwhatsapp_bridge.py"))
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class FishWhatsAppStabilityTests(unittest.TestCase):
    def test_systemd_service_uses_portable_user_specifiers(self):
        svc = (ROOT / "harbour-fishwhatsappd.service").read_text(encoding="utf-8")
        self.assertIn("Environment=HOME=%h", svc)
        self.assertIn("Environment=XDG_RUNTIME_DIR=%t", svc)
        self.assertIn("Environment=DBUS_SESSION_BUS_ADDRESS=unix:path=%t/dbus/user_bus_socket", svc)
        self.assertNotIn("/home/defaultuser", svc)
        self.assertNotIn("/run/user/100000", svc)

    def test_qml_does_not_hardcode_defaultuser_datadir(self):
        app_qml = (ROOT / "qml" / "harbour-fishwhatsapp.qml").read_text(encoding="utf-8")
        self.assertNotIn("/home/defaultuser", app_qml)
        self.assertIn("res.data_dir", app_qml)

        pair_qml = (ROOT / "qml" / "pages" / "PairingPage.qml").read_text(encoding="utf-8")
        self.assertIn("triggerQrRefresh()", pair_qml)

    def test_ensure_daemon_reports_missing_binary_cleanly(self):
        mod = _load_bridge()
        with mock.patch.object(mod, "_request", return_value={"ok": False, "error": "refused"}), \
             mock.patch.object(mod.subprocess, "run"), \
             mock.patch.object(mod.time, "sleep"), \
             mock.patch.object(mod.os.path, "exists", return_value=False):
            res = mod.ensure_daemon()
            self.assertFalse(res["ok"])
            self.assertIn("/usr/bin/harbour-fishwhatsappd", res["error"])

    def test_ensure_daemon_aborts_early_on_crash_and_includes_log_hint(self):
        mod = _load_bridge()
        with tempfile.TemporaryDirectory() as tmp:
            log_file = Path(tmp) / "daemon.log"
            log_file.write_text("startup\nfatal: permission denied on app.db\n", encoding="utf-8")
            fake_proc = mock.MagicMock()
            fake_proc.poll.return_value = 1
            fake_proc.returncode = 1
            with mock.patch.object(mod, "DATA_DIR", tmp), \
                 mock.patch.object(mod, "_request", return_value={"ok": False, "error": "refused"}), \
                 mock.patch.object(mod.subprocess, "run"), \
                 mock.patch.object(mod.subprocess, "Popen", return_value=fake_proc), \
                 mock.patch.object(mod.time, "sleep"), \
                 mock.patch.object(mod.os.path, "exists", return_value=True):
                res = mod.ensure_daemon()
                self.assertFalse(res["ok"])
                self.assertIn("exit 1", res["error"])
                self.assertIn("permission denied on app.db", res["error"])

    def test_start_qr_recovers_daemon_automatically(self):
        mod = _load_bridge()
        calls = []

        def fake_request(method, path, payload=None, timeout=20):
            calls.append((method, path))
            if len(calls) == 1:
                return {"ok": False, "error": "Connection refused"}
            return {"ok": True}

        with mock.patch.object(mod, "_request", side_effect=fake_request), \
             mock.patch.object(mod, "ensure_daemon", return_value={"ok": True}) as mock_ensure:
            res = mod.start_qr()
            self.assertTrue(res["ok"])
            mock_ensure.assert_called_once()
            self.assertEqual(calls, [("POST", "/api/pair/qr"), ("POST", "/api/pair/qr")])

    def test_reset_all_data_endpoint_and_settings_ui(self):
        mod = _load_bridge()
        with mock.patch.object(mod, "_request", return_value={"ok": True}) as mock_req:
            res = mod.reset_all_data()
            self.assertTrue(res["ok"])
            mock_req.assert_called_once_with("POST", "/api/reset", {}, timeout=20)

        settings_qml = (ROOT / "qml" / "pages" / "SettingsPage.qml").read_text(encoding="utf-8")
        self.assertIn("reset_all_data", settings_qml)
        self.assertIn("RemorsePopup", settings_qml)
        i18n_js = (ROOT / "qml" / "i18n.js").read_text(encoding="utf-8")
        self.assertIn("clear_all_data_reset", i18n_js)
        self.assertIn("clearing_all_data_remorse", i18n_js)

    def test_detect_microsd_mounts_parses_proc_mounts_and_deduplicates(self):
        mod = _load_bridge()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            sd_real = root / "run" / "media" / "defaultuser" / "My SD Card"
            sd_real.mkdir(parents=True)
            sd_link_base = root / "media" / "sdcard"
            sd_link_base.mkdir(parents=True)
            sd_link = sd_link_base / "My SD Card"
            sd_link.symlink_to(sd_real)

            proc_mounts = root / "proc_mounts"
            esc_real = str(sd_real).replace(" ", "\\040")
            esc_link = str(sd_link).replace(" ", "\\040")
            proc_mounts.write_text(
                "\n".join([
                    "tmpfs /run/media/defaultuser/tmpvol tmpfs rw 0 0",
                    f"/dev/mmcblk1p1 {esc_real} exfat rw 0 0",
                    f"/dev/mmcblk1p1 {esc_link} exfat rw 0 0",
                ]) + "\n",
                encoding="utf-8",
            )

            with mock.patch.object(mod, "_is_removable_mount_path", side_effect=lambda p, u: "media" in p):
                mounts = mod.detect_microsd_mounts(proc_mounts_path=str(proc_mounts), scan_bases=[])
            self.assertEqual(len(mounts), 1)
            self.assertEqual(mounts[0]["name"], "My SD Card")
            self.assertEqual(mounts[0]["path"], str(sd_real))

    def test_list_directory_reads_files_from_microsd_and_filters_media(self):
        mod = _load_bridge()
        with tempfile.TemporaryDirectory() as tmp:
            sd_root = Path(tmp) / "SD_64GB"
            dcim = sd_root / "DCIM"
            dcim.mkdir(parents=True)
            (sd_root / ".Trash-1000").mkdir()
            (dcim / "holiday.JPG").write_bytes(b"jpegdata")
            (dcim / "clip.mp4").write_bytes(b"videodata")
            (dcim / "notes.pdf").write_bytes(b"pdfdata")

            fake_mounts = [{"name": "SD_64GB", "path": str(sd_root), "free_bytes": 1000, "total_bytes": 2000}]
            with mock.patch.object(mod, "detect_microsd_mounts", return_value=fake_mounts):
                res_root = mod.list_directory("sdcard", mode="all")
                self.assertTrue(res_root["ok"])
                self.assertEqual(res_root["path"], str(sd_root))
                self.assertEqual(res_root["parent"], "")
                names = [e["name"] for e in res_root["entries"]]
                self.assertEqual(names, ["DCIM"])

                res_img = mod.list_directory(str(dcim), mode="image")
                self.assertTrue(res_img["ok"])
                self.assertEqual(res_img["parent"], str(sd_root))
                self.assertEqual([e["name"] for e in res_img["entries"]], ["holiday.JPG"])

                res_all = mod.list_directory(str(dcim), mode="all")
                self.assertEqual(sorted(e["name"] for e in res_all["entries"]), ["clip.mp4", "holiday.JPG", "notes.pdf"])

    def test_ui_wires_microsd_picker_and_group_sender_names(self):
        picker_qml = (ROOT / "qml" / "pages" / "SafeFilePickerPage.qml").read_text(encoding="utf-8")
        self.assertIn("sdcardMounts", picker_qml)
        self.assertIn("storage_sdcard", picker_qml)

        main_qml = (ROOT / "qml" / "pages" / "MainPage.qml").read_text(encoding="utf-8")
        self.assertIn("last_msg_sender_name", main_qml)

        conv_qml = (ROOT / "qml" / "pages" / "ConversationPage.qml").read_text(encoding="utf-8")
        self.assertIn("groupMembersSummary", conv_qml)
        self.assertIn("senderNameColor", conv_qml)
        self.assertIn("onNamesRefreshed", conv_qml)

    def test_camera_capture_detects_new_photo_and_cancels_cleanly(self):
        mod = _load_bridge()
        with tempfile.TemporaryDirectory() as tmp:
            cam_dir = Path(tmp) / "Camera"
            cam_dir.mkdir()
            (cam_dir / "old_photo.jpg").write_bytes(b"x" * 2048)

            emitted = []
            launched = []

            def fake_launch(facing="back"):
                launched.append(facing)
                return True, ""

            with mock.patch.object(mod, "_camera_watch_dirs", return_value=[str(cam_dir)]), \
                 mock.patch.object(mod, "_launch_default_camera", side_effect=fake_launch), \
                 mock.patch.object(mod, "_emit", side_effect=lambda name, payload: emitted.append((name, payload))):
                res = mod.start_camera_capture("48600123456@s.whatsapp.net", "front")
                self.assertTrue(res["ok"])
                self.assertEqual(launched, ["front"])

                # New photo snapped by default camera
                new_photo = cam_dir / "20270101_070000.jpg"
                new_photo.write_bytes(b"JPEG" * 512)

                chk = mod.check_camera_capture()
                self.assertTrue(chk["ok"])
                self.assertEqual(chk["path"], str(new_photo))
                self.assertEqual(len(emitted), 1)
                self.assertEqual(emitted[0][1]["type"], "camera_photo_ready")
                self.assertEqual(emitted[0][1]["data"]["path"], str(new_photo))

                # Discarding removes the file from disk
                mod.cancel_camera_capture(str(new_photo))
                self.assertFalse(new_photo.exists())

    def test_send_media_delete_source_purges_photo_and_thumbnail(self):
        mod = _load_bridge()
        with tempfile.TemporaryDirectory() as tmp:
            fake_home = Path(tmp)
            photo = fake_home / "Pictures" / "Camera" / "snap.jpg"
            photo.parent.mkdir(parents=True)
            photo.write_bytes(b"JPEGDATA" * 256)

            uri = "file://" + mod.urllib.parse.quote(str(photo.resolve()), safe="/")
            thumb = fake_home / ".cache" / "thumbnails" / "normal" / (mod.hashlib.md5(uri.encode()).hexdigest() + ".png")
            thumb.parent.mkdir(parents=True)
            thumb.write_bytes(b"PNGTHUMB")

            with mock.patch.dict(mod.os.environ, {"HOME": str(fake_home)}), \
                 mock.patch.object(mod, "_request", return_value={"ok": True}) as mock_req:
                res = mod.send_media("48600123456@s.whatsapp.net", str(photo), "image", "Hi", 0, False, True)
                self.assertTrue(res["ok"])
                self.assertTrue(mock_req.call_args[0][2]["delete_source"])
                self.assertFalse(photo.exists())
                self.assertFalse(thumb.exists())

    def test_ui_replaces_paperclip_with_plus_camera_menu(self):
        conv_qml = (ROOT / "qml" / "pages" / "ConversationPage.qml").read_text(encoding="utf-8")
        self.assertNotIn("icon-m-attach", conv_qml)
        self.assertIn("icon-m-add", conv_qml)
        self.assertIn("insert_attachment", conv_qml)
        self.assertIn("take_photo_rear", conv_qml)
        self.assertIn("take_photo_front", conv_qml)
        self.assertIn("cache: false", conv_qml)
        self.assertIn("photo_sent_deleted_locally", conv_qml)

        app_qml = (ROOT / "qml" / "harbour-fishwhatsapp.qml").read_text(encoding="utf-8")
        self.assertIn("cameraPhotoReady", app_qml)
        self.assertIn("check_camera_capture", app_qml)

    def test_bridge_reads_api_token(self):
        mod = _load_bridge()
        with tempfile.TemporaryDirectory() as tmp:
            tok_file = Path(tmp) / "api.token"
            tok_file.write_text("deadbeef1234\n", encoding="utf-8")
            with mock.patch.object(mod, "DATA_DIR", tmp):
                self.assertEqual(mod.get_api_token(), "deadbeef1234")


if __name__ == "__main__":
    unittest.main()
