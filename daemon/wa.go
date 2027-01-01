package main

// wa.go - WhatsApp multi-device session manager built on hypermeow/whatsmeow handling pairing, sync, messaging, media, and presence.

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waCompanionReg"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waWeb"
	wastore "github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/store/sqlstore"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	waLog "github.com/polymorfa/hypermeow/util/log"
	"github.com/skip2/go-qrcode"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

// === Connection State, Media Metadata & WAManager Struct ===
// Defines serializable session state, downloadable media metadata, and the core WAManager fields.
type StoredMediaMeta struct {
	Type          string `json:"type"`
	URL           string `json:"url"`
	DirectPath    string `json:"direct_path"`
	MediaKey      []byte `json:"media_key"`
	FileEncSHA256 []byte `json:"file_enc_sha256"`
	FileSHA256    []byte `json:"file_sha256"`
	FileLength    uint64 `json:"file_length"`
	MimeType      string `json:"mime_type"`
}

type ConnectionState struct {
	Paired       bool   `json:"paired"`
	Connected    bool   `json:"connected"`
	SelfJID      string `json:"self_jid"`
	SelfName     string `json:"self_name"`
	QRCode       string `json:"qr_code"`
	PairingCode  string `json:"pairing_code"`
	StatusText   string `json:"status_text"`
	TotalUnread  int    `json:"total_unread"`
	LastError    string `json:"last_error"`
	VoIPEnabled  bool   `json:"voip_enabled"`
	AppActive    bool   `json:"app_active"`
	ClientLocale string `json:"client_locale"`
}

type WAManager struct {
	dataDir  string
	store    *AppStore
	hub      *EventHub
	notifier *Notifier

	sqlDB     *sql.DB
	container *sqlstore.Container
	cli       *whatsmeow.Client
	voip      *VoIPManager

	mu            sync.RWMutex
	connected     bool
	appActive     bool
	qrCode        string
	pairingCode   string
	statusText    string
	lastError     string
	typingMap     map[string]map[string]string // chatJID -> senderJID -> "composing"/"recording"
	presenceMap   map[string]map[string]any    // jid -> {online, last_seen}
	lastTypingOut map[string]time.Time         // chatJID -> last composing sent
	lastGroupSync time.Time
	lidToPN       map[string]string // lid user -> phone digits
	pnToLID       map[string]string // phone digits -> lid user
	avatarFetch   sync.Map          // jid -> bool
	avatarQueue   chan string
	rootCtx       context.Context
}

// === Client Identity, Logging & Manager Initialization ===
// Configures Chrome/Linux companion properties, adapts whatsmeow logging, and initializes SQLite plus VoIP hooks.
func configureClientIdentity() {
	// Present as a standard Chrome on Linux Linked Device instead of default "whatsmeow 0.1.0"
	wastore.DeviceProps.Os = proto.String("Linux")
	wastore.DeviceProps.PlatformType = waCompanionReg.DeviceProps_CHROME.Enum()
	wastore.DeviceProps.Version = &waCompanionReg.DeviceProps_AppVersion{
		Primary:   proto.Uint32(131),
		Secondary: proto.Uint32(0),
		Tertiary:  proto.Uint32(0),
	}
	if wastore.BaseClientPayload != nil && wastore.BaseClientPayload.UserAgent != nil {
		lang, country, _ := DetectSystemLocale()
		wastore.BaseClientPayload.UserAgent.OsVersion = proto.String("6.1")
		wastore.BaseClientPayload.UserAgent.LocaleLanguageIso6391 = proto.String(lang)
		wastore.BaseClientPayload.UserAgent.LocaleCountryIso31661Alpha2 = proto.String(country)
	}
}

// stdWaLogger routes whatsmeow/hypermeow logs through Go's standard log package
// (which tees to both stderr/journald and daemon.log).
type stdWaLogger struct {
	module   string
	minLevel int
}

func newStdWaLogger(module string, minLevel int) waLog.Logger {
	return &stdWaLogger{module: module, minLevel: minLevel}
}

func (l *stdWaLogger) output(level int, tag, msg string, args ...any) {
	if level < l.minLevel {
		return
	}
	log.Printf("[%s %s] "+msg, append([]any{l.module, tag}, args...)...)
}

func (l *stdWaLogger) Errorf(msg string, args ...any) { l.output(3, "ERROR", msg, args...) }
func (l *stdWaLogger) Warnf(msg string, args ...any)  { l.output(2, "WARN", msg, args...) }
func (l *stdWaLogger) Infof(msg string, args ...any)  { l.output(1, "INFO", msg, args...) }
func (l *stdWaLogger) Debugf(msg string, args ...any) { l.output(0, "DEBUG", msg, args...) }
func (l *stdWaLogger) Sub(module string) waLog.Logger {
	return &stdWaLogger{module: l.module + "/" + module, minLevel: l.minLevel}
}

func NewWAManager(ctx context.Context, dataDir string, appStore *AppStore, hub *EventHub, notifier *Notifier, logWriter io.Writer) (*WAManager, error) {
	configureClientIdentity()
	// Recover faster from Sailfish OS sleep/suspend half-open WebSocket drops
	whatsmeow.KeepAliveMaxFailTime = 45 * time.Second

	waDBPath := filepath.Join(dataDir, "whatsmeow.db")
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", waDBPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open whatsmeow sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)

	logger := newStdWaLogger("WA", 2) // WARN & ERROR
	container := sqlstore.NewWithDB(sqlDB, "sqlite3", logger)
	if err := container.Upgrade(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("upgrade whatsmeow db: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("get first device: %w", err)
	}

	cli := whatsmeow.NewClient(deviceStore, logger)
	cli.EnableAutoReconnect = true
	cli.AutoTrustIdentity = true

	m := &WAManager{
		dataDir:       dataDir,
		store:         appStore,
		hub:           hub,
		notifier:      notifier,
		sqlDB:         sqlDB,
		container:     container,
		cli:           cli,
		statusText:    "initializing",
		typingMap:     make(map[string]map[string]string),
		presenceMap:   make(map[string]map[string]any),
		lastTypingOut: make(map[string]time.Time),
		lidToPN:       make(map[string]string),
		pnToLID:       make(map[string]string),
		avatarQueue:   make(chan string, 64),
		rootCtx:       ctx,
	}

	// Load existing LID->PN & contact name mappings synchronously at boot so names/phones are ready immediately
	m.RefreshContactNamesFromLocalDB()

	// Single rate-limited avatar worker (max 1 fetch every 4.5s) to avoid IQ bursts
	go m.avatarWorker(ctx)

	// IMPORTANT: Initialize meowcaller VoIP manager BEFORE Connect() so call hooks install cleanly!
	m.voip = NewVoIPManager(m, appStore, hub, notifier, dataDir, logWriter)

	cli.AddEventHandler(m.handleEvent)
	return m, nil
}

func (m *WAManager) Close() {
	if m.voip != nil {
		m.voip.Shutdown()
	}
	if m.cli != nil {
		m.cli.Disconnect()
	}
	if m.sqlDB != nil {
		_ = m.sqlDB.Close()
	}
}

// === Session State, Pairing, Reconnect & Logout ===
// Manages WhatsApp Web version checks, QR/phone-code linked-device pairing, foreground presence, and unlinking.
func (m *WAManager) State() ConnectionState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	paired := m.cli != nil && m.cli.Store != nil && m.cli.Store.ID != nil
	selfJID := ""
	selfName := ""
	if paired {
		selfJID = m.cli.Store.ID.ToNonAD().String()
		selfName = m.cli.Store.PushName
	}
	_, _, bcp47 := DetectSystemLocale()
	voipEnabled := false
	if m.voip != nil {
		voipEnabled = m.voip.IsEnabled()
	}
	return ConnectionState{
		Paired:       paired,
		Connected:    m.connected,
		SelfJID:      selfJID,
		SelfName:     selfName,
		QRCode:       m.qrCode,
		PairingCode:  m.pairingCode,
		StatusText:   m.statusText,
		TotalUnread:  m.store.TotalUnread(),
		LastError:    m.lastError,
		VoIPEnabled:  voipEnabled,
		AppActive:    m.appActive,
		ClientLocale: bcp47,
	}
}

func (m *WAManager) SetAppActive(ctx context.Context, active bool) {
	m.mu.Lock()
	prev := m.appActive
	m.appActive = active
	connected := m.connected
	m.mu.Unlock()

	if prev == active || !connected || m.cli == nil || !m.cli.IsConnected() {
		return
	}
	if active {
		_ = m.cli.SendPresence(ctx, types.PresenceAvailable)
	} else {
		_ = m.cli.SendPresence(ctx, types.PresenceUnavailable)
	}
	m.emitState()
}

func (m *WAManager) emitState() {
	m.hub.Publish("state", m.State())
}

func (m *WAManager) setStatus(status, errMsg string) {
	m.mu.Lock()
	m.statusText = status
	m.lastError = errMsg
	m.mu.Unlock()
	m.emitState()
}

func (m *WAManager) refreshWAVersion(ctx context.Context) {
	vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ver, err := whatsmeow.GetLatestVersion(vctx, nil)
	if err != nil {
		log.Printf("[wa] failed to fetch latest WA web version (keeping %s): %v", wastore.GetWAVersion().String(), err)
		return
	}
	wastore.SetWAVersion(*ver)
	log.Printf("[wa] updated WhatsApp Web version to %s", ver.String())
}

func (m *WAManager) Start(ctx context.Context) {
	m.refreshWAVersion(ctx)
	if m.cli.Store.ID == nil {
		m.StartQRLogin(ctx)
		return
	}
	m.setStatus("connecting", "")
	if err := m.cli.Connect(); err != nil {
		log.Printf("[wa] connect error: %v", err)
		m.setStatus("error", err.Error())
		return
	}
}

func (m *WAManager) StartQRLogin(ctx context.Context) {
	if m.cli.Store.ID != nil {
		return
	}
	m.cli.Disconnect()
	qrChan, err := m.cli.GetQRChannel(ctx)
	if err != nil {
		log.Printf("[wa] get qr channel: %v", err)
		m.setStatus("qr_error", err.Error())
		return
	}
	m.setStatus("waiting_qr", "")
	if err := m.cli.Connect(); err != nil {
		log.Printf("[wa] connect for qr: %v", err)
		m.setStatus("error", err.Error())
		return
	}
	go func() {
		for evt := range qrChan {
			switch evt.Event {
			case "code":
				m.mu.Lock()
				m.qrCode = evt.Code
				m.statusText = "qr_ready"
				m.lastError = ""
				m.mu.Unlock()
				m.hub.Publish("qr", map[string]any{"code": evt.Code, "ts": time.Now().Unix()})
				m.emitState()
			case "success":
				m.mu.Lock()
				m.qrCode = ""
				m.pairingCode = ""
				m.statusText = "paired"
				m.mu.Unlock()
				m.emitState()
			case "timeout":
				m.mu.Lock()
				m.qrCode = ""
				m.statusText = "qr_timeout"
				m.mu.Unlock()
				m.emitState()
			default:
				log.Printf("[wa] qr event: %s", evt.Event)
			}
		}
	}()
}

