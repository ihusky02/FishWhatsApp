package main

import (
	"context"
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

func newTestWAManager(t *testing.T) (*AppStore, *WAManager) {
	t.Helper()
	tmp := t.TempDir()
	store, err := OpenAppStore(filepath.Join(tmp, "app.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	mgr := &WAManager{
		dataDir:       tmp,
		store:         store,
		hub:           NewEventHub(),
		notifier:      NewNotifier(),
		typingMap:     make(map[string]map[string]string),
		presenceMap:   make(map[string]map[string]any),
		lastTypingOut: make(map[string]time.Time),
		lidToPN:       make(map[string]string),
		pnToLID:       make(map[string]string),
		avatarQueue:   make(chan string, 16),
		rootCtx:       context.Background(),
	}
	return store, mgr
}

func TestGroupChatSenderNamesInListAndInsideChat(t *testing.T) {
	store, mgr := newTestWAManager(t)

	groupJID := "120363000111222333@g.us"
	annaPN := "48600111222@s.whatsapp.net"
	marekLID := "987654321012345@lid"

	// 1. Incoming group message from an unmapped @lid user who only has a PushName
	// Previously resolveNameWithLID returned "Kontakt WhatsApp" and dropped PushName!
	inEvt := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     types.NewJID("120363000111222333", types.GroupServer),
				Sender:   types.NewJID("987654321012345", types.HiddenUserServer),
				IsFromMe: false,
				IsGroup:  true,
			},
			ID:        "grp1",
			PushName:  "Marek",
			Timestamp: time.Unix(1000, 0),
		},
		Message: &waE2E.Message{Conversation: proto.String("Cześć wszystkim!")},
	}
	mgr.handleIncomingMessage(inEvt)

	msgs, err := store.ListMessages(groupJID, 20, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d (err=%v)", len(msgs), err)
	}
	if msgs[0].SenderName != "Marek" {
		t.Fatalf("expected group message sender_name 'Marek', got %q", msgs[0].SenderName)
	}

	chats, err := store.ListChats(false, "")
	if err != nil || len(chats) != 1 {
		t.Fatalf("expected 1 chat, got %d (err=%v)", len(chats), err)
	}
	if chats[0].LastMsgSenderName != "Marek" || chats[0].LastMsgSenderJID != marekLID {
		t.Fatalf("expected chat list last sender 'Marek' (%s), got %q (%s)", marekLID, chats[0].LastMsgSenderName, chats[0].LastMsgSenderJID)
	}

	// 2. HistorySync group message where sender is ONLY in WebMessageInfo.Participant (not Key.Participant)
	_ = store.UpsertContact(Contact{JID: annaPN, FullName: "Anna Nowak", Phone: "48600111222"})
	hsEvt := &events.HistorySync{
		Data: &waHistorySync.HistorySync{
			Conversations: []*waHistorySync.Conversation{
				{
					ID:                    proto.String(groupJID),
					ConversationTimestamp: proto.Uint64(1200),
					Participant: []*waHistorySync.GroupParticipant{
						{UserJID: proto.String(annaPN)},
						{UserJID: proto.String(marekLID)},
					},
					Messages: []*waHistorySync.HistorySyncMsg{
						{
							Message: &waWeb.WebMessageInfo{
								Key:              &waCommon.MessageKey{ID: proto.String("grp2"), RemoteJID: proto.String(groupJID), FromMe: proto.Bool(false)},
								Participant:      proto.String(annaPN),
								PushName:         proto.String("Ania"),
								MessageTimestamp: proto.Uint64(1200),
								Message:          &waE2E.Message{Conversation: proto.String("Hej Marek!")},
							},
						},
					},
				},
			},
		},
	}
	mgr.handleHistorySync(hsEvt)

	chats, _ = store.ListChats(false, "")
	if len(chats) != 1 {
		t.Fatalf("expected 1 group chat, got %d", len(chats))
	}
	// Unnamed group should get participant names instead of "Grupa WhatsApp"
	if chats[0].Name != "Anna Nowak, Marek" {
		t.Fatalf("expected unnamed group fallback name 'Anna Nowak, Marek', got %q", chats[0].Name)
	}
	if chats[0].LastMsgSenderName != "Anna Nowak" {
		t.Fatalf("expected updated chat list last sender 'Anna Nowak', got %q", chats[0].LastMsgSenderName)
	}

	msgs, _ = store.ListMessages(groupJID, 20, 0)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 group messages, got %d", len(msgs))
	}
	if msgs[1].SenderName != "Anna Nowak" || msgs[1].SenderJID != annaPN {
		t.Fatalf("expected second message sender 'Anna Nowak' (%s), got %q (%s)", annaPN, msgs[1].SenderName, msgs[1].SenderJID)
	}
}

