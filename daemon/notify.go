package main

import (
	"log"
	"os/exec"
	"sync"

	"github.com/godbus/dbus/v5"
)

type Notifier struct {
	mu           sync.Mutex
	conn         *dbus.Conn
	sysConn      *dbus.Conn
	ringEventID  uint32
	ringActive   bool
	callNotifID  uint32
}

func NewNotifier() *Notifier {
	n := &Notifier{}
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
	if n.conn == nil {
		conn, err := dbus.ConnectSessionBus()
		if err != nil {
			return nil
		}
		n.conn = conn
	}
	return n.conn
}

func (n *Notifier) ensureSystemConn() *dbus.Conn {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sysConn == nil {
		conn, err := dbus.ConnectSystemBus()
		if err != nil {
			return nil
		}
		n.sysConn = conn
	}
	return n.sysConn
}

func (n *Notifier) NotifyMessage(chatJID, title, body string) {
	conn := n.ensureConn()
	if conn == nil {
		return
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	hints := map[string]dbus.Variant{
		"category":               dbus.MakeVariant("x-nemo.messaging.im"),
		"x-nemo-feedback":        dbus.MakeVariant("chat"),
		"x-nemo-preview-summary": dbus.MakeVariant(title),
		"x-nemo-preview-body":    dbus.MakeVariant(body),
		"x-nemo-owner":           dbus.MakeVariant("harbour-fishwhatsapp"),
		"x-nemo-origin":          dbus.MakeVariant(chatJID),
	}
	call := obj.Call(
		"org.freedesktop.Notifications.Notify", 0,
		"FishWhatsApp",
		uint32(0),
		"harbour-fishwhatsapp",
		title,
		body,
		[]string{},
		hints,
		int32(5000),
	)
	if call.Err != nil {
		log.Printf("[notify] message notify failed: %v", call.Err)
	}
}

func (n *Notifier) NotifyIncomingCall(callerName string, isVideo bool) {
	conn := n.ensureConn()
	kind := trDaemon("incoming_voice_call")
	if isVideo {
		kind = trDaemon("incoming_video_call")
	}

	if conn != nil {
		obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
		hints := map[string]dbus.Variant{
			"category":               dbus.MakeVariant("x-nemo.call.incoming"),
			"x-nemo-display-on":      dbus.MakeVariant(true),
			"x-nemo-preview-summary": dbus.MakeVariant(callerName),
			"x-nemo-preview-body":    dbus.MakeVariant(kind),
			"x-nemo-owner":           dbus.MakeVariant("harbour-fishwhatsapp"),
			"urgency":                dbus.MakeVariant(byte(2)),
		}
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
		}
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
	conn := n.conn
	n.mu.Unlock()
	if conn != nil && id != 0 {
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
	conn := n.ensureSystemConn()
	if conn == nil {
		conn = n.ensureConn()
	}
	if conn == nil {
		return
	}
	obj := conn.Object("com.nokia.NonGraphicFeedback1.Backend", "/com/nokia/NonGraphicFeedback1")
	props := map[string]dbus.Variant{
		"media.audio": dbus.MakeVariant(true),
	}
	var eventID uint32
	err := obj.Call("com.nokia.NonGraphicFeedback1.Play", 0, "voip_ringtone", props).Store(&eventID)
	if err != nil {
		err = obj.Call("com.nokia.NonGraphicFeedback1.Play", 0, "ringtone", props).Store(&eventID)
	}
	if err != nil {
		log.Printf("[notify] NGF ringtone failed: %v", err)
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
	conn := n.sysConn
	if conn == nil {
		conn = n.conn
	}
	n.mu.Unlock()

	if !active || conn == nil || eventID == 0 {
		return
	}
	obj := conn.Object("com.nokia.NonGraphicFeedback1.Backend", "/com/nokia/NonGraphicFeedback1")
	_ = obj.Call("com.nokia.NonGraphicFeedback1.Stop", 0, eventID).Err
}
