package main

// notify.go - Sailfish OS Lipstick D-Bus notifications and NGFD ringtone/feedback controller.

import (
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// === Notifier State & D-Bus Connection Lifecycle ===
// Maintains auto-reconnecting session and system D-Bus connections for Lipstick notifications and NGFD.
const (
	// Sailfish OS NGFD chat.ini:
	//   - "chat_exists" plays im.alert.tone sound + PatternCommunicationIM LED
	//   - "chat" (without foreground play.mode) plays haptic vibration only
	// Combining both (just like native Sailfish OS voicemail/messaging categories)
	// guarantees audible IM alert sound + LED + vibration on every incoming message.
	sailfishIMFeedback = "chat_exists,chat"
)

type Notifier struct {
	mu          sync.Mutex
	conn        *dbus.Conn
	sysConn     *dbus.Conn
	ringEventID uint32
	ringActive  bool
	callNotifID uint32
	chatNotifID map[string]uint32
}

func NewNotifier() *Notifier {
	n := &Notifier{
		chatNotifID: make(map[string]uint32),
	}
	n.connect()
	return n
}

func (n *Notifier) connect() {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("[notify] session D-Bus unavailable: %v", err)
	} else {
		n.conn = conn
	}
	sysConn, err := dbus.ConnectSystemBus()
	if err != nil {
		log.Printf("[notify] system D-Bus unavailable: %v", err)
	} else {
		n.sysConn = sysConn
	}
}

func (n *Notifier) ensureConn() *dbus.Conn {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.conn != nil && !n.conn.Connected() {
		_ = n.conn.Close()
		n.conn = nil
	}
	if n.conn == nil {
		conn, err := dbus.ConnectSessionBus()
		if err != nil {
			log.Printf("[notify] session D-Bus reconnect failed: %v", err)
			return nil
		}
		n.conn = conn
	}
	return n.conn
}

func (n *Notifier) resetConn() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.conn != nil {
		_ = n.conn.Close()
		n.conn = nil
	}
}

func (n *Notifier) ensureSystemConn() *dbus.Conn {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sysConn != nil && !n.sysConn.Connected() {
		_ = n.sysConn.Close()
		n.sysConn = nil
	}
	if n.sysConn == nil {
		conn, err := dbus.ConnectSystemBus()
		if err != nil {
			log.Printf("[notify] system D-Bus reconnect failed: %v", err)
			return nil
		}
		n.sysConn = conn
	}
	return n.sysConn
}

func (n *Notifier) resetSystemConn() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sysConn != nil {
		_ = n.sysConn.Close()
		n.sysConn = nil
	}
}

// === Incoming Message Notifications ===
// Posts persistent, per-chat grouped Sailfish OS IM notifications with NGFD sound, LED, and vibration hints.
func buildMessageNotificationHints(chatJID, title, body string, unreadCount int, now time.Time) map[string]dbus.Variant {
	return buildMessageNotificationHintsEx(chatJID, title, body, unreadCount, now, false)
}

func buildMessageNotificationHintsEx(chatJID, title, body string, unreadCount int, now time.Time, silent bool) map[string]dbus.Variant {
	if unreadCount < 1 {
		unreadCount = 1
	}
	hints := map[string]dbus.Variant{
		"category":               dbus.MakeVariant("x-nemo.messaging.im"),
		"x-nemo-priority":        dbus.MakeVariant(int32(120)),
		"x-nemo-timestamp":       dbus.MakeVariant(now.UTC().Format(time.RFC3339)),
		"x-nemo-item-count":      dbus.MakeVariant(int32(unreadCount)),
		"x-nemo-preview-summary": dbus.MakeVariant(title),
		"x-nemo-preview-body":    dbus.MakeVariant(body),
		"x-nemo-owner":           dbus.MakeVariant("harbour-fishwhatsapp"),
		"x-nemo-origin":          dbus.MakeVariant(chatJID),
		"x-nemo-user-removable":  dbus.MakeVariant(true),
		"urgency":                dbus.MakeVariant(byte(1)),
	}
	if !silent {
		hints["x-nemo-feedback"] = dbus.MakeVariant(sailfishIMFeedback)
		hints["x-nemo-display-on"] = dbus.MakeVariant(true)
	}
	return hints
}

