// ChatInfoPage.qml - Contact and WhatsApp group details view with quick audio/video call buttons and participant roster.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: infoPage

    // === Chat Metadata & Participant Loader ===
    // Queries daemon chat info to populate the contact phone, group topic, and member list.
    property string chatJid: ""
    property string chatName: ""
    property string chatPhone: ""
    property bool isGroup: false
    property string topicText: ""

    ListModel { id: partModel }

    function loadInfo() {
        appWindow.apiCall("get_chat_info", [chatJid], function(res) {
            if (!res || !res.ok || !res.info) return
            if (res.info.phone) chatPhone = res.info.phone
            if (res.info.name) chatName = res.info.name
            topicText = res.info.topic || ""
            partModel.clear()
            var parts = res.info.participants || []
            for (var i = 0; i < parts.length; i++) {
                partModel.append(parts[i])
            }
        })
    }

    Component.onCompleted: loadInfo()

    // === Profile Header, Call Actions & Member List ===
    // Displays the avatar, identity info, audio/video call triggers, and clickable group participants.
    SilicaFlickable {
        anchors.fill: parent
        contentHeight: col.height + Theme.paddingLarge * 2

        Column {
            id: col
            width: parent.width
            spacing: Theme.paddingMedium

            PageHeader {
                title: isGroup ? appWindow.tr("group_info") : appWindow.tr("contact_info")
            }

            Rectangle {
                anchors.horizontalCenter: parent.horizontalCenter
                width: Theme.dp(140)
                height: width
                radius: width / 2
                color: Helpers.avatarColor(chatJid)
                Label {
                    anchors.centerIn: parent
                    text: Helpers.initials(chatName)
                    font.pixelSize: Theme.fontSizeHuge
                    font.bold: true
                    color: "#FFFFFF"
                }
            }

            Label {
                anchors.horizontalCenter: parent.horizontalCenter
                text: chatName
                font.pixelSize: Theme.fontSizeLarge
                font.bold: true
            }

            Label {
                visible: text !== ""
                anchors.horizontalCenter: parent.horizontalCenter
                text: isGroup ? appWindow.tr("whatsapp_group") : (chatPhone || (chatJid.indexOf("@s.whatsapp.net") > 0 ? Helpers.formatPhone(chatJid.split("@")[0]) : ""))
                font.pixelSize: Theme.fontSizeExtraSmall
                color: Theme.secondaryColor
            }

            Label {
                visible: topicText !== ""
                x: Theme.horizontalPageMargin
                width: parent.width - Theme.horizontalPageMargin * 2
                wrapMode: Text.Wrap
                text: topicText
                font.pixelSize: Theme.fontSizeSmall
                color: Theme.secondaryHighlightColor
            }

            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: Theme.paddingMedium

                Button {
                    text: appWindow.tr("btn_audio")
                    preferredWidth: Theme.buttonWidthSmall
                    onClicked: isGroup ? appWindow.startGroupCall(chatJid, false) : appWindow.startVoiceCall(chatJid)
                }
                Button {
                    text: appWindow.tr("btn_video")
                    preferredWidth: Theme.buttonWidthSmall
                    onClicked: isGroup ? appWindow.startGroupCall(chatJid, true) : appWindow.startVideoCall(chatJid)
                }
            }

            SectionHeader {
                visible: isGroup
                text: appWindow.tr("participants_count", { count: partModel.count })
            }

            Repeater {
                model: partModel
                ListItem {
                    width: col.width
                    contentHeight: Theme.itemSizeSmall
                    onClicked: {
                        pageStack.push(Qt.resolvedUrl("ConversationPage.qml"), {
                            chatJid: model.jid,
                            chatName: model.name,
                            chatPhone: model.phone || "",
                            isGroup: false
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

                        Label {
                            text: model.name + (model.is_super_admin ? " ★" : (model.is_admin ? " (admin)" : ""))
                            font.pixelSize: Theme.fontSizeSmall
                            truncationMode: TruncationMode.Fade
                            width: parent.width
                        }
                    }
                }
            }
        }
    }
}
