// NewChatPage.qml - Contact search, direct phone dialer, and new WhatsApp group creator.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: newChatPage

    // === Contact Search & Group Selection State ===
    // Debounces contact queries, patches ListModel rows in place, and tracks selected members for group creation.
    property bool dialMode: false
    property bool groupMode: false
    property string query: ""
    property var selectedJids: []

    ListModel { id: contactsModel }

    Timer {
        id: searchDebounce
        interval: 160
        repeat: false
        onTriggered: newChatPage.loadContacts()
    }

    function syncContactsModel(items) {
        var n = items.length
        for (var i = 0; i < n; i++) {
            var item = items[i]
            if (i < contactsModel.count) {
                var cur = contactsModel.get(i)
                if (cur.jid === item.jid) {
                    if (cur.display !== item.display) contactsModel.setProperty(i, "display", item.display)
                    if (cur.phone !== item.phone) contactsModel.setProperty(i, "phone", item.phone)
                    if (cur.subtitle !== item.subtitle) contactsModel.setProperty(i, "subtitle", item.subtitle)
                } else {
                    contactsModel.set(i, item)
                }
            } else {
                contactsModel.append(item)
            }
        }
        while (contactsModel.count > n) {
            contactsModel.remove(contactsModel.count - 1)
        }
    }

    function loadContacts() {
        var currentQuery = query
        appWindow.apiCall("list_contacts", [currentQuery], function(res) {
            if (!res || !res.ok || currentQuery !== newChatPage.query) return
            var list = res.contacts || []
            var items = []
            for (var i = 0; i < list.length; i++) {
                var c = list[i]
                var fmtPhone = Helpers.formatPhone(c.phone || (c.jid && c.jid.indexOf("@s.whatsapp.net") > 0 ? c.jid.split("@")[0] : ""))
                var uname = c.username ? ("@" + c.username.replace(/^@/, "")) : ""
                var display = c.full_name || c.business_name || c.push_name || uname || fmtPhone || appWindow.tr("whatsapp_contact")
                var sub = (fmtPhone && fmtPhone !== display) ? fmtPhone : ((uname && uname !== display) ? uname : "")
                items.push({
                    jid: c.jid,
                    display: display,
                    phone: fmtPhone,
                    subtitle: sub
                })
            }
            syncContactsModel(items)
        })
    }

    function isSelected(jid) {
        return selectedJids.indexOf(jid) >= 0
    }

    function toggleSelected(jid) {
        var arr = selectedJids.slice(0)
        var idx = arr.indexOf(jid)
        if (idx >= 0) arr.splice(idx, 1)
        else arr.push(jid)
        selectedJids = arr
    }

    Component.onCompleted: loadContacts()

    // === Mode Switcher, Direct Phone Input & Group Creator ===
    // Hosts 1:1/group mode controls, direct phone chat/call actions, group naming, and the contact search bar.
    Column {
        id: topArea
        anchors {
            top: parent.top
            left: parent.left
            right: parent.right
        }
        spacing: Theme.paddingSmall

        PageHeader {
            title: dialMode ? appWindow.tr("new_voip_call") : (groupMode ? appWindow.tr("new_group") : appWindow.tr("new_chat"))
        }

        Row {
            visible: !dialMode && !contactSearchField.activeFocus && query.length === 0
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: Theme.paddingMedium
            Button {
                text: appWindow.tr("chat_1on1")
                highlighted: !groupMode
                preferredWidth: Theme.buttonWidthSmall
                onClicked: groupMode = false
            }
            Button {
                text: appWindow.tr("new_group")
                highlighted: groupMode
                preferredWidth: Theme.buttonWidthSmall
                onClicked: groupMode = true
            }
        }

        // Direct phone number input (collapses while searching contacts so more results stay visible above keyboard)
        Column {
            visible: !groupMode && !contactSearchField.activeFocus && query.length === 0
            width: parent.width
            spacing: Theme.paddingSmall

            TextField {
                id: directPhoneField
                width: parent.width
                label: appWindow.tr("phone_number_hint")
                placeholderText: "+48…"
                inputMethodHints: Qt.ImhDialableCharactersOnly
                EnterKey.onClicked: focus = false
            }

            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: Theme.paddingMedium
                Button {
                    visible: !dialMode
                    text: appWindow.tr("open_chat")
                    enabled: directPhoneField.text.trim().length >= 6
                    onClicked: {
                        var digits = directPhoneField.text.replace(/[^0-9]/g, "")
                        var jid = digits + "@s.whatsapp.net"
                        var fmt = Helpers.formatPhone(digits) || ("+" + digits)
                        pageStack.replace(Qt.resolvedUrl("ConversationPage.qml"), {
                            chatJid: jid,
                            chatName: fmt,
                            chatPhone: fmt,
                            isGroup: false
                        })
                    }
                }
                Button {
                    text: appWindow.tr("btn_audio")
                    preferredWidth: Theme.buttonWidthExtraSmall
                    enabled: directPhoneField.text.trim().length >= 6
                    onClicked: appWindow.startVoiceCall(directPhoneField.text.trim())
                }
                Button {
                    text: appWindow.tr("btn_video")
                    preferredWidth: Theme.buttonWidthExtraSmall
                    enabled: directPhoneField.text.trim().length >= 6
                    onClicked: appWindow.startVideoCall(directPhoneField.text.trim())
                }
            }
        }

        // Group creation inputs
        Column {
            visible: groupMode
            width: parent.width
            spacing: Theme.paddingSmall

            TextField {
                id: groupNameField
                width: parent.width
                label: appWindow.tr("group_name_label")
                placeholderText: appWindow.tr("group_name_placeholder")
                maximumLength: 25
                EnterKey.onClicked: focus = false
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: appWindow.tr("create_group_count", { count: selectedJids.length })
                enabled: groupNameField.text.trim().length > 0 && selectedJids.length > 0
                onClicked: {
                    appWindow.apiCall("create_group", [groupNameField.text.trim(), selectedJids], function(res) {
                        if (res && res.ok && res.chat) {
                            pageStack.replace(Qt.resolvedUrl("ConversationPage.qml"), {
                                chatJid: res.chat.jid,
                                chatName: res.chat.name,
                                isGroup: true
                            })
                        }
                    })
                }
            }
        }

        SectionHeader {
            visible: !contactSearchField.activeFocus && query.length === 0
            text: appWindow.tr("whatsapp_contacts")
        }

        SearchField {
            id: contactSearchField
            width: parent.width
            placeholderText: appWindow.tr("search_contact")
            EnterKey.onClicked: focus = false
            onTextChanged: {
                query = text
                searchDebounce.restart()
            }
        }
    }

    // === Filtered WhatsApp Contacts List ===
    // Lists matching WhatsApp contacts to open a chat, toggle group membership, or start a VoIP call.
    SilicaListView {
        id: contactsList
        anchors {
            top: topArea.bottom
            left: parent.left
            right: parent.right
            bottom: parent.bottom
        }
        clip: true
        currentIndex: -1
        model: contactsModel

        delegate: ListItem {
            width: newChatPage.width
            contentHeight: Theme.itemSizeMedium
            highlighted: down || (groupMode && isSelected(model.jid))

            onClicked: {
                if (groupMode) {
                    toggleSelected(model.jid)
                } else if (dialMode) {
                    appWindow.startVoiceCall(model.jid)
                } else {
                    pageStack.replace(Qt.resolvedUrl("ConversationPage.qml"), {
                        chatJid: model.jid,
                        chatName: model.display,
                        chatPhone: model.phone || "",
                        isGroup: false
                    })
                }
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
                    width: Theme.iconSizeMedium
                    height: width
                    radius: width / 2
                    color: Helpers.avatarColor(model.jid)
                    Label {
                        anchors.centerIn: parent
                        text: (groupMode && isSelected(model.jid)) ? "✓" : Helpers.initials(model.display)
                        font.pixelSize: Theme.fontSizeSmall
                        font.bold: true
                        color: "#FFFFFF"
                    }
                }

                Column {
                    anchors.verticalCenter: parent.verticalCenter
                    width: parent.width - Theme.iconSizeMedium - Theme.paddingLarge * 3
                    Label {
                        text: model.display
                        font.pixelSize: Theme.fontSizeMedium
                        truncationMode: TruncationMode.Fade
                        width: parent.width
                    }
                    Label {
                        visible: model.subtitle !== ""
                        text: model.subtitle
                        font.pixelSize: Theme.fontSizeExtraSmall
                        color: Theme.secondaryColor
                    }
                }

                IconButton {
                    visible: dialMode
                    icon.source: "image://theme/icon-m-video"
                    onClicked: appWindow.startVideoCall(model.jid)
                }
            }
        }

        VerticalScrollDecorator {}
    }
}
