// SafeFilePickerPage.qml - Lightweight local & microSD file browser for selecting photos, videos, audio, or documents to send.
import QtQuick 2.0
import Sailfish.Silica 1.0
import "../i18n.js" as Helpers

Page {
    id: pickerPage

    // === Directory & Storage State ===
    // Queries filtered directory entries and mounted microSD volumes from fishwhatsapp_bridge.py.
    property string mode: "all" // all, image, video, audio
    property string currentPath: ""
    property string parentPath: ""
    property string errorText: ""
    property var sdcardMounts: []

    signal fileSelected(string filePath)

    ListModel { id: filesModel }

    function isInsidePath(child, root) {
        if (!child || !root) return false
        return child === root || child.indexOf(root + "/") === 0
    }

    function isOnSdcard() {
        for (var i = 0; i < sdcardMounts.length; i++) {
            if (isInsidePath(currentPath, sdcardMounts[i].path)) return true
        }
        return false
    }

    function loadDir(path) {
        appWindow.apiCall("list_directory", [path || "", mode], function(res) {
            if (!res) return
            if (res.sdcard_mounts !== undefined) {
                sdcardMounts = res.sdcard_mounts || []
            }
            if (!res.ok) {
                errorText = res.error || appWindow.tr("folder_read_error")
                if (res.path) currentPath = res.path
                if (res.parent !== undefined) parentPath = res.parent || ""
                filesModel.clear()
                return
            }
            errorText = ""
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

    // === Folder Shortcuts, microSD Switcher & File List View ===
    // Provides 1-tap switching between internal storage and mounted microSD cards, plus pull-down shortcuts.
    SilicaListView {
        anchors.fill: parent
        model: filesModel

        PullDownMenu {
            MenuItem {
                visible: sdcardMounts.length > 0
                text: appWindow.tr("storage_sdcard") + (sdcardMounts.length > 0 ? (" (" + sdcardMounts[0].name + ")") : "")
                onClicked: loadDir(sdcardMounts[0].path)
            }
            MenuItem {
                text: appWindow.tr("pictures_dir")
                onClicked: loadDir("~/Pictures")
            }
            MenuItem {
                text: appWindow.tr("videos_dir")
                onClicked: loadDir("~/Videos")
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

        header: Column {
            width: pickerPage.width
            spacing: Theme.paddingSmall

            PageHeader {
                title: mode === "image" ? appWindow.tr("choose_photo") : (mode === "video" ? appWindow.tr("choose_video") : appWindow.tr("choose_file"))
                description: currentPath
            }

            // Storage quick-switcher (Internal + detected microSD cards)
            Flow {
                x: Theme.horizontalPageMargin
                width: parent.width - Theme.horizontalPageMargin * 2
                spacing: Theme.paddingSmall

                Rectangle {
                    height: Theme.itemSizeExtraSmall
                    width: internalLbl.implicitWidth + Theme.paddingLarge
                    radius: height / 2
                    color: !pickerPage.isOnSdcard() ? Theme.rgba("#25D366", 0.28) : Theme.rgba(Theme.primaryColor, 0.10)
                    border.width: 1
                    border.color: !pickerPage.isOnSdcard() ? "#25D366" : Theme.rgba(Theme.primaryColor, 0.25)

                    Label {
                        id: internalLbl
                        anchors.centerIn: parent
                        text: "📱 " + appWindow.tr("storage_internal")
                        font.pixelSize: Theme.fontSizeExtraSmall
                        font.bold: !pickerPage.isOnSdcard()
                        color: !pickerPage.isOnSdcard() ? "#25D366" : Theme.primaryColor
                    }

                    MouseArea {
                        anchors.fill: parent
                        onClicked: pickerPage.loadDir("")
                    }
                }

                Repeater {
                    model: pickerPage.sdcardMounts
                    Rectangle {
                        property bool activeMount: pickerPage.isInsidePath(pickerPage.currentPath, modelData.path)
                        height: Theme.itemSizeExtraSmall
                        width: Math.min(pickerPage.width - Theme.horizontalPageMargin * 2, sdLbl.implicitWidth + Theme.paddingLarge)
                        radius: height / 2
                        color: activeMount ? Theme.rgba("#25D366", 0.28) : Theme.rgba(Theme.primaryColor, 0.10)
                        border.width: 1
                        border.color: activeMount ? "#25D366" : Theme.rgba(Theme.primaryColor, 0.25)

                        Label {
                            id: sdLbl
                            anchors.centerIn: parent
                            width: Math.min(implicitWidth, parent.width - Theme.paddingMedium)
                            truncationMode: TruncationMode.Fade
                            text: "💾 " + appWindow.tr("storage_sdcard") + (modelData.name ? (": " + modelData.name) : "")
                            font.pixelSize: Theme.fontSizeExtraSmall
                            font.bold: activeMount
                            color: activeMount ? "#25D366" : Theme.primaryColor
                        }

                        MouseArea {
                            anchors.fill: parent
                            onClicked: pickerPage.loadDir(modelData.path)
                        }
                    }
                }
            }

            Label {
                visible: pickerPage.sdcardMounts.length === 0
                x: Theme.horizontalPageMargin
                width: parent.width - Theme.horizontalPageMargin * 2
                text: appWindow.tr("sdcard_not_detected")
                font.pixelSize: Theme.fontSizeTiny
                color: Theme.secondaryColor
            }

            // 1-tap Parent directory row for fast navigation inside microSD / phone folders
            BackgroundItem {
                visible: pickerPage.parentPath !== ""
                width: parent.width
                height: Theme.itemSizeSmall
                onClicked: pickerPage.loadDir(pickerPage.parentPath)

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
                        text: "⬆"
                        font.pixelSize: Theme.fontSizeMedium
                        color: Theme.highlightColor
                    }
                    Label {
                        anchors.verticalCenter: parent.verticalCenter
                        text: appWindow.tr("parent_dir")
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.highlightColor
                        truncationMode: TruncationMode.Fade
                        width: parent.width - Theme.paddingLarge * 2
                    }
                }
            }
        }

        ViewPlaceholder {
            enabled: filesModel.count === 0
            text: pickerPage.errorText !== "" ? pickerPage.errorText : appWindow.tr("no_files_here")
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
