// MainPage.qml - Primary tabbed hub for WhatsApp chats, 24-hour statuses, and VoIP call history.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: mainPage
    objectName: "MainPage"

    // === Tab Models, Debouncing & Diff Synchronization ===
    // Maintains chats, statuses, and call-log models with in-place diffing to prevent delegate flicker.
    property int currentTab: 0 // 0=Chats, 1=Statuses, 2=Calls
    property bool showArchived: false
    property string searchQuery: ""
    property int typingRev: 0

    ListModel { id: chatsModel }
    ListModel { id: statusesModel }
    ListModel { id: callsModel }

    Timer {
        id: chatsDebounce
        interval: 180
        repeat: false
        onTriggered: mainPage.refreshChats()
    }

    Timer {
        id: searchDebounce
        interval: 160
        repeat: false
        onTriggered: mainPage.refreshChats()
    }

    function scheduleRefreshChats() {
        chatsDebounce.restart()
    }

    // In-place diffing avoids destroying delegates or flickering avatars during live updates
    function syncChatsModel(list) {
        var n = list.length
        for (var i = 0; i < n; i++) {
            var item = list[i]
            if (i < chatsModel.count) {
                var cur = chatsModel.get(i)
                if (cur.jid === item.jid) {
                    if (cur.name !== item.name) chatsModel.setProperty(i, "name", item.name)
                    if (cur.phone !== item.phone) chatsModel.setProperty(i, "phone", item.phone || "")
                    if (cur.last_msg_text !== item.last_msg_text) chatsModel.setProperty(i, "last_msg_text", item.last_msg_text)
                    if (cur.last_msg_ts !== item.last_msg_ts) chatsModel.setProperty(i, "last_msg_ts", item.last_msg_ts)
                    if (cur.last_msg_from_me !== item.last_msg_from_me) chatsModel.setProperty(i, "last_msg_from_me", item.last_msg_from_me)
                    if (cur.last_msg_sender_jid !== item.last_msg_sender_jid) chatsModel.setProperty(i, "last_msg_sender_jid", item.last_msg_sender_jid || "")
                    if (cur.last_msg_sender_name !== item.last_msg_sender_name) chatsModel.setProperty(i, "last_msg_sender_name", item.last_msg_sender_name || "")
                    if (cur.unread_count !== item.unread_count) chatsModel.setProperty(i, "unread_count", item.unread_count)
                    if (cur.pinned !== item.pinned) chatsModel.setProperty(i, "pinned", item.pinned)
                    if (cur.archived !== item.archived) chatsModel.setProperty(i, "archived", item.archived)
                    if (cur.muted_until !== item.muted_until) chatsModel.setProperty(i, "muted_until", item.muted_until)
                    if (cur.avatar_path !== item.avatar_path) chatsModel.setProperty(i, "avatar_path", item.avatar_path)
                    continue
                }
                // Look ahead to move existing row into position instead of recreating it
                var found = -1
                for (var j = i + 1; j < chatsModel.count; j++) {
                    if (chatsModel.get(j).jid === item.jid) {
                        found = j
                        break
                    }
                }
                if (found > i) {
                    chatsModel.move(found, i, 1)
                    chatsModel.set(i, item)
                } else {
                    chatsModel.insert(i, item)
                }
            } else {
                chatsModel.append(item)
            }
        }
        while (chatsModel.count > n) {
            chatsModel.remove(chatsModel.count - 1)
        }
    }

    function refreshChats() {
        appWindow.apiCall("list_chats", [showArchived, searchQuery], function(res) {
            if (!res || !res.ok) return
            syncChatsModel(res.chats || [])
            if (res.total_unread !== undefined) {
                appWindow.totalUnread = res.total_unread
            }
        })
    }

    function refreshStatuses() {
        appWindow.apiCall("list_statuses", [], function(res) {
            if (!res || !res.ok) return
            statusesModel.clear()
            var list = res.statuses || []
            for (var i = 0; i < list.length; i++) {
                statusesModel.append(list[i])
            }
        })
    }

    function refreshCalls() {
        appWindow.apiCall("list_calls", [], function(res) {
            if (!res || !res.ok) return
            callsModel.clear()
            var list = res.calls || []
            for (var i = 0; i < list.length; i++) {
                callsModel.append(list[i])
            }
        })
    }

    function refreshCurrentTab() {
        if (currentTab === 0) refreshChats()
        else if (currentTab === 1) refreshStatuses()
        else refreshCalls()
    }

    function refreshAll() {
        refreshChats()
        if (currentTab === 1) refreshStatuses()
        if (currentTab === 2) refreshCalls()
    }

    Component.onCompleted: {
        if (appWindow.bridgeReady) refreshCurrentTab()
    }

    onStatusChanged: {
        if (status === PageStatus.Active && appWindow.bridgeReady) {
            refreshCurrentTab()
        }
    }

    Connections {
        target: appWindow
        onChatsChanged: mainPage.scheduleRefreshChats()
        onStatusesChanged: if (mainPage.currentTab === 1) mainPage.refreshStatuses()
        onCallLogsChanged: if (mainPage.currentTab === 2) mainPage.refreshCalls()
        onTypingChanged: mainPage.typingRev += 1
    }

    // === Top Header, Active Call Banner & Tab Switcher ===
    // Hosts the pull-down menu, return-to-call bar, segmented tab strip, and chat search field.
    SilicaFlickable {
        anchors.fill: parent
        contentHeight: parent.height

        PullDownMenu {
            MenuItem {
                text: appWindow.tr("settings")
                onClicked: pageStack.push(Qt.resolvedUrl("SettingsPage.qml"))
            }
            MenuItem {
                text: showArchived ? appWindow.tr("show_active_chats") : appWindow.tr("show_archive")
                onClicked: {
                    showArchived = !showArchived
                    currentTab = 0
                    refreshChats()
                }
            }
            MenuItem {
                text: appWindow.tr("pairing_qr")
                visible: !appWindow.paired
                onClicked: pageStack.push(Qt.resolvedUrl("PairingPage.qml"))
            }
            MenuItem {
                text: appWindow.tr("new_chat_or_group")
                onClicked: pageStack.push(Qt.resolvedUrl("NewChatPage.qml"))
            }
            MenuItem {
                text: appWindow.tr("refresh")
                onClicked: refreshAll()
            }
        }

        Column {
            id: topArea
            width: parent.width

            // Active Call Banner (when user backed out of CallPage during an active call)
            BackgroundItem {
                visible: appWindow.activeCall.active
                width: parent.width
                height: Theme.itemSizeSmall
                highlightedColor: Theme.rgba("#25D366", 0.35)
                onClicked: appWindow.openCallPage()

                Rectangle {
                    anchors.fill: parent
                    color: "#1B5E20"
                }

                Row {
                    anchors.centerIn: parent
                    spacing: Theme.paddingMedium
                    Label {
                        text: (appWindow.activeCall.is_video ? "📹 " : "📞 ") +
                              (appWindow.activeCall.peer_name || appWindow.tr("call_generic")) + " • " +
                              (appWindow.activeCall.phase === "active"
                               ? Helpers.formatDuration(appWindow.activeCall.duration_sec)
                               : Helpers.callPhaseLabel(appWindow.uiLang, appWindow.activeCall.phase, appWindow.activeCall.direction))
                        font.pixelSize: Theme.fontSizeSmall
                        font.bold: true
                        color: "#FFFFFF"
                    }
                }
            }

            PageHeader {
                title: showArchived ? appWindow.tr("archive") : "FishWhatsApp"
                description: appWindow.connected
                             ? (appWindow.selfName ? appWindow.tr("connected_as", { name: appWindow.selfName }) : appWindow.tr("connected_to_wa"))
                             : (appWindow.paired ? appWindow.tr("connecting") : appWindow.tr("not_paired"))
            }

            // Segmented tabs: Chats | Statuses | Calls
            Row {
                width: parent.width
                height: Theme.itemSizeSmall

                Repeater {
                    model: [
                        { key: "tab_chats", idx: 0 },
                        { key: "tab_statuses", idx: 1 },
                        { key: "tab_calls", idx: 2 }
                    ]
                    BackgroundItem {
                        width: topArea.width / 3
                        height: parent.height
                        onClicked: {
                            mainPage.currentTab = modelData.idx
                            if (modelData.idx === 0) refreshChats()
                            else if (modelData.idx === 1) refreshStatuses()
                            else refreshCalls()
                        }

                        Label {
                            anchors.centerIn: parent
                            text: modelData.idx === 0 && appWindow.totalUnread > 0
                                  ? (appWindow.tr(modelData.key) + " (" + appWindow.totalUnread + ")")
                                  : appWindow.tr(modelData.key)
                            font.pixelSize: Theme.fontSizeSmall
                            font.bold: mainPage.currentTab === modelData.idx
                            color: mainPage.currentTab === modelData.idx ? "#25D366" : Theme.secondaryColor
                        }

                        Rectangle {
                            anchors {
                                left: parent.left
                                right: parent.right
                                bottom: parent.bottom
                            }
                            height: mainPage.currentTab === modelData.idx ? 4 : 1
                            color: mainPage.currentTab === modelData.idx ? "#25D366" : Theme.rgba(Theme.primaryColor, 0.15)
                        }
                    }
                }
            }

            SearchField {
                visible: currentTab === 0
                width: parent.width
                placeholderText: appWindow.tr("search_chats")
                onTextChanged: {
                    searchQuery = text
                    searchDebounce.restart()
                }
            }
        }

        // === Chats Tab ===
        // Lists active or archived WhatsApp threads with avatars, typing indicators, unread badges, and context actions.
        // TAB 0: CHATS LIST
        SilicaListView {
            id: chatsList
            visible: currentTab === 0
            anchors {
                top: topArea.bottom
                left: parent.left
                right: parent.right
                bottom: parent.bottom
            }
            clip: true
            cacheBuffer: height * 1.5
            model: chatsModel

            ViewPlaceholder {
                enabled: chatsModel.count === 0
                text: appWindow.paired ? (showArchived ? appWindow.tr("no_archived_chats") : appWindow.tr("no_chats")) : appWindow.tr("connect_wa_account")
                hintText: appWindow.paired ? appWindow.tr("pull_down_new_chat") : appWindow.tr("pull_down_pairing")
            }

            delegate: ListItem {
                id: chatItem
                width: chatsList.width
                contentHeight: Theme.itemSizeLarge

                onClicked: {
                    pageStack.push(Qt.resolvedUrl("ConversationPage.qml"), {
                        chatJid: model.jid,
                        chatName: model.name,
                        chatPhone: model.phone || "",
                        isGroup: model.is_group,
                        avatarPath: model.avatar_path
                    })
                }

                menu: ContextMenu {
                    MenuItem {
                        text: appWindow.tr("call_audio")
                        onClicked: model.is_group ? appWindow.startGroupCall(model.jid, false) : appWindow.startVoiceCall(model.jid)
                    }
                    MenuItem {
                        text: appWindow.tr("call_video")
                        onClicked: model.is_group ? appWindow.startGroupCall(model.jid, true) : appWindow.startVideoCall(model.jid)
                    }
                    MenuItem {
                        text: model.pinned ? appWindow.tr("unpin") : appWindow.tr("pin")
                        onClicked: appWindow.apiCall("set_chat_flags", [model.jid, null, !model.pinned, null], function() { refreshChats() })
                    }
                    MenuItem {
                        text: model.muted_until > (Date.now() / 1000) ? appWindow.tr("enable_notifications") : appWindow.tr("mute_8h")
                        onClicked: {
                            var muted = model.muted_until > (Date.now() / 1000) ? 0 : Math.floor(Date.now() / 1000) + 28800
                            appWindow.apiCall("set_chat_flags", [model.jid, null, null, muted], function() { refreshChats() })
                        }
                    }
                    MenuItem {
                        text: model.archived ? appWindow.tr("unarchive") : appWindow.tr("archive_action")
                        onClicked: appWindow.apiCall("set_chat_flags", [model.jid, !model.archived, null, null], function() { refreshChats() })
                    }
                    MenuItem {
                        visible: model.unread_count > 0
                        text: appWindow.tr("mark_as_read")
                        onClicked: appWindow.apiCall("mark_read", [model.jid], function() { refreshChats() })
                    }
                }

                // Avatar
                Rectangle {
                    id: avCircle
                    anchors {
                        left: parent.left
                        leftMargin: Theme.horizontalPageMargin
                        verticalCenter: parent.verticalCenter
                    }
                    width: Theme.iconSizeMedium + Theme.paddingSmall * 2
                    height: width
                    radius: width / 2
                    color: Helpers.avatarColor(model.jid)
                    clip: true

                    Label {
                        anchors.centerIn: parent
                        visible: avImg.status !== Image.Ready
                        text: Helpers.initials(model.name)
                        font.pixelSize: Theme.fontSizeSmall
                        font.bold: true
                        color: "#FFFFFF"
                    }

                    Image {
                        id: avImg
                        anchors.fill: parent
                        fillMode: Image.PreserveAspectCrop
                        sourceSize.width: 96
                        sourceSize.height: 96
                        smooth: true
                        source: model.avatar_path ? appWindow.avatarUrl(model.avatar_path) : ""
                        asynchronous: true
                    }
                }

                Column {
                    anchors {
                        left: avCircle.right
                        leftMargin: Theme.paddingMedium
                        right: rightMeta.left
                        rightMargin: Theme.paddingSmall
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: 2

                    Row {
                        width: parent.width
                        spacing: Theme.paddingSmall
                        Label {
                            text: (model.pinned ? "📌 " : "") + (model.is_group ? "👥 " : "") + model.name
                            font.pixelSize: Theme.fontSizeMedium
                            font.bold: model.unread_count > 0
                            color: chatItem.highlighted ? Theme.highlightColor : Theme.primaryColor
                            truncationMode: TruncationMode.Fade
                            width: parent.width
                        }
                    }

                    Label {
                        width: parent.width
                        property string typingStr: mainPage.typingRev >= 0 ? appWindow.typingTextFor(model.jid) : ""
                        property string senderPrefix: model.last_msg_from_me
                                                      ? appWindow.tr("you_prefix")
                                                      : ((model.is_group && model.last_msg_sender_name) ? (model.last_msg_sender_name + ": ") : "")
                        text: typingStr !== ""
                              ? typingStr
                              : (senderPrefix + (model.last_msg_text || ""))
                        font.pixelSize: Theme.fontSizeSmall
                        font.italic: typingStr !== ""
                        color: typingStr !== "" ? "#25D366" : Theme.secondaryColor
                        truncationMode: TruncationMode.Fade
                        maximumLineCount: 1
                    }
                }

                Column {
                    id: rightMeta
                    anchors {
                        right: parent.right
                        rightMargin: Theme.horizontalPageMargin
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: 6
                    width: Theme.dp(110)

                    Label {
                        anchors.right: parent.right
                        text: Helpers.formatTime(model.last_msg_ts)
                        font.pixelSize: Theme.fontSizeTiny
                        color: model.unread_count > 0 ? "#25D366" : Theme.secondaryColor
                    }

                    Row {
                        anchors.right: parent.right
                        spacing: 6

                        Label {
                            visible: model.muted_until > (Date.now() / 1000)
                            text: "🔕"
                            font.pixelSize: Theme.fontSizeTiny
                        }

                        Rectangle {
                            visible: model.unread_count > 0
                            width: Math.max(Theme.dp(28), unreadLbl.implicitWidth + 14)
                            height: Theme.dp(28)
                            radius: height / 2
                            color: "#25D366"

                            Label {
                                id: unreadLbl
                                anchors.centerIn: parent
                                text: model.unread_count > 99 ? "99+" : String(model.unread_count)
                                font.pixelSize: Theme.fontSizeTiny
                                font.bold: true
                                color: "#0B141A"
                            }
                        }
                    }
                }
            }

            VerticalScrollDecorator {}
        }

        // === Statuses Tab ===
        // Displays the compose-status header and recent 24-hour contact statuses with viewed-ring indicators.
        // TAB 1: STATUSES
        SilicaListView {
            id: statusesList
            visible: currentTab === 1
            anchors {
                top: topArea.bottom
                left: parent.left
                right: parent.right
                bottom: parent.bottom
            }
            clip: true
            model: statusesModel

            header: BackgroundItem {
                width: statusesList.width
                height: Theme.itemSizeMedium
                onClicked: pageStack.push(Qt.resolvedUrl("StatusPage.qml"), { composeMode: true })

                Row {
                    anchors {
                        left: parent.left
                        leftMargin: Theme.horizontalPageMargin
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: Theme.paddingMedium

                    Rectangle {
                        width: Theme.iconSizeMedium
                        height: width
                        radius: width / 2
                        color: "#25D366"
                        Label {
                            anchors.centerIn: parent
                            text: "+"
                            font.pixelSize: Theme.fontSizeLarge
                            font.bold: true
                            color: "#0B141A"
                        }
                    }

                    Column {
                        anchors.verticalCenter: parent.verticalCenter
                        Label {
                            text: appWindow.tr("add_my_status")
                            font.pixelSize: Theme.fontSizeMedium
                            font.bold: true
                        }
                        Label {
                            text: appWindow.tr("text_or_photo_24h")
                            font.pixelSize: Theme.fontSizeExtraSmall
                            color: Theme.secondaryColor
                        }
                    }
                }
            }

            ViewPlaceholder {
                enabled: statusesModel.count === 0
                text: appWindow.tr("no_new_statuses")
                hintText: appWindow.tr("statuses_24h_hint")
            }

            delegate: BackgroundItem {
                width: statusesList.width
                height: Theme.itemSizeMedium
                onClicked: {
                    appWindow.apiCall("mark_status_viewed", [model.id])
                    pageStack.push(Qt.resolvedUrl("StatusPage.qml"), {
                        composeMode: false,
                        statusObj: {
                            id: model.id,
                            sender_name: model.sender_name,
                            timestamp: model.timestamp,
                            msg_type: model.msg_type,
                            body: model.body,
                            caption: model.caption,
                            media_path: model.media_path,
                            bg_color: model.bg_color
                        }
                    })
                }

                Row {
                    anchors {
                        left: parent.left
                        right: parent.right
                        leftMargin: Theme.horizontalPageMargin
                        rightMargin: Theme.horizontalPageMargin
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: Theme.paddingMedium

                    Rectangle {
                        width: Theme.iconSizeMedium + 6
                        height: width
                        radius: width / 2
                        color: model.bg_color || "#128C7E"
                        border.width: 3
                        border.color: model.viewed ? Theme.rgba(Theme.primaryColor, 0.3) : "#25D366"

                        Label {
                            anchors.centerIn: parent
                            text: Helpers.initials(model.sender_name)
                            font.pixelSize: Theme.fontSizeSmall
                            font.bold: true
                            color: "#FFFFFF"
                        }
                    }

                    Column {
                        anchors.verticalCenter: parent.verticalCenter
                        width: parent.width - Theme.iconSizeMedium - Theme.paddingLarge
                        Label {
                            text: model.sender_name
                            font.pixelSize: Theme.fontSizeMedium
                            font.bold: !model.viewed
                            truncationMode: TruncationMode.Fade
                            width: parent.width
                        }
                        Label {
                            text: Helpers.formatTime(model.timestamp) + " • " + (model.body || model.caption || (model.msg_type === "image" ? appWindow.tr("photo_badge") : appWindow.tr("video_badge")))
                            font.pixelSize: Theme.fontSizeExtraSmall
                            color: Theme.secondaryColor
                            truncationMode: TruncationMode.Fade
                            width: parent.width
                        }
                    }
                }
            }

            VerticalScrollDecorator {}
        }

        // === Calls Tab ===
        // Shows a quick-dial launcher and recent incoming/outgoing audio and video VoIP call logs.
        // TAB 2: CALLS HISTORY + QUICK DIAL
        SilicaListView {
            id: callsList
            visible: currentTab === 2
            anchors {
                top: topArea.bottom
                left: parent.left
                right: parent.right
                bottom: parent.bottom
            }
            clip: true
            model: callsModel

            header: BackgroundItem {
                width: callsList.width
                height: Theme.itemSizeMedium
                onClicked: pageStack.push(Qt.resolvedUrl("NewChatPage.qml"), { dialMode: true })

                Row {
                    anchors {
                        left: parent.left
                        leftMargin: Theme.horizontalPageMargin
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: Theme.paddingMedium

                    Rectangle {
                        width: Theme.iconSizeMedium
                        height: width
                        radius: width / 2
                        color: "#25D366"
                        Label {
                            anchors.centerIn: parent
                            text: "📞"
                            font.pixelSize: Theme.fontSizeMedium
                        }
                    }

                    Column {
                        anchors.verticalCenter: parent.verticalCenter
                        Label {
                            text: appWindow.tr("new_voip_call")
                            font.pixelSize: Theme.fontSizeMedium
                            font.bold: true
                        }
                        Label {
                            text: appWindow.tr("select_contact_or_number")
                            font.pixelSize: Theme.fontSizeExtraSmall
                            color: Theme.secondaryColor
                        }
                    }
                }
            }

            ViewPlaceholder {
                enabled: callsModel.count === 0
                text: appWindow.tr("no_call_history")
                hintText: appWindow.tr("call_history_hint")
            }

            delegate: ListItem {
                width: callsList.width
                contentHeight: Theme.itemSizeMedium

                onClicked: model.is_video ? appWindow.startVideoCall(model.peer_jid) : appWindow.startVoiceCall(model.peer_jid)

                Row {
                    anchors {
                        left: parent.left
                        right: callActions.left
                        leftMargin: Theme.horizontalPageMargin
                        rightMargin: Theme.paddingSmall
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: Theme.paddingMedium

                    Rectangle {
                        width: Theme.iconSizeMedium
                        height: width
                        radius: width / 2
                        color: Helpers.avatarColor(model.peer_jid)
                        Label {
                            anchors.centerIn: parent
                            text: Helpers.initials(model.peer_name)
                            font.pixelSize: Theme.fontSizeSmall
                            font.bold: true
                            color: "#FFFFFF"
                        }
                    }

                    Column {
                        anchors.verticalCenter: parent.verticalCenter
                        width: parent.width - Theme.iconSizeMedium - Theme.paddingMedium
                        Label {
                            text: model.peer_name || model.peer_phone || appWindow.tr("whatsapp_call")
                            font.pixelSize: Theme.fontSizeMedium
                            color: model.status === "missed" ? "#FF6E6E" : Theme.primaryColor
                            truncationMode: TruncationMode.Fade
                            width: parent.width
                        }
                        Label {
                            text: (model.direction === "incoming" ? "↙ " : "↗ ") +
                                  (model.is_video ? (appWindow.tr("video_short") + " • ") : (appWindow.tr("audio_short") + " • ")) +
                                  Helpers.formatTime(model.started_at) +
                                  (model.duration_sec > 0 ? (" (" + Helpers.formatDuration(model.duration_sec) + ")") : (" • " + model.status))
                            font.pixelSize: Theme.fontSizeExtraSmall
                            color: Theme.secondaryColor
                            truncationMode: TruncationMode.Fade
                            width: parent.width
                        }
                    }
                }

                Row {
                    id: callActions
                    anchors {
                        right: parent.right
                        rightMargin: Theme.horizontalPageMargin
                        verticalCenter: parent.verticalCenter
                    }
                    spacing: Theme.paddingSmall

                    IconButton {
                        icon.source: "image://theme/icon-m-call"
                        onClicked: appWindow.startVoiceCall(model.peer_jid)
                    }
                    IconButton {
                        icon.source: "image://theme/icon-m-video"
                        onClicked: appWindow.startVideoCall(model.peer_jid)
                    }
                }
            }

            VerticalScrollDecorator {}
        }
    }
}