func (m *WAManager) RequestPairingCode(ctx context.Context, phone string) (string, error) {
	clean := cleanPhoneDigits(phone)
	if len(clean) < 7 {
		return "", errors.New("podaj pełny numer z kierunkowym kraju (np. 48600123456)")
	}
	if m.cli.Store.ID != nil {
		return "", errors.New("urządzenie jest już sparowane")
	}
	if !m.cli.IsConnected() {
		if err := m.cli.Connect(); err != nil {
			return "", err
		}
		time.Sleep(1200 * time.Millisecond)
	}
	code, err := m.cli.PairPhone(ctx, clean, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.pairingCode = code
	m.statusText = "pairing_code_ready"
	m.lastError = ""
	m.mu.Unlock()
	m.emitState()
	return code, nil
}

func (m *WAManager) QRImagePNG() ([]byte, error) {
	m.mu.RLock()
	code := m.qrCode
	m.mu.RUnlock()
	if code == "" {
		return nil, errors.New("brak aktywnego kodu QR")
	}
	return qrcode.Encode(code, qrcode.Medium, 384)
}

func (m *WAManager) Logout(ctx context.Context) error {
	return m.wipeLocalSessionAndData(ctx, false)
}

func (m *WAManager) ResetAllData(ctx context.Context) error {
	return m.wipeLocalSessionAndData(ctx, true)
}

func clearDirContents(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
}

func (m *WAManager) wipeLocalSessionAndData(ctx context.Context, clearSettings bool) error {
	if m.voip != nil && m.voip.Snapshot().Active {
		_ = m.voip.Hangup()
	}

	if m.cli != nil {
		if m.cli.Store != nil && m.cli.Store.ID != nil {
			logoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := m.cli.Logout(logoutCtx)
			cancel()
			if err != nil {
				log.Printf("[wa] logout warning: %v", err)
				_ = m.cli.Store.Delete(ctx)
			}
		}
		m.cli.Disconnect()
	}

	// Purge all residual whatsmeow session, LID map, and privacy token tables and rebuild container cache.
	if m.sqlDB != nil {
		for _, stmt := range []string{
			`DELETE FROM whatsmeow_device`,
			`DELETE FROM whatsmeow_lid_map`,
			`DELETE FROM whatsmeow_privacy_tokens`,
			`PRAGMA wal_checkpoint(TRUNCATE)`,
		} {
			_, _ = m.sqlDB.Exec(stmt)
		}
		m.container = sqlstore.NewWithDB(m.sqlDB, "sqlite3", newStdWaLogger("WA", 2))
	}

	if m.store != nil {
		if err := m.store.ClearUserData(clearSettings); err != nil {
			log.Printf("[wa] clear app store warning: %v", err)
		}
	}

	if m.dataDir != "" {
		clearDirContents(filepath.Join(m.dataDir, "media"))
		clearDirContents(filepath.Join(m.dataDir, "avatars"))
		clearDirContents(filepath.Join(m.dataDir, "tmp"))
	}

	m.mu.Lock()
	m.connected = false
	m.qrCode = ""
	m.pairingCode = ""
	m.statusText = "logged_out"
	m.lastError = ""
	m.typingMap = make(map[string]map[string]string)
	m.presenceMap = make(map[string]map[string]any)
	m.lastTypingOut = make(map[string]time.Time)
	m.lidToPN = make(map[string]string)
	m.pnToLID = make(map[string]string)
	m.lastGroupSync = time.Time{}
	m.mu.Unlock()

	m.avatarFetch.Range(func(k, _ any) bool {
		m.avatarFetch.Delete(k)
		return true
	})
	if m.avatarQueue != nil {
	drainAvatars:
		for {
			select {
			case <-m.avatarQueue:
			default:
				break drainAvatars
			}
		}
	}

	if clearSettings && m.voip != nil {
		m.voip.SetEnabled(true)
	}

	// Reinitialize fresh device store for immediate re-pairing
	if m.cli != nil && m.container != nil {
		dev, err := m.container.GetFirstDevice(ctx)
		if err == nil && dev != nil {
			m.cli.Store = dev
		}
	}

	if m.hub != nil {
		m.hub.Publish("chat_updated", map[string]any{"reset": true})
		m.hub.Publish("status_updated", map[string]any{"reset": true})
		m.hub.Publish("call_log_updated", map[string]any{"reset": true})
	}
	m.emitState()

	if m.cli != nil && m.cli.Store != nil && m.cli.Store.ID == nil && m.rootCtx != nil {
		go m.StartQRLogin(m.rootCtx)
	}
	return nil
}

func (m *WAManager) Reconnect() error {
	if m.cli == nil {
		return errors.New("client not initialized")
	}
	m.cli.EnableAutoReconnect = true
	m.cli.Disconnect()
	if m.cli.Store.ID == nil {
		go m.StartQRLogin(m.rootCtx)
		return nil
	}
	return m.cli.Connect()
}

// === WhatsApp Event Dispatcher ===
// Processes connection lifecycle, contact updates, group changes, history sync, messages, receipts, and presence events.
func (m *WAManager) handleEvent(raw any) {
	switch evt := raw.(type) {
	case *events.Connected:
		log.Printf("[wa] connected")
		m.mu.Lock()
		m.connected = true
		m.statusText = "connected"
		m.lastError = ""
		appActive := m.appActive
		m.mu.Unlock()
		// Only announce online when the UI is actually open in the foreground
		if appActive {
			_ = m.cli.SendPresence(m.rootCtx, types.PresenceAvailable)
		} else {
			_ = m.cli.SendPresence(m.rootCtx, types.PresenceUnavailable)
		}
		m.emitState()
		go m.SyncContactsAndGroups(m.rootCtx, false)

	case *events.StreamReplaced:
		log.Printf("[wa] stream replaced by another session; pausing auto-reconnect")
		m.cli.EnableAutoReconnect = false
		m.mu.Lock()
		m.connected = false
		m.statusText = "stream_replaced"
		m.lastError = trDaemon("stream_replaced")
		m.mu.Unlock()
		m.emitState()

	case *events.Disconnected:
		log.Printf("[wa] disconnected")
		m.mu.Lock()
		m.connected = false
		m.statusText = "disconnected"
		m.mu.Unlock()
		m.emitState()

	case *events.KeepAliveTimeout:
		log.Printf("[wa] keepalive timeout (count=%d, last_ok=%s)", evt.ErrorCount, evt.LastSuccess.Format("15:04:05"))
		if evt.ErrorCount >= 2 && m.cli != nil && m.cli.EnableAutoReconnect {
			log.Printf("[wa] forcing reconnect after %d keepalive timeouts", evt.ErrorCount)
			go func() {
				_ = m.Reconnect()
			}()
		}

	case *events.LoggedOut:
		log.Printf("[wa] logged out: %v", evt.Reason)
		m.mu.Lock()
		m.connected = false
		m.statusText = "logged_out"
		m.lastError = evt.Reason.String()
		m.mu.Unlock()
		m.emitState()

	case *events.ClientOutdated:
		log.Printf("[wa] client outdated, refreshing WA Web version and reconnecting...")
		go func() {
			m.refreshWAVersion(m.rootCtx)
			_ = m.Reconnect()
		}()

	case *events.PairSuccess:
		log.Printf("[wa] pair success: %s", evt.ID.String())
		m.mu.Lock()
		m.qrCode = ""
		m.pairingCode = ""
		m.statusText = "connected"
		m.mu.Unlock()
		m.emitState()

	case *events.PushName:
		jid := m.canonicalizeParsedJID(evt.JID).String()
		_ = m.store.UpsertContact(Contact{
			JID:      jid,
			Phone:    m.phoneDigitsForJID(evt.JID),
			PushName: evt.NewPushName,
		})
		go m.RefreshContactNamesFromLocalDB()

	case *events.Contact:
		jid := m.canonicalizeParsedJID(evt.JID).String()
		if evt.Action != nil {
			_ = m.store.UpsertContact(Contact{
				JID:      jid,
				Phone:    m.phoneDigitsForJID(evt.JID),
				FullName: evt.Action.GetFullName(),
			})
		}
		go m.RefreshContactNamesFromLocalDB()

	case *events.AppStateSyncComplete:
		go m.RefreshContactNamesFromLocalDB()

	case *events.JoinedGroup:
		jid := evt.JID.String()
		learned := m.ingestGroupParticipants(evt.Participants)
		name := strings.TrimSpace(evt.Name)
		if name == "" {
			name = m.formatGroupFallbackName(evt.Participants)
		}
		_ = m.store.UpsertChat(Chat{
			JID:     jid,
			Name:    name,
			IsGroup: true,
		})
		if learned {
			go m.RefreshContactNamesFromLocalDB()
		}
		m.hub.Publish("chat_updated", map[string]any{"jid": jid})

	case *events.GroupInfo:
		jid := evt.JID.String()
		if evt.Name != nil {
			_ = m.store.UpsertChat(Chat{
				JID:     jid,
				Name:    evt.Name.Name,
				IsGroup: true,
			})
			m.hub.Publish("chat_updated", map[string]any{"jid": jid})
		}

	case *events.HistorySync:
		go m.handleHistorySync(evt)

	case *events.Message:
		go m.handleIncomingMessage(evt)

	case *events.Receipt:
		m.handleReceipt(evt)

	case *events.ChatPresence:
		m.handleChatPresence(evt)

	case *events.Presence:
		jid := m.canonicalizeParsedJID(evt.From).String()
		p := map[string]any{
			"jid":       jid,
			"online":    !evt.Unavailable,
			"last_seen": evt.LastSeen.Unix(),
		}
		m.mu.Lock()
		m.presenceMap[jid] = p
		m.mu.Unlock()
		m.hub.Publish("presence", p)
	}
}

// === Contact Name Resolution, LID Mapping & Group Sync ===
// Maps WhatsApp LIDs to phone numbers from local SQLite, canonicalizes JIDs, and rate-limits group title queries.
func (m *WAManager) recordLIDPair(lidRaw, pnRaw string, persist bool) bool {
	lid := strings.TrimSpace(lidRaw)
	if at := strings.IndexByte(lid, '@'); at >= 0 {
		lid = lid[:at]
	}
	if colon := strings.IndexByte(lid, ':'); colon >= 0 {
		lid = lid[:colon]
	}
	pn := cleanPhoneDigits(strings.Split(strings.Split(strings.TrimSpace(pnRaw), "@")[0], ":")[0])
	if lid == "" || len(pn) < 7 || len(pn) > 15 || lid == pn {
		return false
	}

	m.mu.Lock()
	existing := m.lidToPN[lid]
	m.lidToPN[lid] = pn
	m.pnToLID[pn] = lid
	m.mu.Unlock()

	if existing == pn {
		return false
	}
	if persist && m.cli != nil && m.cli.Store != nil && m.cli.Store.LIDs != nil && m.rootCtx != nil {
		_ = m.cli.Store.LIDs.PutLIDMapping(
			m.rootCtx,
			types.NewJID(lid, types.HiddenUserServer),
			types.NewJID(pn, types.DefaultUserServer),
		)
	}
	return true
}

func (m *WAManager) recordMessageSourceLID(src types.MessageSource) {
	learned := make(map[string]string)
	addPair := func(lidJID, pnJID types.JID) {
		if lidJID.Server != types.HiddenUserServer {
			return
		}
		if pnJID.Server != types.DefaultUserServer && pnJID.Server != types.LegacyUserServer {
			return
		}
		if m.recordLIDPair(lidJID.User, pnJID.User, true) {
			if digits := cleanPhoneDigits(pnJID.User); digits != "" {
				learned[lidJID.ToNonAD().String()] = digits + "@s.whatsapp.net"
			}
		}
	}

	if !src.IsGroup {
		if src.Chat.Server == types.HiddenUserServer {
			if !src.IsFromMe {
				addPair(src.Chat, src.SenderAlt)
			} else {
				addPair(src.Chat, src.RecipientAlt)
			}
		} else if src.Chat.Server == types.DefaultUserServer || src.Chat.Server == types.LegacyUserServer {
			if !src.IsFromMe {
				addPair(src.SenderAlt, src.Chat)
			} else {
				addPair(src.RecipientAlt, src.Chat)
			}
		}
	}
	addPair(src.Sender, src.SenderAlt)
	addPair(src.SenderAlt, src.Sender)

	if len(learned) > 0 && m.store != nil {
		if merged, err := m.store.MergeDuplicateChats(learned); err == nil && merged > 0 {
			log.Printf("[wa] merged %d duplicate conversation(s) after learning LID mapping", merged)
			if m.hub != nil {
				m.hub.Publish("chat_updated", map[string]any{"deduplicated": true})
			}
		}
	}
}

func (m *WAManager) canonicalizeParsedJID(jid types.JID) types.JID {
	if jid.IsEmpty() {
		return jid
	}
	jid = jid.ToNonAD()
	if jid.Server == types.LegacyUserServer {
		jid.Server = types.DefaultUserServer
	}
	if jid.Server == types.HiddenUserServer {
		m.mu.RLock()
		pn := m.lidToPN[jid.User]
		m.mu.RUnlock()
		if pn == "" && m.cli != nil && m.cli.Store != nil && m.cli.Store.LIDs != nil && m.rootCtx != nil {
			if resolved, err := m.cli.Store.LIDs.GetPNForLID(m.rootCtx, jid); err == nil && !resolved.IsEmpty() && resolved.User != "" {
				pn = cleanPhoneDigits(resolved.User)
				if pn != "" {
					m.mu.Lock()
					m.lidToPN[jid.User] = pn
					m.pnToLID[pn] = jid.User
					m.mu.Unlock()
				}
			}
		}
		if digits := cleanPhoneDigits(pn); len(digits) >= 7 && len(digits) <= 15 {
			return types.NewJID(digits, types.DefaultUserServer)
		}
	}
	return jid
}

func (m *WAManager) CanonicalChatJID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if jid, err := types.ParseJID(s); err == nil && !jid.IsEmpty() {
		return m.canonicalizeParsedJID(jid).String()
	}
	return NormalizeLegacyJID(s)
}

