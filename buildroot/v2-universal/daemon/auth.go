package main

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Panel protection.
//   - Looking at Ao Vivo and Histórico is free on the local network.
//   - Everything else (settings, terminal, backup, report) needs the panel password.
//   - Addresses outside the local network are refused unless the owner allows them.
//   - Forgot the password: a file called resetar-senha.txt on the SD card's boot
//     partition clears it at the next start, so only who holds the card can do it.

const (
	authCookie   = "pu2pny_session"
	authTTL      = 30 * 24 * time.Hour
	authIter     = 60000
	authMinLen   = 8
	authFreeTry  = 5
	authMaxDelay = 15 * time.Minute
)

type authStore struct {
	Salt        string `json:"salt"`
	Hash        string `json:"hash"`
	Iter        int    `json:"iter"`
	Secret      string `json:"secret"` // signs the sessions; a new password makes a new one
	AllowRemote bool   `json:"allow_remote,omitempty"`
}

type loginFails struct {
	n     int
	until time.Time
}

var (
	authMu    sync.Mutex
	authCache *authStore
	authRead  bool
	failMu    sync.Mutex
	failBy    = map[string]*loginFails{}
)

func authPath() string { return setupStatePath("auth.json") }

func loadAuth() *authStore {
	authMu.Lock()
	defer authMu.Unlock()
	if !authRead {
		authRead = true
		authCache = nil
		var a authStore
		if b, err := os.ReadFile(authPath()); err == nil && json.Unmarshal(b, &a) == nil && a.Hash != "" {
			authCache = &a
		}
	}
	if authCache == nil {
		return nil
	}
	cp := *authCache
	return &cp
}

func saveAuth(a authStore) error {
	b, _ := json.Marshal(a)
	if err := writeSetupState("auth.json", b); err != nil {
		return err
	}
	forgetAuthCache()
	return nil
}

func forgetAuthCache() {
	authMu.Lock()
	authCache, authRead = nil, false
	authMu.Unlock()
}

func randB64(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashPassword(pw, salt string, iter int) string {
	k, err := pbkdf2.Key(sha256.New, pw, []byte(salt), iter, 32)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(k)
}

func newAuth(pw string, old *authStore) authStore {
	a := authStore{Salt: randB64(16), Iter: authIter, Secret: randB64(32)}
	a.Hash = hashPassword(pw, a.Salt, a.Iter)
	if old != nil {
		a.AllowRemote = old.AllowRemote
	}
	return a
}

func checkPassword(a *authStore, pw string) bool {
	h := hashPassword(pw, a.Salt, a.Iter)
	return h != "" && subtle.ConstantTimeCompare([]byte(h), []byte(a.Hash)) == 1
}

func signSession(a *authStore, exp string) string {
	m := hmac.New(sha256.New, []byte(a.Secret))
	m.Write([]byte("session:" + exp))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func setSession(w http.ResponseWriter, a *authStore) {
	exp := strconv.FormatInt(time.Now().Add(authTTL).Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: authCookie, Value: exp + "." + signSession(a, exp), Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(authTTL.Seconds())})
}

func hasSession(r *http.Request, a *authStore) bool {
	c, err := r.Cookie(authCookie)
	if a == nil || err != nil {
		return false
	}
	exp, sig, ok := strings.Cut(c.Value, ".")
	if !ok || subtle.ConstantTimeCompare([]byte(sig), []byte(signSession(a, exp))) != 1 {
		return false
	}
	n, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && time.Now().Unix() < n
}

// isLocalClient accepts private addresses and any address in the hotspot's own networks.
func isLocalClient(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	host, _, _ = strings.Cut(host, "%")
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xC0 == 64 {
		return true // 100.64/10: private overlay networks such as Tailscale
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
			return true
		}
	}
	return false
}

// Read-only endpoints that Ao Vivo, Histórico, the update notice and the first-boot
// wizard need. None of them returns passwords.
var publicGET = map[string]bool{
	"/api/auth/status": true, "/api/dashboard": true, "/api/status": true, "/api/language": true,
	"/api/live": true, "/api/live/events": true, "/api/history/summary": true,
	"/api/operator/lookup": true, "/api/qrz-photo": true, "/api/qrz-photo.php": true,
	"/api/connectivity": true, "/api/network/connect/status": true, "/api/setup/complete": true,
	"/api/protocol/profiles": true, "/api/protocol/status": true, "/api/update": true,
}

// Only until the first setup is finished and while no password exists.
var wizardAPI = map[string]bool{
	"/api/language": true, "/api/setup/complete": true, "/api/wifi/scan": true, "/api/network/connect": true,
	"/api/hardware": true, "/api/hardware/status": true, "/api/hardware/scan": true,
}

func securePanel(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := loadAuth()
		local := isLocalClient(r.RemoteAddr)
		if !local && (a == nil || !a.AllowRemote) {
			http.Error(w, "Acesso permitido somente pela rede local do hotspot.", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")

		p := r.URL.Path
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		switch {
		case !strings.HasPrefix(p, "/api/"),
			p == "/api/auth/login", p == "/api/auth/setup",
			read && (publicGET[p] || strings.HasPrefix(p, "/api/operator/photo/")),
			hasSession(r, a),
			a == nil && !setupIsComplete() && wizardAPI[p]:
			next.ServeHTTP(w, r)
			return
		}
		need, msg := "login", "Entre com a senha do painel para continuar."
		if a == nil {
			need, msg = "create", "Crie a senha do painel para continuar."
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "auth": need, "error": msg})
	})
}

