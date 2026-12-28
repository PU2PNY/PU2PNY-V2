package main

import (
	"crypto/sha256"
	"encoding/hex"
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

func writeFileAtomicSync(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if df, err := os.Open(dir); err == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return nil
}

func writeSetupState(name string, data []byte) error {
	setupMu.Lock()
	defer setupMu.Unlock()
	return writeFileAtomicSync(setupStatePath(name), data, 0o600)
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

func hasConfiguredProtocol() bool {
	c := loadConfig()
	return strings.TrimSpace(c.Callsign) != "" && strings.TrimSpace(c.Protocol) != "" && c.RXHz > 0
}

func healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "service": "pu2pnyd", "id": deviceID(), "version": currentVersion(), "run_id": runID, "host": mdnsHost()})
}

// deviceID lets the panel recognize this same hotspot after its IP address changed,
// without exposing the MAC address itself.
func deviceID() string {
	for _, ifc := range []string{"wlan0", "eth0"} {
		if mac := readTrim("/sys/class/net/" + ifc + "/address"); mac != "" {
			sum := sha256.Sum256([]byte("pu2pny:" + mac))
			return hex.EncodeToString(sum[:6])
		}
	}
	return ""
}

var spaRoutes = map[string]bool{
	"/dashboard":     true,
	"/live":          true,
	"/internet":      true,
	"/internet.html": true,
	"/hotspot":       true,
	"/hotspot.html":  true,
	"/protocols":     true,
	"/direct":        true,
	"/direct.html":   true,
	"/aprs":          true,
	"/aprs.html":     true,
	"/history":       true,
	"/history.html":  true,
	"/display":       true,
	"/display.html":  true,
	"/system":        true,
	"/system.html":   true,
	"/expert":        true,
	"/expert.html":   true,
}

func rootOrStaticHandler() http.Handler {
	files := http.FileServer(http.Dir(wwwDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" {
			st := getWifi()
			wifiUp := st["state"] == "connected"
			if !wifiUp {
				_, _, _, staUp := wifiLinkMetrics()
				wifiUp = staUp && len(ipv4Of(apIface)) > 0
			}
			if !setupIsComplete() && !wifiUp {
				http.Redirect(w, r, "/wizard", http.StatusFound)
				return
			}
			if !hasConfiguredProtocol() {
				http.Redirect(w, r, "/protocols", http.StatusFound)
				return
			}
		}
		if p == "/" || p == "/index.html" || spaRoutes[p] {
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
			http.ServeFile(w, r, filepath.Join(wwwDir, "index.html"))
			return
		}
		if strings.HasPrefix(p, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if strings.HasSuffix(p, ".html") {
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		}
		files.ServeHTTP(w, r)
	})
}
