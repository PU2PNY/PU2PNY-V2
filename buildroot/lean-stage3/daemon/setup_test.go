package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func useTempSetupDirs(t *testing.T) {
	t.Helper()
	oldData, oldWWW := setupDataDir, wwwDir
	setupDataDir = t.TempDir()
	wwwDir = t.TempDir()
	t.Cleanup(func() {
		setupDataDir, wwwDir = oldData, oldWWW
	})
}

func TestLanguageHandlerPersistsSelection(t *testing.T) {
	useTempSetupDirs(t)
	get := httptest.NewRecorder()
	languageHandler(get, httptest.NewRequest(http.MethodGet, "/api/language", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"selected":false`) {
		t.Fatalf("expected unselected default language, got %d %s", get.Code, get.Body.String())
	}

	post := httptest.NewRequest(http.MethodPost, "/api/language", strings.NewReader(`{"language":"en"}`))
	post.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	languageHandler(rec, post)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected language save 200, got %d %s", rec.Code, rec.Body.String())
	}

	check := httptest.NewRecorder()
	languageHandler(check, httptest.NewRequest(http.MethodGet, "/api/language", nil))
	if check.Code != http.StatusOK || !strings.Contains(check.Body.String(), `"language":"en"`) || !strings.Contains(check.Body.String(), `"selected":true`) {
		t.Fatalf("expected saved English selection, got %d %s", check.Code, check.Body.String())
	}
}

func TestLanguageHandlerRejectsUnsupportedLanguage(t *testing.T) {
	useTempSetupDirs(t)
	post := httptest.NewRequest(http.MethodPost, "/api/language", strings.NewReader(`{"language":"fr"}`))
	post.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	languageHandler(rec, post)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported language, got %d", rec.Code)
	}
}

func TestSetupCompleteHandlerPersistsCompletion(t *testing.T) {
	useTempSetupDirs(t)
	post := httptest.NewRequest(http.MethodPost, "/api/setup/complete", strings.NewReader(`{"complete":true}`))
	post.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	setupCompleteHandler(rec, post)
	if rec.Code != http.StatusOK || !setupIsComplete() {
		t.Fatalf("expected setup completion, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestRootRedirectsToWizardUntilComplete(t *testing.T) {
	useTempSetupDirs(t)
	if err := os.WriteFile(filepath.Join(wwwDir, "index.html"), []byte("dashboard"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := rootOrStaticHandler()
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/", nil))
	if first.Code != http.StatusFound || first.Header().Get("Location") != "/wizard" {
		t.Fatalf("expected first boot redirect to /wizard, got %d %q", first.Code, first.Header().Get("Location"))
	}
	if err := writeSetupState("setup-complete", []byte("complete\n")); err != nil {
		t.Fatal(err)
	}
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/", nil))
	if second.Code != http.StatusOK || second.Body.String() != "dashboard" {
		t.Fatalf("expected dashboard after setup, got %d %s", second.Code, second.Body.String())
	}
}
