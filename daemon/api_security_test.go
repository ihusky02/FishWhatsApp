package main

import (
	"net/http"
	"net/http/httptest"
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
