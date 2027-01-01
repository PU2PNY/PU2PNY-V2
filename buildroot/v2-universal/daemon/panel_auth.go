package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Panel password. Daily use (talking, changing server, Direct, listening) stays free;
// terminal, backup, settings and updates ask for it.
//
// The factory password is public and shown on the screen, so it only opens one door:
// choosing the operator's own password. Nothing protected runs before that.
//
// Forgotten password: turn the hotspot off from the mains 4 times in a row, each time
// about one minute after turning it on. Who can do that has the hotspot in hands.

const (
	factoryPassword = "pu2pny73"
	panelCookie     = "pu2pny_painel"
	panelSession    = 12 * time.Hour
	panelKeep       = 180 * 24 * time.Hour // device where the person chose to save the password
	panelKeepMax    = 20                   // devices
	panelMinLen     = 8
	panelIter       = 20000
	recoverBoots    = 5 // the 4 short ones and the one that stays on
	recoverWindow   = 90 * time.Second
)

type panelSecret struct {
	Kind string `json:"kind"` // "pu2pny-panel-1"
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
	Iter int    `json:"iter"`
}

type panelTry struct {
	fails int
	until time.Time
}

type panelGate struct {
	mu       sync.Mutex
	hashing  sync.Mutex // one at a time: a Pi Zero has a single core
	sessions map[[32]byte]time.Time
	tries    map[string]panelTry
	kept     map[[32]byte]time.Time // saved devices; nil while the file was not read
	keptFor  string                 // the password they belong to
}

var panel = panelGate{sessions: map[[32]byte]time.Time{}, tries: map[string]panelTry{}}

// pbkdf2 with HMAC-SHA256, one 32-byte block (RFC 8018).
func panelHash(password string, salt []byte, iter int) []byte {
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write(salt)
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], 1)
	mac.Write(n[:])
	u := mac.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < iter; i++ {
		mac.Reset()
		mac.Write(u)
		u = mac.Sum(u[:0])
		for k := range out {
			out[k] ^= u[k]
		}
	}
	return out
}

// loadPanelSecret returns nil while the operator has not chosen a password. A file that
// cannot be read is an error: a damaged card must not open the panel by itself.
func loadPanelSecret() (*panelSecret, error) {
	b, err := os.ReadFile(setupStatePath("auth.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s panelSecret
	if json.Unmarshal(b, &s) != nil || s.Kind != "pu2pny-panel-1" || len(s.Salt) < 16 || len(s.Hash) != 32 || s.Iter < 1000 || s.Iter > 1000000 {
		return nil, nil // file of an old system, never used by this panel
	}
	return &s, nil
}

func savePanelPassword(password string) error {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	panel.hashing.Lock()
	h := panelHash(password, salt, panelIter)
	panel.hashing.Unlock()
	b, _ := json.Marshal(panelSecret{Kind: "pu2pny-panel-1", Salt: salt, Hash: h, Iter: panelIter})
	return writeSetupState("auth.json", b)
}

// The operator may also keep the factory password, or leave the panel without any. Both are
// the operator's own responsibility, and the panel says so before accepting.
const (
	panelFirst   = "first"   // nothing chosen yet
	panelOwn     = "own"     // password created by the operator
	panelFactory = "factory" // the factory one stays valid
	panelOff     = "off"     // no password
)

func panelMode() string {
	if s, err := loadPanelSecret(); s != nil || err != nil {
		return panelOwn // also when the card cannot be read: never opens by itself
	}
	switch m := readTrim(setupStatePath("panel-mode")); m {
	case panelFactory, panelOff:
		return m
	}
	return panelFirst
}

func setPanelMode(mode string) error {
	// The own password, if any, rules until its file is gone.
	if err := writeSetupState("panel-mode", []byte(mode+"\n")); err != nil {
		return err
	}
	if err := os.Remove(setupStatePath("auth.json")); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Two hotspots of the same house may exchange names (pu2pny-v2.local, pu2pny-v2-2.local).
// With a name of its own, the saved access of one does not erase the one of the other.
func panelCookieName() string {
	if id := deviceID(); len(id) >= 6 {
		return panelCookie + "_" + id[:6]
	}
	return panelCookie
}

func panelToken(r *http.Request) string {
	for _, n := range []string{panelCookieName(), panelCookie} {
		if c, err := r.Cookie(n); err == nil {
			return c.Value
		}
	}
	return ""
}

func (g *panelGate) check(s *panelSecret, password string) bool {
	if len(password) > 128 {
		return false
	}
	if s == nil {
		return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(password)), []byte(factoryPassword)) == 1
	}
	g.hashing.Lock()
	defer g.hashing.Unlock()
	return subtle.ConstantTimeCompare(panelHash(password, s.Salt, s.Iter), s.Hash) == 1
}

func (g *panelGate) blocked(client string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Until(g.tries[client].until)
}

// failed makes each address wait longer after the fifth mistake, up to 15 minutes.
func (g *panelGate) failed(client string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.tries) > 200 {
		for k, t := range g.tries {
			if time.Since(t.until) > time.Hour {
				delete(g.tries, k)
			}
		}
	}
	t := g.tries[client]
	t.fails++
	t.until = time.Now()
	if t.fails >= 5 {
		wait := 30 * time.Second << min(t.fails-5, 5)
		t.until = time.Now().Add(min(wait, 15*time.Minute))
	}
	g.tries[client] = t
}

