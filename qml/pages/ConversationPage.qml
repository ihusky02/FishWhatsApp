// ConversationPage.qml - Full WhatsApp chat screen with media bubbles, voice notes, replies, reactions, and VoIP buttons.
import QtQuick 2.0
import QtMultimedia 5.6
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: convPage
    objectName: "ConversationPage"

    // === Conversation State, Audio Player & Typing Timers ===
    // Tracks reply/edit drafts, voice note recording/playback, and typing-state debounce timers.
    property string chatJid: ""
    property string chatName: ""
    property string chatPhone: ""
    property bool isGroup: false
    property string avatarPath: ""

    property string replyToId: ""
    property string replyToSender: ""
    property string replyToText: ""

    property string editingMsgId: ""
    property string subtitleText: ""
    property string groupMembersSummary: ""
    readonly property bool groupChat: isGroup || chatJid.indexOf("@g.us") > 0

    property bool recordingVoice: false
    property int recordSeconds: 0
    property string playingAudioId: ""
    property double lastTypingSentMs: 0
    readonly property bool isLightAmbience: (palette ? palette.colorScheme : Theme.colorScheme) === Theme.DarkOnLight

    ListModel { id: msgModel }

    Audio {
        id: voicePlayer
        onStopped: convPage.playingAudioId = ""
        onError: convPage.playingAudioId = ""
    }

    Timer {
        id: recTimer
        interval: 1000
        repeat: true
        running: convPage.recordingVoice
        onTriggered: convPage.recordSeconds += 1
    }

    Timer {
        id: typingStopTimer
        interval: 3500
        repeat: false
        onTriggered: appWindow.apiCall("send_typing", [convPage.chatJid, "paused"])
    }

    // === Message Loading, Normalization & Dispatch Actions ===
    // Fetches history, formats reaction summaries, sends text/edits/media, and manages PTT voice recordings.
    function updateSubtitle() {
        var t = appWindow.typingTextFor(chatJid)
        if (t !== "") {
            subtitleText = t
            return
        }
        if (groupChat) {
            subtitleText = groupMembersSummary !== "" ? groupMembersSummary : appWindow.tr("whatsapp_group")
            return
        }
        var p = appWindow.presenceMap[chatJid]
        if (p && p.online) {
            subtitleText = appWindow.tr("online")
        } else if (p && p.last_seen > 0) {
            subtitleText = appWindow.tr("last_seen", { time: Helpers.formatTime(p.last_seen) })
        } else if (chatPhone !== "") {
            subtitleText = chatPhone
        } else if (chatJid.indexOf("@s.whatsapp.net") > 0) {
            subtitleText = Helpers.formatPhone(chatJid.split("@")[0])
        } else {
            subtitleText = ""
        }
    }

    function loadMessages(scrollBottom) {
        appWindow.apiCall("list_messages", [chatJid, 100, 0], function(res) {
            if (!res || !res.ok) return
            msgModel.clear()
            var list = res.messages || []
            for (var i = 0; i < list.length; i++) {
                msgModel.append(normalizeMsg(list[i]))
            }
            if (scrollBottom) {
                msgList.positionViewAtEnd()
            }
        })
    }

    function normalizeMsg(m) {
        var rxText = ""
        if (m.reactions && m.reactions.length > 0) {
            var counts = {}
            for (var i = 0; i < m.reactions.length; i++) {
                var e = m.reactions[i].emoji
                counts[e] = (counts[e] || 0) + 1
            }
            var parts = []
            for (var k in counts) {
                parts.push(counts[k] > 1 ? (k + " " + counts[k]) : k)
            }
            rxText = parts.join("  ")
        }
        return {
            id: m.id || "",
            chat_jid: m.chat_jid || "",
            sender_jid: m.sender_jid || "",
            sender_name: m.sender_name || "",
            from_me: !!m.from_me,
            timestamp: m.timestamp || 0,
            msg_type: m.msg_type || "text",
            body: m.body || "",
            caption: m.caption || "",
            media_path: m.media_path || "",
            media_mime: m.media_mime || "",
            media_name: m.media_name || "",
            media_size: m.media_size || 0,
            media_duration: m.media_duration || 0,
            media_downloaded: !!m.media_downloaded,
            quote_id: m.quote_id || "",
            quote_sender: m.quote_sender || "",
            quote_text: m.quote_text || "",
            reactions_str: rxText,
            edited: !!m.edited,
            deleted: !!m.deleted,
            ack_status: m.ack_status || 1
        }
    }

    function findMsgIndex(id) {
        for (var i = msgModel.count - 1; i >= 0; i--) {
            if (msgModel.get(i).id === id) return i
        }
        return -1
    }

    function sendCurrentText() {
        var txt = inputField.text.trim()
        if (txt === "") return
        inputField.text = ""
        typingStopTimer.stop()
        appWindow.apiCall("send_typing", [chatJid, "paused"])

        if (editingMsgId !== "") {
            var editId = editingMsgId
            editingMsgId = ""
            appWindow.apiCall("edit_message", [chatJid, editId, txt])
            return
        }

        var qid = replyToId
        replyToId = ""
        replyToSender = ""
        replyToText = ""
        appWindow.apiCall("send_text", [chatJid, txt, qid])
    }

    function refreshMessageNames() {
        if (!groupChat || msgModel.count === 0) return
        appWindow.apiCall("list_messages", [chatJid, 100, 0], function(res) {
            if (!res || !res.ok || !res.messages) return
            var byId = {}
            for (var i = 0; i < res.messages.length; i++) {
                byId[res.messages[i].id] = res.messages[i]
            }
            for (var j = 0; j < msgModel.count; j++) {
                var row = msgModel.get(j)
                var fresh = byId[row.id]
                if (!fresh) continue
                if (fresh.sender_name && fresh.sender_name !== row.sender_name) {
                    msgModel.setProperty(j, "sender_name", fresh.sender_name)
                }
                if (fresh.sender_jid && fresh.sender_jid !== row.sender_jid) {
                    msgModel.setProperty(j, "sender_jid", fresh.sender_jid)
                }
                if (fresh.quote_sender && fresh.quote_sender !== row.quote_sender) {
                    msgModel.setProperty(j, "quote_sender", fresh.quote_sender)
                }
            }
        })
    }

    function openPicker(mode) {
        var p = pageStack.push(Qt.resolvedUrl("SafeFilePickerPage.qml"), { mode: mode })
        p.fileSelected.connect(function(filePath) {
            appWindow.apiCall("send_media", [convPage.chatJid, filePath, mode === "all" ? "" : mode, "", 0, false], function(res) {
                if (res && !res.ok && res.error) {
                    appWindow.showError(res.error)
                }
            })
        })
    }

    function toggleVoiceRecord() {
        if (!recordingVoice) {
            recordSeconds = 0
            appWindow.apiCall("start_voice_record", [], function(res) {
                if (res && res.ok) {
                    recordingVoice = true
                    appWindow.apiCall("send_typing", [chatJid, "recording"])
                }
            })
        } else {
            recordingVoice = false
            appWindow.apiCall("send_typing", [chatJid, "paused"])
            appWindow.apiCall("stop_voice_record", [], function(res) {
                if (res && res.ok && res.path) {
                    appWindow.apiCall("send_media", [chatJid, res.path, "audio", "", res.duration || 1, true])
                }
            })
        }
    }

    function cancelVoiceRecord() {
        recordingVoice = false
        appWindow.apiCall("send_typing", [chatJid, "paused"])
        appWindow.apiCall("cancel_voice_record", [])
    }

    // === Real-Time SSE Event Sync ===
    // Appends incoming messages, patches edits/deletions/acks/reactions in place, and updates presence subtitles.
    Component.onCompleted: {
        updateSubtitle()
        loadMessages(true)
        appWindow.apiCall("mark_read", [chatJid])
        appWindow.apiCall("get_chat_info", [chatJid], function(res) {
            if (res && res.ok && res.info) {
                if (res.info.phone) convPage.chatPhone = res.info.phone
                if (res.info.name && res.info.name !== convPage.chatJid) convPage.chatName = res.info.name
                if (res.info.participants && res.info.participants.length > 0) {
                    var names = []
                    var seen = {}
                    for (var i = 0; i < res.info.participants.length; i++) {
                        var pn = res.info.participants[i].name || ""
                        if (!pn || pn === "Kontakt WhatsApp" || pn === "WhatsApp Contact" || seen[pn]) continue
                        seen[pn] = true
                        names.push(pn)
                    }
                    if (names.length > 5) {
                        convPage.groupMembersSummary = names.slice(0, 5).join(", ") + "…"
                    } else if (names.length > 0) {
                        convPage.groupMembersSummary = names.join(", ")
                    }
                }
            }
            updateSubtitle()
        })
    }

    Connections {
        target: appWindow
        onMessageReceived: {
            if (!msg || msg.chat_jid !== convPage.chatJid) return
            var idx = findMsgIndex(msg.id)
            var norm = normalizeMsg(msg)
            if (idx >= 0) {
                msgModel.set(idx, norm)
            } else {
                msgModel.append(norm)
                msgList.positionViewAtEnd()
            }
            if (!msg.from_me && convPage.status === PageStatus.Active && Qt.application.state === Qt.ApplicationActive) {
                appWindow.apiCall("mark_read", [convPage.chatJid])
            }
        }
        onMessageUpdated: {
            if (!patch || (patch.chat_jid && patch.chat_jid !== convPage.chatJid)) return
            var idx = findMsgIndex(patch.id)
            if (idx < 0) return
            if (patch.deleted) {
                msgModel.setProperty(idx, "deleted", true)
                msgModel.setProperty(idx, "body", "")
            }
            if (patch.edited && patch.body !== undefined) {
                msgModel.setProperty(idx, "body", patch.body)
                msgModel.setProperty(idx, "edited", true)
            }
            if (patch.ack_status !== undefined) {
                msgModel.setProperty(idx, "ack_status", patch.ack_status)
            }
            if (patch.media_path !== undefined) {
                msgModel.setProperty(idx, "media_path", patch.media_path)
                msgModel.setProperty(idx, "media_downloaded", true)
            }
            if (patch.reactions !== undefined) {
                var norm = normalizeMsg({ reactions: patch.reactions })
                msgModel.setProperty(idx, "reactions_str", norm.reactions_str)
            }
        }
        onTypingChanged: {
            if (chatJid === convPage.chatJid) updateSubtitle()
        }
        onPresenceChanged: {
            if (jid === convPage.chatJid) updateSubtitle()
        }
        onNamesRefreshed: {
            if (convPage.groupChat) convPage.refreshMessageNames()
        }
    }

    // === Conversation Header & VoIP Call Buttons ===
    // Shows the peer/group avatar, live presence or typing status, info launcher, and audio/video call buttons.
    // Header bar with avatar, subtitle & VoIP call buttons
    Item {
        id: headerBar
        anchors {
            top: parent.top
            left: parent.left
            right: parent.right
        }
        height: Theme.itemSizeLarge

        Rectangle {
            anchors.fill: parent
            color: convPage.isLightAmbience ? Theme.rgba("#075E54", 0.92) : Theme.rgba("#075E54", 0.55)
        }

        BackgroundItem {
            anchors {
                left: parent.left
                right: callBtnRow.left
                top: parent.top
                bottom: parent.bottom
            }
            onClicked: pageStack.push(Qt.resolvedUrl("ChatInfoPage.qml"), {
                chatJid: convPage.chatJid,
                chatName: convPage.chatName,
                chatPhone: convPage.chatPhone,
                isGroup: convPage.isGroup
            })

            Row {
                anchors {
                    left: parent.left
                    right: parent.right
                    leftMargin: Theme.horizontalPageMargin
                    verticalCenter: parent.verticalCenter
                }
                spacing: Theme.paddingMedium

                Rectangle {
                    width: Theme.iconSizeMedium
                    height: width
                    radius: width / 2
                    color: Helpers.avatarColor(convPage.chatJid)
                    clip: true

                    Label {
                        anchors.centerIn: parent
                        visible: hdrAv.status !== Image.Ready
                        text: Helpers.initials(convPage.chatName)
                        font.pixelSize: Theme.fontSizeSmall
                        font.bold: true
                        color: "#FFFFFF"
                    }
                    Image {
                        id: hdrAv
                        anchors.fill: parent
                        fillMode: Image.PreserveAspectCrop
                        sourceSize.width: 96
                        sourceSize.height: 96
                        smooth: true
                        asynchronous: true
                        source: convPage.avatarPath ? appWindow.avatarUrl(convPage.avatarPath) : ""
                    }
                }

                Column {
                    anchors.verticalCenter: parent.verticalCenter
                    width: parent.width - Theme.iconSizeMedium - Theme.paddingLarge
                    Label {
                        text: convPage.chatName
                        font.pixelSize: Theme.fontSizeMedium
                        font.bold: true
                        color: "#FFFFFF"
                        truncationMode: TruncationMode.Fade
                        width: parent.width
                    }
                    Label {
                        text: convPage.subtitleText
                        font.pixelSize: Theme.fontSizeExtraSmall
                        color: convPage.subtitleText === appWindow.tr("online") || appWindow.typingTextFor(convPage.chatJid) !== "" ? "#69F0AE" : Theme.rgba("#FFFFFF", 0.80)
                        truncationMode: TruncationMode.Fade
                        width: parent.width
                    }
                }
            }
        }

        Row {
            id: callBtnRow
            anchors {
                right: parent.right
                rightMargin: Theme.paddingSmall
                verticalCenter: parent.verticalCenter
            }
            spacing: 0

            IconButton {
                icon.source: "image://theme/icon-m-call?#FFFFFF"
                onClicked: convPage.isGroup
                           ? appWindow.startGroupCall(convPage.chatJid, false)
                           : appWindow.startVoiceCall(convPage.chatJid)
            }
            IconButton {
                icon.source: "image://theme/icon-m-video?#FFFFFF"
                onClicked: convPage.isGroup
                           ? appWindow.startGroupCall(convPage.chatJid, true)
                           : appWindow.startVideoCall(convPage.chatJid)
            }
        }
    }

    // === Message History & Media Bubble List ===
    // Renders quotes, images, voice players, downloadable media, delivery ticks, reaction pills, and context menus.
    // Messages list
    SilicaListView {
        id: msgList
        anchors {
            top: headerBar.bottom
            left: parent.left
            right: parent.right
            bottom: composerCol.top
        }
        clip: true
        cacheBuffer: height * 2
        spacing: Theme.paddingSmall
        model: msgModel

        PullDownMenu {
            MenuItem {
                text: appWindow.tr("attach_photo")
                onClicked: openPicker("image")
            }
            MenuItem {
                text: appWindow.tr("attach_video")
                onClicked: openPicker("video")
            }
            MenuItem {
                text: appWindow.tr("attach_file")
                onClicked: openPicker("all")
            }
            MenuItem {
                text: appWindow.tr("chat_info")
                onClicked: pageStack.push(Qt.resolvedUrl("ChatInfoPage.qml"), {
                    chatJid: convPage.chatJid,
                    chatName: convPage.chatName,
                    chatPhone: convPage.chatPhone,
                    isGroup: convPage.isGroup
                })
            }
        }

        delegate: ListItem {
            id: msgRow
            width: msgList.width
            contentHeight: bubbleRect.height + (rxPill.visible ? rxPill.height + 4 : 0) + Theme.paddingSmall

            menu: ContextMenu {
                MenuItem {
                    text: appWindow.tr("reply")
                    onClicked: {
                        convPage.editingMsgId = ""
                        convPage.replyToId = model.id
                        convPage.replyToSender = model.from_me ? appWindow.tr("you") : model.sender_name
                        convPage.replyToText = model.body || model.caption || model.msg_type
                    }
                }
                MenuItem {
                    text: appWindow.tr("react_thumbs")
                    onClicked: appWindow.apiCall("react_message", [convPage.chatJid, model.id, "👍"])
                }
                MenuItem {
                    text: appWindow.tr("react_heart")
                    onClicked: appWindow.apiCall("react_message", [convPage.chatJid, model.id, "❤️"])
                }
                MenuItem {
                    text: appWindow.tr("react_laugh")
                    onClicked: appWindow.apiCall("react_message", [convPage.chatJid, model.id, "😂"])
                }
                MenuItem {
                    visible: model.body !== ""
                    text: appWindow.tr("copy_text")
                    onClicked: Clipboard.text = model.body
                }
                MenuItem {
                    visible: model.from_me && !model.deleted && model.msg_type === "text"
                    text: appWindow.tr("edit")
                    onClicked: {
                        convPage.replyToId = ""
                        convPage.editingMsgId = model.id
                        inputField.text = model.body
                    }
                }
                MenuItem {
                    visible: model.from_me && !model.deleted
                    text: appWindow.tr("delete_for_everyone")
                    onClicked: appWindow.apiCall("revoke_message", [convPage.chatJid, model.id])
                }
                MenuItem {
                    visible: model.media_downloaded && model.media_path !== ""
                    text: appWindow.tr("save_to_gallery_downloads")
                    onClicked: appWindow.apiCall("save_media_to_gallery", [model.media_path, model.msg_type])
                }
            }

            Rectangle {
                id: bubbleRect
                property real maxContentW: msgList.width * 0.72
                property bool fullBubbleW: (model.quote_id !== "" || model.msg_type !== "text") && !model.deleted
                width: fullBubbleW
                       ? (maxContentW + Theme.paddingMedium * 2)
                       : Math.min(
                             maxContentW + Theme.paddingMedium * 2,
                             Math.max(
                                 Theme.dp(150),
                                 senderLabel.visible ? (senderLabel.implicitWidth + Theme.paddingMedium * 2) : 0,
                                 bodyLabel.implicitWidth + Theme.paddingMedium * 2,
                                 metaRow.implicitWidth + Theme.paddingMedium * 2
                             )
                         )
                height: bubbleCol.implicitHeight + metaRow.implicitHeight + Theme.paddingMedium * 1.8
                radius: Theme.paddingMedium
                anchors {
                    right: model.from_me ? parent.right : undefined
                    left: model.from_me ? undefined : parent.left
                    rightMargin: Theme.horizontalPageMargin
                    leftMargin: Theme.horizontalPageMargin
                    top: parent.top
                    topMargin: 4
                }
                color: model.from_me ? Theme.rgba("#005C4B", 0.90) : Theme.rgba("#202C33", 0.90)

                Column {
                    id: bubbleCol
                    anchors {
                        left: parent.left
                        top: parent.top
                        margins: Theme.paddingMedium
                    }
                    width: bubbleRect.maxContentW
                    spacing: 6

                    // Group sender name
                    Label {
                        id: senderLabel
                        visible: convPage.groupChat && !model.from_me && model.sender_name !== ""
                        width: Math.min(bubbleRect.maxContentW, implicitWidth)
                        text: model.sender_name
                        font.pixelSize: Theme.fontSizeExtraSmall
                        font.bold: true
                        color: Helpers.senderNameColor(model.sender_jid || model.sender_name)
                        truncationMode: TruncationMode.Fade
                    }

                    // Quoted reply box
                    Rectangle {
                        visible: model.quote_id !== "" && !model.deleted
                        width: parent.width
                        height: quoteCol.implicitHeight + 12
                        radius: 8
                        color: Theme.rgba("#000000", 0.25)

                        Rectangle {
                            width: 4
                            height: parent.height
                            radius: 2
                            color: "#25D366"
                        }

                        Column {
                            id: quoteCol
                            anchors {
                                left: parent.left
                                right: parent.right
                                leftMargin: 12
                                rightMargin: 8
                                verticalCenter: parent.verticalCenter
                            }
                            Label {
                                text: model.quote_sender || appWindow.tr("message_generic")
                                font.pixelSize: Theme.fontSizeTiny
                                font.bold: true
                                color: "#25D366"
                                width: parent.width
                                truncationMode: TruncationMode.Fade
                            }
                            Label {
                                text: model.quote_text || ""
                                font.pixelSize: Theme.fontSizeTiny
                                color: Theme.rgba("#FFFFFF", 0.80)
                                width: parent.width
                                maximumLineCount: 2
                                wrapMode: Text.Wrap
                            }
                        }
                    }

                    // Deleted message notice
                    Label {
                        visible: model.deleted
                        text: appWindow.tr("message_deleted")
                        font.italic: true
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.rgba("#FFFFFF", 0.72)
                    }

                    // Image or Sticker inline preview
                    Image {
                        visible: !model.deleted && (model.msg_type === "image" || model.msg_type === "sticker") && model.media_downloaded && model.media_path !== ""
                        width: model.msg_type === "sticker" ? Theme.dp(180) : Math.min(bubbleRect.maxContentW, Theme.dp(360))
                        height: model.msg_type === "sticker" ? Theme.dp(180) : Theme.dp(260)
                        sourceSize.width: model.msg_type === "sticker" ? 220 : 480
                        sourceSize.height: model.msg_type === "sticker" ? 220 : 480
                        fillMode: Image.PreserveAspectFit
                        smooth: true
                        asynchronous: true
                        source: (model.media_downloaded && model.media_path !== "") ? appWindow.mediaUrl(model.media_path) : ""

                        MouseArea {
                            anchors.fill: parent
                            onClicked: pageStack.push(Qt.resolvedUrl("MediaViewerPage.qml"), {
                                mediaUrl: appWindow.mediaUrl(model.media_path),
                                mediaRelPath: model.media_path,
                                mediaType: model.msg_type,
                                caption: model.caption
                            })
                        }
                    }

                    // Audio / Voice Note inline player
                    Row {
                        visible: !model.deleted && model.msg_type === "audio"
                        spacing: Theme.paddingSmall
                        width: Math.min(msgList.width * 0.68, Theme.dp(320))

                        IconButton {
                            icon.source: convPage.playingAudioId === model.id
                                         ? "image://theme/icon-m-pause?#FFFFFF"
                                         : "image://theme/icon-m-play?#FFFFFF"
                            onClicked: {
                                if (convPage.playingAudioId === model.id) {
                                    voicePlayer.stop()
                                    convPage.playingAudioId = ""
                                } else if (model.media_downloaded && model.media_path !== "") {
                                    voicePlayer.source = appWindow.mediaUrl(model.media_path)
                                    voicePlayer.play()
                                    convPage.playingAudioId = model.id
                                } else {
                                    appWindow.apiCall("download_media", [convPage.chatJid, model.id], function(res) {
                                        if (res && res.ok && res.media_path) {
                                            voicePlayer.source = appWindow.mediaUrl(res.media_path)
                                            voicePlayer.play()
                                            convPage.playingAudioId = model.id
                                        }
                                    })
                                }
                            }
                        }

                        Column {
                            anchors.verticalCenter: parent.verticalCenter
                            Label {
                                text: appWindow.tr("voice_message")
                                font.pixelSize: Theme.fontSizeSmall
                                color: "#FFFFFF"
                            }
                            Label {
                                text: (model.media_duration > 0 ? Helpers.formatDuration(model.media_duration) : "") +
                                      (model.media_size > 0 ? (" • " + Helpers.formatSize(model.media_size)) : "")
                                font.pixelSize: Theme.fontSizeTiny
                                color: Theme.rgba("#FFFFFF", 0.75)
                            }
                        }
                    }

                    // Video / Document / Undownloaded Media button
                    Button {
                        visible: !model.deleted && ((model.msg_type === "video" || model.msg_type === "document") || (model.msg_type === "image" && !model.media_downloaded))
                        text: model.media_downloaded
                              ? (model.msg_type === "video" ? appWindow.tr("open_video") : ("📄 " + (model.media_name || appWindow.tr("save_file"))))
                              : (appWindow.tr("download_prefix") + (model.media_name || model.msg_type) + (model.media_size > 0 ? (" (" + Helpers.formatSize(model.media_size) + ")") : ""))
                        onClicked: {
                            if (!model.media_downloaded) {
                                appWindow.apiCall("download_media", [convPage.chatJid, model.id])
                            } else if (model.msg_type === "video") {
                                pageStack.push(Qt.resolvedUrl("MediaViewerPage.qml"), {
                                    mediaUrl: appWindow.mediaUrl(model.media_path),
                                    mediaRelPath: model.media_path,
                                    mediaType: "video",
                                    caption: model.caption
                                })
                            } else {
                                appWindow.apiCall("save_media_to_gallery", [model.media_path, model.msg_type])
                            }
                        }
                    }

                    // Text body or media caption
                    Label {
                        id: bodyLabel
                        visible: !model.deleted && (model.body !== "" || model.caption !== "")
                        width: Math.min(bubbleRect.maxContentW, implicitWidth)
                        wrapMode: Text.Wrap
                        textFormat: Text.PlainText
                        font.pixelSize: Theme.fontSizeSmall
                        color: "#FFFFFF"
                        text: model.body !== "" ? model.body : model.caption
                    }
                }

                // Timestamp + Edited + Read ticks (anchored cleanly to bubbleRect)
                Row {
                    id: metaRow
                    anchors {
                        right: parent.right
                        bottom: parent.bottom
                        rightMargin: Theme.paddingMedium
                        bottomMargin: Theme.paddingSmall
                    }
                    spacing: 6

                    Label {
                        visible: model.edited && !model.deleted
                        text: appWindow.tr("edited_short")
                        font.pixelSize: Theme.fontSizeTiny
                        font.italic: true
                        color: Theme.rgba("#FFFFFF", 0.65)
                    }
                    Label {
                        text: Helpers.formatTime(model.timestamp)
                        font.pixelSize: Theme.fontSizeTiny
                        color: Theme.rgba("#FFFFFF", 0.7)
                    }
                    Label {
                        visible: model.from_me
                        text: model.ack_status >= 2 ? "✓✓" : "✓"
                        font.pixelSize: Theme.fontSizeTiny
                        font.bold: true
                        color: model.ack_status >= 3 ? "#53BDEB" : Theme.rgba("#FFFFFF", 0.75)
                    }
                }
            }

            // Reaction pills under bubble
            Rectangle {
                id: rxPill
                visible: model.reactions_str !== "" && !model.deleted
                anchors {
                    top: bubbleRect.bottom
                    topMargin: -4
                    right: model.from_me ? bubbleRect.right : undefined
                    left: model.from_me ? undefined : bubbleRect.left
                }
                width: rxLbl.implicitWidth + 16
                height: rxLbl.implicitHeight + 8
                radius: height / 2
                color: "#182229"
                border.color: Theme.rgba("#FFFFFF", 0.18)
                border.width: 1

                Label {
                    id: rxLbl
                    anchors.centerIn: parent
                    text: model.reactions_str
                    font.pixelSize: Theme.fontSizeExtraSmall
                    color: "#FFFFFF"
                }
            }
        }

        VerticalScrollDecorator {}
    }

    // === Bottom Reply/Edit Banner, Voice Recorder & Composer ===
    // Displays active reply/edit previews, the red voice recording bar, and the auto-sizing text/mic input row.
    // Bottom composer area (Reply/Edit banner + Voice Recording bar + Text Input)
    Column {
        id: composerCol
        anchors {
            left: parent.left
            right: parent.right
            bottom: parent.bottom
        }

        // Reply or Edit Banner
        Rectangle {
            visible: convPage.replyToId !== "" || convPage.editingMsgId !== ""
            width: parent.width
            height: Theme.itemSizeSmall
            color: convPage.isLightAmbience ? Theme.rgba("#E5E9EC", 0.96) : Theme.rgba("#1F2C34", 0.95)

            Rectangle {
                anchors { top: parent.top; left: parent.left; right: parent.right }
                height: 1
                color: convPage.isLightAmbience ? Theme.rgba("#000000", 0.12) : Theme.rgba("#FFFFFF", 0.10)
            }

            Row {
                anchors {
                    fill: parent
                    leftMargin: Theme.horizontalPageMargin
                    rightMargin: Theme.paddingSmall
                }
                spacing: Theme.paddingSmall

                Column {
                    width: parent.width - cancelBannerBtn.width - Theme.paddingSmall
                    anchors.verticalCenter: parent.verticalCenter
                    Label {
                        text: convPage.editingMsgId !== "" ? appWindow.tr("editing_message") : appWindow.tr("reply_to", { sender: convPage.replyToSender })
                        font.pixelSize: Theme.fontSizeTiny
                        font.bold: true
                        color: convPage.isLightAmbience ? "#008069" : "#25D366"
                    }
                    Label {
                        text: convPage.editingMsgId !== "" ? appWindow.tr("type_new_text_below") : convPage.replyToText
                        font.pixelSize: Theme.fontSizeExtraSmall
                        color: convPage.isLightAmbience ? Theme.rgba("#111B21", 0.72) : Theme.rgba("#FFFFFF", 0.72)
                        width: parent.width
                        truncationMode: TruncationMode.Fade
                    }
                }

                IconButton {
                    id: cancelBannerBtn
                    anchors.verticalCenter: parent.verticalCenter
                    icon.source: "image://theme/icon-m-clear?" + (convPage.isLightAmbience ? "#111B21" : "#FFFFFF")
                    onClicked: {
                        convPage.replyToId = ""
                        convPage.editingMsgId = ""
                    }
                }
            }
        }

        // Voice recording bar
        Rectangle {
            visible: convPage.recordingVoice
            width: parent.width
            height: Theme.itemSizeMedium
            color: "#7F1D1D"

            Row {
                anchors {
                    fill: parent
                    leftMargin: Theme.horizontalPageMargin
                    rightMargin: Theme.horizontalPageMargin
                }
                spacing: Theme.paddingMedium

                IconButton {
                    anchors.verticalCenter: parent.verticalCenter
                    icon.source: "image://theme/icon-m-delete?#FFFFFF"
                    onClicked: cancelVoiceRecord()
                }

                Label {
                    anchors.verticalCenter: parent.verticalCenter
                    text: appWindow.tr("recording_voice", { dur: Helpers.formatDuration(convPage.recordSeconds) })
                    font.pixelSize: Theme.fontSizeMedium
                    font.bold: true
                    color: "#FFFFFF"
                    width: parent.width - Theme.iconSizeMedium * 2 - Theme.paddingLarge * 2
                }

                IconButton {
                    anchors.verticalCenter: parent.verticalCenter
                    icon.source: "image://theme/icon-m-send?#FFFFFF"
                    onClicked: toggleVoiceRecord()
                }
            }
        }

        // Standard composer bar (adapts cleanly to Snow White / DarkOnLight and dark ambiences)
        Rectangle {
            visible: !convPage.recordingVoice
            width: parent.width
            height: Math.max(Theme.itemSizeMedium, inputField.height + Theme.paddingMedium)
            color: convPage.isLightAmbience ? Theme.rgba("#FFFFFF", 0.96) : Theme.rgba("#1F2C34", 0.96)

            Rectangle {
                anchors { top: parent.top; left: parent.left; right: parent.right }
                height: 1
                color: convPage.isLightAmbience ? Theme.rgba("#000000", 0.14) : Theme.rgba("#FFFFFF", 0.12)
            }

            Row {
                anchors {
                    left: parent.left
                    right: parent.right
                    verticalCenter: parent.verticalCenter
                    leftMargin: Theme.paddingSmall
                    rightMargin: Theme.paddingSmall
                }
                spacing: 4

                IconButton {
                    id: attachBtn
                    anchors.verticalCenter: parent.verticalCenter
                    icon.source: "image://theme/icon-m-attach?" + (convPage.isLightAmbience ? "#2A3942" : "#FFFFFF")
                    onClicked: openPicker("all")
                }

                Rectangle {
                    id: inputPill
                    anchors.verticalCenter: parent.verticalCenter
                    width: parent.width - attachBtn.width - sendOrMicBtn.width - 8
                    height: Math.max(Theme.itemSizeSmall, inputField.height)
                    radius: Theme.paddingMedium
                    color: convPage.isLightAmbience ? "#F0F2F5" : "#2A3942"
                    border.width: 1
                    border.color: convPage.isLightAmbience ? Theme.rgba("#000000", 0.10) : Theme.rgba("#FFFFFF", 0.10)

                    TextArea {
                        id: inputField
                        width: parent.width
                        anchors.verticalCenter: parent.verticalCenter
                        placeholderText: appWindow.tr("message_placeholder")
                        color: convPage.isLightAmbience ? "#111B21" : "#FFFFFF"
                        placeholderColor: convPage.isLightAmbience ? "#54656F" : Theme.rgba("#FFFFFF", 0.68)
                        labelVisible: false
                        backgroundStyle: TextEditor.NoBackground
                        height: Math.min(Theme.itemSizeExtraLarge * 1.5, Math.max(Theme.itemSizeSmall, implicitHeight))
                        onTextChanged: {
                            if (text.length > 0) {
                                var nowMs = Date.now()
                                if (nowMs - convPage.lastTypingSentMs >= 10000) {
                                    convPage.lastTypingSentMs = nowMs
                                    appWindow.apiCall("send_typing", [convPage.chatJid, "composing"])
                                }
                                typingStopTimer.restart()
                            }
                        }
                    }
                }

                IconButton {
                    id: sendOrMicBtn
                    anchors.verticalCenter: parent.verticalCenter
                    readonly property bool hasDraftText: inputField.text.trim().length > 0
                    icon.source: (hasDraftText ? "image://theme/icon-m-send?" : "image://theme/icon-m-mic?")
                                 + (hasDraftText
                                    ? (convPage.isLightAmbience ? "#008069" : "#25D366")
                                    : (convPage.isLightAmbience ? "#2A3942" : "#FFFFFF"))
                    onClicked: {
                        if (hasDraftText) {
                            sendCurrentText()
                        } else {
                            toggleVoiceRecord()
                        }
                    }
                }
            }
        }
    }
}