func (n *Notifier) NotifyMessage(chatJID, title, body string) {
	n.NotifyMessageWithCount(chatJID, title, body, 1)
}

func (n *Notifier) NotifyMessageWithCount(chatJID, title, body string, unreadCount int) {
	n.notifyMessageWithCount(chatJID, title, body, unreadCount, false)
}

func (n *Notifier) NotifyMessageSilentWithCount(chatJID, title, body string, unreadCount int) {
	n.notifyMessageWithCount(chatJID, title, body, unreadCount, true)
}

func (n *Notifier) notifyMessageWithCount(chatJID, title, body string, unreadCount int, silent bool) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "FishWhatsApp"
	}
	body = strings.TrimSpace(body)
	if body == "" {
		body = "New message"
	}
	if unreadCount < 1 {
		unreadCount = 1
	}

	hints := buildMessageNotificationHintsEx(chatJID, title, body, unreadCount, time.Now(), silent)

	// Close previous notification for the same chat before posting a fresh one:
	// keeps Events View tidy (1 grouped card per chat with x-nemo-item-count) while
	// guaranteeing Lipstick always shows the preview banner, wakes the screen, and plays
	// NGFD chat_exists sound + LED + vibration on every new message.
	n.mu.Lock()
	if n.chatNotifID == nil {
		n.chatNotifID = make(map[string]uint32)
	}
	prevID := n.chatNotifID[chatJID]
	delete(n.chatNotifID, chatJID)
	n.mu.Unlock()

	var id uint32
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		conn := n.ensureConn()
		if conn == nil {
			return
		}
		obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
		if attempt == 0 && prevID != 0 {
			_ = obj.Call("org.freedesktop.Notifications.CloseNotification", 0, prevID).Err
		}
		// expire_timeout = -1 keeps the notification persistent in Sailfish OS Events View
		// (pull-out side panel) until dismissed or cleared when the user reads the chat.
		err := obj.Call(
			"org.freedesktop.Notifications.Notify", 0,
			"FishWhatsApp",
			uint32(0),
			"harbour-fishwhatsapp",
			title,
			body,
			[]string{},
			hints,
			int32(-1),
		).Store(&id)
		if err == nil {
			lastErr = nil
			break
		}
		lastErr = err
		log.Printf("[notify] message notify attempt %d failed: %v", attempt+1, err)
		n.resetConn()
	}

	if lastErr != nil {
		return
	}
	if id != 0 && chatJID != "" {
		n.mu.Lock()
		n.chatNotifID[chatJID] = id
		n.mu.Unlock()
	}
	log.Printf("[notify] message notif sent id=%d chat=%s count=%d", id, chatJID, unreadCount)
}

