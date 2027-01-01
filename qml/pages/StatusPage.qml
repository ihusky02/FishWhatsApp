// StatusPage.qml - Dual-mode page for viewing a 24-hour WhatsApp status or composing a new text/photo status.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: statusPage

    // === Status Page Mode & Draft State ===
    // Controls viewer vs. composer mode, background color choice, optional photo attachment, and publish state.
    property bool composeMode: false
    property var statusObj: ({})
    property string selectedImagePath: ""
    property string selectedBgColor: "#128C7E"
    property bool posting: false

    // === Full-Screen Status Viewer ===
    // Renders a received text or image status with sender header, timestamp, and optional caption.
    // Viewer mode
    Rectangle {
        visible: !composeMode
        anchors.fill: parent
        color: statusObj.bg_color || "#0B141A"

        Image {
            visible: statusObj.msg_type === "image" && statusObj.media_path
            anchors.fill: parent
            fillMode: Image.PreserveAspectFit
            cache: false
            source: statusObj.media_path ? appWindow.mediaUrl(statusObj.media_path) : ""
        }

        Column {
            anchors {
                top: parent.top
                left: parent.left
                right: parent.right
                margins: Theme.horizontalPageMargin
                topMargin: Theme.paddingLarge * 2
            }
            Label {
                text: statusObj.sender_name || "Status"
                font.pixelSize: Theme.fontSizeLarge
                font.bold: true
                color: "#FFFFFF"
            }
            Label {
                text: Helpers.formatTime(statusObj.timestamp)
                font.pixelSize: Theme.fontSizeExtraSmall
                color: Theme.rgba("#FFFFFF", 0.75)
            }
        }

        Label {
            visible: statusObj.msg_type === "text"
            anchors.centerIn: parent
            width: parent.width - Theme.horizontalPageMargin * 2
            horizontalAlignment: Text.AlignHCenter
            wrapMode: Text.Wrap
            font.pixelSize: Theme.fontSizeExtraLarge
            color: "#FFFFFF"
            text: statusObj.body || ""
        }

        Label {
            visible: statusObj.caption && statusObj.caption !== ""
            anchors {
                bottom: parent.bottom
                left: parent.left
                right: parent.right
                margins: Theme.horizontalPageMargin
                bottomMargin: Theme.paddingLarge * 2
            }
            horizontalAlignment: Text.AlignHCenter
            wrapMode: Text.Wrap
            font.pixelSize: Theme.fontSizeMedium
            color: "#FFFFFF"
            text: statusObj.caption || ""
        }
    }

    // === Status Composer Form ===
    // Lets the user enter status text, choose a backdrop color, attach an optional photo, and publish.
    // Compose mode
    SilicaFlickable {
        visible: composeMode
        anchors.fill: parent
        contentHeight: compCol.height + Theme.paddingLarge * 2

        Column {
            id: compCol
            width: parent.width
            spacing: Theme.paddingMedium

            PageHeader { title: appWindow.tr("new_wa_status") }

            TextArea {
                id: statusInput
                width: parent.width
                label: appWindow.tr("status_text_label")
                placeholderText: appWindow.tr("status_placeholder")
            }

            Row {
                anchors.horizontalCenter: parent.horizontalCenter
                spacing: Theme.paddingSmall
                Repeater {
                    model: ["#128C7E", "#075E54", "#1E88E5", "#8E24AA", "#D81B60", "#263238"]
                    Rectangle {
                        width: Theme.dp(56)
                        height: width
                        radius: width / 2
                        color: modelData
                        border.width: statusPage.selectedBgColor === modelData ? 4 : 0
                        border.color: Theme.primaryColor
                        MouseArea {
                            anchors.fill: parent
                            onClicked: statusPage.selectedBgColor = modelData
                        }
                    }
                }
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: selectedImagePath ? appWindow.tr("change_photo") : appWindow.tr("add_photo_optional")
                onClicked: {
                    var p = pageStack.push(Qt.resolvedUrl("SafeFilePickerPage.qml"), { mode: "image" })
                    p.fileSelected.connect(function(fp) { statusPage.selectedImagePath = fp })
                }
            }

            Label {
                visible: selectedImagePath !== ""
                x: Theme.horizontalPageMargin
                width: parent.width - Theme.horizontalPageMargin * 2
                wrapMode: Text.Wrap
                font.pixelSize: Theme.fontSizeExtraSmall
                color: "#25D366"
                text: appWindow.tr("selected_photo", { path: selectedImagePath })
            }

            Button {
                anchors.horizontalCenter: parent.horizontalCenter
                text: posting ? appWindow.tr("publishing") : appWindow.tr("publish_status")
                enabled: !posting && (statusInput.text.trim() !== "" || selectedImagePath !== "")
                onClicked: {
                    posting = true
                    appWindow.apiCall("post_status", [statusInput.text.trim(), selectedImagePath, selectedBgColor], function(res) {
                        posting = false
                        if (res && res.ok) {
                            pageStack.pop()
                        }
                    })
                }
            }
        }
    }
}
