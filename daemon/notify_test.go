package main

import (
	"testing"
	"time"
)

func TestBuildMessageNotificationHints(t *testing.T) {
	ts := time.Date(2026, 12, 29, 13, 30, 0, 0, time.UTC)
	hints := buildMessageNotificationHints("48123456789@s.whatsapp.net", "Jan", "Cześć!", 3, ts)

	if got := hints["category"].Value(); got != "x-nemo.messaging.im" {
		t.Fatalf("category = %v, want x-nemo.messaging.im", got)
	}
	if got := hints["x-nemo-feedback"].Value(); got != "chat_exists,chat" {
		t.Fatalf("x-nemo-feedback = %v, want chat_exists,chat", got)
	}
	if got := hints["x-nemo-display-on"].Value(); got != true {
		t.Fatalf("x-nemo-display-on = %v, want true", got)
	}
	if got := hints["x-nemo-priority"].Value(); got != int32(120) {
		t.Fatalf("x-nemo-priority = %v, want 120", got)
	}
	if got := hints["x-nemo-item-count"].Value(); got != int32(3) {
		t.Fatalf("x-nemo-item-count = %v, want 3", got)
	}
	if got := hints["x-nemo-timestamp"].Value(); got != "2026-12-29T13:30:00Z" {
		t.Fatalf("x-nemo-timestamp = %v, want 2026-12-29T13:30:00Z", got)
	}
	if got := hints["x-nemo-owner"].Value(); got != "harbour-fishwhatsapp" {
		t.Fatalf("x-nemo-owner = %v, want harbour-fishwhatsapp", got)
	}
	if got := hints["x-nemo-user-removable"].Value(); got != true {
		t.Fatalf("x-nemo-user-removable = %v, want true", got)
	}

	// Minimum item count is clamped to 1
	hintsZero := buildMessageNotificationHints("48123456789@s.whatsapp.net", "Jan", "Hej", 0, ts)
	if got := hintsZero["x-nemo-item-count"].Value(); got != int32(1) {
		t.Fatalf("x-nemo-item-count(0) = %v, want 1", got)
	}

	// Silent in-call notifications omit NGFD audible feedback so call audio routing is undisturbed
	hintsSilent := buildMessageNotificationHintsEx("48123456789@s.whatsapp.net", "Jan", "Hej", 2, ts, true)
	if _, exists := hintsSilent["x-nemo-feedback"]; exists {
		t.Fatalf("silent notification must not include x-nemo-feedback")
	}
	if _, exists := hintsSilent["x-nemo-display-on"]; exists {
		t.Fatalf("silent notification must not wake display via x-nemo-display-on")
	}
	if got := hintsSilent["x-nemo-item-count"].Value(); got != int32(2) {
		t.Fatalf("silent x-nemo-item-count = %v, want 2", got)
	}
}
