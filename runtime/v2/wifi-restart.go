package main

import (
	"context"
	"net/http"
	"os/exec"
	"sync"
	"time"
)

var wifiRestartMu sync.Mutex

func saveWiFiAndRestart(w http.ResponseWriter, r *http.Request, ssid, password, bssid string) {
	if !sameOrigin(r) {
		http.Error(w, "request rejected", http.StatusForbidden)
		return
	}
	if !wifiRestartMu.TryLock() {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "Já existe uma troca de Wi-Fi em andamento."})
		return
	}

	writeNetworkConnectState("saving", "Salvando a rede Wi-Fi no hotspot…", ssid)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "state": "saving", "ssid": ssid, "will_reboot": true})
	go func() {
		defer wifiRestartMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()

		if err := exec.CommandContext(ctx, "/usr/local/sbin/2pny-network-switch", "stage", ssid, password, bssid).Run(); err != nil {
			writeNetworkConnectState("error", "Não foi possível salvar a rede Wi-Fi. Confira a senha e tente novamente.", ssid)
			return
		}
		writeNetworkConnectState("restarting", "Rede Wi-Fi salva. Reiniciando o hotspot…", ssid)
		time.Sleep(2 * time.Second)
		if err := exec.Command("systemctl", "--no-block", "reboot").Run(); err != nil {
			writeNetworkConnectState("error", "Rede salva, mas o hotspot não conseguiu reiniciar. Reinicie pelo menu Sistema.", ssid)
		}
	}()
}