// The saved device has a random key of its own. Neither the password nor that key are
// written: only the fingerprint of the key, tied to the current password. Changing the
// password, or recovering it by the power, ends all of them.
type panelDevices struct {
	For  string           `json:"for"`
	Keys map[string]int64 `json:"keys"` // fingerprint: until when
}

func panelSecretMark() string {
	s, err := loadPanelSecret()
	if s == nil && err == nil && panelMode() == panelFactory {
		return panelFactory
	}
	if s == nil || err != nil {
		return ""
	}
	h := sha256.Sum256(append([]byte("devices"), s.Hash...))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func (g *panelGate) loadKeptLocked() {
	mark := panelSecretMark()
	if g.kept != nil && g.keptFor == mark {
		return
	}
	g.kept, g.keptFor = map[[32]byte]time.Time{}, mark
	var d panelDevices
	b, err := os.ReadFile(setupStatePath("panel-devices.json"))
	if err != nil || json.Unmarshal(b, &d) != nil || mark == "" || d.For != mark {
		return
	}
	for k, until := range d.Keys {
		if raw, err := base64.RawURLEncoding.DecodeString(k); err == nil && len(raw) == 32 {
			g.kept[[32]byte(raw)] = time.Unix(until, 0)
		}
	}
}

func (g *panelGate) saveKeptLocked() {
	for k, until := range g.kept {
		if time.Now().After(until) {
			delete(g.kept, k)
		}
	}
	for len(g.kept) > panelKeepMax { // the oldest leaves
		var old [32]byte
		first := true
		for k, until := range g.kept {
			if first || until.Before(g.kept[old]) {
				old, first = k, false
			}
		}
		delete(g.kept, old)
	}
	d := panelDevices{For: g.keptFor, Keys: map[string]int64{}}
	for k, until := range g.kept {
		d.Keys[base64.RawURLEncoding.EncodeToString(k[:])] = until.Unix()
	}
	b, _ := json.Marshal(d)
	_ = writeSetupState("panel-devices.json", b)
}

func (g *panelGate) open(w http.ResponseWriter, client string, dropOthers, keep bool) {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	g.mu.Lock()
	delete(g.tries, client)
	if dropOthers {
		g.sessions = map[[32]byte]time.Time{}
	}
	for k, until := range g.sessions {
		if time.Now().After(until) {
			delete(g.sessions, k)
		}
	}
	life := panelSession
	if keep {
		life = panelKeep
		g.loadKeptLocked()
		g.kept[sha256.Sum256([]byte(token))] = time.Now().Add(life)
		g.saveKeptLocked()
	} else {
		g.sessions[sha256.Sum256([]byte(token))] = time.Now().Add(life)
	}
	g.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: panelCookieName(), Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(life.Seconds())})
}

