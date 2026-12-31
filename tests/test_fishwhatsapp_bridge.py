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


if __name__ == "__main__":
    unittest.main()
