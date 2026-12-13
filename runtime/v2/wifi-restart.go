package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

	cleanSSID := strings.TrimSpace(ssid)
	writeNetworkConnectState("saving", "Salvando a rede Wi-Fi no hotspot…", cleanSSID)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "state": "saving", "ssid": cleanSSID, "will_reboot": true})
	go func() {
		defer wifiRestartMu.Unlock()
		if err := saveBootWiFiProfile(cleanSSID, password, bssid == ""); err != nil {
			writeNetworkConnectState("error", err.Error(), cleanSSID)
			return
		}
		writeNetworkConnectState("restarting", "Rede Wi-Fi salva. Reiniciando o hotspot…", cleanSSID)
		_ = exec.Command("sync").Run()
		time.Sleep(1500 * time.Millisecond)
		if err := exec.Command("systemctl", "--no-block", "reboot").Run(); err != nil {
			writeNetworkConnectState("error", "Rede salva, mas o hotspot não conseguiu reiniciar. Reinicie pelo menu Sistema.", cleanSSID)
		}
	}()
}

func wifiPSK(ssid, password string) (string, error) {
	if len(password) == 64 {
		if _, err := hex.DecodeString(password); err == nil {
			return strings.ToLower(password), nil
		}
	}
	if len(password) < 8 || len(password) > 63 {
		return "", fmt.Errorf("Use uma senha WPA/WPA2 de 8 a 63 caracteres ou uma chave de 64 dígitos hexadecimais.")
	}
	key, err := pbkdf2.Key(sha1.New, password, []byte(ssid), 4096, 32)
	if err != nil {
		return "", fmt.Errorf("Não foi possível preparar a chave Wi-Fi.")
	}
	return hex.EncodeToString(key), nil
}

// Save a persistent NetworkManager profile while hostapd still owns the radio.
// On reboot, NetworkManager uses the same supplicant executable as PU2PNY-OS 5.10.
func saveBootWiFiProfile(ssid, password string, hidden bool) error {
	if ssid == "" || len(ssid) > 32 || strings.ContainsAny(ssid, "\r\n\x00") {
		return fmt.Errorf("Informe um nome de rede Wi-Fi válido, de até 32 bytes.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	args := []string{"--offline", "connection", "add", "type", "wifi",
		"con-name", "PU2PNY-WIFI", "ifname", "*", "ssid", ssid,
		"connection.autoconnect", "yes", "connection.autoconnect-priority", "200",
		"ipv4.method", "auto", "ipv4.dhcp-timeout", "30", "ipv6.method", "auto",
		"802-11-wireless.powersave", "2"}
	if hidden {
		args = append(args, "802-11-wireless.hidden", "yes")
	}
	if password != "" {
		psk, err := wifiPSK(ssid, password)
		if err != nil {
			return err
		}
		args = append(args, "802-11-wireless-security.key-mgmt", "wpa-psk",
			"802-11-wireless-security.psk", psk)
	}
	profile, err := exec.CommandContext(ctx, "/usr/bin/nmcli", args...).Output()
	if err != nil || len(profile) == 0 {
		return fmt.Errorf("O NetworkManager não conseguiu gerar o perfil de Wi-Fi.")
	}
	if err := writeBootWiFiProfile("/etc/NetworkManager/system-connections", profile); err != nil {
		return fmt.Errorf("O hotspot não conseguiu gravar o perfil de Wi-Fi no cartão.")
	}
	if err := os.Remove(filepath.Join(dataDir, "wifi-direct.conf")); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("O hotspot não conseguiu desativar o perfil Wi-Fi direto anterior.")
	}
	return nil
}

func writeAtomicFile(dir, filename string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".pu2pny-tmp-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)

	if err := file.Chmod(perm); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	target := filepath.Join(dir, filename)
	if err := os.Rename(name, target); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func writeBootWiFiProfile(dir string, profile []byte) error {
	return writeAtomicFile(dir, "PU2PNY-WIFI.nmconnection", profile, 0600)
}

func findIWBinary() string {
	for _, p := range []string{"/usr/sbin/iw", "/sbin/iw", "/usr/bin/iw", "/bin/iw"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "iw"
}

func directWiFiLink(wifis []string) (string, string, int, string, float64) {
	savedSSID := ""
	if b, err := os.ReadFile("/var/lib/2pny/wifi-direct.ssid"); err == nil {
		savedSSID = strings.TrimSpace(string(b))
	}
	iwBin := findIWBinary()
	for _, iface := range wifis {
		out, err := exec.Command(iwBin, "dev", iface, "link").Output()
		if err != nil {
			continue
		}
		text := string(out)
		if strings.Contains(text, "Not connected.") {
			continue
		}
		ssid := ""
		rssi := 0.0
		for _, line := range strings.Split(text, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "SSID:") {
				ssid = strings.TrimSpace(strings.TrimPrefix(t, "SSID:"))
			} else if strings.HasPrefix(t, "signal:") {
				fields := strings.Fields(t)
				if len(fields) >= 2 {
					if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
						rssi = v
					}
				}
			}
		}
		if ssid == "" {
			ssid = savedSSID
		}
		if ssid == "" {
			continue
		}
		sig := 75
		if rssi < 0 {
			sig = 2 * (int(rssi) + 100)
			if sig < 0 {
				sig = 0
			}
			if sig > 100 {
				sig = 100
			}
		}
		qual := "Fraco"
		switch {
		case sig >= 70:
			qual = "Bom"
		case sig >= 45:
			qual = "Medio"
		}
		return iface, ssid, sig, qual, rssi
	}
	return "", "", 0, "", 0.0
}

// The browser polls this after the reboot. A responding recovery AP is not
// evidence that the hotspot has joined the selected Wi-Fi.
func setupReadyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	wanted := r.URL.Query().Get("ssid")
	if wanted == "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else {
		origin := r.Header.Get("Origin")
		w.Header().Set("Vary", "Origin")
		if origin == "http://"+setup513IP || origin == "http://pu2pny-v2.local" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		} else if !sameOrigin(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ready := false
	if !captive513Request(r) {
		if wanted != "" {
			ready = setupWiFiHasIPv4(r.Context(), wanted)
		} else {
			ready = setupHasInternet(cachedConnectivitySnapshot())
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ready": ready})
}

func setupWiFiHasIPv4(ctx context.Context, wanted string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for _, name := range wifiInterfaces() {
		link, err := exec.CommandContext(ctx, findIWBinary(), "dev", name, "link").Output()
		if err != nil || !wifiLinkMatchesSSID(string(link), wanted) {
			continue
		}
		iface, err := net.InterfaceByName(name)
		if err != nil {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			if ip, ok := addr.(*net.IPNet); ok && ip.IP.To4() != nil &&
				ip.IP.IsGlobalUnicast() && ip.IP.String() != setup513IP {
				return true
			}
		}
	}
	return false
}

func wifiLinkMatchesSSID(link, wanted string) bool {
	if !strings.HasPrefix(link, "Connected to ") {
		return false
	}
	for _, line := range strings.Split(link, "\n") {
		if ssid, ok := strings.CutPrefix(strings.TrimLeft(line, " \t"), "SSID: "); ok {
			return ssid == wanted
		}
	}
	return false
}

func setupHasInternet(c ConnectivityStatus) bool {
	return c.Internet && c.DefaultInterface != ""
}