func (m *WAManager) phoneDigitsForJID(jid types.JID) string {
	switch jid.Server {
	case types.DefaultUserServer, types.LegacyUserServer:
		return cleanPhoneDigits(jid.User)
	case types.HiddenUserServer:
		m.mu.RLock()
		pn := m.lidToPN[jid.User]
		m.mu.RUnlock()
		return cleanPhoneDigits(pn)
	default:
		return ""
	}
}

func (m *WAManager) resolvePhoneForJID(jidStr string) string {
	if jidStr == "" || strings.HasSuffix(jidStr, "@g.us") || strings.HasSuffix(jidStr, "@broadcast") {
		return ""
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return ""
	}
	digits := m.phoneDigitsForJID(jid)
	if digits == "" {
		return ""
	}
	return formatPhoneNumber(digits)
}

func (m *WAManager) RefreshContactNamesFromLocalDB() {
	if m.sqlDB == nil {
		return
	}

	lidToPN := make(map[string]string)
	pnToLID := make(map[string]string)
	// Preserve any in-memory LID<->PN pairs learned from HistorySync or group metadata
	m.mu.RLock()
	for lid, pn := range m.lidToPN {
		lidToPN[lid] = pn
		pnToLID[pn] = lid
	}
	m.mu.RUnlock()

	if rows, err := m.sqlDB.Query(`SELECT lid, pn FROM whatsmeow_lid_map`); err == nil {
		for rows.Next() {
			var lid, pn string
			if err := rows.Scan(&lid, &pn); err == nil && lid != "" && pn != "" {
				lidToPN[lid] = pn
				pnToLID[pn] = lid
			}
		}
		rows.Close()
	}

	m.mu.Lock()
	m.lidToPN = lidToPN
	m.pnToLID = pnToLID
	m.mu.Unlock()

	type wmContact struct {
		jid           string
		firstName     string
		fullName      string
		pushName      string
		businessName  string
		redactedPhone string
		username      string
	}

	byJID := make(map[string]wmContact)
	if rows, err := m.sqlDB.Query(`SELECT their_jid, COALESCE(first_name,''), COALESCE(full_name,''), COALESCE(push_name,''), COALESCE(business_name,''), COALESCE(redacted_phone,''), COALESCE(username,'') FROM whatsmeow_contacts`); err == nil {
		for rows.Next() {
			var wc wmContact
			if err := rows.Scan(&wc.jid, &wc.firstName, &wc.fullName, &wc.pushName, &wc.businessName, &wc.redactedPhone, &wc.username); err == nil && wc.jid != "" {
				byJID[wc.jid] = wc
			}
		}
		rows.Close()
	}

	pickRealName := func(wc wmContact) string {
		if wc.fullName != "" {
			return wc.fullName
		}
		if wc.firstName != "" {
			return wc.firstName
		}
		if wc.businessName != "" {
			return wc.businessName
		}
		if wc.pushName != "" {
			return wc.pushName
		}
		if wc.username != "" {
			return "@" + strings.TrimPrefix(wc.username, "@")
		}
		return ""
	}

	contacts := make([]Contact, 0, len(byJID)+len(lidToPN))
	displayNames := make(map[string]string, len(byJID)+len(lidToPN)*2)
	jidPhones := make(map[string]string, len(byJID)+len(lidToPN)*2)

	// 1) Process all whatsmeow_contacts (PN and LID entries)
	for jid, wc := range byJID {
		best := pickRealName(wc)
		user := strings.Split(strings.Split(jid, "@")[0], ":")[0]
		phone := ""
		if strings.HasSuffix(jid, "@s.whatsapp.net") {
			phone = cleanPhoneDigits(user)
		} else if strings.HasSuffix(jid, "@lid") {
			if pn, ok := lidToPN[user]; ok {
				phone = cleanPhoneDigits(pn)
			}
		}
		formattedPhone := formatPhoneNumber(phone)
		if formattedPhone != "" {
			jidPhones[jid] = formattedPhone
			if strings.HasSuffix(jid, "@s.whatsapp.net") {
				if lid, ok := pnToLID[user]; ok {
					jidPhones[lid+"@lid"] = formattedPhone
				}
			} else if strings.HasSuffix(jid, "@lid") {
				jidPhones[phone+"@s.whatsapp.net"] = formattedPhone
			}
		}

		contacts = append(contacts, Contact{
			JID:          jid,
			Phone:        phone,
			PushName:     wc.pushName,
			FullName:     wc.fullName,
			BusinessName: wc.businessName,
			Username:     wc.username,
		})

		if best != "" {
			displayNames[jid] = best
			if strings.HasSuffix(jid, "@s.whatsapp.net") {
				if lid, ok := pnToLID[user]; ok {
					displayNames[lid+"@lid"] = best
				}
			} else if strings.HasSuffix(jid, "@lid") && phone != "" {
				pnJID := phone + "@s.whatsapp.net"
				if _, exists := displayNames[pnJID]; !exists {
					displayNames[pnJID] = best
				}
			}
		} else if strings.HasSuffix(jid, "@lid") {
			// Fall back to formatted real phone, then @username, then redacted_phone — NEVER raw +LID
			if formattedPhone != "" {
				if _, exists := displayNames[jid]; !exists {
					displayNames[jid] = formattedPhone
				}
			} else if wc.username != "" {
				displayNames[jid] = "@" + strings.TrimPrefix(wc.username, "@")
			} else if wc.redactedPhone != "" {
				displayNames[jid] = wc.redactedPhone
			}
		} else if strings.HasSuffix(jid, "@s.whatsapp.net") && formattedPhone != "" {
			if _, exists := displayNames[jid]; !exists {
				displayNames[jid] = formattedPhone
			}
		}
	}

	// 2) For every LID in whatsmeow_lid_map, ensure both displayNames and jidPhones are populated
	for lid, pn := range lidToPN {
		lidJID := lid + "@lid"
		cleanPN := cleanPhoneDigits(pn)
		pnJID := cleanPN + "@s.whatsapp.net"
		fp := formatPhoneNumber(cleanPN)
		if fp != "" {
			jidPhones[lidJID] = fp
			jidPhones[pnJID] = fp
		}
		if name, ok := displayNames[pnJID]; ok && name != "" {
			displayNames[lidJID] = name
		} else if _, ok := displayNames[lidJID]; !ok {
			existing := m.store.ResolveDisplayName(pnJID)
			if existing != "" && existing != pnJID && !strings.HasPrefix(existing, "+") && existing != "Kontakt WhatsApp" {
				displayNames[lidJID] = existing
			} else if fp != "" {
				displayNames[lidJID] = fp
			}
		}
	}

	// Merge any existing duplicate @lid / @c.us / device-suffixed conversations into canonical @s.whatsapp.net threads
	aliases := make(map[string]string, len(lidToPN))
	for lid, pn := range lidToPN {
		if cleanPN := cleanPhoneDigits(pn); len(cleanPN) >= 7 && len(cleanPN) <= 15 {
			aliases[lid+"@lid"] = cleanPN + "@s.whatsapp.net"
		}
	}
	if merged, err := m.store.MergeDuplicateChats(aliases); err != nil {
		log.Printf("[wa] merge duplicate chats failed: %v", err)
	} else if merged > 0 {
		log.Printf("[wa] merged %d duplicate conversation(s) into canonical JIDs", merged)
	}

	if err := m.store.BulkApplyContactsAndNames(contacts, displayNames, jidPhones); err != nil {
		log.Printf("[wa] bulk contact name refresh failed: %v", err)
		return
	}
	m.hub.Publish("chat_updated", map[string]any{"names_refreshed": true})
}

func (m *WAManager) isSelfJID(jidStr string) bool {
	if m.cli == nil || m.cli.Store == nil || m.cli.Store.ID == nil || jidStr == "" {
		return false
	}
	selfPN := m.cli.Store.ID.ToNonAD().String()
	if jidStr == selfPN {
		return true
	}
	if m.canonicalizeParsedJID(m.cli.Store.ID.ToNonAD()).String() == m.CanonicalChatJID(jidStr) {
		return true
	}
	if !m.cli.Store.LID.IsEmpty() && m.cli.Store.LID.ToNonAD().String() == NormalizeLegacyJID(jidStr) {
		return true
	}
	return false
}

func (m *WAManager) resolveNameWithLID(jidStr string) string {
	jidStr = NormalizeLegacyJID(jidStr)
	name := m.store.ResolveDisplayName(jidStr)
	if name != "" && !isPlaceholderChatName(jidStr, name) && !strings.HasPrefix(name, "+") {
		return name
	}
	if strings.HasSuffix(jidStr, "@lid") {
		lid := strings.Split(strings.Split(jidStr, "@")[0], ":")[0]
		m.mu.RLock()
		pn := m.lidToPN[lid]
		m.mu.RUnlock()
		if pn != "" {
			pnJID := cleanPhoneDigits(pn) + "@s.whatsapp.net"
			pnName := m.store.ResolveDisplayName(pnJID)
			if pnName != "" && !isPlaceholderChatName(pnJID, pnName) {
				return pnName
			}
			if fp := formatPhoneNumber(pn); fp != "" {
				return fp
			}
		}
	} else if strings.HasSuffix(jidStr, "@s.whatsapp.net") {
		pn := cleanPhoneDigits(strings.Split(strings.Split(jidStr, "@")[0], ":")[0])
		if pn != "" {
			m.mu.RLock()
			lid := m.pnToLID[pn]
			m.mu.RUnlock()
			if lid != "" {
				lidJID := lid + "@lid"
				lidName := m.store.ResolveDisplayName(lidJID)
				if lidName != "" && !isPlaceholderChatName(lidJID, lidName) && !strings.HasPrefix(lidName, "+") {
					return lidName
				}
			}
		}
	}
	return name
}

func isObfuscatedDisplayName(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || strings.ContainsAny(s, "•*")
}

func (m *WAManager) ingestGroupParticipants(participants []types.GroupParticipant) bool {
	learned := false
	for _, p := range participants {
		lidJID := p.LID.ToNonAD()
		if lidJID.IsEmpty() && p.JID.Server == types.HiddenUserServer {
			lidJID = p.JID.ToNonAD()
		}
		pnJID := p.PhoneNumber.ToNonAD()
		if pnJID.IsEmpty() && (p.JID.Server == types.DefaultUserServer || p.JID.Server == types.LegacyUserServer) {
			pnJID = p.JID.ToNonAD()
		}
		if !lidJID.IsEmpty() && !pnJID.IsEmpty() {
			if m.recordLIDPair(lidJID.User, pnJID.User, true) {
				learned = true
			}
		}

		canon := pnJID
		if canon.IsEmpty() {
			canon = m.canonicalizeParsedJID(p.JID)
		}
		if canon.IsEmpty() {
			continue
		}
		username := strings.TrimPrefix(strings.TrimSpace(p.Username), "@")
		pushName := ""
		if !isObfuscatedDisplayName(p.DisplayName) {
			pushName = strings.TrimSpace(p.DisplayName)
		}
		phone := m.phoneDigitsForJID(canon)
		if (username != "" || pushName != "") && m.store != nil {
			_ = m.store.UpsertContact(Contact{
				JID:      canon.String(),
				Phone:    phone,
				PushName: pushName,
				Username: username,
			})
			if !lidJID.IsEmpty() && lidJID.String() != canon.String() {
				_ = m.store.UpsertContact(Contact{
					JID:      lidJID.String(),
					Phone:    phone,
					PushName: pushName,
					Username: username,
				})
			}
		}
	}
	return learned
}