func (g *panelGate) logged(r *http.Request) bool {
	token := panelToken(r)
	if token == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	key := sha256.Sum256([]byte(token))
	until, ok := g.sessions[key]
	if !ok {
		g.loadKeptLocked()
		until, ok = g.kept[key]
	}
	return ok && time.Now().Before(until)
}

func (g *panelGate) close(r *http.Request) {
	if token := panelToken(r); token != "" {
		g.mu.Lock()
		key := sha256.Sum256([]byte(token))
		delete(g.sessions, key)
		if g.loadKeptLocked(); !g.kept[key].IsZero() {
			delete(g.kept, key)
			g.saveKeptLocked()
		}
		g.mu.Unlock()
	}
}

func panelAuthState(r *http.Request) map[string]any {
	mode := panelMode()
	m := map[string]any{"logged": mode == panelOff || panel.logged(r), "first": mode == panelFirst, "mode": mode, "min": panelMinLen, "setup": !setupIsComplete()}
	if mode == panelFirst {
		m["factory"] = factoryPassword
	}
	return m
}

func panelAuthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		writeJSON(w, 200, panelAuthState(r))
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action   string `json:"action"`
		Password string `json:"password"`
		New      string `json:"new"`
		Keep     bool   `json:"keep"` // save on this device
		Mode     string `json:"mode"` // action "mode": factory or off
		Accept   bool   `json:"accept"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	if in.Action == "logout" {
		panel.close(r)
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	if in.Action != "login" && in.Action != "change" && in.Action != "mode" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ação desconhecida"})
		return
	}
	client := captiveClientKey(r)
	if wait := panel.blocked(client); wait > 0 {
		writeJSON(w, 429, map[string]any{"ok": false, "error": "Muitas tentativas. Espere " + strconv.Itoa(int(wait.Seconds())+1) + " segundos e tente de novo."})
		return
	}
	s, err := loadPanelSecret()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "Não consegui ler a senha guardada no cartão."})
		return
	}
	mode := panelMode()
	if mode != panelOff && !panel.check(s, in.Password) {
		panel.failed(client)
		writeJSON(w, 403, map[string]any{"ok": false, "error": "Senha incorreta."})
		return
	}
	if in.Action == "mode" {
		if in.Mode != panelFactory && in.Mode != panelOff {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "escolha inválida"})
			return
		}
		if !in.Accept {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Marque que você assume a responsabilidade."})
			return
		}
		if setPanelMode(in.Mode) != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "Não foi possível guardar a escolha no cartão."})
			return
		}
		netLog("senha do painel: escolha do operador: %s", map[string]string{panelFactory: "manter a senha padrão", panelOff: "sem senha"}[in.Mode])
		panel.open(w, client, true, in.Keep)
		writeJSON(w, 200, map[string]any{"ok": true, "message": map[string]string{panelFactory: "A senha padrão continua valendo.", panelOff: "Painel sem senha."}[in.Mode]})
		return
	}
	if s == nil && !(mode == panelFactory && in.Action == "login") || in.Action == "change" {
		switch {
		case utf8.RuneCountInString(in.New) < panelMinLen:
			writeJSON(w, 400, map[string]any{"ok": false, "error": "A nova senha precisa de pelo menos " + strconv.Itoa(panelMinLen) + " caracteres."})
			return
		case len(in.New) > 128:
			writeJSON(w, 400, map[string]any{"ok": false, "error": "A nova senha é longa demais."})
			return
		case strings.EqualFold(strings.TrimSpace(in.New), factoryPassword):
			writeJSON(w, 400, map[string]any{"ok": false, "error": "Escolha uma senha diferente da padrão."})
			return
		}
		if savePanelPassword(in.New) != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "Não foi possível guardar a senha no cartão."})
			return
		}
		_ = os.Remove(setupStatePath("panel-mode"))
		panel.open(w, client, true, in.Keep)
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Senha do painel salva."})
		return
	}
	panel.open(w, client, false, in.Keep)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// panelProtected tells if the request needs the password. Of the endpoints that mix
// several actions, only the ones listed here as free go without it.
func panelProtected(r *http.Request) (bool, error) {
	free := map[string]bool{}
	switch r.URL.Path {
	case "/api/config/export", "/api/config/import", "/api/expert/terminal", "/api/history/clear":
		return true, nil
	case "/api/config", "/api/expert/qrz":
		return r.Method != http.MethodGet && r.Method != http.MethodHead, nil
	case "/api/network/connect", "/api/network/wifi/profiles":
		// The first setup happens on the hotspot's own network, before any password.
		return r.Method != http.MethodGet && r.Method != http.MethodHead && setupIsComplete(), nil
	case "/api/identity/apply":
		return r.Method != http.MethodGet && r.Method != http.MethodHead && loadConfig().Callsign != "", nil
	case "/api/system":
		for _, a := range []string{"full-report", "operational-on", "operational-off", "timezone", "reboot", "poweroff"} {
			free[a] = true
		}
	case "/api/update":
		free["check"] = true
	case "/api/brandmeister": // the key asks for the password; choosing talkgroups does not
		for _, a := range []string{"add", "remove", "drop-call", "drop-dynamic"} {
			free[a] = true
		}
	default:
		return false, nil
	}
	if r.Method != http.MethodPost {
		return false, nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	if err != nil || len(body) > 8192 {
		return true, io.ErrShortBuffer
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var in struct {
		Action string `json:"action"`
	}
	_ = json.NewDecoder(bytes.NewReader(body)).Decode(&in) // same reading as the handlers
	return !free[in.Action], nil
}

func guardPassword(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		need, err := panelProtected(r)
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "pedido grande demais"})
			return
		}
		if need && !requireOrigin(w, r) {
			return
		}
		if need && panelMode() != panelOff && !panel.logged(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "Esta área pede a senha do painel.", "auth": panelAuthState(r)})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// countPowerOn runs once per start. The count returns to zero when the hotspot stays on
// and when it is turned off or restarted by the system (S50pu2pny stop), so only cutting
// the power several times in a row gets here. It reports if the password was cleared.
func countPowerOn(bootID string) bool {
	last, _, _ := strings.Cut(readTrim(setupStatePath("power-count")), " ")
	_, count, _ := strings.Cut(readTrim(setupStatePath("power-count")), " ")
	n, _ := strconv.Atoi(count)
	if bootID == "" || last == bootID {
		return false // the daemon restarted, the hotspot did not
	}
	n++
	if n >= recoverBoots {
		clearPowerCount()
		if panelMode() == panelFirst {
			return false
		}
		_ = os.Remove(setupStatePath("panel-mode"))
		if err := os.Remove(setupStatePath("auth.json")); err != nil && !os.IsNotExist(err) {
			return false
		}
		netLog("senha do painel voltou ao padrão: energia desligada %d vezes seguidas", recoverBoots-1)
		return true
	}
	_ = writeSetupState("power-count", []byte(bootID+" "+strconv.Itoa(n)+"\n"))
	return false
}

func clearPowerCount() { _ = os.Remove(setupStatePath("power-count")) }

func watchPasswordRecovery() {
	countPowerOn(readTrim("/proc/sys/kernel/random/boot_id"))
	time.Sleep(recoverWindow)
	clearPowerCount()
}
