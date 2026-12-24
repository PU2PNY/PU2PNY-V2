package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	setupDataDir = envOr("PU2PNY_DATA_DIR", "/var/lib/pu2pny")
	setupMu      sync.Mutex
)

func setupStatePath(name string) string {
	return filepath.Join(setupDataDir, name)
}

func writeSetupState(name string, data []byte) error {
	setupMu.Lock()
	defer setupMu.Unlock()
	if err := os.MkdirAll(setupDataDir, 0o755); err != nil {
		return err
	}
	path := setupStatePath(name)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func setupIsComplete() bool {
	st, err := os.Stat(setupStatePath("setup-complete"))
	return err == nil && st.Mode().IsRegular()
}

func sameSetupOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func languageHandler(w http.ResponseWriter, r *http.Request) {
	path := setupStatePath("language")
	switch r.Method {
	case http.MethodGet:
		lang := "pt"
		selected := false
		if b, err := os.ReadFile(path); err == nil {
			v := strings.ToLower(strings.TrimSpace(string(b)))
			if v == "pt" || v == "en" || v == "es" {
				lang, selected = v, true
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"language": lang, "selected": selected})
	case http.MethodPost:
		if !sameSetupOrigin(r) {
			http.Error(w, "request rejected", http.StatusForbidden)
			return
		}
		var in struct {
			Language string `json:"language"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "idioma inválido"})
			return
		}
		lang := strings.ToLower(strings.TrimSpace(in.Language))
		if lang != "pt" && lang != "en" && lang != "es" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "idioma não suportado"})
			return
		}
		if err := writeSetupState("language", []byte(lang+"\n")); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "não foi possível salvar o idioma"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "language": lang, "selected": true})
	default:
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
	}
}

func setupCompleteHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"complete": setupIsComplete()})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !sameSetupOrigin(r) {
		http.Error(w, "request rejected", http.StatusForbidden)
		return
	}
	var in struct {
		Complete bool `json:"complete"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || !in.Complete {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "confirme a conclusão da configuração inicial"})
		return
	}
	if err := writeSetupState("setup-complete", []byte("complete\n")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "não foi possível concluir a configuração inicial"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "complete": true})
}

func wizardHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeFile(w, r, filepath.Join(wwwDir, "wizard.html"))
}

func rootOrStaticHandler() http.Handler {
	files := http.FileServer(http.Dir(wwwDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && !setupIsComplete() {
			http.Redirect(w, r, "/wizard", http.StatusFound)
			return
		}
		files.ServeHTTP(w, r)
	})
}