func clientHost(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

func loginWait(who string) time.Duration {
	failMu.Lock()
	defer failMu.Unlock()
	if f := failBy[who]; f != nil {
		return time.Until(f.until)
	}
	return 0
}

// noteLogin makes each wrong password after the fifth cost twice as much waiting.
func noteLogin(who string, ok bool) {
	failMu.Lock()
	defer failMu.Unlock()
	if ok {
		delete(failBy, who)
		return
	}
	if len(failBy) > 200 {
		failBy = map[string]*loginFails{}
	}
	f := failBy[who]
	if f == nil {
		f = &loginFails{}
		failBy[who] = f
	}
	f.n++
	if f.n >= authFreeTry {
		d := 30 * time.Second << min(f.n-authFreeTry, 10)
		f.until = time.Now().Add(min(d, authMaxDelay))
	}
}

func authHandler(w http.ResponseWriter, r *http.Request) {
	a := loadAuth()
	action := strings.TrimPrefix(r.URL.Path, "/api/auth/")
	if action == "status" {
		out := map[string]any{"ok": true, "configured": a != nil, "logged_in": hasSession(r, a), "setup_complete": setupIsComplete(), "min_length": authMinLen}
		if a != nil && hasSession(r, a) {
			out["allow_remote"] = a.AllowRemote
		}
		writeJSON(w, 200, out)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Password string `json:"password"`
		Current  string `json:"current"`
		Allow    bool   `json:"allow"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	fail := func(code int, msg string) { writeJSON(w, code, map[string]any{"ok": false, "error": msg}) }
	weak := func() bool {
		if len([]rune(in.Password)) < authMinLen || len(in.Password) > 200 {
			fail(400, fmt.Sprintf("A senha precisa ter pelo menos %d caracteres.", authMinLen))
			return true
		}
		if c := loadConfig().Callsign; c != "" && strings.EqualFold(in.Password, c) || strings.Trim(in.Password, in.Password[:1]) == "" ||
			strings.HasPrefix("1234567890", in.Password) {
			fail(400, "Essa senha é fácil de adivinhar. Escolha outra.")
			return true
		}
		return false
	}
	who := clientHost(r)
	verify := func(pw string) bool {
		if d := loginWait(who); d > 0 {
			fail(429, fmt.Sprintf("Muitas tentativas. Aguarde %d segundos.", int(d.Seconds())+1))
			return false
		}
		ok := a != nil && checkPassword(a, pw)
		noteLogin(who, ok)
		if !ok {
			fail(403, "Senha incorreta.")
		}
		return ok
	}

	switch action {
	case "setup":
		if a != nil {
			fail(409, "O painel já tem senha. Entre com ela.")
			return
		}
		if !isLocalClient(r.RemoteAddr) || weak() {
			return
		}
		n := newAuth(in.Password, nil)
		if saveAuth(n) != nil {
			fail(500, "Não foi possível salvar a senha.")
			return
		}
		setSession(w, &n)
	case "login":
		if !verify(in.Password) {
			return
		}
		setSession(w, a)
	case "change":
		if weak() || !verify(in.Current) {
			return
		}
		n := newAuth(in.Password, a)
		if saveAuth(n) != nil {
			fail(500, "Não foi possível salvar a senha.")
			return
		}
		setSession(w, &n)
	case "remote":
		if a == nil {
			fail(409, "Crie a senha primeiro.")
			return
		}
		a.AllowRemote = in.Allow
		if saveAuth(*a) != nil {
			fail(500, "Não foi possível salvar.")
			return
		}
	case "logout":
		http.SetCookie(w, &http.Cookie{Name: authCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	default:
		http.NotFound(w, r)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// passwordResetFromSD looks for resetar-senha.txt on the boot partition, once per start.
func passwordResetFromSD() {
	if loadAuth() == nil {
		return
	}
	_, _ = run(5*time.Second, "sh", "-c", "modprobe vfat; modprobe nls_cp437; modprobe nls_iso8859-1; modprobe nls_ascii")
	dir, err := os.MkdirTemp("", "boot")
	if err != nil {
		return
	}
	defer os.Remove(dir)
	if _, err := run(10*time.Second, "mount", "-t", "vfat", "-o", "ro", "/dev/mmcblk0p1", dir); err != nil {
		fmt.Println("auth: boot partition not readable, password reset by SD card unavailable:", err)
		return
	}
	defer func() { _, _ = run(10*time.Second, "umount", dir) }()
	name := ""
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if n := strings.ToLower(e.Name()); strings.HasPrefix(n, "resetar-senha") {
			name = e.Name()
		}
	}
	if name == "" {
		return
	}
	_ = os.Remove(authPath())
	forgetAuthCache()
	if _, err := run(10*time.Second, "mount", "-o", "remount,rw", dir); err == nil {
		_ = os.Remove(filepath.Join(dir, name))
		_, _ = run(5*time.Second, "sync")
	}
	fmt.Println("auth: password cleared by resetar-senha file on the SD card")
}
