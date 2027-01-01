package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waHistorySync"
	"github.com/polymorfa/hypermeow/proto/waWeb"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestMergeDuplicateChatsConsolidatesLIDLegacyAndDeviceThreads(t *testing.T) {
	tmp := t.TempDir()
	store, err := OpenAppStore(filepath.Join(tmp, "app.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	pnJID := "48600123456@s.whatsapp.net"
	lidJID := "123456789012345@lid"
	legacyJID := "48600123456@c.us"
	deviceJID := "48600123456:12@s.whatsapp.net"

	// Insert fragmented chats for the same contact
	if err := store.UpsertChat(Chat{JID: pnJID, Name: "+48 600 123 456", LastMsgTS: 100, UnreadCount: 1, Archived: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertChat(Chat{JID: lidJID, Name: "Alice Kowalska", LastMsgTS: 200, UnreadCount: 2, Pinned: true, Archived: false, AvatarPath: "alice.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertChat(Chat{JID: legacyJID, Name: "", LastMsgTS: 150}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertChat(Chat{JID: deviceJID, Name: "", LastMsgTS: 180}); err != nil {
		t.Fatal(err)
	}

	// Insert messages spread across the duplicate threads, including one overlapping ID
	msgs := []Message{
		{ID: "m1", ChatJID: pnJID, SenderJID: pnJID, SenderName: "Alice", Timestamp: 100, MsgType: "text", Body: "First", AckStatus: 1},
		{ID: "m1", ChatJID: lidJID, SenderJID: lidJID, SenderName: "Alice", Timestamp: 100, MsgType: "text", Body: "First", AckStatus: 3, Edited: true},
		{ID: "m2", ChatJID: legacyJID, SenderJID: legacyJID, SenderName: "Alice", Timestamp: 150, MsgType: "text", Body: "Second"},
		{ID: "m3", ChatJID: deviceJID, SenderJID: deviceJID, SenderName: "Alice", Timestamp: 180, MsgType: "text", Body: "Third"},
		{ID: "m4", ChatJID: lidJID, SenderJID: lidJID, SenderName: "Alice", Timestamp: 200, MsgType: "text", Body: "Latest from LID"},
	}
	for _, m := range msgs {
		if err := store.UpsertMessage(m, false); err != nil {
			t.Fatalf("upsert msg %s: %v", m.ID, err)
		}
	}

	if err := store.UpsertCallLog(CallLog{ID: "call1", PeerJID: lidJID, PeerName: "Alice", Direction: "incoming", Status: "ended", StartedAt: 210}); err != nil {
		t.Fatal(err)
	}

	merged, err := store.MergeDuplicateChats(map[string]string{lidJID: pnJID})
	if err != nil {
		t.Fatalf("MergeDuplicateChats: %v", err)
	}
	if merged != 3 {
		t.Fatalf("expected 3 duplicate threads merged, got %d", merged)
	}

	chats, err := store.ListChats(false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 {
		t.Fatalf("expected 1 canonical chat after merge, got %d: %+v", len(chats), chats)
	}
	c := chats[0]
	if c.JID != pnJID {
		t.Fatalf("expected JID %s, got %s", pnJID, c.JID)
	}
	if c.Name != "Alice Kowalska" {
		t.Fatalf("expected best real name Alice Kowalska, got %q", c.Name)
	}
	if !c.Pinned || c.Archived {
		t.Fatalf("expected pinned=true archived=false, got pinned=%v archived=%v", c.Pinned, c.Archived)
	}
	if c.AvatarPath != "alice.jpg" {
		t.Fatalf("expected preserved avatar alice.jpg, got %q", c.AvatarPath)
	}
	if c.LastMsgText != "Latest from LID" || c.LastMsgTS != 200 {
		t.Fatalf("unexpected last msg preview: %q @ %d", c.LastMsgText, c.LastMsgTS)
	}

	gotMsgs, err := store.ListMessages(pnJID, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotMsgs) != 4 {
		t.Fatalf("expected 4 deduplicated messages, got %d", len(gotMsgs))
	}
	if gotMsgs[0].ID != "m1" || gotMsgs[0].AckStatus != 3 || !gotMsgs[0].Edited {
		t.Fatalf("expected richer merged fields on m1, got %+v", gotMsgs[0])
	}
	for _, m := range gotMsgs {
		if m.SenderJID != pnJID {
			t.Fatalf("expected canonical sender_jid %s on %s, got %s", pnJID, m.ID, m.SenderJID)
		}
	}

	calls, err := store.ListCallLogs(10)
	if err != nil || len(calls) != 1 || calls[0].PeerJID != pnJID {
		t.Fatalf("expected call log peer_jid updated to %s, got %+v (err=%v)", pnJID, calls, err)
	}
}

func TestMergeDuplicateChatsUsesStoredPhoneFallback(t *testing.T) {
	tmp := t.TempDir()
	store, err := OpenAppStore(filepath.Join(tmp, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	lidJID := "998877665544332@lid"
	pnJID := "447700900123@s.whatsapp.net"
	if err := store.UpsertChat(Chat{JID: lidJID, Name: "Bob", LastMsgTS: 50}); err != nil {
		t.Fatal(err)
	}
	_, _ = store.db.Exec(`UPDATE chats SET phone = '+44 7700 900123' WHERE jid = ?`, lidJID)
	if err := store.UpsertChat(Chat{JID: pnJID, Name: "Bob", LastMsgTS: 90}); err != nil {
		t.Fatal(err)
	}

	merged, err := store.MergeDuplicateChats(nil)
	if err != nil {
		t.Fatal(err)
	}
	if merged != 1 {
		t.Fatalf("expected 1 merge via phone fallback, got %d", merged)
	}
	chats, _ := store.ListChats(false, "")
	if len(chats) != 1 || chats[0].JID != pnJID {
		t.Fatalf("expected single chat %s, got %+v", pnJID, chats)
	}
}

func TestHistorySyncAndIncomingMessageDeduplicateLIDConversations(t *testing.T) {
	tmp := t.TempDir()
	store, err := OpenAppStore(filepath.Join(tmp, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	hub := NewEventHub()
	mgr := &WAManager{
		dataDir:       tmp,
		store:         store,
		hub:           hub,
		notifier:      NewNotifier(),
		typingMap:     make(map[string]map[string]string),
		presenceMap:   make(map[string]map[string]any),
		lastTypingOut: make(map[string]time.Time),
		lidToPN:       make(map[string]string),
		pnToLID:       make(map[string]string),
		avatarQueue:   make(chan string, 16),
		rootCtx:       context.Background(),
	}

	lidJID := "111222333444555@lid"
	pnJID := "48600999888@s.whatsapp.net"

	// Simulate HistorySync containing both the PN thread and a duplicate LID thread
	hsEvt := &events.HistorySync{
		Data: &waHistorySync.HistorySync{
			PhoneNumberToLidMappings: []*waHistorySync.PhoneNumberToLIDMapping{
				{PnJID: proto.String(pnJID), LidJID: proto.String(lidJID)},
			},
			Conversations: []*waHistorySync.Conversation{
				{
					ID:                    proto.String(pnJID),
					Name:                  proto.String("Jan Nowak"),
					ConversationTimestamp: proto.Uint64(1000),
					Messages: []*waHistorySync.HistorySyncMsg{
						{
							Message: &waWeb.WebMessageInfo{
								Key:              &waCommon.MessageKey{ID: proto.String("hist1"), RemoteJID: proto.String(pnJID), FromMe: proto.Bool(false)},
								MessageTimestamp: proto.Uint64(1000),
								Message:          &waE2E.Message{Conversation: proto.String("Hello from PN")},
							},
						},
					},
				},
				{
					ID:                    proto.String(lidJID),
					PnJID:                 proto.String(pnJID),
					PnhDuplicateLidThread: proto.Bool(true),
					ConversationTimestamp: proto.Uint64(1100),
					Messages: []*waHistorySync.HistorySyncMsg{
						{
							Message: &waWeb.WebMessageInfo{
								Key:              &waCommon.MessageKey{ID: proto.String("hist2"), RemoteJID: proto.String(lidJID), FromMe: proto.Bool(false)},
								MessageTimestamp: proto.Uint64(1100),
								Message:          &waE2E.Message{Conversation: proto.String("Hello from LID")},
							},
						},
					},
				},
			},
		},
	}

	mgr.handleHistorySync(hsEvt)

	chats, err := store.ListChats(false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 || chats[0].JID != pnJID {
		t.Fatalf("expected 1 canonical chat after HistorySync, got %+v", chats)
	}
	msgs, _ := store.ListMessages(pnJID, 20, 0)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 merged messages in canonical chat, got %d", len(msgs))
	}

	// Simulate an existing unmapped @lid chat for another contact, then an incoming message carrying SenderAlt (PN)
	lid2 := "222333444555666@lid"
	pn2 := "48500111222@s.whatsapp.net"
	_ = store.UpsertMessage(Message{ID: "old_lid", ChatJID: lid2, SenderJID: lid2, Timestamp: 500, MsgType: "text", Body: "Before mapping"}, false)

	inEvt := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:           types.NewJID("222333444555666", types.HiddenUserServer),
				Sender:         types.NewJID("222333444555666", types.HiddenUserServer),
				SenderAlt:      types.NewJID("48500111222", types.DefaultUserServer),
				AddressingMode: types.AddressingModeLID,
				IsFromMe:       false,
				IsGroup:        false,
			},
			ID:        "live1",
			PushName:  "Kasia",
			Timestamp: time.Unix(600, 0),
		},
		Message: &waE2E.Message{Conversation: proto.String("After mapping")},
	}
	mgr.handleIncomingMessage(inEvt)

	chats, _ = store.ListChats(false, "")
	if len(chats) != 2 {
		t.Fatalf("expected 2 total canonical chats, got %d: %+v", len(chats), chats)
	}
	msgs2, _ := store.ListMessages(pn2, 20, 0)
	if len(msgs2) != 2 {
		t.Fatalf("expected old LID message + new message merged under %s, got %d", pn2, len(msgs2))
	}
}

func TestResetAllDataWipesStoreMediaAndEndpoint(t *testing.T) {
	tmp := t.TempDir()
	for _, sub := range []string{"media", "avatars", "tmp"} {
		if err := os.MkdirAll(filepath.Join(tmp, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(tmp, "media", "img1.jpg"), []byte("IMG"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "avatars", "av1.jpg"), []byte("AV"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "tmp", "ptt.ogg"), []byte("OGG"), 0o644)

	store, err := OpenAppStore(filepath.Join(tmp, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_ = store.UpsertMessage(Message{ID: "m1", ChatJID: "48600123456@s.whatsapp.net", Timestamp: 100, MsgType: "text", Body: "Hi"}, true)
	_ = store.UpsertContact(Contact{JID: "48600123456@s.whatsapp.net", FullName: "Test"})
	_ = store.SetSetting("voip_enabled", "0")

	hub := NewEventHub()
	mgr := &WAManager{
		dataDir:       tmp,
		store:         store,
		hub:           hub,
		typingMap:     map[string]map[string]string{"x": {"y": "composing"}},
		presenceMap:   map[string]map[string]any{"x": {"online": true}},
		lastTypingOut: map[string]time.Time{"x": time.Now()},
		lidToPN:       map[string]string{"12345": "48600123456"},
		pnToLID:       map[string]string{"48600123456": "12345"},
		avatarQueue:   make(chan string, 4),
	}
	api := NewAPIServer(tmp, store, mgr, nil, hub)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18745/api/reset", nil)
	api.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/reset, got %d (%s)", rec.Code, rec.Body.String())
	}

	chats, _ := store.ListChats(false, "")
	if len(chats) != 0 {
		t.Fatalf("expected 0 chats after reset, got %d", len(chats))
	}
	contacts, _ := store.ListContacts("")
	if len(contacts) != 0 {
		t.Fatalf("expected 0 contacts after reset, got %d", len(contacts))
	}
	if v := store.GetSetting("voip_enabled", "default"); v != "default" {
		t.Fatalf("expected settings cleared after reset, got %q", v)
	}
	for _, sub := range []string{"media", "avatars", "tmp"} {
		entries, err := os.ReadDir(filepath.Join(tmp, sub))
		if err != nil || len(entries) != 0 {
			t.Fatalf("expected %s dir empty after reset, got %d entries (err=%v)", sub, len(entries), err)
		}
	}
	if len(mgr.lidToPN) != 0 || len(mgr.presenceMap) != 0 {
		t.Fatalf("expected in-memory maps cleared after reset")
	}
}