func (m *WAManager) formatGroupFallbackName(participants []types.GroupParticipant) string {
	const maxNames = 4
	seen := make(map[string]struct{}, len(participants))
	names := make([]string, 0, maxNames+1)
	totalOther := 0

	for _, p := range participants {
		canon := p.PhoneNumber.ToNonAD()
		if canon.IsEmpty() {
			canon = m.canonicalizeParsedJID(p.JID)
		}
		jidStr := canon.String()
		if jidStr == "" || m.isSelfJID(jidStr) || (!p.LID.IsEmpty() && m.isSelfJID(p.LID.ToNonAD().String())) {
			continue
		}
		name := m.resolveNameWithLID(jidStr)
		if isPlaceholderChatName(jidStr, name) && !p.LID.IsEmpty() {
			cand := m.resolveNameWithLID(p.LID.ToNonAD().String())
			if !isPlaceholderChatName(p.LID.ToNonAD().String(), cand) {
				name = cand
			}
		}
		if isPlaceholderChatName(jidStr, name) && strings.TrimSpace(p.Username) != "" {
			name = "@" + strings.TrimPrefix(strings.TrimSpace(p.Username), "@")
		}
		if isPlaceholderChatName(jidStr, name) && !isObfuscatedDisplayName(p.DisplayName) {
			name = strings.TrimSpace(p.DisplayName)
		}
		if isPlaceholderChatName(jidStr, name) {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		totalOther++
		if len(names) < maxNames {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	out := strings.Join(names, ", ")
	if totalOther > maxNames {
		out += "…"
	}
	return out
}

func (m *WAManager) SyncContactsAndGroups(ctx context.Context, forceGroups bool) {
	if m.cli == nil || !m.cli.IsConnected() {
		return
	}
	// Resolve all contact names + LID->PN mappings from local whatsmeow SQLite (zero network traffic!)
	m.RefreshContactNamesFromLocalDB()

	// Refresh group names once per 24h, or if any group chat still lacks a title, or when forced
	m.mu.RLock()
	sinceLast := time.Since(m.lastGroupSync)
	m.mu.RUnlock()
	learnedParticipants := false
	if forceGroups || sinceLast > 24*time.Hour || m.store.HasUnnamedGroupChats() {
		if groups, err := m.cli.GetJoinedGroups(ctx); err == nil {
			m.mu.Lock()
			m.lastGroupSync = time.Now()
			m.mu.Unlock()
			for _, g := range groups {
				if m.ingestGroupParticipants(g.Participants) {
					learnedParticipants = true
				}
				groupName := strings.TrimSpace(g.Name)
				if groupName == "" {
					groupName = m.formatGroupFallbackName(g.Participants)
				}
				if groupName == "" {
					continue
				}
				_ = m.store.UpsertChat(Chat{
					JID:     g.JID.String(),
					Name:    groupName,
					IsGroup: true,
				})
			}
		}
		// Try fetching metadata for any still-unnamed groups (e.g. community/archived groups), gently rate-limited
		unnamed := m.store.ListUnnamedGroupJIDs()
		for i, gj := range unnamed {
			if i >= 10 {
				break
			}
			if jid, err := types.ParseJID(gj); err == nil {
				if gi, err := m.cli.GetGroupInfo(ctx, jid); err == nil && gi != nil {
					if m.ingestGroupParticipants(gi.Participants) {
						learnedParticipants = true
					}
					groupName := strings.TrimSpace(gi.Name)
					if groupName == "" {
						groupName = m.formatGroupFallbackName(gi.Participants)
					}
					if groupName != "" {
						_ = m.store.UpsertChat(Chat{
							JID:     gj,
							Name:    groupName,
							IsGroup: true,
						})
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	if learnedParticipants {
		m.RefreshContactNamesFromLocalDB()
	}
	m.hub.Publish("chat_updated", map[string]any{"sync": true})
}

// === History Sync, Incoming Messages & Status Ingestion ===
// Imports linked-device history, persists incoming chats/statuses, unwraps E2EE payloads, and triggers notifications.
func (m *WAManager) handleHistorySync(evt *events.HistorySync) {
	if evt == nil || evt.Data == nil {
		return
	}
	// 1) Ingest LID<->PN mappings first so all subsequent conversations resolve to one canonical JID.
	for _, mapping := range evt.Data.GetPhoneNumberToLidMappings() {
		if mapping == nil {
			continue
		}
		m.recordLIDPair(mapping.GetLidJID(), mapping.GetPnJID(), false)
	}

	extraAliases := make(map[string]string)
	for _, conv := range evt.Data.GetConversations() {
		if conv == nil {
			continue
		}
		id := strings.TrimSpace(conv.GetID())
		pnJID := strings.TrimSpace(conv.GetPnJID())
		lidJID := strings.TrimSpace(conv.GetLidJID())
		if lidJID != "" && pnJID != "" {
			m.recordLIDPair(lidJID, pnJID, false)
		} else if strings.HasSuffix(id, "@lid") && pnJID != "" {
			m.recordLIDPair(id, pnJID, false)
		} else if (strings.HasSuffix(id, "@s.whatsapp.net") || strings.HasSuffix(id, "@c.us")) && lidJID != "" {
			m.recordLIDPair(lidJID, id, false)
		}
		if oldJID, newJID := strings.TrimSpace(conv.GetOldJID()), strings.TrimSpace(conv.GetNewJID()); oldJID != "" && newJID != "" && oldJID != newJID {
			extraAliases[oldJID] = m.CanonicalChatJID(newJID)
		}
	}

	for _, pn := range evt.Data.GetPushnames() {
		if jid, err := types.ParseJID(pn.GetID()); err == nil {
			canon := m.canonicalizeParsedJID(jid)
			_ = m.store.UpsertContact(Contact{
				JID:      canon.String(),
				Phone:    m.phoneDigitsForJID(canon),
				PushName: pn.GetPushname(),
			})
		}
	}

	for _, conv := range evt.Data.GetConversations() {
		if conv == nil {
			continue
		}
		rawTarget := strings.TrimSpace(conv.GetNewJID())
		if rawTarget == "" {
			rawTarget = strings.TrimSpace(conv.GetPnJID())
		}
		if rawTarget == "" {
			rawTarget = strings.TrimSpace(conv.GetID())
		}
		jid, err := types.ParseJID(rawTarget)
		if err != nil {
			continue
		}
		canonJID := m.canonicalizeParsedJID(jid)
		chatJID := canonJID.String()
		if chatJID == "status@broadcast" {
			continue
		}
		// Skip empty PNH duplicate LID shadow threads (messages, if any, are still merged into canonical chatJID)
		if conv.GetPnhDuplicateLidThread() && len(conv.GetMessages()) == 0 {
			continue
		}
		isGroup := canonJID.Server == types.GroupServer
		name := strings.TrimSpace(conv.GetName())
		if name == "" {
			name = strings.TrimSpace(conv.GetDisplayName())
		}
		if name == "" && isGroup && len(conv.GetParticipant()) > 0 {
			seen := make(map[string]struct{}, len(conv.GetParticipant()))
			pNames := make([]string, 0, 4)
			totalOther := 0
			for _, gp := range conv.GetParticipant() {
				if gp == nil {
					continue
				}
				u := strings.TrimSpace(gp.GetUserJID())
				if u == "" {
					continue
				}
				cj := m.CanonicalChatJID(u)
				if m.isSelfJID(cj) {
					continue
				}
				rn := m.resolveNameWithLID(cj)
				if isPlaceholderChatName(cj, rn) {
					continue
				}
				if _, dup := seen[rn]; dup {
					continue
				}
				seen[rn] = struct{}{}
				totalOther++
				if len(pNames) < 4 {
					pNames = append(pNames, rn)
				}
			}
			if len(pNames) > 0 {
				name = strings.Join(pNames, ", ")
				if totalOther > 4 {
					name += "…"
				}
			}
		}
		if name == "" {
			name = m.resolveNameWithLID(chatJID)
		}
		_ = m.store.UpsertChat(Chat{
			JID:         chatJID,
			Name:        name,
			IsGroup:     isGroup,
			UnreadCount: int(conv.GetUnreadCount()),
			Archived:    conv.GetArchived(),
			Pinned:      conv.GetPinned() > 0,
			LastMsgTS:   int64(conv.GetConversationTimestamp()),
		})
		for _, hmsg := range conv.GetMessages() {
			wm := hmsg.GetMessage()
			if wm == nil || wm.GetKey() == nil || wm.GetMessage() == nil {
				continue
			}
			m.processWebMessage(chatJID, wm)
		}
	}
	if len(extraAliases) > 0 {
		_, _ = m.store.MergeDuplicateChats(extraAliases)
	}
	m.RefreshContactNamesFromLocalDB()
	m.hub.Publish("chat_updated", map[string]any{"history_sync": true})
	m.emitState()
}

func (m *WAManager) processWebMessage(chatJID string, wm *waWeb.WebMessageInfo) {
	key := wm.GetKey()
	id := key.GetID()
	if id == "" {
		return
	}
	fromMe := key.GetFromMe()
	senderJID := chatJID
	rawParticipant := strings.TrimSpace(key.GetParticipant())
	if rawParticipant == "" {
		rawParticipant = strings.TrimSpace(wm.GetParticipant())
	}
	if rawParticipant != "" {
		if pj, err := types.ParseJID(rawParticipant); err == nil {
			senderJID = m.canonicalizeParsedJID(pj).String()
		}
	}
	if fromMe && m.cli != nil && m.cli.Store != nil && m.cli.Store.ID != nil {
		senderJID = m.cli.Store.ID.ToNonAD().String()
	}
	pushName := strings.TrimSpace(wm.GetPushName())
	bizName := strings.TrimSpace(wm.GetVerifiedBizName())
	if !fromMe && senderJID != "" && !strings.HasSuffix(senderJID, "@g.us") && (pushName != "" || bizName != "") {
		if sj, err := types.ParseJID(senderJID); err == nil {
			_ = m.store.UpsertContact(Contact{
				JID:          senderJID,
				Phone:        m.phoneDigitsForJID(sj),
				PushName:     pushName,
				BusinessName: bizName,
			})
		}
	}
	effectivePush := pushName
	if effectivePush == "" {
		effectivePush = bizName
	}
	ts := int64(wm.GetMessageTimestamp())
	if ts == 0 {
		ts = time.Now().Unix()
	}
	msg, specialHandled := m.extractMessage(chatJID, id, senderJID, effectivePush, fromMe, ts, wm.GetMessage(), false)
	if specialHandled || msg == nil {
		return
	}
	_ = m.store.UpsertMessage(*msg, false)
}

func (m *WAManager) handleIncomingMessage(evt *events.Message) {
	m.recordMessageSourceLID(evt.Info.MessageSource)

	canonChat := m.canonicalizeParsedJID(evt.Info.Chat)
	canonSender := m.canonicalizeParsedJID(evt.Info.Sender)
	chatJID := canonChat.String()
	senderJID := canonSender.String()
	pushName := evt.Info.PushName
	if pushName != "" && !evt.Info.IsFromMe {
		_ = m.store.UpsertContact(Contact{
			JID:      senderJID,
			Phone:    m.phoneDigitsForJID(canonSender),
			PushName: pushName,
		})
	}

	// Status broadcasts
	if chatJID == "status@broadcast" {
		m.handleIncomingStatus(evt)
		return
	}

	msg, specialHandled := m.extractMessage(
		chatJID,
		evt.Info.ID,
		senderJID,
		pushName,
		evt.Info.IsFromMe,
		evt.Info.Timestamp.Unix(),
		evt.Message,
		true,
	)
	if specialHandled || msg == nil {
		return
	}

	if err := m.store.UpsertMessage(*msg, !evt.Info.IsFromMe); err != nil {
		log.Printf("[wa] store message err: %v", err)
		return
	}

	m.hub.Publish("message", msg)
	m.hub.Publish("chat_updated", map[string]any{"jid": chatJID})
	m.emitState()

	// Rate-limited lazy avatar fetch
	m.QueueAvatar(chatJID)

	// Send desktop/Sailfish OS notification for incoming messages from others
	if !evt.Info.IsFromMe {
		chat, _ := m.store.GetChat(chatJID)
		muted := chat != nil && chat.MutedUntil > time.Now().Unix()
		if !muted {
			title := msg.SenderName
			if strings.HasSuffix(chatJID, "@g.us") && chat != nil && chat.Name != "" {
				title = fmt.Sprintf("%s @ %s", msg.SenderName, chat.Name)
			}
			unread := 1
			if chat != nil && chat.UnreadCount > 0 {
				unread = chat.UnreadCount
			}
			if m.voip != nil && m.voip.Snapshot().Active {
				// Suppress audible NGFD IM alert during an active VoIP call so Sailfish OHM
				// never hijacks sink.primary_output back to output-speaker mid-call.
				m.notifier.NotifyMessageSilentWithCount(chatJID, title, messagePreview(*msg), unread)
			} else {
				m.notifier.NotifyMessageWithCount(chatJID, title, messagePreview(*msg), unread)
			}
		}
	}
}

func (m *WAManager) handleIncomingStatus(evt *events.Message) {
	senderJID := m.canonicalizeParsedJID(evt.Info.Sender).String()
	senderName := m.store.ResolveDisplayName(senderJID)
	if senderName == senderJID && evt.Info.PushName != "" {
		senderName = evt.Info.PushName
	}
	raw := unwrapMessage(evt.Message)
	if raw == nil {
		return
	}

	st := StatusItem{
		ID:         evt.Info.ID,
		SenderJID:  senderJID,
		SenderName: senderName,
		Timestamp:  evt.Info.Timestamp.Unix(),
		BgColor:    "#128C7E",
	}

	switch {
	case raw.GetConversation() != "":
		st.MsgType = "text"
		st.Body = raw.GetConversation()
	case raw.GetExtendedTextMessage() != nil:
		et := raw.GetExtendedTextMessage()
		st.MsgType = "text"
		st.Body = et.GetText()
		if bg := et.GetBackgroundArgb(); bg != 0 {
			st.BgColor = fmt.Sprintf("#%06x", bg&0xFFFFFF)
		}
	case raw.GetImageMessage() != nil:
		im := raw.GetImageMessage()
		st.MsgType = "image"
		st.Caption = im.GetCaption()
		st.MediaMime = im.GetMimetype()
		if data, err := m.cli.Download(m.rootCtx, im); err == nil {
			if p, err := m.saveMediaFile("status_"+evt.Info.ID, st.MediaMime, "", data); err == nil {
				st.MediaPath = p
			}
		}
	case raw.GetVideoMessage() != nil:
		vm := raw.GetVideoMessage()
		st.MsgType = "video"
		st.Caption = vm.GetCaption()
		st.MediaMime = vm.GetMimetype()
		if vm.GetFileLength() <= 15*1024*1024 {
			if data, err := m.cli.Download(m.rootCtx, vm); err == nil {
				if p, err := m.saveMediaFile("status_"+evt.Info.ID, st.MediaMime, "", data); err == nil {
					st.MediaPath = p
				}
			}
		}
	default:
		return
	}

	_ = m.store.UpsertStatus(st)
	m.hub.Publish("status_updated", st)
}

// === Message Decoding, Receipts & Typing Presence ===
// Extracts text, quotes, media, polls, edits, revokes, and reactions from protobuf messages and handles receipts.
func unwrapMessage(msg *waE2E.Message) *waE2E.Message {
	if msg == nil {
		return nil
	}
	if e := msg.GetEphemeralMessage(); e != nil && e.GetMessage() != nil {
		return unwrapMessage(e.GetMessage())
	}
	if v := msg.GetViewOnceMessage(); v != nil && v.GetMessage() != nil {
		return unwrapMessage(v.GetMessage())
	}
	if v2 := msg.GetViewOnceMessageV2(); v2 != nil && v2.GetMessage() != nil {
		return unwrapMessage(v2.GetMessage())
	}
	if d := msg.GetDocumentWithCaptionMessage(); d != nil && d.GetMessage() != nil {
		return unwrapMessage(d.GetMessage())
	}
	if ed := msg.GetEditedMessage(); ed != nil && ed.GetMessage() != nil {
		return unwrapMessage(ed.GetMessage())
	}
	return msg
}

func (m *WAManager) extractMessage(chatJID, id, senderJID, pushName string, fromMe bool, ts int64, rawWrap *waE2E.Message, autoDownload bool) (*Message, bool) {
	if rawWrap == nil {
		return nil, false
	}

	// Protocol messages: Revoke (delete) & Edit
	if pm := rawWrap.GetProtocolMessage(); pm != nil {
		switch pm.GetType() {
		case waE2E.ProtocolMessage_REVOKE:
			if k := pm.GetKey(); k != nil && k.GetID() != "" {
				_ = m.store.MarkMessageDeleted(chatJID, k.GetID())
				m.hub.Publish("message_updated", map[string]any{"chat_jid": chatJID, "id": k.GetID(), "deleted": true})
				m.hub.Publish("chat_updated", map[string]any{"jid": chatJID})
				return nil, true
			}
		case waE2E.ProtocolMessage_MESSAGE_EDIT:
			if k := pm.GetKey(); k != nil && k.GetID() != "" && pm.GetEditedMessage() != nil {
				newText := m.extractPlainText(unwrapMessage(pm.GetEditedMessage()))
				if newText != "" {
					_ = m.store.UpdateMessageEdited(chatJID, k.GetID(), newText)
					m.hub.Publish("message_updated", map[string]any{"chat_jid": chatJID, "id": k.GetID(), "body": newText, "edited": true})
					m.hub.Publish("chat_updated", map[string]any{"jid": chatJID})
				}
				return nil, true
			}
		}
		return nil, true
	}

	// Edited wrapper (ProtocolMessage inside EditedMessage)
	if ed := rawWrap.GetEditedMessage(); ed != nil && ed.GetMessage() != nil && ed.GetMessage().GetProtocolMessage() != nil {
		return m.extractMessage(chatJID, id, senderJID, pushName, fromMe, ts, ed.GetMessage(), autoDownload)
	}

	raw := unwrapMessage(rawWrap)
	if raw == nil {
		return nil, false
	}

	// Reactions
	if rx := raw.GetReactionMessage(); rx != nil {
		if k := rx.GetKey(); k != nil && k.GetID() != "" {
			reactions, err := m.store.UpsertReaction(chatJID, k.GetID(), senderJID, rx.GetText())
			if err == nil {
				m.hub.Publish("message_updated", map[string]any{"chat_jid": chatJID, "id": k.GetID(), "reactions": reactions})
			}
		}
		return nil, true
	}

	senderName := m.resolveNameWithLID(senderJID)
	if (isPlaceholderChatName(senderJID, senderName) || strings.HasPrefix(senderName, "+")) && pushName != "" {
		senderName = pushName
	}

	msg := &Message{
		ID:         id,
		ChatJID:    chatJID,
		SenderJID:  senderJID,
		SenderName: senderName,
		FromMe:     fromMe,
		Timestamp:  ts,
		AckStatus:  1,
		Reactions:  []ReactionItem{},
	}

	extractQuote := func(ci *waE2E.ContextInfo) {
		if ci == nil || ci.GetStanzaID() == "" {
			return
		}
		msg.QuoteID = ci.GetStanzaID()
		if p := ci.GetParticipant(); p != "" {
			if pj, err := types.ParseJID(p); err == nil {
				canon := m.canonicalizeParsedJID(pj)
				if m.isSelfJID(canon.String()) || m.isSelfJID(pj.ToNonAD().String()) {
					msg.QuoteSender = trDaemon("you")
				} else {
					qn := m.resolveNameWithLID(canon.String())
					if isPlaceholderChatName(canon.String(), qn) && canon.String() != pj.ToNonAD().String() {
						qn = m.resolveNameWithLID(pj.ToNonAD().String())
					}
					msg.QuoteSender = qn
				}
			}
		}
		if qm := ci.GetQuotedMessage(); qm != nil {
			msg.QuoteText = m.extractPlainText(unwrapMessage(qm))
		}
	}

	switch {
	case raw.GetConversation() != "":
		msg.MsgType = "text"
		msg.Body = raw.GetConversation()

	case raw.GetExtendedTextMessage() != nil:
		et := raw.GetExtendedTextMessage()
		msg.MsgType = "text"
		msg.Body = m.resolveMentions(et.GetText(), et.GetContextInfo())
		extractQuote(et.GetContextInfo())

	case raw.GetImageMessage() != nil:
		im := raw.GetImageMessage()
		msg.MsgType = "image"
		msg.Caption = m.resolveMentions(im.GetCaption(), im.GetContextInfo())
		msg.MediaMime = im.GetMimetype()
		msg.MediaSize = int64(im.GetFileLength())
		extractQuote(im.GetContextInfo())
		meta := StoredMediaMeta{
			Type: "image", URL: im.GetURL(), DirectPath: im.GetDirectPath(),
			MediaKey: im.GetMediaKey(), FileEncSHA256: im.GetFileEncSHA256(),
			FileSHA256: im.GetFileSHA256(), FileLength: im.GetFileLength(), MimeType: im.GetMimetype(),
		}
		b, _ := json.Marshal(meta)
		msg.RawMediaJSON = string(b)
		if autoDownload && im.GetFileLength() <= 8*1024*1024 {
			if data, err := m.cli.Download(m.rootCtx, im); err == nil {
				if p, err := m.saveMediaFile(id, msg.MediaMime, "", data); err == nil {
					msg.MediaPath = p
					msg.MediaDownloaded = true
				}
			}
		}

	case raw.GetVideoMessage() != nil:
		vm := raw.GetVideoMessage()
		msg.MsgType = "video"
		msg.Caption = m.resolveMentions(vm.GetCaption(), vm.GetContextInfo())
		msg.MediaMime = vm.GetMimetype()
		msg.MediaSize = int64(vm.GetFileLength())
		msg.MediaDuration = int(vm.GetSeconds())
		extractQuote(vm.GetContextInfo())
		meta := StoredMediaMeta{
			Type: "video", URL: vm.GetURL(), DirectPath: vm.GetDirectPath(),
			MediaKey: vm.GetMediaKey(), FileEncSHA256: vm.GetFileEncSHA256(),
			FileSHA256: vm.GetFileSHA256(), FileLength: vm.GetFileLength(), MimeType: vm.GetMimetype(),
		}
		b, _ := json.Marshal(meta)
		msg.RawMediaJSON = string(b)
		if autoDownload && vm.GetFileLength() <= 10*1024*1024 {
			if data, err := m.cli.Download(m.rootCtx, vm); err == nil {
				if p, err := m.saveMediaFile(id, msg.MediaMime, "", data); err == nil {
					msg.MediaPath = p
					msg.MediaDownloaded = true
				}
			}
		}

	case raw.GetAudioMessage() != nil:
		am := raw.GetAudioMessage()
		msg.MsgType = "audio"
		msg.MediaMime = am.GetMimetype()
		msg.MediaSize = int64(am.GetFileLength())
		msg.MediaDuration = int(am.GetSeconds())
		extractQuote(am.GetContextInfo())
		meta := StoredMediaMeta{
			Type: "audio", URL: am.GetURL(), DirectPath: am.GetDirectPath(),
			MediaKey: am.GetMediaKey(), FileEncSHA256: am.GetFileEncSHA256(),
			FileSHA256: am.GetFileSHA256(), FileLength: am.GetFileLength(), MimeType: am.GetMimetype(),
		}
		b, _ := json.Marshal(meta)
		msg.RawMediaJSON = string(b)
		if autoDownload && am.GetFileLength() <= 10*1024*1024 {
			if data, err := m.cli.Download(m.rootCtx, am); err == nil {
				if p, err := m.saveMediaFile(id, msg.MediaMime, "", data); err == nil {
					msg.MediaPath = p
					msg.MediaDownloaded = true
				}
			}
		}

	case raw.GetDocumentMessage() != nil:
		dm := raw.GetDocumentMessage()
		msg.MsgType = "document"
		msg.Caption = m.resolveMentions(dm.GetCaption(), dm.GetContextInfo())
		msg.MediaMime = dm.GetMimetype()
		msg.MediaName = dm.GetFileName()
		if msg.MediaName == "" {
			msg.MediaName = dm.GetTitle()
		}
		msg.MediaSize = int64(dm.GetFileLength())
		extractQuote(dm.GetContextInfo())
		meta := StoredMediaMeta{
			Type: "document", URL: dm.GetURL(), DirectPath: dm.GetDirectPath(),
			MediaKey: dm.GetMediaKey(), FileEncSHA256: dm.GetFileEncSHA256(),
			FileSHA256: dm.GetFileSHA256(), FileLength: dm.GetFileLength(), MimeType: dm.GetMimetype(),
		}
		b, _ := json.Marshal(meta)
		msg.RawMediaJSON = string(b)

	case raw.GetStickerMessage() != nil:
		sm := raw.GetStickerMessage()
		msg.MsgType = "sticker"
		msg.MediaMime = sm.GetMimetype()
		if msg.MediaMime == "" {
			msg.MediaMime = "image/webp"
		}
		msg.MediaSize = int64(sm.GetFileLength())
		extractQuote(sm.GetContextInfo())
		if autoDownload && sm.GetFileLength() <= 2*1024*1024 {
			if data, err := m.cli.Download(m.rootCtx, sm); err == nil {
				if p, err := m.saveMediaFile(id, msg.MediaMime, "", data); err == nil {
					msg.MediaPath = p
					msg.MediaDownloaded = true
				}
			}
		}

	case raw.GetLocationMessage() != nil:
		lm := raw.GetLocationMessage()
		msg.MsgType = "location"
		msg.Body = fmt.Sprintf("%.5f, %.5f", lm.GetDegreesLatitude(), lm.GetDegreesLongitude())
		if lm.GetName() != "" {
			msg.Caption = lm.GetName()
		}

	case raw.GetContactMessage() != nil:
		cm := raw.GetContactMessage()
		msg.MsgType = "contact"
		msg.Body = cm.GetDisplayName()

	case raw.GetPollCreationMessage() != nil:
		pm := raw.GetPollCreationMessage()
		msg.MsgType = "poll"
		var opts []string
		for _, o := range pm.GetOptions() {
			opts = append(opts, "• "+o.GetOptionName())
		}
		msg.Body = pm.GetName() + "\n" + strings.Join(opts, "\n")

	case raw.GetPollCreationMessageV3() != nil:
		pm := raw.GetPollCreationMessageV3()
		msg.MsgType = "poll"
		var opts []string
		for _, o := range pm.GetOptions() {
			opts = append(opts, "• "+o.GetOptionName())
		}
		msg.Body = pm.GetName() + "\n" + strings.Join(opts, "\n")

	default:
		return nil, false
	}

	return msg, false
}

func replaceMentionToken(text, userID, displayName string) string {
	if userID == "" || displayName == "" || !strings.Contains(text, "@"+userID) {
		return text
	}
	token := "@" + userID
	replacement := "@" + strings.TrimPrefix(displayName, "@")
	var b strings.Builder
	b.Grow(len(text))
	i := 0
	for i < len(text) {
		idx := strings.Index(text[i:], token)
		if idx < 0 {
			b.WriteString(text[i:])
			break
		}
		pos := i + idx
		end := pos + len(token)
		// Ensure we don't partially match a longer numeric mention token
		if end < len(text) && text[end] >= '0' && text[end] <= '9' {
			b.WriteString(text[i : pos+1])
			i = pos + 1
			continue
		}
		b.WriteString(text[i:pos])
		b.WriteString(replacement)
		i = end
	}
	return b.String()
}

func (m *WAManager) resolveMentions(text string, ci *waE2E.ContextInfo) string {
	if text == "" || ci == nil {
		return text
	}
	mentioned := ci.GetMentionedJID()
	if len(mentioned) == 0 || !strings.Contains(text, "@") {
		return text
	}
	type pair struct {
		user string
		name string
	}
	pairs := make([]pair, 0, len(mentioned)*2)
	seen := make(map[string]struct{}, len(mentioned)*2)
	addPair := func(user, name string) {
		if user == "" || name == "" {
			return
		}
		if _, ok := seen[user]; ok {
			return
		}
		seen[user] = struct{}{}
		pairs = append(pairs, pair{user: user, name: name})
	}

	for _, rawJID := range mentioned {
		pj, err := types.ParseJID(strings.TrimSpace(rawJID))
		if err != nil || pj.IsEmpty() {
			continue
		}
		pj = pj.ToNonAD()
		canon := m.canonicalizeParsedJID(pj)
		var resolved string
		if m.isSelfJID(canon.String()) || m.isSelfJID(pj.String()) {
			if m.cli != nil && m.cli.Store != nil && strings.TrimSpace(m.cli.Store.PushName) != "" {
				resolved = strings.TrimSpace(m.cli.Store.PushName)
			} else {
				resolved = trDaemon("you")
			}
		} else {
			resolved = m.resolveNameWithLID(canon.String())
			if isPlaceholderChatName(canon.String(), resolved) && canon.String() != pj.String() {
				resolved = m.resolveNameWithLID(pj.String())
			}
		}
		if resolved == "" || isPlaceholderChatName(canon.String(), resolved) {
			continue
		}
		addPair(pj.User, resolved)
		if canon.User != "" && canon.User != pj.User {
			addPair(canon.User, resolved)
		}
	}
	if len(pairs) == 0 {
		return text
	}
	sort.Slice(pairs, func(i, j int) bool {
		return len(pairs[i].user) > len(pairs[j].user)
	})
	out := text
	for _, p := range pairs {
		out = replaceMentionToken(out, p.user, p.name)
	}
	return out
}

func (m *WAManager) extractPlainText(raw *waE2E.Message) string {
	if raw == nil {
		return ""
	}
	if s := raw.GetConversation(); s != "" {
		return s
	}
	if et := raw.GetExtendedTextMessage(); et != nil {
		return m.resolveMentions(et.GetText(), et.GetContextInfo())
	}
	if im := raw.GetImageMessage(); im != nil {
		if im.GetCaption() != "" {
			return "📷 " + m.resolveMentions(im.GetCaption(), im.GetContextInfo())
		}
		return trDaemon("preview_photo")
	}
	if vm := raw.GetVideoMessage(); vm != nil {
		if vm.GetCaption() != "" {
			return "🎥 " + m.resolveMentions(vm.GetCaption(), vm.GetContextInfo())
		}
		return trDaemon("preview_video")
	}
	if raw.GetAudioMessage() != nil {
		return trDaemon("preview_voice")
	}
	if dm := raw.GetDocumentMessage(); dm != nil {
		return "📄 " + dm.GetFileName()
	}
	if raw.GetStickerMessage() != nil {
		return trDaemon("preview_sticker")
	}
	return ""
}

func (m *WAManager) handleReceipt(evt *events.Receipt) {
	m.recordMessageSourceLID(evt.MessageSource)
	chatJID := m.canonicalizeParsedJID(evt.Chat).String()
	ack := 0
	switch evt.Type {
	case types.ReceiptTypeDelivered, types.ReceiptTypeSender:
		ack = 2
	case types.ReceiptTypeRead, types.ReceiptTypeReadSelf, types.ReceiptTypePlayed, types.ReceiptTypePlayedSelf:
		ack = 3
	default:
		return
	}
	for _, id := range evt.MessageIDs {
		_ = m.store.UpdateMessageAck(chatJID, id, ack)
		m.hub.Publish("message_updated", map[string]any{"chat_jid": chatJID, "id": id, "ack_status": ack})
	}
}

func (m *WAManager) handleChatPresence(evt *events.ChatPresence) {
	m.recordMessageSourceLID(evt.MessageSource)
	chatJID := m.canonicalizeParsedJID(evt.Chat).String()
	senderJID := m.canonicalizeParsedJID(evt.Sender).String()
	state := string(evt.State)
	if evt.State == types.ChatPresenceComposing && evt.Media == types.ChatPresenceMediaAudio {
		state = "recording"
	}

	m.mu.Lock()
	if m.typingMap[chatJID] == nil {
		m.typingMap[chatJID] = make(map[string]string)
	}
	if evt.State == types.ChatPresencePaused {
		delete(m.typingMap[chatJID], senderJID)
	} else {
		m.typingMap[chatJID][senderJID] = state
	}
	m.mu.Unlock()

	m.hub.Publish("typing", map[string]any{
		"chat_jid":    chatJID,
		"sender_jid":  senderJID,
		"sender_name": m.resolveNameWithLID(senderJID),
		"state":       state,
	})
}

// === Media Storage, On-Demand Downloads & Avatar Worker ===
// Writes encrypted-then-decrypted media files to disk and caches profile pictures via a rate-limited background queue.
func (m *WAManager) saveMediaFile(id, mimeType, origName string, data []byte) (string, error) {
	ext := ""
	if origName != "" {
		ext = filepath.Ext(origName)
	}
	if ext == "" && mimeType != "" {
		baseMime := strings.Split(mimeType, ";")[0]
		switch strings.TrimSpace(baseMime) {
		case "image/jpeg":
			ext = ".jpg"
		case "image/png":
			ext = ".png"
		case "image/webp":
			ext = ".webp"
		case "video/mp4":
			ext = ".mp4"
		case "audio/ogg":
			ext = ".ogg"
		case "audio/mpeg":
			ext = ".mp3"
		case "audio/mp4":
			ext = ".m4a"
		case "application/pdf":
			ext = ".pdf"
		default:
			if exts, _ := mime.ExtensionsByType(baseMime); len(exts) > 0 {
				ext = exts[0]
			}
		}
	}
	if ext == "" {
		ext = ".bin"
	}
	safeID := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_").Replace(id)
	filename := safeID + ext
	fullPath := filepath.Join(m.dataDir, "media", filename)
	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		return "", err
	}
	return filename, nil
}

func (m *WAManager) DownloadMessageMedia(ctx context.Context, chatJID, msgID string) (string, error) {
	chatJID = m.CanonicalChatJID(chatJID)
	msg, err := m.store.GetMessage(chatJID, msgID)
	if err != nil {
		return "", err
	}
	if msg.MediaDownloaded && msg.MediaPath != "" {
		full := filepath.Join(m.dataDir, "media", msg.MediaPath)
		if _, err := os.Stat(full); err == nil {
			return msg.MediaPath, nil
		}
	}
	if msg.RawMediaJSON == "" {
		return "", errors.New("brak metadanych pliku do pobrania")
	}
	var meta StoredMediaMeta
	if err := json.Unmarshal([]byte(msg.RawMediaJSON), &meta); err != nil {
		return "", err
	}

	var downloadable whatsmeow.DownloadableMessage
	switch meta.Type {
	case "image":
		downloadable = &waE2E.ImageMessage{
			URL: proto.String(meta.URL), DirectPath: proto.String(meta.DirectPath),
			MediaKey: meta.MediaKey, FileEncSHA256: meta.FileEncSHA256,
			FileSHA256: meta.FileSHA256, FileLength: proto.Uint64(meta.FileLength),
			Mimetype: proto.String(meta.MimeType),
		}
	case "video":
		downloadable = &waE2E.VideoMessage{
			URL: proto.String(meta.URL), DirectPath: proto.String(meta.DirectPath),
			MediaKey: meta.MediaKey, FileEncSHA256: meta.FileEncSHA256,
			FileSHA256: meta.FileSHA256, FileLength: proto.Uint64(meta.FileLength),
			Mimetype: proto.String(meta.MimeType),
		}
	case "audio":
		downloadable = &waE2E.AudioMessage{
			URL: proto.String(meta.URL), DirectPath: proto.String(meta.DirectPath),
			MediaKey: meta.MediaKey, FileEncSHA256: meta.FileEncSHA256,
			FileSHA256: meta.FileSHA256, FileLength: proto.Uint64(meta.FileLength),
			Mimetype: proto.String(meta.MimeType),
		}
	case "document":
		downloadable = &waE2E.DocumentMessage{
			URL: proto.String(meta.URL), DirectPath: proto.String(meta.DirectPath),
			MediaKey: meta.MediaKey, FileEncSHA256: meta.FileEncSHA256,
			FileSHA256: meta.FileSHA256, FileLength: proto.Uint64(meta.FileLength),
			Mimetype: proto.String(meta.MimeType),
		}
	default:
		return "", fmt.Errorf("nieobsługiwany typ mediów: %s", meta.Type)
	}

	data, err := m.cli.Download(ctx, downloadable)
	if err != nil {
		return "", err
	}
	relPath, err := m.saveMediaFile(msgID, meta.MimeType, msg.MediaName, data)
	if err != nil {
		return "", err
	}
	_ = m.store.UpdateMessageMediaPath(chatJID, msgID, relPath)
	m.hub.Publish("message_updated", map[string]any{"chat_jid": chatJID, "id": msgID, "media_path": relPath, "media_downloaded": true})
	return relPath, nil
}

func (m *WAManager) QueueAvatar(jidStr string) {
	jidStr = m.CanonicalChatJID(jidStr)
	if jidStr == "" {
		return
	}
	if _, loaded := m.avatarFetch.LoadOrStore(jidStr, true); loaded {
		return
	}
	select {
	case m.avatarQueue <- jidStr:
	default:
		// Queue full; skip gracefully instead of bursting IQ queries
		m.avatarFetch.Delete(jidStr)
	}
}

func (m *WAManager) avatarWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case jidStr := <-m.avatarQueue:
			m.fetchAvatarOnce(ctx, jidStr)
			select {
			case <-ctx.Done():
				return
			case <-time.After(4500 * time.Millisecond):
			}
		}
	}
}

func (m *WAManager) fetchAvatarOnce(ctx context.Context, jidStr string) string {
	if m.cli == nil || !m.cli.IsConnected() {
		return ""
	}
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return ""
	}
	safe := strings.NewReplacer("@", "_", ".", "_", ":", "_").Replace(jidStr) + ".jpg"
	fullPath := filepath.Join(m.dataDir, "avatars", safe)
	// Cache avatars for 7 days to minimize profile-picture IQ traffic
	if info, err := os.Stat(fullPath); err == nil && time.Since(info.ModTime()) < 7*24*time.Hour {
		_ = m.store.SetChatAvatar(jidStr, safe)
		return safe
	}
	pic, err := m.cli.GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{Preview: true})
	if (err != nil || pic == nil || pic.URL == "") && strings.HasSuffix(jidStr, "@lid") {
		m.mu.RLock()
		pn := m.lidToPN[jid.User]
		m.mu.RUnlock()
		if pn != "" {
			pic, err = m.cli.GetProfilePictureInfo(ctx, types.NewJID(pn, types.DefaultUserServer), &whatsmeow.GetProfilePictureParams{Preview: true})
		}
	}
	if err != nil || pic == nil || pic.URL == "" {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pic.URL, nil)
	if err != nil {
		return ""
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil || len(data) == 0 {
		return ""
	}
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return ""
	}
	_ = m.store.SetChatAvatar(jidStr, safe)
	m.hub.Publish("chat_updated", map[string]any{"jid": jidStr})
	return safe
}

// === Outgoing Messages, Edits, Reactions, Media & Statuses ===
// Sends text replies, edits, revokes, emoji reactions, uploaded media attachments, and 24-hour WhatsApp statuses.
func parseTargetJID(target string) (types.JID, error) {
	t := strings.TrimSpace(target)
	if strings.Contains(t, "@") {
		return types.ParseJID(t)
	}
	digits := cleanPhoneDigits(t)
	if digits == "" {
		return types.EmptyJID, errors.New("nieprawidłowy numer lub JID")
	}
	return types.NewJID(digits, types.DefaultUserServer), nil
}

func cleanPhoneDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *WAManager) SendText(ctx context.Context, target, text, quoteID string) (*Message, error) {
	if !m.cli.IsConnected() {
		return nil, errors.New("brak połączenia z WhatsApp")
	}
	jid, err := parseTargetJID(target)
	if err != nil {
		return nil, err
	}
	jid = m.canonicalizeParsedJID(jid)

	var waMsg *waE2E.Message
	var quoteSender, quoteText string

	if quoteID != "" {
		if qm, err := m.store.GetMessage(jid.String(), quoteID); err == nil {
			quoteSender = qm.SenderName
			quoteText = qm.Body
			if quoteText == "" {
				quoteText = messagePreview(*qm)
			}
			waMsg = &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{
					Text: proto.String(text),
					ContextInfo: &waE2E.ContextInfo{
						StanzaID:      proto.String(qm.ID),
						Participant:   proto.String(qm.SenderJID),
						QuotedMessage: &waE2E.Message{Conversation: proto.String(quoteText)},
					},
				},
			}
		}
	}
	if waMsg == nil {
		waMsg = &waE2E.Message{Conversation: proto.String(text)}
	}

	resp, err := m.cli.SendMessage(ctx, jid, waMsg)
	if err != nil {
		return nil, err
	}

	selfJID := ""
	if m.cli.Store.ID != nil {
		selfJID = m.cli.Store.ID.ToNonAD().String()
	}
	msg := &Message{
		ID:          resp.ID,
		ChatJID:     jid.ToNonAD().String(),
		SenderJID:   selfJID,
		SenderName:  "Ja",
		FromMe:      true,
		Timestamp:   resp.Timestamp.Unix(),
		MsgType:     "text",
		Body:        text,
		QuoteID:     quoteID,
		QuoteSender: quoteSender,
		QuoteText:   quoteText,
		AckStatus:   1,
		Reactions:   []ReactionItem{},
	}
	_ = m.store.UpsertMessage(*msg, false)
	m.hub.Publish("message", msg)
	m.hub.Publish("chat_updated", map[string]any{"jid": msg.ChatJID})
	return msg, nil
}

