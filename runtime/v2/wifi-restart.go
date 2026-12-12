package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
		if err := saveBootWiFiProfile(ssid, password, bssid == ""); err != nil {
			writeNetworkConnectState("error", err.Error(), ssid)
			return
		}
		writeNetworkConnectState("restarting", "Rede Wi-Fi salva. Reiniciando o hotspot…", ssid)
		time.Sleep(2 * time.Second)
		if err := exec.Command("systemctl", "--no-block", "reboot").Run(); err != nil {
			writeNetworkConnectState("error", "Rede salva, mas o hotspot não conseguiu reiniciar. Reinicie pelo menu Sistema.", ssid)
		}
	}()
}

// Generate the persistent keyfile without asking the running NetworkManager
// to configure the radio while hostapd still owns it.
func saveBootWiFiProfile(ssid, password string, hidden bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	args := []string{"--offline", "connection", "add", "type", "wifi",
		"con-name", "PU2PNY-WIFI", "ifname", "*", "ssid", ssid,
		"connection.autoconnect", "yes", "connection.autoconnect-priority", "200",
		"ipv4.method", "auto", "ipv6.method", "auto"}
	if hidden {
		args = append(args, "802-11-wireless.hidden", "yes")
	}
	if password != "" {
		args = append(args, "802-11-wireless-security.key-mgmt", "wpa-psk",
			"802-11-wireless-security.psk", password)
	}
	profile, err := exec.CommandContext(ctx, "/usr/bin/nmcli", args...).Output()
	if err != nil || len(profile) == 0 {
		return fmt.Errorf("Não foi possível preparar o perfil Wi-Fi. Verifique o tipo de segurança e os dados da rede.")
	}
	if err := writeBootWiFiProfile("/etc/NetworkManager/system-connections", profile); err != nil {
		return fmt.Errorf("O hotspot não conseguiu gravar o perfil Wi-Fi no cartão. O AP será mantido.")
	}
	return nil
}

func writeBootWiFiProfile(dir string, profile []byte) error {
	file, err := os.CreateTemp(dir, ".pu2pny-wifi-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	defer file.Close()

	if _, err := file.Write(profile); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, "PU2PNY-WIFI.nmconnection"))
}

// The browser polls this after the reboot. A responding recovery AP is not
// evidence that the hotspot has joined the selected Wi-Fi.
func setupReadyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ready := !captive513Request(r) && setupHasInternet(cachedConnectivitySnapshot())
	writeJSON(w, http.StatusOK, map[string]bool{"ready": ready})
}

func setupHasInternet(c ConnectivityStatus) bool {
	return c.Internet && c.DefaultInterface != "" && (c.WiFi || c.Ethernet)
}
