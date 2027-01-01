// harbour-fishwhatsapp.qml - Root ApplicationWindow coordinating PyOtherSide bridge, SSE events, VoIP calls, and audio focus.
import QtQuick 2.0
import Sailfish.Silica 1.0
import Nemo.Policy 1.0
import io.thp.pyotherside 1.5
import "i18n.js" as Helpers
import "pages"
import "cover"

ApplicationWindow {
    id: appWindow

    property string appVersion: "0.1.10"
    property string uiLang: Helpers.normalizeLang(Qt.locale().name)
    property string clientLocale: uiLang === "pl" ? "pl-PL" : "en-US"
    property string daemonUrl: "http://127.0.0.1:18745"
    property string dataDir: ""
    property string apiToken: ""

    function tr(key, vars) {
        return Helpers.tr(uiLang, key, vars)
    }

    function localizedStatus(raw) {
        return Helpers.statusTextLabel(uiLang, raw)
    }

    // === Global Session, Call & UI State ===
    // Stores pairing/connection flags, active VoIP call snapshot, typing/presence maps, and error toasts.
    property bool bridgeReady: false
    property bool paired: false
    property bool connected: false
    property string selfJID: ""
    property string selfName: ""
    property string qrCode: ""
    property int qrSeq: 0
    property string pairingCode: ""
    property string statusText: Helpers.tr(uiLang, "starting_daemon")
    property string lastError: ""
    property int totalUnread: 0
    property bool voipEnabled: true

    property var activeCall: ({
        active: false,
        call_id: "",
        peer_jid: "",
        peer_name: "",
        peer_phone: "",
        direction: "",
        phase: "idle",
        is_video: false,
        sending_video: false,
        receiving_video: false,
        video_upgrade_pending: false,
        remote_video_orientation: 0,
        remote_video_seq: 0,
        muted: false,
        audio_route: "earpiece",
        call_volume: 42,
        is_group: false,
        hand_raised: false,
        participants: [],
        last_reaction: "",
        started_at: 0,
        answered_at: 0,
        duration_sec: 0,
        codec: "MLow 16kHz",
        end_reason: "",
        hook_error: ""
    })

    property var typingMap: ({})
    property var presenceMap: ({})
    property bool callPageOpen: false
    property bool _switchedToMain: false
    property string errorToast: ""

    Timer {
        id: errorToastTimer
        interval: 6000
        repeat: false
        onTriggered: appWindow.errorToast = ""
    }

    function showError(msg) {
        if (!msg) return
        lastError = String(msg)
        errorToast = String(msg)
        errorToastTimer.restart()
    }

    // Signals for pages to react immediately
    signal chatsChanged()
    signal namesRefreshed()
    signal messageReceived(var msg)
    signal messageUpdated(var patch)
    signal statusesChanged()
    signal callLogsChanged()
    signal callStateChanged(var callSnap)
    signal typingChanged(string chatJid)
    signal presenceChanged(string jid)
    signal cameraPhotoReady(string chatJid, string filePath)

    initialPage: Component { MainPage {} }
    cover: Component { CoverPage {} }
    allowedOrientations: defaultAllowedOrientations

    // === Sailfish OHM Audio Focus & PyOtherSide Bridge ===
    // Acquires player audio focus during VoIP calls and boots the Python SSE bridge to harbour-fishwhatsappd.
    // Acquire Sailfish OS OHM "player" audio focus while a VoIP call is active so background
    // music pauses cleanly. IMPORTANT: do NOT use applicationClass: "call" with AudioPlayback /
    // AudioRecorder — Sailfish OHM reserves "call" for cellular modem calls and forces
    // source.primary_input onto port "input-voice_call" (modem call-recording tap = 100% silence
    // during VoIP). Earpiece Receiver + builtin mic routing is handled directly in voip.go via
    // PulseAudio voicecall profile + 60-fishwhatsapp.conf (policy.group=call).
    Permissions {
        id: callAudioPermissions
        enabled: appWindow.activeCall.active
        applicationClass: "player"
        autoRelease: false

        Resource {
            type: Resource.AudioPlayback
            required: true
        }
        Resource {
            type: Resource.AudioRecorder
            required: true
        }
    }

    Python {
        id: py

        Component.onCompleted: {
            addImportPath(Qt.resolvedUrl("../python"))
            importModule("fishwhatsapp_bridge", function() {
                setHandler("wa_event", function(evt) {
                    appWindow.handleEvent(evt)
                })
                call("fishwhatsapp_bridge.init_bridge", [], function(res) {
                    appWindow.bridgeReady = true
                    if (res && res.data_dir) {
                        appWindow.dataDir = String(res.data_dir)
                    }
                    if (res && res.api_token) {
                        appWindow.apiToken = String(res.api_token)
                    }
                    if (res && res.locale) {
                        if (res.locale.lang) appWindow.uiLang = Helpers.normalizeLang(res.locale.lang)
                        if (res.locale.bcp47) appWindow.clientLocale = res.locale.bcp47
                    }
                    if (res && res.state) {
                        appWindow.applyState(res.state)
                    } else if (res && res.error) {
                        appWindow.lastError = res.error
                        appWindow.statusText = appWindow.tr("daemon_error")
                    }
                    if (res && res.call) {
                        appWindow.applyCall(res.call)
                    }
                    appWindow.apiCall("set_app_active", [Qt.application.state === Qt.ApplicationActive])
                    appWindow.chatsChanged()
                })
            })
        }

        onError: {
            console.log("FishWhatsApp Python error:", traceback)
            appWindow.lastError = traceback
        }
    }

    Connections {
        target: Qt.application
        onStateChanged: {
            if (appWindow.bridgeReady) {
                var active = Qt.application.state === Qt.ApplicationActive
                appWindow.apiCall("set_app_active", [active])
                if (active) {
                    appWindow.apiCall("check_camera_capture", [])
                }
            }
        }
    }

    // === Daemon RPC, State Sync & Call Launchers ===
    // Invokes bridge endpoints, syncs daemon/call snapshots, and opens PairingPage or CallPage as needed.
    function apiCall(funcName, args, cb) {
        py.call("fishwhatsapp_bridge." + funcName, args || [], function(res) {
            if (cb) cb(res)
        })
    }

    function applyState(st) {
        if (!st) return
        var wasPaired = paired
        paired = !!st.paired
        connected = !!st.connected
        selfJID = st.self_jid || ""
        selfName = st.self_name || ""
        qrCode = st.qr_code || ""
        pairingCode = st.pairing_code || ""
        statusText = st.status_text || ""
        lastError = st.last_error || ""
        if (st.total_unread !== undefined) {
            totalUnread = st.total_unread
        }
        if (st.voip_enabled !== undefined) {
            voipEnabled = !!st.voip_enabled
        }
        if (st.client_locale) {
            clientLocale = String(st.client_locale)
        }
        if (qrCode !== "") {
            qrSeq += 1
        }
        if (!paired && !_switchedToMain) {
            // Open PairingPage on top if not paired yet
            if (pageStack.currentPage && pageStack.currentPage.objectName !== "PairingPage") {
                pageStack.push(Qt.resolvedUrl("pages/PairingPage.qml"))
            }
        } else if (paired && !wasPaired) {
            _switchedToMain = true
            if (pageStack.currentPage && pageStack.currentPage.objectName === "PairingPage") {
                pageStack.pop()
            }
            chatsChanged()
        }
    }

    function applyCall(snap) {
        if (!snap) return
        var wasActive = activeCall && activeCall.active
        activeCall = snap
        callStateChanged(snap)
        if (snap.active && !wasActive && !callPageOpen) {
            openCallPage()
        }
    }

    function openCallPage() {
        if (callPageOpen) return
        callPageOpen = true
        pageStack.push(Qt.resolvedUrl("pages/CallPage.qml"))
    }

    function startVoiceCall(target) {
        apiCall("start_call", [target, false], function(res) {
            if (res && res.ok && res.call) {
                applyCall(res.call)
                openCallPage()
            } else {
                showError((res && res.error) ? tr("call_error", { err: res.error }) : tr("call_start_failed"))
            }
        })
    }

    function startVideoCall(target) {
        apiCall("start_call", [target, true], function(res) {
            if (res && res.ok && res.call) {
                applyCall(res.call)
                openCallPage()
            } else {
                showError((res && res.error) ? tr("video_call_error", { err: res.error }) : tr("video_call_start_failed"))
            }
        })
    }

    function startGroupCall(groupJid, video) {
        apiCall("start_group_call", [groupJid, [], !!video], function(res) {
            if (res && res.ok && res.call) {
                applyCall(res.call)
                openCallPage()
            } else {
                showError((res && res.error) ? tr("group_call_error", { err: res.error }) : tr("group_call_start_failed"))
            }
        })
    }

    // === SSE Event Dispatcher & Media URL Helpers ===
    // Routes real-time daemon events to page signals and resolves local media, avatar, and typing strings.
    function handleEvent(evt) {
        if (!evt || !evt.type) return
        var t = evt.type
        var d = evt.data
        if (t === "state") {
            applyState(d)
        } else if (t === "qr") {
            qrCode = d.code || ""
            qrSeq += 1
        } else if (t === "chat_updated") {
            chatsChanged()
            if (d && (d.names_refreshed || d.sync || d.deduplicated)) {
                namesRefreshed()
            }
        } else if (t === "message") {
            messageReceived(d)
            chatsChanged()
        } else if (t === "message_updated") {
            messageUpdated(d)
        } else if (t === "status_updated") {
            statusesChanged()
        } else if (t === "call") {
            applyCall(d)
        } else if (t === "call_log_updated") {
            callLogsChanged()
        } else if (t === "typing") {
            var map = typingMap
            if (d.state === "paused") {
                delete map[d.chat_jid]
            } else {
                map[d.chat_jid] = d
            }
            typingMap = map
            typingChanged(d.chat_jid || "")
        } else if (t === "presence") {
            var pmap = presenceMap
            pmap[d.jid] = d
            presenceMap = pmap
            presenceChanged(d.jid || "")
        } else if (t === "camera_photo_ready") {
            cameraPhotoReady(d.chat_jid || "", d.path || "")
            appWindow.activate()
        }
    }

    function mediaUrl(relPath) {
        if (!relPath || !dataDir) return ""
        return "file://" + dataDir + "/media/" + relPath
    }

    function avatarUrl(relPath) {
        if (!relPath || !dataDir) return ""
        return "file://" + dataDir + "/avatars/" + relPath
    }

    function authQuerySuffix() {
        return apiToken ? ("&token=" + encodeURIComponent(apiToken)) : ""
    }

    function typingTextFor(chatJid) {
        var info = typingMap[chatJid]
        if (!info) return ""
        var action = ""
        if (info.state === "recording") {
            action = tr("typing_recording")
        } else if (info.state === "composing") {
            action = tr("typing_composing")
        } else {
            return ""
        }
        if (chatJid && chatJid.indexOf("@g.us") > 0 && info.sender_name &&
            info.sender_name !== "Kontakt WhatsApp" && info.sender_name !== "Grupa WhatsApp" &&
            info.sender_name !== "WhatsApp Contact" && info.sender_name !== "WhatsApp Group") {
            return info.sender_name + " " + action
        }
        return action
    }

    // === Floating Error Toast Overlay ===
    // Displays dismissible red banners at the bottom of the window for call or network failures.
    // Floating error banner for call / network errors
    Rectangle {
        visible: appWindow.errorToast !== ""
        z: 999
        anchors {
            left: parent.left
            right: parent.right
            bottom: parent.bottom
            margins: Theme.paddingMedium
            bottomMargin: Theme.paddingLarge * 2
        }
        height: toastLbl.implicitHeight + Theme.paddingMedium * 2
        radius: Theme.paddingSmall
        color: Theme.rgba("#B71C1C", 0.94)
        border.color: "#FF8A80"
        border.width: 1

        Label {
            id: toastLbl
            anchors {
                left: parent.left
                right: parent.right
                verticalCenter: parent.verticalCenter
                margins: Theme.paddingMedium
            }
            text: appWindow.errorToast
            font.pixelSize: Theme.fontSizeSmall
            color: "#FFFFFF"
            wrapMode: Text.Wrap
            horizontalAlignment: Text.AlignHCenter
        }

        MouseArea {
            anchors.fill: parent
            onClicked: appWindow.errorToast = ""
        }
    }
}