func (m *WAManager) EditMessage(ctx context.Context, chatJID, msgID, newText string) error {
	jid, err := parseTargetJID(chatJID)
	if err != nil {
		return err
	}
	jid = m.canonicalizeParsedJID(jid)
	editMsg := m.cli.BuildEdit(jid, msgID, &waE2E.Message{Conversation: proto.String(newText)})
	if _, err := m.cli.SendMessage(ctx, jid, editMsg); err != nil {
		return err
	}
	_ = m.store.UpdateMessageEdited(jid.String(), msgID, newText)
	m.hub.Publish("message_updated", map[string]any{"chat_jid": jid.String(), "id": msgID, "body": newText, "edited": true})
	m.hub.Publish("chat_updated", map[string]any{"jid": jid.String()})
	return nil
}

func (m *WAManager) RevokeMessage(ctx context.Context, chatJID, msgID string) error {
	jid, err := parseTargetJID(chatJID)
	if err != nil {
		return err
	}
	jid = m.canonicalizeParsedJID(jid)
	revokeMsg := m.cli.BuildRevoke(jid, types.EmptyJID, msgID)
	if _, err := m.cli.SendMessage(ctx, jid, revokeMsg); err != nil {
		return err
	}
	_ = m.store.MarkMessageDeleted(jid.String(), msgID)
	m.hub.Publish("message_updated", map[string]any{"chat_jid": jid.String(), "id": msgID, "deleted": true})
	m.hub.Publish("chat_updated", map[string]any{"jid": jid.String()})
	return nil
}