func (n *Notifier) ClearChat(chatJID string) {
	if chatJID == "" {
		return
	}
	n.mu.Lock()
	id := n.chatNotifID[chatJID]
	delete(n.chatNotifID, chatJID)
	n.mu.Unlock()

	if id == 0 {
		return
	}
	conn := n.ensureConn()
	if conn == nil {
		return
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	if err := obj.Call("org.freedesktop.Notifications.CloseNotification", 0, id).Err; err != nil {
		n.resetConn()
	}
}

// === Incoming VoIP Call Alerts & NGFD Ringtone ===
// Raises high-urgency call banners, launches the UI if closed, and starts or stops the NGFD ringtone.
func (n *Notifier) NotifyIncomingCall(callerName string, isVideo bool) {
	kind := trDaemon("incoming_voice_call")
	if isVideo {
		kind = trDaemon("incoming_video_call")
	}

	hints := map[string]dbus.Variant{
		"category":               dbus.MakeVariant("x-nemo.call.incoming"),
		"x-nemo-display-on":      dbus.MakeVariant(true),
		"x-nemo-priority":        dbus.MakeVariant(int32(120)),
		"x-nemo-timestamp":       dbus.MakeVariant(time.Now().UTC().Format(time.RFC3339)),
		"x-nemo-preview-summary": dbus.MakeVariant(callerName),
		"x-nemo-preview-body":    dbus.MakeVariant(kind),
		"x-nemo-owner":           dbus.MakeVariant("harbour-fishwhatsapp"),
		"urgency":                dbus.MakeVariant(byte(2)),
	}

	for attempt := 0; attempt < 2; attempt++ {
		conn := n.ensureConn()
		if conn == nil {
			break
		}
		obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
		var id uint32
		err := obj.Call(
			"org.freedesktop.Notifications.Notify", 0,
			"FishWhatsApp",
			uint32(0),
			"harbour-fishwhatsapp",
			callerName,
			kind,
			[]string{},
			hints,
			int32(30000),
		).Store(&id)
		if err == nil {
			n.mu.Lock()
			n.callNotifID = id
			n.mu.Unlock()
			break
		}
		log.Printf("[notify] call notify attempt %d failed: %v", attempt+1, err)
		n.resetConn()
	}

	n.StartRingtone()
	// Wake / launch FishWhatsApp UI only if not already running (avoid duplicate instances)
	go func() {
		if err := exec.Command("pgrep", "-f", "harbour-fishwhatsapp").Run(); err == nil {
			return
		}
		cmd := exec.Command("sailfish-qml", "harbour-fishwhatsapp")
		if err := cmd.Start(); err != nil {
			log.Printf("[notify] launch sailfish-qml failed: %v", err)
		}
	}()
}

func (n *Notifier) ClearIncomingCall() {
	n.StopRingtone()
	n.mu.Lock()
	id := n.callNotifID
	n.callNotifID = 0
	n.mu.Unlock()
	if id == 0 {
		return
	}
	conn := n.ensureConn()
	if conn != nil {
		obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
		_ = obj.Call("org.freedesktop.Notifications.CloseNotification", 0, id).Err
	}
}

func (n *Notifier) StartRingtone() {
	n.mu.Lock()
	if n.ringActive {
		n.mu.Unlock()
		return
	}
	n.ringActive = true
	n.mu.Unlock()

	// On Sailfish OS, com.nokia.NonGraphicFeedback1.Backend lives on the system D-Bus.
	props := map[string]dbus.Variant{
		"media.audio": dbus.MakeVariant(true),
	}
	var eventID uint32
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		conn := n.ensureSystemConn()
		if conn == nil {
			conn = n.ensureConn()
		}
		if conn == nil {
			return
		}
		obj := conn.Object("com.nokia.NonGraphicFeedback1.Backend", "/com/nokia/NonGraphicFeedback1")
		err = obj.Call("com.nokia.NonGraphicFeedback1.Play", 0, "voip_ringtone", props).Store(&eventID)
		if err != nil {
			err = obj.Call("com.nokia.NonGraphicFeedback1.Play", 0, "ringtone", props).Store(&eventID)
		}
		if err == nil {
			break
		}
		n.resetSystemConn()
	}
	if err != nil {
		log.Printf("[notify] NGF ringtone failed: %v", err)
		n.mu.Lock()
		n.ringActive = false
		n.mu.Unlock()
		return
	}
	n.mu.Lock()
	n.ringEventID = eventID
	n.mu.Unlock()
}

func (n *Notifier) StopRingtone() {
	n.mu.Lock()
	active := n.ringActive
	eventID := n.ringEventID
	n.ringActive = false
	n.ringEventID = 0
	n.mu.Unlock()

	if !active || eventID == 0 {
		return
	}
	conn := n.ensureSystemConn()
	if conn == nil {
		conn = n.ensureConn()
	}
	if conn == nil {
		return
	}
	obj := conn.Object("com.nokia.NonGraphicFeedback1.Backend", "/com/nokia/NonGraphicFeedback1")
	_ = obj.Call("com.nokia.NonGraphicFeedback1.Stop", 0, eventID).Err
}
