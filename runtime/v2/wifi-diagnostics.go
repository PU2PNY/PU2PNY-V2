package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const wifiTraceLimit = 24 * 1024

var wifiTraceMu sync.Mutex

func recordWiFiEvent(event string) {
	wifiTraceMu.Lock()
	defer wifiTraceMu.Unlock()

	name := filepath.Join(dataDir, "wifi-diagnostic.log")
	if info, err := os.Stat(name); err == nil && info.Size() >= wifiTraceLimit {
		if err := os.Rename(name, name+".previous"); err != nil {
			return
		}
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), event)
	_ = f.Sync()
}

func wifiDiagnosticsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !sameOrigin(r) {
		http.Error(w, "request rejected", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintln(w, "PU2PNY-V2 - Diagnóstico de conexão")
	for _, file := range []struct{ title, path string }{
		{"Eventos do assistente e do servidor", filepath.Join(dataDir, "wifi-diagnostic.log")},
		{"Eventos deste boot", "/run/2pny/wifi-boot-events"},
	} {
		fmt.Fprintf(w, "\n%s\n", file.title)
		if payload, err := os.ReadFile(file.path); err == nil {
			_, _ = w.Write(payload)
		} else {
			fmt.Fprintln(w, "Sem eventos disponíveis.")
		}
	}
}