func (m *WAManager) SendReaction(ctx context.Context, chatJID, msgID, emoji string) error {
	jid, err := parseTargetJID(chatJID)
	if err != nil {
		return err
	}
	jid = m.canonicalizeParsedJID(jid)
	orig, err := m.store.GetMessage(jid.String(), msgID)
	if err != nil {
		return err
	}
	var senderJID types.JID
	if !orig.FromMe && orig.SenderJID != "" {
		senderJID, _ = types.ParseJID(orig.SenderJID)
	}
	rxMsg := m.cli.BuildReaction(jid, senderJID, msgID, emoji)
	if _, err := m.cli.SendMessage(ctx, jid, rxMsg); err != nil {
		return err
	}
	self := ""
	if m.cli.Store.ID != nil {
		self = m.cli.Store.ID.ToNonAD().String()
	}
	reactions, _ := m.store.UpsertReaction(jid.String(), msgID, self, emoji)
	m.hub.Publish("message_updated", map[string]any{"chat_jid": jid.String(), "id": msgID, "reactions": reactions})
	return nil
}

// removeFileAndThumbnailCache deletes a temporary captured photo from disk along with
// any freedesktop / Sailfish OS cached thumbnails for its file:// URI.
func removeFileAndThumbnailCache(filePath string) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	realPath, _ := filepath.EvalSymlinks(absPath)
	if err := os.Remove(absPath); err != nil && !os.IsNotExist(err) {
		log.Printf("[wa] cleanup source media %q warning: %v", absPath, err)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return
	}
	candidates := []string{absPath}
	if realPath != "" && realPath != absPath {
		candidates = append(candidates, realPath)
	}
	thumbDirs := []string{
		filepath.Join(home, ".cache", "thumbnails", "normal"),
		filepath.Join(home, ".cache", "thumbnails", "large"),
		filepath.Join(home, ".cache", "thumbnails", "x-large"),
		filepath.Join(home, ".cache", "thumbnails", "xx-large"),
		filepath.Join(home, ".cache", "thumbnails", "fail", "gnome-thumbnail-factory"),
		filepath.Join(home, ".cache", "org.nemomobile", "thumbnails"),
	}
	for _, cand := range candidates {
		uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(cand)}).String()
		sum := md5.Sum([]byte(uri))
		thumbName := hex.EncodeToString(sum[:]) + ".png"
		for _, dir := range thumbDirs {
			_ = os.Remove(filepath.Join(dir, thumbName))
		}
	}
}

