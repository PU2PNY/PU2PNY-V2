package main

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// Panel protection that the user never notices (the password is in panel_auth.go):
//   - addresses outside the local network are refused;
//   - an Internet page cannot reach the panel through a visitor's browser: besides the
//     origin check of each action, API calls need a local name or an IP address (this
//     stops a public name that is pointed at the hotspot's address).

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

func isLocalHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".home", ".localdomain", ".internal", ".home.arpa", ".ts.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func securePanel(next http.Handler) http.Handler {
	inner := recordPanel(guardPassword(next))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 10.43.0.x is the hotspot's own setup network, where phones open the wizard
		// under the name of the site they were testing.
		setupNet := strings.HasPrefix(r.RemoteAddr, "10.43.0.")
		if !isLocalClient(r.RemoteAddr) || (strings.HasPrefix(r.URL.Path, "/api/") && !setupNet && !isLocalHost(r.Host)) {
			http.Error(w, "Acesso permitido somente pela rede local do hotspot.", http.StatusForbidden)
			return
		}
		lastPanelUse.Store(time.Now().Unix())
		if setupNet {
			lastAPUse.Store(time.Now().Unix())
		}
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		inner.ServeHTTP(w, r)
	})
}
