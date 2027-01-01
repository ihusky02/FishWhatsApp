package main

import (
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestServeRootFileBlocksTraversalAndSymlinkEscape(t *testing.T) {
	tmp := t.TempDir()
	mediaDir := filepath.Join(tmp, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}

	// Secret file outside mediaDir
	secretPath := filepath.Join(tmp, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	// Legitimate media file inside mediaDir
	validPath := filepath.Join(mediaDir, "photo.jpg")
	if err := os.WriteFile(validPath, []byte("JPEGDATA"), 0o644); err != nil {
		t.Fatalf("write valid file: %v", err)
	}

	// Symlink inside mediaDir pointing outside mediaDir
	escapeLink := filepath.Join(mediaDir, "escape.jpg")
	if err := os.Symlink(secretPath, escapeLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// 1. Valid file is served cleanly
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/media/photo.jpg", nil)
	serveRootFile(rec, req, mediaDir, "photo.jpg")
	if rec.Code != http.StatusOK || rec.Body.String() != "JPEGDATA" {
		t.Fatalf("expected 200 JPEGDATA, got %d %q", rec.Code, rec.Body.String())
	}

	// 2. Traversal and separator inputs are rejected with 400
	for _, bad := range []string{"", ".", "..", "../secret.txt", "sub/photo.jpg", `..\secret.txt`} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/media/test", nil)
		serveRootFile(rec, req, mediaDir, bad)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("input %q: expected 400, got %d", bad, rec.Code)
		}
	}

	// 3. Symlink escaping mediaDir is blocked by os.OpenRoot (404, never leaks secret)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/media/escape.jpg", nil)
	serveRootFile(rec, req, mediaDir, "escape.jpg")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("symlink escape: expected 404, got %d (%q)", rec.Code, rec.Body.String())
	}
}

func TestRemoveFileAndThumbnailCacheDeletesPhotoAndThumbnails(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	camDir := filepath.Join(fakeHome, "Pictures", "Camera")
	if err := os.MkdirAll(camDir, 0o755); err != nil {
		t.Fatal(err)
	}
	photoPath := filepath.Join(camDir, "20270101_065500.jpg")
	if err := os.WriteFile(photoPath, []byte("JPEGBYTES"), 0o644); err != nil {
		t.Fatal(err)
	}

	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(photoPath)}).String()
	sum := md5.Sum([]byte(uri))
	thumbName := hex.EncodeToString(sum[:]) + ".png"
	thumbDir := filepath.Join(fakeHome, ".cache", "thumbnails", "large")
	if err := os.MkdirAll(thumbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	thumbPath := filepath.Join(thumbDir, thumbName)
	if err := os.WriteFile(thumbPath, []byte("PNGTHUMB"), 0o644); err != nil {
		t.Fatal(err)
	}

	removeFileAndThumbnailCache(photoPath)

	if _, err := os.Stat(photoPath); !os.IsNotExist(err) {
		t.Fatalf("expected source photo to be deleted, stat err=%v", err)
	}
	if _, err := os.Stat(thumbPath); !os.IsNotExist(err) {
		t.Fatalf("expected cached thumbnail to be deleted, stat err=%v", err)
	}
}

func TestAPITokenHostAndOriginProtection(t *testing.T) {
	store, mgr := newTestWAManager(t)
	token := "unit-test-token-256bit"
	api := NewAPIServer(mgr.dataDir, store, mgr, nil, mgr.hub)
	api.SetAPIToken(token)
	handler := api.Routes()

	// Non-loopback Host rejected (DNS rebinding guard)
	req := httptest.NewRequest(http.MethodGet, "http://evil.example/api/chats", nil)
	req.Header.Set("X-FishWhatsApp-Token", token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for evil Host, got %d", rec.Code)
	}

	// Browser Origin rejected
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18745/api/chats", nil)
	req.Header.Set("X-FishWhatsApp-Token", token)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Origin header, got %d", rec.Code)
	}

	// Missing token rejected with 401
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18745/api/chats", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Valid token succeeds
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18745/api/chats", nil)
	req.Header.Set("X-FishWhatsApp-Token", token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", rec.Code)
	}
}
