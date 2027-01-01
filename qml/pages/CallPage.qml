// CallPage.qml - Full-screen Sailfish Silica VoIP audio/video call view with volume keys, video feed, and reactions.
import QtQuick 2.0
import Sailfish.Silica 1.0
import Nemo.Policy 1.0
import "../i18n.js" as Helpers

Page {
    id: callPage
    objectName: "CallPage"
    focus: true

    // === Call Timers, Volume Keys & Lifecycle ===
    // Binds hardware volume keys, tracks live call duration, polls remote video frames, and auto-closes after hangup.
    property int liveSeconds: 0
    property int videoFrameSeq: 0
    property bool showReactions: false

    function stepCallVolume(delta) {
        var cur = Number(appWindow.activeCall.call_volume) || 42
        var nxt = Math.max(15, Math.min(100, cur + delta))
        appWindow.apiCall("set_call_volume", [nxt])
    }

    Keys.onVolumeUpPressed: stepCallVolume(8)
    Keys.onVolumeDownPressed: stepCallVolume(-8)

    Permissions {
        enabled: callPage.status === PageStatus.Active && appWindow.activeCall.active
        applicationClass: "player"
        autoRelease: true
        Resource {
            id: volumeKeysResource
            type: Resource.ScaleButton
            optional: true
        }
    }

    Component.onCompleted: {
        appWindow.callPageOpen = true
        liveSeconds = appWindow.activeCall.duration_sec || 0
    }

    Component.onDestruction: {
        appWindow.callPageOpen = false
    }

    Timer {
        id: durationTimer
        interval: 1000
        repeat: true
        running: appWindow.activeCall.active && appWindow.activeCall.phase === "active"
        onTriggered: {
            if (appWindow.activeCall.answered_at > 0) {
                callPage.liveSeconds = Math.max(0, Math.floor(Date.now() / 1000) - appWindow.activeCall.answered_at)
            } else {
                callPage.liveSeconds += 1
            }
        }
    }

    // Refresh remote decoded H.264 JPEG frame ~12 fps during active video call
    Timer {
        id: videoPollTimer
        interval: 85
        repeat: true
        running: appWindow.activeCall.active && appWindow.activeCall.receiving_video
        onTriggered: callPage.videoFrameSeq += 1
    }

    Timer {
        id: autoCloseTimer
        interval: 2200
        repeat: false
        onTriggered: {
            if (!appWindow.activeCall.active && pageStack.currentPage === callPage) {
                pageStack.pop()
            }
        }
    }

    Connections {
        target: appWindow
        onCallStateChanged: {
            if (callSnap && !callSnap.active && callSnap.phase === "ended") {
                autoCloseTimer.start()
            }
        }
    }

    // === Call Backdrop & Remote Video Canvas ===
    // Draws the WhatsApp ambient call gradient and renders incoming decoded H.264 JPEG video frames.
    // Ambient dark WhatsApp call gradient background
    Rectangle {
        anchors.fill: parent
        gradient: Gradient {
            GradientStop { position: 0.0; color: "#075E54" }
            GradientStop { position: 0.45; color: "#0B141A" }
            GradientStop { position: 1.0; color: "#050A0E" }
        }
    }

    // Remote H.264 Video Canvas (when receiving video)
    Image {
        id: remoteVideoImg
        visible: appWindow.activeCall.receiving_video
        anchors.fill: parent
        fillMode: Image.PreserveAspectCrop
        cache: false
        rotation: (appWindow.activeCall.remote_video_orientation || 0) * 90
        source: visible ? (appWindow.daemonUrl + "/api/call/video/remote.jpg?seq=" + callPage.videoFrameSeq + appWindow.authQuerySuffix()) : ""
    }

    // === Caller Identity, Phase & Video Upgrade Header ===
    // Displays E2EE codec status, avatar or caller name, group participants, and mid-call video upgrade prompts.
    // Top info overlay
    Column {
        anchors {
            top: parent.top
            left: parent.left
            right: parent.right
            topMargin: Theme.paddingLarge * 2.5
            leftMargin: Theme.horizontalPageMargin
            rightMargin: Theme.horizontalPageMargin
        }
        spacing: Theme.paddingSmall

        Label {
            anchors.horizontalCenter: parent.horizontalCenter
            text: appWindow.tr("encrypted_e2ee", { codec: appWindow.activeCall.codec || "MLow 16kHz" })
            font.pixelSize: Theme.fontSizeTiny
            color: "#A5D6A7"
        }

        // Large Avatar when audio-only
        Rectangle {
            visible: !appWindow.activeCall.receiving_video
            anchors.horizontalCenter: parent.horizontalCenter
            width: Theme.dp(150)
            height: width
            radius: width / 2
            color: Helpers.avatarColor(appWindow.activeCall.peer_jid)
            border.color: "#25D366"
            border.width: appWindow.activeCall.phase === "ringing" ? 4 : 2

            Label {
                anchors.centerIn: parent
                text: Helpers.initials(appWindow.activeCall.peer_name || "WA")
                font.pixelSize: Theme.fontSizeHuge
                font.bold: true
                color: "#FFFFFF"
            }
        }

        Label {
            anchors.horizontalCenter: parent.horizontalCenter
            text: appWindow.activeCall.peer_name || appWindow.activeCall.peer_phone || appWindow.tr("whatsapp_call")
            font.pixelSize: Theme.fontSizeExtraLarge
            font.bold: true
            color: "#FFFFFF"
            horizontalAlignment: Text.AlignHCenter
            width: parent.width
            wrapMode: Text.Wrap
        }

        Label {
            visible: appWindow.activeCall.peer_phone && appWindow.activeCall.peer_phone !== "" && appWindow.activeCall.peer_phone !== appWindow.activeCall.peer_name
            anchors.horizontalCenter: parent.horizontalCenter
            text: appWindow.activeCall.peer_phone || ""
            font.pixelSize: Theme.fontSizeSmall
            color: "#A5D6A7"
        }

        Label {
            anchors.horizontalCenter: parent.horizontalCenter
            text: appWindow.activeCall.phase === "active"
                  ? Helpers.formatDuration(callPage.liveSeconds)
                  : (Helpers.callPhaseLabel(appWindow.uiLang, appWindow.activeCall.phase, appWindow.activeCall.direction) +
                     (appWindow.activeCall.end_reason ? (" (" + appWindow.activeCall.end_reason + ")") : ""))
            font.pixelSize: Theme.fontSizeMedium
            color: "#D1D7DB"
        }

        Label {
            visible: appWindow.activeCall.last_reaction !== ""
            anchors.horizontalCenter: parent.horizontalCenter
            text: appWindow.activeCall.last_reaction
            font.pixelSize: Theme.fontSizeHuge
        }

        // Group participants summary
        Label {
            visible: appWindow.activeCall.is_group && appWindow.activeCall.participants && appWindow.activeCall.participants.length > 0
            anchors.horizontalCenter: parent.horizontalCenter
            width: parent.width
            horizontalAlignment: Text.AlignHCenter
            wrapMode: Text.Wrap
            font.pixelSize: Theme.fontSizeExtraSmall
            color: "#A5D6A7"
            text: {
                var arr = appWindow.activeCall.participants || []
                var names = []
                for (var i = 0; i < arr.length; i++) {
                    names.push(arr[i].name + (arr[i].hand_raised ? " ✋" : ""))
                }
                return appWindow.tr("participants_list", { count: arr.length, names: names.join(", ") })
            }
        }

        // Mid-call video upgrade prompt
        Rectangle {
            visible: appWindow.activeCall.video_upgrade_pending
            anchors.horizontalCenter: parent.horizontalCenter
            width: parent.width
            height: Theme.itemSizeLarge
            radius: Theme.paddingMedium
            color: Theme.rgba("#1F2C34", 0.92)
            border.color: "#25D366"
            border.width: 2

            Row {
                anchors.centerIn: parent
                spacing: Theme.paddingMedium
                Label {
                    anchors.verticalCenter: parent.verticalCenter
                    text: appWindow.tr("caller_enabled_camera")
                    font.pixelSize: Theme.fontSizeSmall
                    color: "#FFFFFF"
                }
                Button {
                    preferredWidth: Theme.buttonWidthExtraSmall
                    text: appWindow.tr("turn_on")
                    onClicked: appWindow.apiCall("set_call_video", [true, true])
                }
            }
        }
    }

    // === In-Call Controls, Volume Slider & Answer/Hangup Actions ===
    // Provides incoming Answer/Reject buttons and active-call volume, mute, audio route, video, reactions, and hangup controls.
    // Bottom Call Controls
    Column {
        anchors {
            left: parent.left
            right: parent.right
            bottom: parent.bottom
            margins: Theme.horizontalPageMargin
            bottomMargin: Theme.paddingLarge * 2
        }
        spacing: Theme.paddingLarge

        // Optional in-call emoji reactions strip
        Row {
            visible: callPage.showReactions && appWindow.activeCall.phase === "active"
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: Theme.paddingMedium

            Repeater {
                model: ["👍", "❤️", "😂", "👏", "🎉", "😮"]
                BackgroundItem {
                    width: Theme.dp(64)
                    height: Theme.dp(64)
                    onClicked: {
                        appWindow.apiCall("send_call_reaction", [modelData])
                        callPage.showReactions = false
                    }
                    Rectangle {
                        anchors.fill: parent
                        radius: width / 2
                        color: Theme.rgba("#FFFFFF", 0.16)
                    }
                    Label {
                        anchors.centerIn: parent
                        text: modelData
                        font.pixelSize: Theme.fontSizeLarge
                    }
                }
            }
        }

        // Incoming Call Ringing Buttons (Answer / Reject)
        Row {
            visible: appWindow.activeCall.active && appWindow.activeCall.direction === "incoming" && appWindow.activeCall.phase === "ringing"
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: Theme.paddingLarge * 2.5

            Column {
                spacing: 8
                Rectangle {
                    width: Theme.dp(110)
                    height: width
                    radius: width / 2
                    color: "#E53935"
                    IconButton {
                        anchors.centerIn: parent
                        icon.source: "image://theme/icon-m-call?#FFFFFF"
                        rotation: 135
                        onClicked: appWindow.apiCall("reject_call", [])
                    }
                }
                Label {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: appWindow.tr("reject")
                    font.pixelSize: Theme.fontSizeSmall
                    color: "#FFFFFF"
                }
            }

            Column {
                spacing: 8
                Rectangle {
                    width: Theme.dp(110)
                    height: width
                    radius: width / 2
                    color: "#25D366"
                    IconButton {
                        anchors.centerIn: parent
                        icon.source: "image://theme/icon-m-call?#FFFFFF"
                        onClicked: appWindow.apiCall("answer_call", [])
                    }
                }
                Label {
                    anchors.horizontalCenter: parent.horizontalCenter
                    text: appWindow.tr("answer")
                    font.pixelSize: Theme.fontSizeSmall
                    color: "#FFFFFF"
                }
            }
        }

        // Active / Outgoing Call Controls Grid
        Column {
            visible: !(appWindow.activeCall.direction === "incoming" && appWindow.activeCall.phase === "ringing")
            width: parent.width
            spacing: Theme.paddingMedium

            // In-call calibrated Earpiece / Speaker volume control (synced with hardware Volume keys)
            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                width: parent.width
                spacing: Theme.paddingSmall

                IconButton {
                    anchors.verticalCenter: parent.verticalCenter
                    icon.source: "image://theme/icon-m-remove?#FFFFFF"
                    onClicked: callPage.stepCallVolume(-8)
                }

                Slider {
                    width: parent.width - Theme.iconSizeMedium * 2 - Theme.paddingSmall * 2
                    anchors.verticalCenter: parent.verticalCenter
                    minimumValue: 15
                    maximumValue: 100
                    stepSize: 1
                    value: Number(appWindow.activeCall.call_volume) || 42
                    valueText: Math.round(value) + "%"
                    label: appWindow.activeCall.audio_route === "speaker"
                           ? appWindow.tr("call_volume_speaker")
                           : appWindow.tr("call_volume_earpiece")
                    onReleased: appWindow.apiCall("set_call_volume", [Math.round(value)])
                }

                IconButton {
                    anchors.verticalCenter: parent.verticalCenter
                    icon.source: "image://theme/icon-m-add?#FFFFFF"
                    onClicked: callPage.stepCallVolume(8)
                }
            }

            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: Theme.paddingLarge

                // Mute Mic
                Column {
                    spacing: 6
                    Rectangle {
                        width: Theme.dp(86)
                        height: width
                        radius: width / 2
                        color: appWindow.activeCall.muted ? "#FFFFFF" : Theme.rgba("#FFFFFF", 0.16)
                        IconButton {
                            anchors.centerIn: parent
                            icon.source: "image://theme/icon-m-mic-mute?" + (appWindow.activeCall.muted ? "#111B21" : "#FFFFFF")
                            onClicked: appWindow.apiCall("set_call_muted", [!appWindow.activeCall.muted])
                        }
                    }
                    Label {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: appWindow.activeCall.muted ? appWindow.tr("muted") : appWindow.tr("microphone")
                        font.pixelSize: Theme.fontSizeTiny
                        color: "#D1D7DB"
                    }
                }

                // Audio Route: Earpiece / Speaker / Bluetooth
                Column {
                    spacing: 6
                    Rectangle {
                        width: Theme.dp(86)
                        height: width
                        radius: width / 2
                        color: appWindow.activeCall.audio_route === "speaker" ? "#25D366" : Theme.rgba("#FFFFFF", 0.16)
                        IconButton {
                            anchors.centerIn: parent
                            icon.source: "image://theme/icon-m-speaker-on?#FFFFFF"
                            onClicked: {
                                var next = appWindow.activeCall.audio_route === "speaker" ? "earpiece" : "speaker"
                                appWindow.apiCall("set_call_route", [next])
                            }
                        }
                    }
                    Label {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: appWindow.activeCall.audio_route === "speaker" ? appWindow.tr("speaker") : appWindow.tr("earpiece")
                        font.pixelSize: Theme.fontSizeTiny
                        color: "#D1D7DB"
                    }
                }

                // Video Camera toggle
                Column {
                    spacing: 6
                    Rectangle {
                        width: Theme.dp(86)
                        height: width
                        radius: width / 2
                        color: appWindow.activeCall.sending_video ? "#25D366" : Theme.rgba("#FFFFFF", 0.16)
                        IconButton {
                            anchors.centerIn: parent
                            icon.source: "image://theme/icon-m-video?#FFFFFF"
                            onClicked: appWindow.apiCall("set_call_video", [!appWindow.activeCall.sending_video, false])
                        }
                    }
                    Label {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: appWindow.activeCall.sending_video ? appWindow.tr("camera_on") : appWindow.tr("video_btn")
                        font.pixelSize: Theme.fontSizeTiny
                        color: "#D1D7DB"
                    }
                }

                // Reactions toggle
                Column {
                    spacing: 6
                    Rectangle {
                        width: Theme.dp(86)
                        height: width
                        radius: width / 2
                        color: callPage.showReactions ? "#25D366" : Theme.rgba("#FFFFFF", 0.16)
                        Label {
                            anchors.centerIn: parent
                            text: "😀"
                            font.pixelSize: Theme.fontSizeLarge
                        }
                        MouseArea {
                            anchors.fill: parent
                            onClicked: callPage.showReactions = !callPage.showReactions
                        }
                    }
                    Label {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: appWindow.tr("reaction_btn")
                        font.pixelSize: Theme.fontSizeTiny
                        color: "#D1D7DB"
                    }
                }
            }

            // Hangup Button
            Rectangle {
                anchors.horizontalCenter: parent.horizontalCenter
                width: Theme.dp(116)
                height: width
                radius: width / 2
                color: "#E53935"

                IconButton {
                    anchors.centerIn: parent
                    icon.source: "image://theme/icon-m-call?#FFFFFF"
                    rotation: 135
                    onClicked: {
                        appWindow.apiCall("hangup_call", [])
                        if (!appWindow.activeCall.active) {
                            pageStack.pop()
                        }
                    }
                }
            }
        }
    }
}
