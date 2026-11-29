package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCaptiveProbeDeduplicationIsPerClient(t *testing.T) {
	captiveMu.Lock()
	old := captiveLastByClient
	captiveLastByClient = map[string]time.Time{}
	captiveMu.Unlock()
	defer func() {
		captiveMu.Lock()
		captiveLastByClient = old
		captiveMu.Unlock()
	}()

	first := httptest.NewRequest(http.MethodGet, "/generate_204", nil)
	first.RemoteAddr = "10.43.0.2:41000"
	firstRec := httptest.NewRecorder()
	captiveHandler(firstRec, first)
	if firstRec.Code != http.StatusFound {
		t.Fatalf("first probe should redirect, got %d", firstRec.Code)
	}

	second := httptest.NewRequest(http.MethodGet, "/gen_204", nil)
	second.RemoteAddr = "10.43.0.2:41001"
	secondRec := httptest.NewRecorder()
	captiveHandler(secondRec, second)
	if secondRec.Code != http.StatusNoContent {
		t.Fatalf("second probe from same client should return 204, got %d", secondRec.Code)
	}

	other := httptest.NewRequest(http.MethodGet, "/hotspot-detect.html", nil)
	other.RemoteAddr = "10.43.0.3:42000"
	otherRec := httptest.NewRecorder()
	captiveHandler(otherRec, other)
	if otherRec.Code != http.StatusFound {
		t.Fatalf("first probe from another client should redirect, got %d", otherRec.Code)
	}
}