func TestIngestGroupParticipantsLearnsLIDUsernamesAndFallbackName(t *testing.T) {
	store, mgr := newTestWAManager(t)

	lid1 := types.NewJID("555666777888999", types.HiddenUserServer)
	pn1 := types.NewJID("48501234567", types.DefaultUserServer)
	lid2 := types.NewJID("111000222333444", types.HiddenUserServer)

	_ = store.UpsertContact(Contact{JID: pn1.String(), FullName: "Kasia Kowalska", Phone: "48501234567"})

	// Existing group message arrived earlier with unresolved @lid sender
	groupJID := "120363999888777666@g.us"
	_ = store.UpsertMessage(Message{
		ID:         "m_old",
		ChatJID:    groupJID,
		SenderJID:  lid1.String(),
		SenderName: "Kontakt WhatsApp",
		Timestamp:  500,
		MsgType:    "text",
		Body:       "Stara wiadomość",
	}, false)

	participants := []types.GroupParticipant{
		{JID: lid1, LID: lid1, PhoneNumber: pn1},
		{JID: lid2, LID: lid2, Username: "piotr_dev"},
	}

	learned := mgr.ingestGroupParticipants(participants)
	if !learned {
		t.Fatalf("expected ingestGroupParticipants to learn LID->PN mapping")
	}

	// Canonicalize sender JIDs via MergeDuplicateChats (even with no 1:1 chat for lid1)
	if _, err := store.MergeDuplicateChats(map[string]string{lid1.String(): pn1.String()}); err != nil {
		t.Fatalf("MergeDuplicateChats: %v", err)
	}

	msgs, _ := store.ListMessages(groupJID, 20, 0)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(msgs))
	}
	if msgs[0].SenderJID != pn1.String() || msgs[0].SenderName != "Kasia Kowalska" {
		t.Fatalf("expected canonicalized group sender 'Kasia Kowalska' (%s), got %q (%s)", pn1.String(), msgs[0].SenderName, msgs[0].SenderJID)
	}

	// Fallback group title should show individual names & @username
	fallback := mgr.formatGroupFallbackName(participants)
	if fallback != "Kasia Kowalska, @piotr_dev" {
		t.Fatalf("expected fallback group name 'Kasia Kowalska, @piotr_dev', got %q", fallback)
	}

	// Chat list should also resolve the upgraded sender name
	chats, _ := store.ListChats(false, "")
	if len(chats) != 1 || chats[0].LastMsgSenderName != "Kasia Kowalska" {
		t.Fatalf("expected chat list last sender 'Kasia Kowalska', got %+v", chats)
	}
}

func TestResolveMentionsInGroupMessagesAndQuotes(t *testing.T) {
	store, mgr := newTestWAManager(t)

	lidUser := "777888999000111"
	pnUser := "48600777888"
	mgr.recordLIDPair(lidUser, pnUser, false)
	_ = store.UpsertContact(Contact{JID: pnUser + "@s.whatsapp.net", FullName: "Tomasz", Phone: pnUser})
	_ = store.UpsertContact(Contact{JID: "486007778881@s.whatsapp.net", Username: "ala_w", Phone: "486007778881"})

	rawMsg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String("Hej @777888999000111 i @486007778881, sprawdzicie to?"),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID:    proto.String("orig1"),
				Participant: proto.String(lidUser + "@lid"),
				MentionedJID: []string{
					lidUser + "@lid",
					"486007778881@s.whatsapp.net",
				},
				QuotedMessage: &waE2E.Message{
					ExtendedTextMessage: &waE2E.ExtendedTextMessage{
						Text: proto.String("Pytanie do @48600777888"),
						ContextInfo: &waE2E.ContextInfo{
							MentionedJID: []string{pnUser + "@s.whatsapp.net"},
						},
					},
				},
			},
		},
	}

	msg, special := mgr.extractMessage("120363123456@g.us", "m_mention", pnUser+"@s.whatsapp.net", "", false, 1500, rawMsg, false)
	if special || msg == nil {
		t.Fatalf("expected normal extracted message, got special=%v msg=%v", special, msg)
	}
	wantBody := "Hej @Tomasz i @ala_w, sprawdzicie to?"
	if msg.Body != wantBody {
		t.Fatalf("expected resolved mentions body %q, got %q", wantBody, msg.Body)
	}
	if msg.QuoteSender != "Tomasz" {
		t.Fatalf("expected resolved quote sender 'Tomasz', got %q", msg.QuoteSender)
	}
	if msg.QuoteText != "Pytanie do @Tomasz" {
		t.Fatalf("expected resolved quote text 'Pytanie do @Tomasz', got %q", msg.QuoteText)
	}
}
