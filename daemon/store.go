package main

// store.go - SQLite persistence layer for FishWhatsApp chats, messages, contacts, statuses, call logs, and settings.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// === Domain Models & Store Struct ===
// Defines JSON-serializable entities for chats, messages, reactions, contacts, statuses, and call logs.
type Chat struct {
	JID               string `json:"jid"`
	Name              string `json:"name"`
	Phone             string `json:"phone"`
	IsGroup           bool   `json:"is_group"`
	LastMsgID         string `json:"last_msg_id"`
	LastMsgText       string `json:"last_msg_text"`
	LastMsgTS         int64  `json:"last_msg_ts"`
	LastMsgFromMe     bool   `json:"last_msg_from_me"`
	LastMsgSenderJID  string `json:"last_msg_sender_jid"`
	LastMsgSenderName string `json:"last_msg_sender_name"`
	UnreadCount       int    `json:"unread_count"`
	Archived          bool   `json:"archived"`
	MutedUntil        int64  `json:"muted_until"`
	Pinned            bool   `json:"pinned"`
	AvatarPath        string `json:"avatar_path"`
	UpdatedAt         int64  `json:"updated_at"`
}

type ReactionItem struct {
	Sender string `json:"sender"`
	Emoji  string `json:"emoji"`
}

type Message struct {
	ID              string         `json:"id"`
	ChatJID         string         `json:"chat_jid"`
	SenderJID       string         `json:"sender_jid"`
	SenderName      string         `json:"sender_name"`
	FromMe          bool           `json:"from_me"`
	Timestamp       int64          `json:"timestamp"`
	MsgType         string         `json:"msg_type"`
	Body            string         `json:"body"`
	Caption         string         `json:"caption"`
	MediaPath       string         `json:"media_path"`
	MediaMime       string         `json:"media_mime"`
	MediaName       string         `json:"media_name"`
	MediaSize       int64          `json:"media_size"`
	MediaDuration   int            `json:"media_duration"`
	MediaDownloaded bool           `json:"media_downloaded"`
	QuoteID         string         `json:"quote_id"`
	QuoteSender     string         `json:"quote_sender"`
	QuoteText       string         `json:"quote_text"`
	Reactions       []ReactionItem `json:"reactions"`
	Edited          bool           `json:"edited"`
	Deleted         bool           `json:"deleted"`
	AckStatus       int            `json:"ack_status"` // 0=pending, 1=sent, 2=delivered, 3=read
	RawMediaJSON    string         `json:"-"`
}

type Contact struct {
	JID          string `json:"jid"`
	Phone        string `json:"phone"`
	PushName     string `json:"push_name"`
	FullName     string `json:"full_name"`
	BusinessName string `json:"business_name"`
	Username     string `json:"username"`
	AvatarPath   string `json:"avatar_path"`
	About        string `json:"about"`
	UpdatedAt    int64  `json:"updated_at"`
}

type StatusItem struct {
	ID         string `json:"id"`
	SenderJID  string `json:"sender_jid"`
	SenderName string `json:"sender_name"`
	Timestamp  int64  `json:"timestamp"`
	MsgType    string `json:"msg_type"`
	Body       string `json:"body"`
	Caption    string `json:"caption"`
	MediaPath  string `json:"media_path"`
	MediaMime  string `json:"media_mime"`
	BgColor    string `json:"bg_color"`
	Viewed     bool   `json:"viewed"`
}

type CallLog struct {
	ID          string `json:"id"`
	PeerJID     string `json:"peer_jid"`
	PeerName    string `json:"peer_name"`
	PeerPhone   string `json:"peer_phone"`
	Direction   string `json:"direction"`
	IsVideo     bool   `json:"is_video"`
	IsGroup     bool   `json:"is_group"`
	Status      string `json:"status"`
	StartedAt   int64  `json:"started_at"`
	AnsweredAt  int64  `json:"answered_at"`
	EndedAt     int64  `json:"ended_at"`
	DurationSec int    `json:"duration_sec"`
}

type AppStore struct {
	db *sql.DB
	mu sync.RWMutex
}

