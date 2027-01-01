package main

// api.go - Loopback HTTP/JSON and SSE server exposing WhatsApp, media, status, and VoIP controls to QML.

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// === Server Initialization & JSON Helpers ===
// Wires daemon dependencies into APIServer and provides common JSON encode/decode response helpers.
type APIServer struct {
	dataDir  string
	store    *AppStore
	wa       *WAManager
	voip     *VoIPManager
	hub      *EventHub
	apiToken string
}

func NewAPIServer(dataDir string, store *AppStore, wa *WAManager, voip *VoIPManager, hub *EventHub) *APIServer {
	return &APIServer{
		dataDir: dataDir,
		store:   store,
		wa:      wa,
		voip:    voip,
		hub:     hub,
	}
}

func (a *APIServer) SetAPIToken(apiToken string) {
	a.apiToken = apiToken
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(dst)
}

// === HTTP Route Registration ===
// Registers REST endpoints for health, pairing, chats, messages, statuses, VoIP calls, and static media.
func (a *APIServer) Routes() http.Handler {
	mux := http.NewServeMux()

	// Health & state
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		if !a.isRequestAuthenticated(r) {
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		var callSnap any
		if a.voip != nil {
			callSnap = a.voip.Snapshot()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "state": a.wa.State(), "call": callSnap})
	})
	mux.HandleFunc("/api/logs", func(w http.ResponseWriter, r *http.Request) {
		data, err := os.ReadFile(filepath.Join(a.dataDir, "daemon.log"))
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		lines := strings.Split(string(data), "\n")
		if len(lines) > 250 {
			lines = lines[len(lines)-250:]
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(strings.Join(lines, "\n")))
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.wa.State())
	})
	mux.HandleFunc("/api/presence", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Active bool `json:"active"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		a.wa.SetAppActive(r.Context(), body.Active)
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/settings/voip", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		a.voip.SetEnabled(body.Enabled)
		a.wa.emitState()
		writeJSON(w, 200, map[string]any{"ok": true, "voip_enabled": a.voip.IsEnabled()})
	})
	mux.HandleFunc("/api/sync", func(w http.ResponseWriter, r *http.Request) {
		go a.wa.SyncContactsAndGroups(a.wa.rootCtx, true)
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/events", a.handleSSE)

	// Pairing & session
	mux.HandleFunc("/api/qr.png", func(w http.ResponseWriter, r *http.Request) {
		png, err := a.wa.QRImagePNG()
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(png)
	})
	mux.HandleFunc("/api/pair/qr", func(w http.ResponseWriter, r *http.Request) {
		go a.wa.StartQRLogin(a.wa.rootCtx)
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/pair/phone", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Phone string `json:"phone"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		code, err := a.wa.RequestPairingCode(r.Context(), body.Phone)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "code": code})
	})
	mux.HandleFunc("/api/reconnect", func(w http.ResponseWriter, r *http.Request) {
		if err := a.wa.Reconnect(); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/logout", func(w http.ResponseWriter, r *http.Request) {
		if err := a.wa.Logout(r.Context()); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/reset", func(w http.ResponseWriter, r *http.Request) {
		if err := a.wa.ResetAllData(r.Context()); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	// Chats & contacts
	mux.HandleFunc("/api/chats", func(w http.ResponseWriter, r *http.Request) {
		archived := r.URL.Query().Get("archived") == "1"
		q := r.URL.Query().Get("q")
		chats, err := a.store.ListChats(archived, q)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "chats": chats, "total_unread": a.store.TotalUnread()})
	})
	mux.HandleFunc("/api/chat/info", func(w http.ResponseWriter, r *http.Request) {
		jid := a.wa.CanonicalChatJID(r.URL.Query().Get("jid"))
		go a.wa.SubscribePresence(a.wa.rootCtx, jid)
		a.wa.QueueAvatar(jid)
		info, err := a.wa.GetChatDetails(r.Context(), jid)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "info": info})
	})
	mux.HandleFunc("/api/chat/flags", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID        string `json:"jid"`
			Archived   *bool  `json:"archived"`
			Pinned     *bool  `json:"pinned"`
			MutedUntil *int64 `json:"muted_until"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		jid := a.wa.CanonicalChatJID(body.JID)
		if err := a.store.SetChatFlags(jid, body.Archived, body.Pinned, body.MutedUntil); err != nil {
			writeErr(w, 500, err)
			return
		}
		a.hub.Publish("chat_updated", map[string]any{"jid": jid})
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/chat/read", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID string `json:"jid"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		_ = a.wa.MarkChatRead(r.Context(), body.JID)
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/chat/typing", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID   string `json:"jid"`
			State string `json:"state"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		_ = a.wa.SendTyping(r.Context(), body.JID, body.State)
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/contacts", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		list, err := a.store.ListContacts(q)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "contacts": list})
	})
	mux.HandleFunc("/api/groups/create", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name         string   `json:"name"`
			Participants []string `json:"participants"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		c, err := a.wa.CreateGroup(r.Context(), body.Name, body.Participants)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "chat": c})
	})

	// Messages
	mux.HandleFunc("/api/messages", func(w http.ResponseWriter, r *http.Request) {
		jid := a.wa.CanonicalChatJID(r.URL.Query().Get("jid"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		beforeTS, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		msgs, err := a.store.ListMessages(jid, limit, beforeTS)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "messages": msgs})
	})
	mux.HandleFunc("/api/messages/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		msgs, err := a.store.SearchMessages(q, 60)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "messages": msgs})
	})
	mux.HandleFunc("/api/messages/send", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID     string `json:"jid"`
			Text    string `json:"text"`
			QuoteID string `json:"quote_id"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		msg, err := a.wa.SendText(r.Context(), body.JID, body.Text, body.QuoteID)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
	})
	mux.HandleFunc("/api/messages/send_media", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID          string `json:"jid"`
			FilePath     string `json:"file_path"`
			MediaKind    string `json:"media_kind"`
			Caption      string `json:"caption"`
			DurationSec  int    `json:"duration_sec"`
			PTT          bool   `json:"ptt"`
			DeleteSource bool   `json:"delete_source"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		msg, err := a.wa.SendMedia(r.Context(), body.JID, body.FilePath, body.MediaKind, body.Caption, body.DurationSec, body.PTT, body.DeleteSource)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
	})
	mux.HandleFunc("/api/messages/edit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID   string `json:"jid"`
			MsgID string `json:"msg_id"`
			Text  string `json:"text"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.wa.EditMessage(r.Context(), body.JID, body.MsgID, body.Text); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/messages/revoke", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID   string `json:"jid"`
			MsgID string `json:"msg_id"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.wa.RevokeMessage(r.Context(), body.JID, body.MsgID); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/messages/react", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID   string `json:"jid"`
			MsgID string `json:"msg_id"`
			Emoji string `json:"emoji"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.wa.SendReaction(r.Context(), body.JID, body.MsgID, body.Emoji); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/messages/download", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			JID   string `json:"jid"`
			MsgID string `json:"msg_id"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		rel, err := a.wa.DownloadMessageMedia(r.Context(), body.JID, body.MsgID)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "media_path": rel})
	})

	// Statuses
	mux.HandleFunc("/api/statuses", func(w http.ResponseWriter, r *http.Request) {
		list, err := a.store.ListStatuses()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "statuses": list})
	})
	mux.HandleFunc("/api/statuses/post", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text     string `json:"text"`
			FilePath string `json:"file_path"`
			BgColor  string `json:"bg_color"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.wa.SendStatus(r.Context(), body.Text, body.FilePath, body.BgColor); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/statuses/view", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		_ = a.store.MarkStatusViewed(body.ID)
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	// VoIP Calls
	mux.HandleFunc("/api/calls", func(w http.ResponseWriter, r *http.Request) {
		logs, err := a.store.ListCallLogs(100)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "calls": logs, "active": a.voip.Snapshot()})
	})
	mux.HandleFunc("/api/call/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.voip.Snapshot())
	})
	mux.HandleFunc("/api/call/start", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target   string   `json:"target"`
			GroupJID string   `json:"group_jid"`
			Targets  []string `json:"targets"`
			Video    bool     `json:"video"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		var snap CallSnapshot
		var err error
		if body.GroupJID != "" || len(body.Targets) > 0 {
			snap, err = a.voip.StartGroupCall(r.Context(), body.GroupJID, body.Targets, body.Video)
		} else {
			snap, err = a.voip.StartCall(r.Context(), body.Target, body.Video)
		}
		if err != nil {
			log.Printf("[api] /api/call/start error (target=%q group=%q video=%v): %v", body.Target, body.GroupJID, body.Video, err)
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "call": snap})
	})
	mux.HandleFunc("/api/call/answer", func(w http.ResponseWriter, r *http.Request) {
		if err := a.voip.Answer(); err != nil {
			log.Printf("[api] /api/call/answer error: %v", err)
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "call": a.voip.Snapshot()})
	})
	mux.HandleFunc("/api/call/reject", func(w http.ResponseWriter, r *http.Request) {
		if err := a.voip.Reject(); err != nil {
			log.Printf("[api] /api/call/reject error: %v", err)
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/call/hangup", func(w http.ResponseWriter, r *http.Request) {
		if err := a.voip.Hangup(); err != nil {
			log.Printf("[api] /api/call/hangup error: %v", err)
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/call/mute", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Muted bool `json:"muted"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		_ = a.voip.SetMuted(body.Muted)
		writeJSON(w, 200, map[string]any{"ok": true, "call": a.voip.Snapshot()})
	})
	mux.HandleFunc("/api/call/route", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Route string `json:"route"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		_ = a.voip.SetAudioRoute(body.Route)
		writeJSON(w, 200, map[string]any{"ok": true, "call": a.voip.Snapshot()})
	})
	mux.HandleFunc("/api/call/volume", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Volume int `json:"volume"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		_ = a.voip.SetCallVolume(body.Volume)
		writeJSON(w, 200, map[string]any{"ok": true, "call": a.voip.Snapshot()})
	})
	mux.HandleFunc("/api/call/video", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
			Accept  bool `json:"accept"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		var err error
		if body.Accept {
			err = a.voip.AcceptVideoUpgrade()
		} else {
			err = a.voip.SetVideoEnabled(body.Enabled)
		}
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "call": a.voip.Snapshot()})
	})
	mux.HandleFunc("/api/call/react", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Emoji string `json:"emoji"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.voip.SendReaction(body.Emoji); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/call/hand", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Raised bool `json:"raised"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.voip.SetHandRaised(body.Raised); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/call/add_participant", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target string `json:"target"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := a.voip.AddParticipant(r.Context(), body.Target); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/call/video/remote.jpg", func(w http.ResponseWriter, r *http.Request) {
		p := a.voip.RemoteVideoPath()
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			http.Error(w, "no frame", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})

	// Static media & avatar serving (confined with Go os.Root against traversal and symlink escapes)
	mux.HandleFunc("/api/media/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/media/")
		serveRootFile(w, r, filepath.Join(a.dataDir, "media"), name)
	})
	mux.HandleFunc("/api/avatars/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/avatars/")
		serveRootFile(w, r, filepath.Join(a.dataDir, "avatars"), name)
	})

	return a.securityMiddleware(mux)
}

func isLoopbackHostHeader(rawHost string) bool {
	if rawHost == "" {
		return true
	}
	host := rawHost
	if h, _, err := net.SplitHostPort(rawHost); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func allowsQueryToken(path string) bool {
	return strings.HasPrefix(path, "/api/media/") ||
		strings.HasPrefix(path, "/api/avatars/") ||
		path == "/api/qr.png" ||
		path == "/api/call/video/remote.jpg"
}

func (a *APIServer) isRequestAuthenticated(r *http.Request) bool {
	if a.apiToken == "" {
		return true
	}
	cand := strings.TrimSpace(r.Header.Get("X-FishWhatsApp-Token"))
	if cand == "" {
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(auth, "Bearer ") {
			cand = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if cand == "" && r.Method == http.MethodGet && allowsQueryToken(r.URL.Path) {
		cand = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if len(cand) != len(a.apiToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cand), []byte(a.apiToken)) == 1
}

func (a *APIServer) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHostHeader(r.Host) || r.Header.Get("Origin") != "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.URL.Path != "/api/health" && !a.isRequestAuthenticated(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// === Sandboxed Media Serving & SSE Event Stream ===
// Confines media/avatar file reads with os.Root and streams live daemon events over Server-Sent Events.
func serveRootFile(w http.ResponseWriter, r *http.Request, dir, rawName string) {
	if rawName == "" || strings.ContainsAny(rawName, "/\\") || rawName == "." || rawName == ".." {
		http.Error(w, "invalid file name", http.StatusBadRequest)
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	defer root.Close()

	info, err := root.Stat(rawName)
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	http.ServeFileFS(w, r, root.FS(), rawName)
}

func (a *APIServer) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := a.hub.Subscribe()
	defer func() {
		a.hub.Unsubscribe(ch)
		// If UI closed completely, mark WhatsApp presence as unavailable
		a.hub.mu.RLock()
		remaining := len(a.hub.clients)
		a.hub.mu.RUnlock()
		if remaining == 0 {
			a.wa.SetAppActive(a.wa.rootCtx, false)
		}
	}()

	// Send initial snapshot immediately
	initState, _ := json.Marshal(SSEEvent{Type: "state", Data: a.wa.State()})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", initState)
	if a.voip != nil {
		initCall, _ := json.Marshal(SSEEvent{Type: "call", Data: a.voip.Snapshot()})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", initCall)
	}
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		}
	}
}
