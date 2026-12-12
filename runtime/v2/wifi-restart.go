package main

import (
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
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
		if err := saveBootWiFiProfile(cleanSSID, password, false); err != nil {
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

// Write a direct wpa_supplicant config under /var/lib/2pny/wifi-direct.conf
// so boot connects directly via wpa_supplicant + udhcpc without NetworkManager races.
func saveBootWiFiProfile(ssid, password string, hidden bool) error {
	if ssid == "" || len(ssid) > 32 || strings.ContainsAny(ssid, "\r\n\x00") {
		return fmt.Errorf("Informe um nome de rede Wi-Fi válido, de até 32 bytes.")
	}
	psk := ""
	if password != "" {
		var err error
		psk, err = wifiPSK(ssid, password)
		if err != nil {
			return err
		}
	}

	country := "BR"
	if raw, err := os.ReadFile("/var/lib/2pny/wifi-country"); err == nil {
		c := strings.TrimSpace(strings.ToUpper(string(raw)))
		if len(c) == 2 {
			country = c
		}
	}

	var b strings.Builder
	b.WriteString("ctrl_interface=/run/wpa_supplicant\n")
	b.WriteString("update_config=0\n")
	b.WriteString("country=" + country + "\n\n")
	b.WriteString("network={\n")
	b.WriteString("\tssid=" + hex.EncodeToString([]byte(ssid)) + "\n")
	if hidden {
		b.WriteString("\tscan_ssid=1\n")
	} else {
		b.WriteString("\tscan_ssid=0\n")
	}
	if password == "" {
		b.WriteString("\tkey_mgmt=NONE\n")
	} else {
		b.WriteString("\tkey_mgmt=WPA-PSK\n")
		b.WriteString("\tpsk=" + psk + "\n")
	}
	b.WriteString("}\n")

	if err := writeAtomicFile("/var/lib/2pny", "wifi-direct.conf", []byte(b.String()), 0600); err != nil {
		return fmt.Errorf("O hotspot não conseguiu gravar a configuração Wi-Fi no cartão.")
	}
	if err := writeAtomicFile("/var/lib/2pny", "wifi-direct.ssid", []byte(ssid+"\n"), 0644); err != nil {
		return fmt.Errorf("O hotspot não conseguiu gravar o nome da rede Wi-Fi no cartão.")
	}
	_ = os.Remove("/etc/NetworkManager/system-connections/PU2PNY-WIFI.nmconnection")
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
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ready := !captive513Request(r) && setupHasInternet(cachedConnectivitySnapshot())
	writeJSON(w, http.StatusOK, map[string]bool{"ready": ready})
}

func setupHasInternet(c ConnectivityStatus) bool {
	return c.Internet && c.DefaultInterface != ""
}