// === Database Initialization & Schema Migrations ===
// Opens the WAL-mode SQLite database, applies initial table definitions, and runs idempotent column migrations.
func OpenAppStore(dbPath string) (*AppStore, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	s := &AppStore{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *AppStore) Close() error {
	return s.db.Close()
}

func (s *AppStore) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS chats (
	jid TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	is_group INTEGER NOT NULL DEFAULT 0,
	last_msg_id TEXT NOT NULL DEFAULT '',
	last_msg_text TEXT NOT NULL DEFAULT '',
	last_msg_ts INTEGER NOT NULL DEFAULT 0,
	last_msg_from_me INTEGER NOT NULL DEFAULT 0,
	unread_count INTEGER NOT NULL DEFAULT 0,
	archived INTEGER NOT NULL DEFAULT 0,
	muted_until INTEGER NOT NULL DEFAULT 0,
	pinned INTEGER NOT NULL DEFAULT 0,
	avatar_path TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS messages (
	id TEXT NOT NULL,
	chat_jid TEXT NOT NULL,
	sender_jid TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	from_me INTEGER NOT NULL DEFAULT 0,
	timestamp INTEGER NOT NULL DEFAULT 0,
	msg_type TEXT NOT NULL DEFAULT 'text',
	body TEXT NOT NULL DEFAULT '',
	caption TEXT NOT NULL DEFAULT '',
	media_path TEXT NOT NULL DEFAULT '',
	media_mime TEXT NOT NULL DEFAULT '',
	media_name TEXT NOT NULL DEFAULT '',
	media_size INTEGER NOT NULL DEFAULT 0,
	media_duration INTEGER NOT NULL DEFAULT 0,
	media_downloaded INTEGER NOT NULL DEFAULT 0,
	quote_id TEXT NOT NULL DEFAULT '',
	quote_sender TEXT NOT NULL DEFAULT '',
	quote_text TEXT NOT NULL DEFAULT '',
	reactions_json TEXT NOT NULL DEFAULT '[]',
	edited INTEGER NOT NULL DEFAULT 0,
	deleted INTEGER NOT NULL DEFAULT 0,
	ack_status INTEGER NOT NULL DEFAULT 1,
	raw_media_json TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (chat_jid, id)
);

CREATE INDEX IF NOT EXISTS idx_messages_chat_ts ON messages(chat_jid, timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_messages_sender_jid ON messages(sender_jid);

CREATE TABLE IF NOT EXISTS contacts (
	jid TEXT PRIMARY KEY,
	phone TEXT NOT NULL DEFAULT '',
	push_name TEXT NOT NULL DEFAULT '',
	full_name TEXT NOT NULL DEFAULT '',
	business_name TEXT NOT NULL DEFAULT '',
	avatar_path TEXT NOT NULL DEFAULT '',
	about TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS statuses (
	id TEXT PRIMARY KEY,
	sender_jid TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	timestamp INTEGER NOT NULL DEFAULT 0,
	msg_type TEXT NOT NULL DEFAULT 'text',
	body TEXT NOT NULL DEFAULT '',
	caption TEXT NOT NULL DEFAULT '',
	media_path TEXT NOT NULL DEFAULT '',
	media_mime TEXT NOT NULL DEFAULT '',
	bg_color TEXT NOT NULL DEFAULT '#128C7E',
	viewed INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_statuses_ts ON statuses(timestamp DESC);

CREATE TABLE IF NOT EXISTS call_logs (
	id TEXT PRIMARY KEY,
	peer_jid TEXT NOT NULL DEFAULT '',
	peer_name TEXT NOT NULL DEFAULT '',
	direction TEXT NOT NULL DEFAULT 'incoming',
	is_video INTEGER NOT NULL DEFAULT 0,
	is_group INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'ended',
	started_at INTEGER NOT NULL DEFAULT 0,
	answered_at INTEGER NOT NULL DEFAULT 0,
	ended_at INTEGER NOT NULL DEFAULT 0,
	duration_sec INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_call_logs_ts ON call_logs(started_at DESC);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	// Idempotent column migrations for existing databases
	alters := []string{
		`ALTER TABLE chats ADD COLUMN phone TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE chats ADD COLUMN last_msg_sender_jid TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE chats ADD COLUMN last_msg_sender_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contacts ADD COLUMN username TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE call_logs ADD COLUMN peer_phone TEXT NOT NULL DEFAULT ''`,
	}
	for _, stmt := range alters {
		_, _ = s.db.Exec(stmt)
	}
	// Backfill last message sender metadata for existing group/1:1 chats once
	_, _ = s.db.Exec(`
		UPDATE chats
		SET last_msg_sender_jid = COALESCE((SELECT m.sender_jid FROM messages m WHERE m.chat_jid = chats.jid AND m.id = chats.last_msg_id LIMIT 1), ''),
		    last_msg_sender_name = COALESCE((SELECT m.sender_name FROM messages m WHERE m.chat_jid = chats.jid AND m.id = chats.last_msg_id LIMIT 1), '')
		WHERE last_msg_id != '' AND last_msg_from_me = 0 AND (last_msg_sender_jid = '' OR last_msg_sender_name = '')
	`)
	return nil
}

// === Key-Value Settings & Name/Phone Formatting ===
// Reads/writes daemon settings and formats phone numbers while detecting placeholder JID/LID names.
func (s *AppStore) GetSetting(key, def string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var val string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val); err != nil {
		return def
	}
	return val
}

func (s *AppStore) SetSetting(key, val string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, val)
	return err
}

// formatPhoneNumber renders raw international digits as a readable "+CC ..." string.
// Returns "" for invalid lengths or empty input.
func formatPhoneNumber(raw string) string {
	digits := cleanPhoneDigits(raw)
	if len(digits) < 7 || len(digits) > 15 {
		return ""
	}
	if strings.HasPrefix(digits, "48") && len(digits) == 11 {
		return fmt.Sprintf("+48 %s %s %s", digits[2:5], digits[5:8], digits[8:11])
	}
	if strings.HasPrefix(digits, "1") && len(digits) == 11 {
		return fmt.Sprintf("+1 %s %s %s", digits[1:4], digits[4:7], digits[7:11])
	}
	if strings.HasPrefix(digits, "44") && len(digits) == 12 {
		return fmt.Sprintf("+44 %s %s", digits[2:6], digits[6:12])
	}
	if len(digits) == 11 {
		return fmt.Sprintf("+%s %s %s %s", digits[:2], digits[2:5], digits[5:8], digits[8:11])
	}
	if len(digits) == 12 {
		return fmt.Sprintf("+%s %s %s %s", digits[:2], digits[2:5], digits[5:8], digits[8:12])
	}
	return "+" + digits
}

// isFakeJIDName returns true when name is empty, raw JID, or a raw @lid/@g.us user ID
// mistakenly formatted as "+<digits>".
func isFakeJIDName(jid, name string) bool {
	if name == "" || name == jid {
		return true
	}
	if strings.HasSuffix(jid, "@lid") || strings.HasSuffix(jid, "@g.us") {
		user := strings.Split(strings.Split(jid, "@")[0], ":")[0]
		trimmed := strings.TrimPrefix(strings.TrimSpace(name), "+")
		if trimmed == user {
			return true
		}
	}
	return false
}

func isPlaceholderChatName(jid, name string) bool {
	if isFakeJIDName(jid, name) {
		return true
	}
	switch strings.TrimSpace(name) {
	case "Kontakt WhatsApp", "Grupa WhatsApp", "WhatsApp Contact", "WhatsApp Group":
		return true
	}
	return false
}

func chatNameQuality(jid, name string) int {
	n := strings.TrimSpace(name)
	if n == "" || isPlaceholderChatName(jid, n) {
		return 0
	}
	if strings.HasPrefix(n, "+") {
		return 1
	}
	return 2
}

func pickBetterChatName(dstJID, dstName, srcJID, srcName string) string {
	dq := chatNameQuality(dstJID, dstName)
	sq := chatNameQuality(srcJID, srcName)
	if sq > dq {
		return srcName
	}
	if sq == dq && sq > 0 && len(strings.TrimSpace(srcName)) > len(strings.TrimSpace(dstName)) {
		return srcName
	}
	if dstName != "" {
		return dstName
	}
	return srcName
}

// NormalizeLegacyJID strips AD device suffixes (":N") and converts legacy "@c.us"
// JIDs to standard "@s.whatsapp.net" JIDs while preserving group/LID/broadcast domains.
func NormalizeLegacyJID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	at := strings.IndexByte(s, '@')
	if at <= 0 {
		return s
	}
	user := s[:at]
	server := s[at+1:]
	if colon := strings.IndexByte(user, ':'); colon >= 0 {
		user = user[:colon]
	}
	if server == "c.us" {
		server = "s.whatsapp.net"
	}
	if user == "" || server == "" {
		return s
	}
	return user + "@" + server
}

// MergeDuplicateChats merges duplicate 1:1 conversation rows (e.g. @lid, @c.us, or
// device-suffixed JIDs) into their canonical @s.whatsapp.net thread in one atomic transaction.
func (s *AppStore) MergeDuplicateChats(aliases map[string]string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	mergeMap := make(map[string]string, len(aliases)+8)
	for rawSrc, rawDst := range aliases {
		src := strings.TrimSpace(rawSrc)
		dst := NormalizeLegacyJID(rawDst)
		if src == "" || dst == "" || src == dst {
			continue
		}
		mergeMap[src] = dst
		if normSrc := NormalizeLegacyJID(src); normSrc != "" && normSrc != dst {
			mergeMap[normSrc] = dst
		}
	}

	// Scan existing chats once to detect @c.us, :device suffixes, and @lid chats with known real phone numbers.
	existingChats := make(map[string]bool)
	rows, err := s.db.Query(`SELECT jid, COALESCE(phone,''), is_group FROM chats`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var jid, phone string
		var isGroup int
		if err := rows.Scan(&jid, &phone, &isGroup); err != nil || jid == "" {
			continue
		}
		existingChats[jid] = true
		if norm := NormalizeLegacyJID(jid); norm != "" && norm != jid {
			if _, ok := mergeMap[jid]; !ok {
				mergeMap[jid] = norm
			}
		}
		if isGroup == 0 && strings.HasSuffix(jid, "@lid") {
			if _, ok := mergeMap[jid]; !ok && phone != "" {
				digits := cleanPhoneDigits(phone)
				lidUser := strings.Split(strings.Split(jid, "@")[0], ":")[0]
				if len(digits) >= 7 && len(digits) <= 15 && digits != lidUser {
					mergeMap[jid] = digits + "@s.whatsapp.net"
				}
			}
		}
	}
	rows.Close()

	if len(mergeMap) == 0 {
		return 0, nil
	}

	// Resolve transitive chains (e.g. a:1@lid -> a@lid -> 48...@s.whatsapp.net) safely.
	for src, dst := range mergeMap {
		cur := dst
		for hop := 0; hop < 4; hop++ {
			next, ok := mergeMap[cur]
			if !ok || next == "" || next == cur || next == src {
				break
			}
			cur = next
		}
		if cur == src {
			delete(mergeMap, src)
		} else {
			mergeMap[src] = cur
		}
	}

	// Keep only mappings that actually touch existing chats or group message senders (fast no-op when clean).
	active := make(map[string]string)
	for src, dst := range mergeMap {
		if existingChats[src] {
			active[src] = dst
		}
	}

	senderAliases := make(map[string]string)
	if sRows, err := s.db.Query(`
		SELECT DISTINCT sender_jid FROM messages
		WHERE sender_jid LIKE '%@lid' OR sender_jid LIKE '%@c.us' OR sender_jid LIKE '%:%'
	`); err == nil {
		for sRows.Next() {
			var sj string
			if err := sRows.Scan(&sj); err == nil && sj != "" {
				if dst, ok := mergeMap[sj]; ok && dst != sj {
					senderAliases[sj] = dst
				} else if norm := NormalizeLegacyJID(sj); norm != "" && norm != sj {
					if dst2, ok := mergeMap[norm]; ok && dst2 != sj {
						senderAliases[sj] = dst2
					} else {
						senderAliases[sj] = norm
					}
				}
			}
		}
		sRows.Close()
	}

	if len(active) == 0 && len(senderAliases) == 0 {
		return 0, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	loadChat := func(jid string) (*Chat, bool) {
		var c Chat
		var isGroup, fromMe, archived, pinned int
		err := tx.QueryRow(`
			SELECT jid, name, COALESCE(phone,''), is_group, last_msg_id, last_msg_text, last_msg_ts, last_msg_from_me,
			       COALESCE(last_msg_sender_jid,''), COALESCE(last_msg_sender_name,''),
			       unread_count, archived, muted_until, pinned, avatar_path, updated_at
			FROM chats WHERE jid = ?
		`, jid).Scan(&c.JID, &c.Name, &c.Phone, &isGroup, &c.LastMsgID, &c.LastMsgText, &c.LastMsgTS, &fromMe,
			&c.LastMsgSenderJID, &c.LastMsgSenderName,
			&c.UnreadCount, &archived, &c.MutedUntil, &pinned, &c.AvatarPath, &c.UpdatedAt)
		if err != nil {
			return nil, false
		}
		c.IsGroup = isGroup != 0
		c.LastMsgFromMe = fromMe != 0
		c.Archived = archived != 0
		c.Pinned = pinned != 0
		return &c, true
	}

	keys := make([]string, 0, len(active))
	for srcJID := range active {
		keys = append(keys, srcJID)
	}
	sort.Strings(keys)

	merged := 0
	for _, srcJID := range keys {
		dstJID := active[srcJID]
		srcChat, hasSrc := loadChat(srcJID)
		dstChat, hasDst := loadChat(dstJID)

		if hasSrc {
			var target Chat
			if hasDst {
				target = *dstChat
				target.Name = pickBetterChatName(dstJID, dstChat.Name, srcJID, srcChat.Name)
				if target.Phone == "" {
					target.Phone = srcChat.Phone
				}
				if target.AvatarPath == "" {
					target.AvatarPath = srcChat.AvatarPath
				}
				if srcChat.LastMsgTS > target.LastMsgTS || (srcChat.LastMsgTS == target.LastMsgTS && target.LastMsgText == "" && srcChat.LastMsgText != "") {
					target.LastMsgID = srcChat.LastMsgID
					target.LastMsgText = srcChat.LastMsgText
					target.LastMsgTS = srcChat.LastMsgTS
					target.LastMsgFromMe = srcChat.LastMsgFromMe
					target.LastMsgSenderJID = srcChat.LastMsgSenderJID
					target.LastMsgSenderName = srcChat.LastMsgSenderName
				}
				if srcChat.UnreadCount > target.UnreadCount {
					target.UnreadCount = srcChat.UnreadCount
				}
				target.Pinned = target.Pinned || srcChat.Pinned
				if srcChat.MutedUntil > target.MutedUntil {
					target.MutedUntil = srcChat.MutedUntil
				}
				target.Archived = target.Archived && srcChat.Archived
				if srcChat.UpdatedAt > target.UpdatedAt {
					target.UpdatedAt = srcChat.UpdatedAt
				}
			} else {
				target = *srcChat
				target.JID = dstJID
			}
			if target.Phone == "" && strings.HasSuffix(dstJID, "@s.whatsapp.net") {
				target.Phone = formatPhoneNumber(strings.Split(dstJID, "@")[0])
			}
			if _, err := tx.Exec(`
				INSERT INTO chats (jid, name, phone, is_group, last_msg_id, last_msg_text, last_msg_ts, last_msg_from_me, last_msg_sender_jid, last_msg_sender_name, unread_count, archived, muted_until, pinned, avatar_path, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(jid) DO UPDATE SET
					name = excluded.name,
					phone = excluded.phone,
					is_group = excluded.is_group,
					last_msg_id = excluded.last_msg_id,
					last_msg_text = excluded.last_msg_text,
					last_msg_ts = excluded.last_msg_ts,
					last_msg_from_me = excluded.last_msg_from_me,
					last_msg_sender_jid = excluded.last_msg_sender_jid,
					last_msg_sender_name = excluded.last_msg_sender_name,
					unread_count = excluded.unread_count,
					archived = excluded.archived,
					muted_until = excluded.muted_until,
					pinned = excluded.pinned,
					avatar_path = excluded.avatar_path,
					updated_at = excluded.updated_at
			`, target.JID, target.Name, target.Phone, boolToInt(target.IsGroup), target.LastMsgID, target.LastMsgText,
				target.LastMsgTS, boolToInt(target.LastMsgFromMe), target.LastMsgSenderJID, target.LastMsgSenderName,
				target.UnreadCount, boolToInt(target.Archived), target.MutedUntil, boolToInt(target.Pinned),
				target.AvatarPath, target.UpdatedAt); err != nil {
				return 0, err
			}
		}

		// Move all messages from srcJID into dstJID without losing richer fields on duplicate IDs
		if _, err := tx.Exec(`
			INSERT INTO messages (
				id, chat_jid, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption,
				media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
				quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
			)
			SELECT
				id, ?, CASE WHEN sender_jid = ? THEN ? ELSE sender_jid END, sender_name, from_me, timestamp, msg_type, body, caption,
				media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
				quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
			FROM messages
			WHERE chat_jid = ?
			ON CONFLICT(chat_jid, id) DO UPDATE SET
				body = CASE WHEN messages.body = '' AND excluded.body != '' THEN excluded.body ELSE messages.body END,
				caption = CASE WHEN messages.caption = '' AND excluded.caption != '' THEN excluded.caption ELSE messages.caption END,
				media_path = CASE WHEN messages.media_path = '' AND excluded.media_path != '' THEN excluded.media_path ELSE messages.media_path END,
				media_downloaded = CASE WHEN excluded.media_downloaded != 0 THEN 1 ELSE messages.media_downloaded END,
				edited = CASE WHEN excluded.edited != 0 THEN 1 ELSE messages.edited END,
				deleted = CASE WHEN excluded.deleted != 0 THEN 1 ELSE messages.deleted END,
				ack_status = CASE WHEN excluded.ack_status > messages.ack_status THEN excluded.ack_status ELSE messages.ack_status END,
				raw_media_json = CASE WHEN messages.raw_media_json = '' AND excluded.raw_media_json != '' THEN excluded.raw_media_json ELSE messages.raw_media_json END
		`, dstJID, srcJID, dstJID, srcJID); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`DELETE FROM messages WHERE chat_jid = ?`, srcJID); err != nil {
			return 0, err
		}
		_, _ = tx.Exec(`UPDATE messages SET sender_jid = ? WHERE sender_jid = ?`, dstJID, srcJID)
		_, _ = tx.Exec(`UPDATE chats SET last_msg_sender_jid = ? WHERE last_msg_sender_jid = ?`, dstJID, srcJID)
		_, _ = tx.Exec(`UPDATE call_logs SET peer_jid = ? WHERE peer_jid = ?`, dstJID, srcJID)
		_, _ = tx.Exec(`UPDATE statuses SET sender_jid = ? WHERE sender_jid = ?`, dstJID, srcJID)
		_, _ = tx.Exec(`DELETE FROM chats WHERE jid = ?`, srcJID)

		// Refresh destination chat preview from latest merged message if present
		var lastMsg Message
		var fromMeInt, deletedInt int
		err = tx.QueryRow(`
			SELECT id, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption, media_name, deleted
			FROM messages WHERE chat_jid = ? ORDER BY timestamp DESC LIMIT 1
		`, dstJID).Scan(&lastMsg.ID, &lastMsg.SenderJID, &lastMsg.SenderName, &fromMeInt, &lastMsg.Timestamp, &lastMsg.MsgType, &lastMsg.Body, &lastMsg.Caption, &lastMsg.MediaName, &deletedInt)
		if err == nil && lastMsg.ID != "" {
			lastMsg.FromMe = fromMeInt != 0
			lastMsg.Deleted = deletedInt != 0
			preview := messagePreview(lastMsg)
			senderJID := lastMsg.SenderJID
			senderName := lastMsg.SenderName
			if lastMsg.FromMe {
				senderJID = ""
				senderName = ""
			}
			_, _ = tx.Exec(`
				UPDATE chats SET
					last_msg_id = ?,
					last_msg_text = ?,
					last_msg_ts = CASE WHEN ? >= last_msg_ts THEN ? ELSE last_msg_ts END,
					last_msg_from_me = ?,
					last_msg_sender_jid = ?,
					last_msg_sender_name = ?
				WHERE jid = ? AND (? >= last_msg_ts OR last_msg_text = '')
			`, lastMsg.ID, preview, lastMsg.Timestamp, lastMsg.Timestamp, boolToInt(lastMsg.FromMe), senderJID, senderName, dstJID, lastMsg.Timestamp)
		}

		merged++
	}

	// Canonicalize group/broadcast message sender_jid values even when no 1:1 chat existed for that LID
	if len(senderAliases) > 0 {
		updMsgSenderJID, err := tx.Prepare(`UPDATE messages SET sender_jid = ? WHERE sender_jid = ?`)
		if err == nil {
			defer updMsgSenderJID.Close()
		}
		updChatSenderJID, err2 := tx.Prepare(`UPDATE chats SET last_msg_sender_jid = ? WHERE last_msg_sender_jid = ?`)
		if err2 == nil {
			defer updChatSenderJID.Close()
		}
		for src, dst := range senderAliases {
			if updMsgSenderJID != nil {
				_, _ = updMsgSenderJID.Exec(dst, src)
			}
			if updChatSenderJID != nil {
				_, _ = updChatSenderJID.Exec(dst, src)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return merged, nil
}

// ClearUserData deletes all locally cached chats, messages, contacts, statuses, and call logs.
// When clearSettings is true, daemon key-value settings are wiped as well.
func (s *AppStore) ClearUserData(clearSettings bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	tables := []string{"messages", "chats", "contacts", "statuses", "call_logs"}
	if clearSettings {
		tables = append(tables, "settings")
	}
	for _, tbl := range tables {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	_, _ = s.db.Exec(`VACUUM`)
	return nil
}

// === Bulk Contact Sync & Display Name Resolution ===
// Applies synced contacts in a single transaction, resolves best display names, and queries the contact list.
// BulkApplyContactsAndNames upserts contacts and refreshes 1:1 chat/message/call names & phones in one fast transaction.
func (s *AppStore) BulkApplyContactsAndNames(contacts []Contact, jidDisplayNames map[string]string, jidPhones map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	upsertContactStmt, err := tx.Prepare(`
		INSERT INTO contacts (jid, phone, push_name, full_name, business_name, username, avatar_path, about, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			phone = CASE WHEN excluded.phone != '' THEN excluded.phone ELSE contacts.phone END,
			push_name = CASE WHEN excluded.push_name != '' THEN excluded.push_name ELSE contacts.push_name END,
			full_name = CASE WHEN excluded.full_name != '' THEN excluded.full_name ELSE contacts.full_name END,
			business_name = CASE WHEN excluded.business_name != '' THEN excluded.business_name ELSE contacts.business_name END,
			username = CASE WHEN excluded.username != '' THEN excluded.username ELSE contacts.username END,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer upsertContactStmt.Close()

	for _, c := range contacts {
		if c.JID == "" {
			continue
		}
		_, _ = upsertContactStmt.Exec(c.JID, c.Phone, c.PushName, c.FullName, c.BusinessName, c.Username, c.AvatarPath, c.About, now)
	}

	updateChatStmt, err := tx.Prepare(`UPDATE chats SET name = ? WHERE jid = ? AND is_group = 0`)
	if err != nil {
		return err
	}
	defer updateChatStmt.Close()

	updateChatPhoneStmt, err := tx.Prepare(`UPDATE chats SET phone = ? WHERE jid = ? AND is_group = 0`)
	if err != nil {
		return err
	}
	defer updateChatPhoneStmt.Close()

	updateMsgSenderStmt, err := tx.Prepare(`
		UPDATE messages SET sender_name = ?
		WHERE sender_jid = ? AND from_me = 0
		  AND (? NOT LIKE '+%' OR sender_name = '' OR sender_name = sender_jid OR sender_name = 'Kontakt WhatsApp' OR sender_name = 'Grupa WhatsApp' OR sender_name = 'WhatsApp Contact' OR sender_name = 'WhatsApp Group' OR sender_name LIKE '+%')
	`)
	if err != nil {
		return err
	}
	defer updateMsgSenderStmt.Close()

	updateChatLastSenderStmt, err := tx.Prepare(`
		UPDATE chats SET last_msg_sender_name = ?
		WHERE last_msg_sender_jid = ? AND last_msg_from_me = 0
		  AND (? NOT LIKE '+%' OR last_msg_sender_name = '' OR last_msg_sender_name = last_msg_sender_jid OR last_msg_sender_name = 'Kontakt WhatsApp' OR last_msg_sender_name = 'Grupa WhatsApp' OR last_msg_sender_name = 'WhatsApp Contact' OR last_msg_sender_name = 'WhatsApp Group' OR last_msg_sender_name LIKE '+%')
	`)
	if err != nil {
		return err
	}
	defer updateChatLastSenderStmt.Close()

	updateCallStmt, err := tx.Prepare(`UPDATE call_logs SET peer_name = ? WHERE peer_jid = ?`)
	if err != nil {
		return err
	}
	defer updateCallStmt.Close()

	updateCallPhoneStmt, err := tx.Prepare(`UPDATE call_logs SET peer_phone = ? WHERE peer_jid = ?`)
	if err != nil {
		return err
	}
	defer updateCallPhoneStmt.Close()

	for jid, name := range jidDisplayNames {
		if name == "" {
			continue
		}
		_, _ = updateChatStmt.Exec(name, jid)
		_, _ = updateMsgSenderStmt.Exec(name, jid, name)
		_, _ = updateChatLastSenderStmt.Exec(name, jid, name)
		_, _ = updateCallStmt.Exec(name, jid)
	}

	for jid, phone := range jidPhones {
		if phone == "" {
			continue
		}
		_, _ = updateChatPhoneStmt.Exec(phone, jid)
		_, _ = updateCallPhoneStmt.Exec(phone, jid)
	}

	// Clean up stale bogus "+<group_id>" group names & "+<lid>" chat names that have no better mapping
	_, _ = tx.Exec(`
		UPDATE chats SET name = 'Grupa WhatsApp'
		WHERE is_group = 1 AND (
			name = '' OR name = jid OR name = ('+' || substr(jid, 1, instr(jid, '@') - 1))
		)
	`)
	_, _ = tx.Exec(`
		UPDATE chats SET name = 'Kontakt WhatsApp'
		WHERE is_group = 0 AND jid LIKE '%@lid' AND (
			name = '' OR name = jid OR name = ('+' || substr(jid, 1, instr(jid, '@') - 1))
		)
	`)
	_, _ = tx.Exec(`
		UPDATE messages SET sender_name = 'Grupa WhatsApp'
		WHERE sender_jid LIKE '%@g.us' AND (
			sender_name = sender_jid OR sender_name = ('+' || substr(sender_jid, 1, instr(sender_jid, '@') - 1))
		)
	`)
	_, _ = tx.Exec(`
		UPDATE messages SET sender_name = 'Kontakt WhatsApp'
		WHERE sender_jid LIKE '%@lid' AND (
			sender_name = sender_jid OR sender_name = ('+' || substr(sender_jid, 1, instr(sender_jid, '@') - 1))
		)
	`)
	// Clear bogus LID digits mistakenly stored as phone numbers in contacts
	_, _ = tx.Exec(`
		UPDATE contacts SET phone = ''
		WHERE jid LIKE '%@lid' AND phone = substr(jid, 1, instr(jid, '@') - 1)
	`)

	return tx.Commit()
}

func (s *AppStore) ListUnnamedGroupJIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT jid FROM chats
		WHERE is_group = 1 AND (
			name = '' OR name = jid OR name = 'Grupa WhatsApp' OR name = 'WhatsApp Group'
			OR name = ('+' || substr(jid, 1, instr(jid, '@') - 1))
		)
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err == nil && j != "" {
			out = append(out, j)
		}
	}
	return out
}

func (s *AppStore) HasUnnamedGroupChats() bool {
	return len(s.ListUnnamedGroupJIDs()) > 0
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *AppStore) UpsertContact(c Contact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.UpdatedAt == 0 {
		c.UpdatedAt = time.Now().Unix()
	}
	// Never store raw @lid user ID as a phone number
	if strings.HasSuffix(c.JID, "@lid") {
		lidUser := strings.Split(strings.Split(c.JID, "@")[0], ":")[0]
		if c.Phone == lidUser {
			c.Phone = ""
		}
	}
	_, err := s.db.Exec(`
		INSERT INTO contacts (jid, phone, push_name, full_name, business_name, username, avatar_path, about, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			phone = CASE WHEN excluded.phone != '' THEN excluded.phone ELSE contacts.phone END,
			push_name = CASE WHEN excluded.push_name != '' THEN excluded.push_name ELSE contacts.push_name END,
			full_name = CASE WHEN excluded.full_name != '' THEN excluded.full_name ELSE contacts.full_name END,
			business_name = CASE WHEN excluded.business_name != '' THEN excluded.business_name ELSE contacts.business_name END,
			username = CASE WHEN excluded.username != '' THEN excluded.username ELSE contacts.username END,
			avatar_path = CASE WHEN excluded.avatar_path != '' THEN excluded.avatar_path ELSE contacts.avatar_path END,
			about = CASE WHEN excluded.about != '' THEN excluded.about ELSE contacts.about END,
			updated_at = excluded.updated_at
	`, c.JID, c.Phone, c.PushName, c.FullName, c.BusinessName, c.Username, c.AvatarPath, c.About, c.UpdatedAt)
	if err == nil {
		bestName := bestContactName(c)
		if bestName != "" {
			_, _ = s.db.Exec(`
				UPDATE chats SET name = ?
				WHERE jid = ? AND is_group = 0 AND (name = '' OR name = jid OR name = 'Kontakt WhatsApp' OR name = 'WhatsApp Contact' OR name LIKE '+%' OR name GLOB '[0-9]*')
			`, bestName, c.JID)
			_, _ = s.db.Exec(`
				UPDATE messages SET sender_name = ?
				WHERE sender_jid = ? AND from_me = 0
				  AND (? NOT LIKE '+%' OR sender_name = '' OR sender_name = sender_jid OR sender_name = 'Kontakt WhatsApp' OR sender_name = 'Grupa WhatsApp' OR sender_name = 'WhatsApp Contact' OR sender_name = 'WhatsApp Group' OR sender_name LIKE '+%')
			`, bestName, c.JID, bestName)
			_, _ = s.db.Exec(`
				UPDATE chats SET last_msg_sender_name = ?
				WHERE last_msg_sender_jid = ? AND last_msg_from_me = 0
				  AND (? NOT LIKE '+%' OR last_msg_sender_name = '' OR last_msg_sender_name = last_msg_sender_jid OR last_msg_sender_name = 'Kontakt WhatsApp' OR last_msg_sender_name = 'Grupa WhatsApp' OR last_msg_sender_name = 'WhatsApp Contact' OR last_msg_sender_name = 'WhatsApp Group' OR last_msg_sender_name LIKE '+%')
			`, bestName, c.JID, bestName)
		}
		if c.Phone != "" {
			if fp := formatPhoneNumber(c.Phone); fp != "" {
				_, _ = s.db.Exec(`UPDATE chats SET phone = ? WHERE jid = ? AND is_group = 0`, fp, c.JID)
			}
		}
		if c.AvatarPath != "" {
			_, _ = s.db.Exec(`UPDATE chats SET avatar_path = ? WHERE jid = ?`, c.AvatarPath, c.JID)
		}
	}
	return err
}

func bestContactName(c Contact) string {
	if c.FullName != "" {
		return c.FullName
	}
	if c.BusinessName != "" {
		return c.BusinessName
	}
	if c.PushName != "" {
		return c.PushName
	}
	if c.Username != "" {
		return "@" + strings.TrimPrefix(c.Username, "@")
	}
	if c.Phone != "" {
		if fp := formatPhoneNumber(c.Phone); fp != "" {
			return fp
		}
	}
	return ""
}

func (s *AppStore) resolveDisplayNameLocked(jid string) string {
	var fullName, bizName, pushName, username, phone string
	_ = s.db.QueryRow(`
		SELECT COALESCE(full_name,''), COALESCE(business_name,''), COALESCE(push_name,''), COALESCE(username,''), COALESCE(phone,'')
		FROM contacts WHERE jid = ?
	`, jid).Scan(&fullName, &bizName, &pushName, &username, &phone)
	if fullName != "" {
		return fullName
	}
	if bizName != "" {
		return bizName
	}
	if pushName != "" {
		return pushName
	}

	var chatName string
	_ = s.db.QueryRow(`SELECT name FROM chats WHERE jid = ?`, jid).Scan(&chatName)
	if chatName != "" && !isPlaceholderChatName(jid, chatName) && !strings.HasPrefix(chatName, "+") {
		return chatName
	}

	if username != "" {
		return "@" + strings.TrimPrefix(username, "@")
	}
	if phone != "" {
		if fp := formatPhoneNumber(phone); fp != "" {
			return fp
		}
	}
	if chatName != "" && !isPlaceholderChatName(jid, chatName) {
		return chatName
	}

	user := strings.Split(strings.Split(jid, "@")[0], ":")[0]
	if strings.HasSuffix(jid, "@s.whatsapp.net") || strings.HasSuffix(jid, "@c.us") {
		if fp := formatPhoneNumber(user); fp != "" {
			return fp
		}
	}
	if strings.HasSuffix(jid, "@g.us") {
		return "Grupa WhatsApp"
	}
	if strings.HasSuffix(jid, "@lid") {
		return "Kontakt WhatsApp"
	}
	return jid
}

func (s *AppStore) ResolveDisplayName(jid string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveDisplayNameLocked(jid)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s *AppStore) ListContacts(query string) ([]Contact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := "%" + strings.TrimSpace(query) + "%"
	rows, err := s.db.Query(`
		SELECT jid, phone, push_name, full_name, business_name, username, avatar_path, about, updated_at
		FROM contacts
		WHERE jid != ''
		  AND NOT (
		    jid LIKE '%@lid' AND (
		      (phone != '' AND EXISTS (SELECT 1 FROM contacts c2 WHERE c2.jid = contacts.phone || '@s.whatsapp.net'))
		      OR (full_name = '' AND business_name = '' AND push_name = '' AND username = '' AND phone = '')
		    )
		  )
		  AND (full_name LIKE ? OR push_name LIKE ? OR business_name LIKE ? OR username LIKE ? OR phone LIKE ? OR jid LIKE ?)
		ORDER BY COALESCE(NULLIF(full_name,''), NULLIF(business_name,''), NULLIF(push_name,''), NULLIF(username,''), NULLIF(phone,''), jid) COLLATE NOCASE ASC
		LIMIT 300
	`, q, q, q, q, q, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Contact
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.JID, &c.Phone, &c.PushName, &c.FullName, &c.BusinessName, &c.Username, &c.AvatarPath, &c.About, &c.UpdatedAt); err == nil {
			out = append(out, c)
		}
	}
	if out == nil {
		out = []Contact{}
	}
	return out, nil
}

// === Chat Thread Persistence & Unread Counters ===
// Upserts conversation rows, manages archive/pin/mute flags, and aggregates total unread counts.
func (s *AppStore) UpsertChat(c Chat) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.UpdatedAt == 0 {
		c.UpdatedAt = time.Now().Unix()
	}
	if isPlaceholderChatName(c.JID, c.Name) {
		c.Name = ""
	}
	_, err := s.db.Exec(`
		INSERT INTO chats (jid, name, is_group, last_msg_id, last_msg_text, last_msg_ts, last_msg_from_me, unread_count, archived, muted_until, pinned, avatar_path, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			name = CASE
				WHEN excluded.name != '' AND (chats.name = '' OR chats.name = chats.jid OR chats.name = 'Kontakt WhatsApp' OR chats.name = 'Grupa WhatsApp' OR chats.name LIKE '+%' OR excluded.name NOT LIKE '+%') THEN excluded.name
				ELSE chats.name
			END,
			is_group = CASE WHEN excluded.is_group != 0 THEN excluded.is_group ELSE chats.is_group END,
			last_msg_id = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts AND excluded.last_msg_id != '' THEN excluded.last_msg_id ELSE chats.last_msg_id END,
			last_msg_text = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts AND excluded.last_msg_text != '' THEN excluded.last_msg_text ELSE chats.last_msg_text END,
			last_msg_ts = CASE WHEN excluded.last_msg_ts > chats.last_msg_ts THEN excluded.last_msg_ts ELSE chats.last_msg_ts END,
			last_msg_from_me = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_from_me ELSE chats.last_msg_from_me END,
			avatar_path = CASE WHEN excluded.avatar_path != '' THEN excluded.avatar_path ELSE chats.avatar_path END,
			updated_at = excluded.updated_at
	`, c.JID, c.Name, boolToInt(c.IsGroup), c.LastMsgID, c.LastMsgText, c.LastMsgTS, boolToInt(c.LastMsgFromMe),
		c.UnreadCount, boolToInt(c.Archived), c.MutedUntil, boolToInt(c.Pinned), c.AvatarPath, c.UpdatedAt)
	return err
}

func (s *AppStore) IncrementUnread(chatJID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE chats SET unread_count = unread_count + 1, archived = 0 WHERE jid = ?`, chatJID)
	return err
}

func (s *AppStore) ClearUnread(chatJID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE chats SET unread_count = 0 WHERE jid = ?`, chatJID)
	return err
}

func (s *AppStore) SetChatAvatar(chatJID, avatarPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.Exec(`UPDATE chats SET avatar_path = ? WHERE jid = ?`, avatarPath, chatJID)
	_, err := s.db.Exec(`UPDATE contacts SET avatar_path = ? WHERE jid = ?`, avatarPath, chatJID)
	return err
}

func (s *AppStore) SetChatFlags(chatJID string, archived, pinned *bool, mutedUntil *int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if archived != nil {
		if _, err := s.db.Exec(`UPDATE chats SET archived = ? WHERE jid = ?`, boolToInt(*archived), chatJID); err != nil {
			return err
		}
	}
	if pinned != nil {
		if _, err := s.db.Exec(`UPDATE chats SET pinned = ? WHERE jid = ?`, boolToInt(*pinned), chatJID); err != nil {
			return err
		}
	}
	if mutedUntil != nil {
		if _, err := s.db.Exec(`UPDATE chats SET muted_until = ? WHERE jid = ?`, *mutedUntil, chatJID); err != nil {
			return err
		}
	}
	return nil
}

func (s *AppStore) GetChat(chatJID string) (*Chat, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var c Chat
	var isGroup, fromMe, archived, pinned int
	err := s.db.QueryRow(`
		SELECT jid, name, COALESCE(phone,''), is_group, last_msg_id, last_msg_text, last_msg_ts, last_msg_from_me,
		       COALESCE(last_msg_sender_jid,''), COALESCE(last_msg_sender_name,''),
		       unread_count, archived, muted_until, pinned, avatar_path, updated_at
		FROM chats WHERE jid = ?
	`, chatJID).Scan(&c.JID, &c.Name, &c.Phone, &isGroup, &c.LastMsgID, &c.LastMsgText, &c.LastMsgTS, &fromMe,
		&c.LastMsgSenderJID, &c.LastMsgSenderName,
		&c.UnreadCount, &archived, &c.MutedUntil, &pinned, &c.AvatarPath, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.IsGroup = isGroup != 0
	c.LastMsgFromMe = fromMe != 0
	c.Archived = archived != 0
	c.Pinned = pinned != 0
	return &c, nil
}

func (s *AppStore) ListChats(archivedOnly bool, query string) ([]Chat, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := "%" + strings.TrimSpace(query) + "%"
	archVal := 0
	if archivedOnly {
		archVal = 1
	}

	rows, err := s.db.Query(`
		SELECT jid, name, COALESCE(phone,''), is_group, last_msg_id, last_msg_text, last_msg_ts, last_msg_from_me,
		       COALESCE(last_msg_sender_jid,''), COALESCE(last_msg_sender_name,''),
		       unread_count, archived, muted_until, pinned, avatar_path, updated_at
		FROM chats
		WHERE archived = ? AND (name LIKE ? OR phone LIKE ? OR jid LIKE ? OR last_msg_text LIKE ? OR last_msg_sender_name LIKE ?)
		ORDER BY pinned DESC, last_msg_ts DESC, updated_at DESC
		LIMIT 300
	`, archVal, q, q, q, q, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Chat
	for rows.Next() {
		var c Chat
		var isGroup, fromMe, archived, pinned int
		if err := rows.Scan(&c.JID, &c.Name, &c.Phone, &isGroup, &c.LastMsgID, &c.LastMsgText, &c.LastMsgTS, &fromMe,
			&c.LastMsgSenderJID, &c.LastMsgSenderName,
			&c.UnreadCount, &archived, &c.MutedUntil, &pinned, &c.AvatarPath, &c.UpdatedAt); err == nil {
			c.IsGroup = isGroup != 0
			c.LastMsgFromMe = fromMe != 0
			c.Archived = archived != 0
			c.Pinned = pinned != 0
			if isFakeJIDName(c.JID, c.Name) {
				if c.IsGroup {
					c.Name = "Grupa WhatsApp"
				} else if c.Phone != "" {
					c.Name = c.Phone
				} else if strings.HasSuffix(c.JID, "@s.whatsapp.net") || strings.HasSuffix(c.JID, "@c.us") {
					user := strings.Split(c.JID, "@")[0]
					if fp := formatPhoneNumber(user); fp != "" {
						c.Name = fp
					} else {
						c.Name = c.JID
					}
				} else {
					c.Name = "Kontakt WhatsApp"
				}
			}
			out = append(out, c)
		}
	}
	rows.Close()

	// Resolve missing/placeholder group last-message sender names AFTER closing rows (MaxOpenConns=1)
	resolvedSenders := make(map[string]string)
	for i := range out {
		c := &out[i]
		if !c.IsGroup || c.LastMsgFromMe {
			continue
		}
		if c.LastMsgSenderJID != "" && !strings.HasSuffix(c.LastMsgSenderJID, "@g.us") &&
			(c.LastMsgSenderName == "" || isPlaceholderChatName(c.LastMsgSenderJID, c.LastMsgSenderName) || strings.HasPrefix(c.LastMsgSenderName, "+")) {
			cand, cached := resolvedSenders[c.LastMsgSenderJID]
			if !cached {
				cand = s.resolveDisplayNameLocked(c.LastMsgSenderJID)
				resolvedSenders[c.LastMsgSenderJID] = cand
			}
			if chatNameQuality(c.LastMsgSenderJID, cand) > chatNameQuality(c.LastMsgSenderJID, c.LastMsgSenderName) {
				c.LastMsgSenderName = cand
			}
		}
		if isPlaceholderChatName(c.LastMsgSenderJID, c.LastMsgSenderName) {
			c.LastMsgSenderName = ""
		}
	}
	if out == nil {
		out = []Chat{}
	}
	return out, nil
}

func (s *AppStore) TotalUnread() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var total int
	_ = s.db.QueryRow(`SELECT COALESCE(SUM(unread_count), 0) FROM chats WHERE archived = 0`).Scan(&total)
	return total
}

// === Message History, Search & Mutation Queries ===
// Persists messages, generates thread previews, handles edits/deletions/acks/reactions, and searches history.
func (s *AppStore) UpsertMessage(m Message, incrementUnread bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if m.Reactions == nil {
		m.Reactions = []ReactionItem{}
	}
	reactBytes, _ := json.Marshal(m.Reactions)

	var exists int
	_ = s.db.QueryRow(`SELECT 1 FROM messages WHERE chat_jid = ? AND id = ?`, m.ChatJID, m.ID).Scan(&exists)

	_, err := s.db.Exec(`
		INSERT INTO messages (
			id, chat_jid, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption,
			media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
			quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chat_jid, id) DO UPDATE SET
			sender_jid = CASE
				WHEN (messages.sender_jid = '' OR messages.sender_jid LIKE '%@g.us' OR messages.sender_jid LIKE '%@lid')
				     AND excluded.sender_jid != '' AND excluded.sender_jid NOT LIKE '%@g.us' THEN excluded.sender_jid
				ELSE messages.sender_jid
			END,
			sender_name = CASE
				WHEN excluded.sender_name != ''
				     AND excluded.sender_name != 'Kontakt WhatsApp' AND excluded.sender_name != 'Grupa WhatsApp'
				     AND excluded.sender_name != 'WhatsApp Contact' AND excluded.sender_name != 'WhatsApp Group'
				     AND (messages.sender_name = '' OR messages.sender_name = messages.sender_jid
				          OR messages.sender_name = 'Kontakt WhatsApp' OR messages.sender_name = 'Grupa WhatsApp'
				          OR messages.sender_name = 'WhatsApp Contact' OR messages.sender_name = 'WhatsApp Group'
				          OR (messages.sender_name LIKE '+%' AND excluded.sender_name NOT LIKE '+%'))
				THEN excluded.sender_name
				ELSE messages.sender_name
			END,
			body = CASE WHEN excluded.body != '' THEN excluded.body ELSE messages.body END,
			caption = CASE WHEN excluded.caption != '' THEN excluded.caption ELSE messages.caption END,
			media_path = CASE WHEN excluded.media_path != '' THEN excluded.media_path ELSE messages.media_path END,
			media_downloaded = CASE WHEN excluded.media_downloaded != 0 THEN 1 ELSE messages.media_downloaded END,
			edited = CASE WHEN excluded.edited != 0 THEN 1 ELSE messages.edited END,
			deleted = CASE WHEN excluded.deleted != 0 THEN 1 ELSE messages.deleted END,
			ack_status = CASE WHEN excluded.ack_status > messages.ack_status THEN excluded.ack_status ELSE messages.ack_status END,
			raw_media_json = CASE WHEN excluded.raw_media_json != '' THEN excluded.raw_media_json ELSE messages.raw_media_json END
	`, m.ID, m.ChatJID, m.SenderJID, m.SenderName, boolToInt(m.FromMe), m.Timestamp, m.MsgType, m.Body, m.Caption,
		m.MediaPath, m.MediaMime, m.MediaName, m.MediaSize, m.MediaDuration, boolToInt(m.MediaDownloaded),
		m.QuoteID, m.QuoteSender, m.QuoteText, string(reactBytes), boolToInt(m.Edited), boolToInt(m.Deleted), m.AckStatus, m.RawMediaJSON)
	if err != nil {
		return err
	}

	preview := messagePreview(m)
	isGroup := strings.HasSuffix(m.ChatJID, "@g.us")
	chatName := ""
	if !isGroup && !m.FromMe && m.SenderName != "" {
		chatName = m.SenderName
	}

	lastSenderJID := ""
	lastSenderName := ""
	if !m.FromMe {
		lastSenderJID = m.SenderJID
		lastSenderName = m.SenderName
	}

	unreadDelta := 0
	if incrementUnread && exists == 0 && !m.FromMe {
		unreadDelta = 1
	}

	_, err = s.db.Exec(`
		INSERT INTO chats (jid, name, is_group, last_msg_id, last_msg_text, last_msg_ts, last_msg_from_me, last_msg_sender_jid, last_msg_sender_name, unread_count, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			name = CASE WHEN chats.name = '' AND excluded.name != '' THEN excluded.name ELSE chats.name END,
			last_msg_id = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_id ELSE chats.last_msg_id END,
			last_msg_text = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_text ELSE chats.last_msg_text END,
			last_msg_ts = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_ts ELSE chats.last_msg_ts END,
			last_msg_from_me = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_from_me ELSE chats.last_msg_from_me END,
			last_msg_sender_jid = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_sender_jid ELSE chats.last_msg_sender_jid END,
			last_msg_sender_name = CASE WHEN excluded.last_msg_ts >= chats.last_msg_ts THEN excluded.last_msg_sender_name ELSE chats.last_msg_sender_name END,
			unread_count = chats.unread_count + ?,
			archived = CASE WHEN ? > 0 THEN 0 ELSE chats.archived END,
			updated_at = excluded.updated_at
	`, m.ChatJID, chatName, boolToInt(isGroup), m.ID, preview, m.Timestamp, boolToInt(m.FromMe), lastSenderJID, lastSenderName, unreadDelta, time.Now().Unix(), unreadDelta, unreadDelta)
	return err
}

func messagePreview(m Message) string {
	if m.Deleted {
		return trDaemon("msg_deleted")
	}
	switch m.MsgType {
	case "image":
		if m.Caption != "" {
			return "📷 " + m.Caption
		}
		return trDaemon("preview_photo")
	case "video":
		if m.Caption != "" {
			return "🎥 " + m.Caption
		}
		return trDaemon("preview_video")
	case "audio":
		return trDaemon("preview_voice")
	case "document":
		if m.MediaName != "" {
			return "📄 " + m.MediaName
		}
		return trDaemon("preview_document")
	case "sticker":
		return trDaemon("preview_sticker")
	case "location":
		return trDaemon("preview_location")
	case "contact":
		return trDaemon("preview_contact")
	case "poll":
		return "📊 " + m.Body
	default:
		if m.Body != "" {
			return m.Body
		}
		return m.Caption
	}
}

func (s *AppStore) ListMessages(chatJID string, limit int, beforeTS int64) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 || limit > 300 {
		limit = 80
	}

	var rows *sql.Rows
	var err error
	if beforeTS > 0 {
		rows, err = s.db.Query(`
			SELECT id, chat_jid, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption,
			       media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
			       quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
			FROM messages
			WHERE chat_jid = ? AND timestamp < ?
			ORDER BY timestamp DESC
			LIMIT ?
		`, chatJID, beforeTS, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT id, chat_jid, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption,
			       media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
			       quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
			FROM messages
			WHERE chat_jid = ?
			ORDER BY timestamp DESC
			LIMIT ?
		`, chatJID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var desc []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err == nil {
			desc = append(desc, m)
		}
	}
	rows.Close()

	// Resolve missing/placeholder group sender names AFTER closing rows (MaxOpenConns=1)
	if strings.HasSuffix(chatJID, "@g.us") {
		resolvedSenders := make(map[string]string)
		for i := range desc {
			m := &desc[i]
			if m.FromMe || m.SenderJID == "" || strings.HasSuffix(m.SenderJID, "@g.us") {
				continue
			}
			if m.SenderName == "" || isPlaceholderChatName(m.SenderJID, m.SenderName) || strings.HasPrefix(m.SenderName, "+") {
				cand, cached := resolvedSenders[m.SenderJID]
				if !cached {
					cand = s.resolveDisplayNameLocked(m.SenderJID)
					resolvedSenders[m.SenderJID] = cand
				}
				if chatNameQuality(m.SenderJID, cand) > chatNameQuality(m.SenderJID, m.SenderName) {
					m.SenderName = cand
				}
			}
		}
	}
	// Reverse to chronological ascending
	out := make([]Message, len(desc))
	for i := range desc {
		out[i] = desc[len(desc)-1-i]
	}
	return out, nil
}

func (s *AppStore) GetMessage(chatJID, id string) (*Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT id, chat_jid, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption,
		       media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
		       quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
		FROM messages WHERE chat_jid = ? AND id = ? LIMIT 1
	`, chatJID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, sql.ErrNoRows
	}
	m, err := scanMessage(rows)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *AppStore) SearchMessages(query string, limit int) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	q := "%" + strings.TrimSpace(query) + "%"
	rows, err := s.db.Query(`
		SELECT id, chat_jid, sender_jid, sender_name, from_me, timestamp, msg_type, body, caption,
		       media_path, media_mime, media_name, media_size, media_duration, media_downloaded,
		       quote_id, quote_sender, quote_text, reactions_json, edited, deleted, ack_status, raw_media_json
		FROM messages
		WHERE deleted = 0 AND (body LIKE ? OR caption LIKE ? OR media_name LIKE ?)
		ORDER BY timestamp DESC
		LIMIT ?
	`, q, q, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Message
	for rows.Next() {
		if m, err := scanMessage(rows); err == nil {
			out = append(out, m)
		}
	}
	if out == nil {
		out = []Message{}
	}
	return out, nil
}

func scanMessage(rows *sql.Rows) (Message, error) {
	var m Message
	var fromMe, downloaded, edited, deleted int
	var reactJSON string
	err := rows.Scan(
		&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &fromMe, &m.Timestamp, &m.MsgType, &m.Body, &m.Caption,
		&m.MediaPath, &m.MediaMime, &m.MediaName, &m.MediaSize, &m.MediaDuration, &downloaded,
		&m.QuoteID, &m.QuoteSender, &m.QuoteText, &reactJSON, &edited, &deleted, &m.AckStatus, &m.RawMediaJSON,
	)
	if err != nil {
		return m, err
	}
	m.FromMe = fromMe != 0
	m.MediaDownloaded = downloaded != 0
	m.Edited = edited != 0
	m.Deleted = deleted != 0
	_ = json.Unmarshal([]byte(reactJSON), &m.Reactions)
	if m.Reactions == nil {
		m.Reactions = []ReactionItem{}
	}
	return m, nil
}

func (s *AppStore) UpdateMessageAck(chatJID, id string, ack int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if chatJID != "" {
		_, err := s.db.Exec(`UPDATE messages SET ack_status = ? WHERE chat_jid = ? AND id = ? AND ack_status < ?`, ack, chatJID, id, ack)
		return err
	}
	_, err := s.db.Exec(`UPDATE messages SET ack_status = ? WHERE id = ? AND ack_status < ?`, ack, id, ack)
	return err
}

func (s *AppStore) UpdateMessageEdited(chatJID, id, newBody string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET body = ?, edited = 1 WHERE chat_jid = ? AND id = ?`, newBody, chatJID, id)
	if err == nil {
		_, _ = s.db.Exec(`UPDATE chats SET last_msg_text = ? WHERE jid = ? AND last_msg_id = ?`, newBody, chatJID, id)
	}
	return err
}

func (s *AppStore) MarkMessageDeleted(chatJID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET deleted = 1, body = '', caption = '', media_path = '' WHERE chat_jid = ? AND id = ?`, chatJID, id)
	if err == nil {
		_, _ = s.db.Exec(`UPDATE chats SET last_msg_text = ? WHERE jid = ? AND last_msg_id = ?`, trDaemon("msg_deleted"), chatJID, id)
	}
	return err
}

func (s *AppStore) UpdateMessageMediaPath(chatJID, id, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE messages SET media_path = ?, media_downloaded = 1 WHERE chat_jid = ? AND id = ?`, path, chatJID, id)
	return err
}

func (s *AppStore) UpsertReaction(chatJID, msgID, sender, emoji string) ([]ReactionItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var reactJSON string
	err := s.db.QueryRow(`SELECT reactions_json FROM messages WHERE chat_jid = ? AND id = ?`, chatJID, msgID).Scan(&reactJSON)
	if err != nil {
		return nil, err
	}
	var items []ReactionItem
	_ = json.Unmarshal([]byte(reactJSON), &items)
	out := make([]ReactionItem, 0, len(items)+1)
	for _, it := range items {
		if it.Sender != sender {
			out = append(out, it)
		}
	}
	if emoji != "" {
		out = append(out, ReactionItem{Sender: sender, Emoji: emoji})
	}
	b, _ := json.Marshal(out)
	_, err = s.db.Exec(`UPDATE messages SET reactions_json = ? WHERE chat_jid = ? AND id = ?`, string(b), chatJID, msgID)
	return out, err
}

func (s *AppStore) UnreadIncomingMessageIDs(chatJID string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.Query(`
		SELECT id FROM messages
		WHERE chat_jid = ? AND from_me = 0 AND ack_status < 3
		ORDER BY timestamp DESC LIMIT 50
	`, chatJID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *AppStore) MarkIncomingReadLocally(chatJID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.Exec(`UPDATE messages SET ack_status = 3 WHERE chat_jid = ? AND from_me = 0 AND ack_status < 3`, chatJID)
	_, _ = s.db.Exec(`UPDATE chats SET unread_count = 0 WHERE jid = ?`, chatJID)
}

// === Statuses & VoIP Call Log Persistence ===
// Stores 24-hour WhatsApp statuses with viewed tracking and records incoming/outgoing VoIP call history.
func (s *AppStore) UpsertStatus(st StatusItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`
		INSERT INTO statuses (id, sender_jid, sender_name, timestamp, msg_type, body, caption, media_path, media_mime, bg_color, viewed)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			media_path = CASE WHEN excluded.media_path != '' THEN excluded.media_path ELSE statuses.media_path END,
			viewed = CASE WHEN excluded.viewed != 0 THEN 1 ELSE statuses.viewed END
	`, st.ID, st.SenderJID, st.SenderName, st.Timestamp, st.MsgType, st.Body, st.Caption, st.MediaPath, st.MediaMime, st.BgColor, boolToInt(st.Viewed))
	return err
}

func (s *AppStore) ListStatuses() ([]StatusItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	rows, err := s.db.Query(`
		SELECT id, sender_jid, sender_name, timestamp, msg_type, body, caption, media_path, media_mime, bg_color, viewed
		FROM statuses
		WHERE timestamp >= ?
		ORDER BY timestamp DESC
		LIMIT 200
	`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatusItem
	for rows.Next() {
		var st StatusItem
		var viewed int
		if err := rows.Scan(&st.ID, &st.SenderJID, &st.SenderName, &st.Timestamp, &st.MsgType, &st.Body, &st.Caption, &st.MediaPath, &st.MediaMime, &st.BgColor, &viewed); err == nil {
			st.Viewed = viewed != 0
			out = append(out, st)
		}
	}
	if out == nil {
		out = []StatusItem{}
	}
	return out, nil
}

func (s *AppStore) MarkStatusViewed(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE statuses SET viewed = 1 WHERE id = ?`, id)
	return err
}

func (s *AppStore) UpsertCallLog(cl CallLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`
		INSERT INTO call_logs (id, peer_jid, peer_name, peer_phone, direction, is_video, is_group, status, started_at, answered_at, ended_at, duration_sec)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			peer_name = CASE WHEN excluded.peer_name != '' THEN excluded.peer_name ELSE call_logs.peer_name END,
			peer_phone = CASE WHEN excluded.peer_phone != '' THEN excluded.peer_phone ELSE call_logs.peer_phone END,
			is_video = CASE WHEN excluded.is_video != 0 THEN 1 ELSE call_logs.is_video END,
			status = excluded.status,
			answered_at = CASE WHEN excluded.answered_at > 0 THEN excluded.answered_at ELSE call_logs.answered_at END,
			ended_at = CASE WHEN excluded.ended_at > 0 THEN excluded.ended_at ELSE call_logs.ended_at END,
			duration_sec = CASE WHEN excluded.duration_sec > 0 THEN excluded.duration_sec ELSE call_logs.duration_sec END
	`, cl.ID, cl.PeerJID, cl.PeerName, cl.PeerPhone, cl.Direction, boolToInt(cl.IsVideo), boolToInt(cl.IsGroup), cl.Status,
		cl.StartedAt, cl.AnsweredAt, cl.EndedAt, cl.DurationSec)
	return err
}

func (s *AppStore) ListCallLogs(limit int) ([]CallLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, peer_jid, peer_name, COALESCE(peer_phone,''), direction, is_video, is_group, status, started_at, answered_at, ended_at, duration_sec
		FROM call_logs
		ORDER BY started_at DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CallLog
	for rows.Next() {
		var cl CallLog
		var isVideo, isGroup int
		if err := rows.Scan(&cl.ID, &cl.PeerJID, &cl.PeerName, &cl.PeerPhone, &cl.Direction, &isVideo, &isGroup, &cl.Status,
			&cl.StartedAt, &cl.AnsweredAt, &cl.EndedAt, &cl.DurationSec); err == nil {
			cl.IsVideo = isVideo != 0
			cl.IsGroup = isGroup != 0
			out = append(out, cl)
		}
	}
	if out == nil {
		out = []CallLog{}
	}
	return out, nil
}