func (m *WAManager) SendMedia(ctx context.Context, target, filePath, mediaKind, caption string, durationSec int, ptt bool, deleteSource bool) (*Message, error) {
	if !m.cli.IsConnected() {
		return nil, errors.New("brak połączenia z WhatsApp")
	}
	jid, err := parseTargetJID(target)
	if err != nil {
		return nil, err
	}
	jid = m.canonicalizeParsedJID(jid)
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("plik jest pusty")
	}
	dataLen := int64(len(data))
	if deleteSource {
		defer clear(data)
	}

	fileName := filepath.Base(filePath)
	ext := strings.ToLower(filepath.Ext(fileName))
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	if mediaKind == "" {
		switch {
		case strings.HasPrefix(mimeType, "image/webp"):
			mediaKind = "sticker"
		case strings.HasPrefix(mimeType, "image/"):
			mediaKind = "image"
		case strings.HasPrefix(mimeType, "video/"):
			mediaKind = "video"
		case strings.HasPrefix(mimeType, "audio/"):
			mediaKind = "audio"
		default:
			mediaKind = "document"
		}
	}

	var waMediaType whatsmeow.MediaType
	switch mediaKind {
	case "image", "sticker":
		waMediaType = whatsmeow.MediaImage
	case "video":
		waMediaType = whatsmeow.MediaVideo
	case "audio":
		waMediaType = whatsmeow.MediaAudio
		if ptt && (ext == ".ogg" || ext == ".opus") {
			mimeType = "audio/ogg; codecs=opus"
		}
	default:
		mediaKind = "document"
		waMediaType = whatsmeow.MediaDocument
	}

	up, err := m.cli.Upload(ctx, data, waMediaType)
	if err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}

	var waMsg *waE2E.Message
	switch mediaKind {
	case "image":
		waMsg = &waE2E.Message{
			ImageMessage: &waE2E.ImageMessage{
				Caption:       proto.String(caption),
				Mimetype:      proto.String(mimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
			},
		}
	case "sticker":
		waMsg = &waE2E.Message{
			StickerMessage: &waE2E.StickerMessage{
				Mimetype:      proto.String("image/webp"),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
			},
		}
	case "video":
		waMsg = &waE2E.Message{
			VideoMessage: &waE2E.VideoMessage{
				Caption:       proto.String(caption),
				Mimetype:      proto.String(mimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
				Seconds:       proto.Uint32(uint32(durationSec)),
			},
		}
	case "audio":
		waMsg = &waE2E.Message{
			AudioMessage: &waE2E.AudioMessage{
				Mimetype:      proto.String(mimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
				Seconds:       proto.Uint32(uint32(durationSec)),
				PTT:           proto.Bool(ptt),
			},
		}
	default:
		waMsg = &waE2E.Message{
			DocumentMessage: &waE2E.DocumentMessage{
				Caption:       proto.String(caption),
				Title:         proto.String(fileName),
				FileName:      proto.String(fileName),
				Mimetype:      proto.String(mimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
			},
		}
	}

	resp, err := m.cli.SendMessage(ctx, jid, waMsg)
	if err != nil {
		return nil, err
	}

	// Keep the sent photo visible inside FishWhatsApp (encrypted at rest when Privacy Vault is active),
	// while immediately deleting the original camera capture + thumbnails from disk when deleteSource is set.
	relPath, _ := m.saveMediaFile(resp.ID, mimeType, fileName, data)
	if deleteSource {
		removeFileAndThumbnailCache(filePath)
	}
	selfJID := ""
	if m.cli.Store.ID != nil {
		selfJID = m.cli.Store.ID.ToNonAD().String()
	}
	msg := &Message{
		ID:              resp.ID,
		ChatJID:         jid.ToNonAD().String(),
		SenderJID:       selfJID,
		SenderName:      "Ja",
		FromMe:          true,
		Timestamp:       resp.Timestamp.Unix(),
		MsgType:         mediaKind,
		Caption:         caption,
		MediaPath:       relPath,
		MediaMime:       mimeType,
		MediaName:       fileName,
		MediaSize:       dataLen,
		MediaDuration:   durationSec,
		MediaDownloaded: relPath != "",
		AckStatus:       1,
		Reactions:       []ReactionItem{},
	}
	_ = m.store.UpsertMessage(*msg, false)
	m.hub.Publish("message", msg)
	m.hub.Publish("chat_updated", map[string]any{"jid": msg.ChatJID})
	return msg, nil
}

func (m *WAManager) SendStatus(ctx context.Context, text, filePath, bgColor string) error {
	if !m.cli.IsConnected() {
		return errors.New("brak połączenia z WhatsApp")
	}
	statusJID := types.StatusBroadcastJID
	var waMsg *waE2E.Message
	st := StatusItem{
		SenderName: "Mój status",
		Timestamp:  time.Now().Unix(),
		BgColor:    bgColor,
		Viewed:     true,
	}
	if m.cli.Store.ID != nil {
		st.SenderJID = m.cli.Store.ID.ToNonAD().String()
	}

	var fileData []byte
	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		fileData = data
		mimeType := http.DetectContentType(data)
		up, err := m.cli.Upload(ctx, data, whatsmeow.MediaImage)
		if err != nil {
			return err
		}
		waMsg = &waE2E.Message{
			ImageMessage: &waE2E.ImageMessage{
				Caption:       proto.String(text),
				Mimetype:      proto.String(mimeType),
				URL:           proto.String(up.URL),
				DirectPath:    proto.String(up.DirectPath),
				MediaKey:      up.MediaKey,
				FileEncSHA256: up.FileEncSHA256,
				FileSHA256:    up.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
			},
		}
		st.MsgType = "image"
		st.Caption = text
		st.MediaMime = mimeType
	} else {
		if bgColor == "" {
			bgColor = "#128C7E"
		}
		var argb uint32 = 0xFF128C7E
		if len(bgColor) == 7 && bgColor[0] == '#' {
			var rgb uint32
			if _, err := fmt.Sscanf(bgColor[1:], "%x", &rgb); err == nil {
				argb = 0xFF000000 | rgb
			}
		}
		waMsg = &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:           proto.String(text),
				BackgroundArgb: proto.Uint32(argb),
				TextArgb:       proto.Uint32(0xFFFFFFFF),
			},
		}
		st.MsgType = "text"
		st.Body = text
	}

	resp, err := m.cli.SendMessage(ctx, statusJID, waMsg)
	if err != nil {
		return err
	}
	st.ID = resp.ID
	if filePath != "" && len(fileData) > 0 {
		if rel, err := m.saveMediaFile("status_"+resp.ID, st.MediaMime, filepath.Base(filePath), fileData); err == nil {
			st.MediaPath = rel
		}
	}
	_ = m.store.UpsertStatus(st)
	m.hub.Publish("status_updated", st)
	return nil
}

