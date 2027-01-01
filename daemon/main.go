package main

// main.go - Entry point for harbour-fishwhatsappd managing the SSE hub, logging, SQLite store, WhatsApp engine, and HTTP API.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// === Server-Sent Events Broadcast Hub ===
// Tracks connected QML bridge subscribers and broadcasts real-time WhatsApp and VoIP state updates.
type SSEEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type EventHub struct {
	mu      sync.RWMutex
	clients map[chan []byte]struct{}
}

func NewEventHub() *EventHub {
	return &EventHub{
		clients: make(map[chan []byte]struct{}),
	}
}

func (h *EventHub) Subscribe() chan []byte {
	ch := make(chan []byte, 128)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *EventHub) Unsubscribe(ch chan []byte) {
	h.mu.Lock()
	if _, ok := h.clients[ch]; ok {
		delete(h.clients, ch)
		close(ch)
	}
	h.mu.Unlock()
}

func (h *EventHub) Publish(eventType string, data any) {
	payload, err := json.Marshal(SSEEvent{Type: eventType, Data: data})
	if err != nil {
		return
	}
	h.mu.RLock()
	for ch := range h.clients {
		select {
		case ch <- payload:
		default:
			// Drop oldest if client is temporarily slow
		}
	}
	h.mu.RUnlock()
}

// === Storage Paths & Log Rotation ===
// Resolves the per-user data directory and mirrors daemon logs to stderr and a size-capped log file.
func defaultDataDir() string {
	if d := os.Getenv("FISHWHATSAPP_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "/home/defaultuser"
	}
	return filepath.Join(home, ".local", "share", "harbour-fishwhatsapp")
}

func setupDaemonLogging(dataDir string) (*os.File, io.Writer) {
	logPath := filepath.Join(dataDir, "daemon.log")
	// Simple rotation if log exceeds 2 MB
	if info, err := os.Stat(logPath); err == nil && info.Size() > 2*1024*1024 {
		_ = os.Rename(logPath, logPath+".old")
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.SetFlags(log.LstdFlags | log.Lmicroseconds)
		return nil, os.Stderr
	}
	mw := io.MultiWriter(os.Stderr, f)
	log.SetOutput(mw)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	return f, mw
}

func generateAPIToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("generate api token: %v", err)
	}
	return hex.EncodeToString(b)
}

func writeTokenFileAtomic(path, token string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(token+"\n"), 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	return os.Rename(tmp, path)
}

// === Daemon Startup & Graceful Shutdown ===
// Initializes storage, D-Bus notifications, WhatsApp/VoIP managers, and the loopback HTTP server.
func main() {
	hardenProcessMemory()

	addr := flag.String("addr", "127.0.0.1:18745", "local HTTP/SSE listen address")
	dataDir := flag.String("data", defaultDataDir(), "data directory for databases and media")
	flag.Parse()

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatalf("create data dir: %v", err)
	}
	_ = os.Chmod(*dataDir, 0o700)
	for _, sub := range []string{"media", "avatars", "tmp"} {
		subPath := filepath.Join(*dataDir, sub)
		_ = os.MkdirAll(subPath, 0o700)
		_ = os.Chmod(subPath, 0o700)
	}

	apiToken := generateAPIToken()
	tokenPath := filepath.Join(*dataDir, "api.token")
	if err := writeTokenFileAtomic(tokenPath, apiToken); err != nil {
		log.Fatalf("write api token: %v", err)
	}
	defer os.Remove(tokenPath)

	logFile, logWriter := setupDaemonLogging(*dataDir)
	if logFile != nil {
		defer logFile.Close()
	}

	store, err := OpenAppStore(filepath.Join(*dataDir, "app.db"))
	if err != nil {
		log.Fatalf("open app store: %v", err)
	}
	defer store.Close()

	hub := NewEventHub()
	notifier := NewNotifier()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	wa, err := NewWAManager(ctx, *dataDir, store, hub, notifier, logWriter)
	if err != nil {
		log.Fatalf("init WhatsApp manager: %v", err)
	}
	defer wa.Close()

	api := NewAPIServer(*dataDir, store, wa, wa.voip, hub)
	api.SetAPIToken(apiToken)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("[fishwhatsappd] listening on http://%s (data=%s)", *addr, *dataDir)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	// Auto-connect in background if already paired, or start QR channel
	go wa.Start(ctx)

	<-ctx.Done()
	log.Printf("[fishwhatsappd] shutting down...")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	_ = srv.Shutdown(shutCtx)
}
