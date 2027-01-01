// MediaViewerPage.qml - Full-screen photo and video viewer with pull-down export to Sailfish OS gallery folders.
import QtQuick 2.0
import QtMultimedia 5.6
import Sailfish.Silica 1.0

Page {
    id: viewerPage

    // === Media Input Properties ===
    // Receives the resolved file URL, relative daemon path, media type, and optional message caption.
    property string mediaUrl: ""
    property string mediaRelPath: ""
    property string mediaType: "image"
    property string caption: ""
    property string savedNotice: ""

    // === Full-Screen Image/Video Stage & Save Action ===
    // Renders the image or tap-to-pause video player along with the save-to-gallery pull-down menu.
    Rectangle {
        anchors.fill: parent
        color: "#000000"
    }

    SilicaFlickable {
        anchors.fill: parent

        PullDownMenu {
            MenuItem {
                text: appWindow.tr("save_to_gallery")
                onClicked: {
                    appWindow.apiCall("save_media_to_gallery", [mediaRelPath, mediaType], function(res) {
                        if (res && res.ok) {
                            viewerPage.savedNotice = appWindow.tr("saved_path", { path: res.path })
                        }
                    })
                }
            }
        }

        Image {
            visible: mediaType !== "video"
            anchors.fill: parent
            fillMode: Image.PreserveAspectFit
            cache: false
            source: mediaUrl
        }

        Video {
            id: videoPlayer
            visible: mediaType === "video"
            anchors.fill: parent
            source: mediaType === "video" ? mediaUrl : ""
            autoPlay: mediaType === "video"
            MouseArea {
                anchors.fill: parent
                onClicked: {
                    if (videoPlayer.playbackState === MediaPlayer.PlayingState) videoPlayer.pause()
                    else videoPlayer.play()
                }
            }
        }

        Label {
            visible: caption !== "" || savedNotice !== ""
            anchors {
                left: parent.left
                right: parent.right
                bottom: parent.bottom
                margins: Theme.horizontalPageMargin
                bottomMargin: Theme.paddingLarge * 2
            }
            wrapMode: Text.Wrap
            horizontalAlignment: Text.AlignHCenter
            font.pixelSize: Theme.fontSizeSmall
            color: savedNotice !== "" ? "#25D366" : "#FFFFFF"
            text: savedNotice !== "" ? savedNotice : caption
        }
    }
}