// === Read Receipts, Typing Indicators, Presence & Group Info ===
// Sends throttled read/typing signals, subscribes to contact presence, creates groups, and fetches group details.
func (m *WAManager) MarkChatRead(ctx context.Context, chatJID string) error {
	chatJID = m.CanonicalChatJID(chatJID)
	ids, _ := m.store.UnreadIncomingMessageIDs(chatJID)
	m.store.MarkIncomingReadLocally(chatJID)
	if m.notifier != nil {
		m.notifier.ClearChat(chatJID)
	}
	m.hub.Publish("chat_updated", map[string]any{"jid": chatJID})
	m.emitState()

	if m.cli.IsConnected() && len(ids) > 0 {
		if jid, err := types.ParseJID(chatJID); err == nil {
			// Natural human-like read delay (1.2s - 2.4s) rather than instant 5ms bot receipts
			go func(target types.JID, msgIDs []string) {
				delay := time.Duration(1200+rand.Intn(1200)) * time.Millisecond
				select {
				case <-m.rootCtx.Done():
					return
				case <-time.After(delay):
				}
				if m.cli.IsConnected() {
					_ = m.cli.MarkRead(m.rootCtx, msgIDs, time.Now(), target, types.EmptyJID)
				}
			}(jid, ids)
		}
	}
	return nil
}

func (m *WAManager) SendTyping(ctx context.Context, chatJID, state string) error {
	if !m.cli.IsConnected() {
		return nil
	}
	jid, err := parseTargetJID(chatJID)
	if err != nil {
		return err
	}
	jid = m.canonicalizeParsedJID(jid)
	norm := jid.String()
	// Hard server-friendly throttle: never send composing/recording more than once per 12s per chat
	if state == "composing" || state == "recording" {
		m.mu.Lock()
		last := m.lastTypingOut[norm]
		if time.Since(last) < 12*time.Second {
			m.mu.Unlock()
			return nil
		}
		m.lastTypingOut[norm] = time.Now()
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		delete(m.lastTypingOut, norm)
		m.mu.Unlock()
	}

	cp := types.ChatPresencePaused
	media := types.ChatPresenceMediaText
	if state == "composing" {
		cp = types.ChatPresenceComposing
	} else if state == "recording" {
		cp = types.ChatPresenceComposing
		media = types.ChatPresenceMediaAudio
	}
	return m.cli.SendChatPresence(ctx, jid, cp, media)
}

func (m *WAManager) SubscribePresence(ctx context.Context, jidStr string) {
	jidStr = m.CanonicalChatJID(jidStr)
	if !m.cli.IsConnected() || strings.HasSuffix(jidStr, "@g.us") {
		return
	}
	if jid, err := types.ParseJID(jidStr); err == nil {
		_ = m.cli.SubscribePresence(ctx, jid)
	}
}

func (m *WAManager) GetPresence(jidStr string) map[string]any {
	jidStr = m.CanonicalChatJID(jidStr)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if p, ok := m.presenceMap[jidStr]; ok {
		return p
	}
	return map[string]any{"jid": jidStr, "online": false, "last_seen": int64(0)}
}

func (m *WAManager) CreateGroup(ctx context.Context, name string, participants []string) (*Chat, error) {
	if !m.cli.IsConnected() {
		return nil, errors.New("brak połączenia z WhatsApp")
	}
	var jids []types.JID
	for _, p := range participants {
		if j, err := parseTargetJID(p); err == nil {
			jids = append(jids, j)
		}
	}
	info, err := m.cli.CreateGroup(ctx, whatsmeow.ReqCreateGroup{
		Name:         name,
		Participants: jids,
	})
	if err != nil {
		return nil, err
	}
	c := Chat{
		JID:       info.JID.String(),
		Name:      info.Name,
		IsGroup:   true,
		UpdatedAt: time.Now().Unix(),
	}
	_ = m.store.UpsertChat(c)
	m.hub.Publish("chat_updated", map[string]any{"jid": c.JID})
	return &c, nil
}

func (m *WAManager) GetChatDetails(ctx context.Context, chatJID string) (map[string]any, error) {
	chatJID = m.CanonicalChatJID(chatJID)
	chat, _ := m.store.GetChat(chatJID)
	out := map[string]any{
		"jid":      chatJID,
		"name":     m.resolveNameWithLID(chatJID),
		"phone":    m.resolvePhoneForJID(chatJID),
		"is_group": strings.HasSuffix(chatJID, "@g.us"),
		"presence": m.GetPresence(chatJID),
	}
	if chat != nil {
		out["chat"] = chat
	}
	if strings.HasSuffix(chatJID, "@g.us") && m.cli != nil && m.cli.IsConnected() {
		if jid, err := types.ParseJID(chatJID); err == nil {
			if gi, err := m.cli.GetGroupInfo(ctx, jid); err == nil && gi != nil {
				learned := m.ingestGroupParticipants(gi.Participants)
				groupName := strings.TrimSpace(gi.Name)
				if groupName == "" {
					groupName = m.formatGroupFallbackName(gi.Participants)
				}
				if groupName != "" {
					out["name"] = groupName
					_ = m.store.UpsertChat(Chat{
						JID:     chatJID,
						Name:    groupName,
						IsGroup: true,
					})
				}
				parts := make([]map[string]any, 0, len(gi.Participants))
				for _, p := range gi.Participants {
					canon := p.PhoneNumber.ToNonAD()
					if canon.IsEmpty() {
						canon = m.canonicalizeParsedJID(p.JID)
					}
					pj := canon.String()
					pName := m.resolveNameWithLID(pj)
					if isPlaceholderChatName(pj, pName) && !p.LID.IsEmpty() {
						cand := m.resolveNameWithLID(p.LID.ToNonAD().String())
						if !isPlaceholderChatName(p.LID.ToNonAD().String(), cand) {
							pName = cand
						}
					}
					if isPlaceholderChatName(pj, pName) && strings.TrimSpace(p.Username) != "" {
						pName = "@" + strings.TrimPrefix(strings.TrimSpace(p.Username), "@")
					}
					if isPlaceholderChatName(pj, pName) && !isObfuscatedDisplayName(p.DisplayName) {
						pName = strings.TrimSpace(p.DisplayName)
					}
					parts = append(parts, map[string]any{
						"jid":            pj,
						"name":           pName,
						"phone":          m.resolvePhoneForJID(pj),
						"is_admin":       p.IsAdmin,
						"is_super_admin": p.IsSuperAdmin,
					})
				}
				out["topic"] = gi.Topic
				out["participants"] = parts
				out["owner"] = gi.OwnerJID.String()
				if learned {
					go m.RefreshContactNamesFromLocalDB()
				}
			}
		}
	}
	return out, nil
}

// Unused helper guard for waCommon import if needed for key construction
var _ = (*waCommon.MessageKey)(nil)
