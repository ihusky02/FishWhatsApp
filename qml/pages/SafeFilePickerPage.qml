// SafeFilePickerPage.qml - Lightweight local file browser for selecting photos, videos, audio, or documents to send.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: pickerPage

    // === Directory State & Bridge Loader ===
    // Queries filtered directory entries from fishwhatsapp_bridge.py and emits fileSelected upon pick.
    property string mode: "all" // all, image, video, audio
    property string currentPath: ""
    property string parentPath: ""

    signal fileSelected(string filePath)

    ListModel { id: filesModel }

    function loadDir(path) {
        appWindow.apiCall("list_directory", [path || "", mode], function(res) {
            if (!res || !res.ok) return
            currentPath = res.path || ""
            parentPath = res.parent || ""
            filesModel.clear()
            var entries = res.entries || []
            for (var i = 0; i < entries.length; i++) {
                filesModel.append(entries[i])
            }
        })
    }

    Component.onCompleted: loadDir("")

    // === Folder Shortcuts & File List View ===
    // Provides quick navigation to Pictures/Downloads/Home and lists directories and media files with sizes.
    SilicaListView {
        anchors.fill: parent
        model: filesModel

        PullDownMenu {
            MenuItem {
                text: appWindow.tr("pictures_dir")
                onClicked: loadDir("~/Pictures")
            }
            MenuItem {
                text: appWindow.tr("downloads_dir")
                onClicked: loadDir("~/Downloads")
            }
            MenuItem {
                text: appWindow.tr("home_dir")
                onClicked: loadDir("~")
            }
            MenuItem {
                visible: parentPath !== ""
                text: appWindow.tr("parent_dir")
                onClicked: loadDir(parentPath)
            }
        }

        header: PageHeader {
            title: mode === "image" ? appWindow.tr("choose_photo") : (mode === "video" ? appWindow.tr("choose_video") : appWindow.tr("choose_file"))
            description: currentPath
        }

        delegate: BackgroundItem {
            width: pickerPage.width
            height: Theme.itemSizeMedium
            onClicked: {
                if (model.is_dir) {
                    loadDir(model.path)
                } else {
                    pickerPage.fileSelected(model.path)
                    pageStack.pop()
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

                Label {
                    anchors.verticalCenter: parent.verticalCenter
                    text: model.is_dir ? "📁" : "📎"
                    font.pixelSize: Theme.fontSizeMedium
                }

                Column {
                    anchors.verticalCenter: parent.verticalCenter
                    width: parent.width - Theme.paddingLarge * 3
                    Label {
                        text: model.name
                        font.pixelSize: Theme.fontSizeSmall
                        truncationMode: TruncationMode.Fade
                        width: parent.width
                    }
                    Label {
                        visible: !model.is_dir
                        text: Helpers.formatSize(model.size)
                        font.pixelSize: Theme.fontSizeTiny
                        color: Theme.secondaryColor
                    }
                }
            }
        }

        VerticalScrollDecorator {}
    }
}
