package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Lean Stage-3 config: persisted radio identity + protocol, and MMDVM-Host.ini
// generation for the MMDVM_HS modem on /dev/serial0 @115200. No systemd here;
// the daemon (re)starts MMDVMHost via the pu2pny-radio helper.

const (
	configPath = "/var/lib/pu2pny/config.json"
	mmdvmIni   = "/etc/mmdvmhost/MMDVM-Host.ini"
	modemPort  = "/dev/serial0"
	modemBaud  = 115200
)

type Config struct {
	Callsign      string `json:"callsign"`
	DMRID         string `json:"dmr_id"`
	Protocol      string `json:"protocol"`
	ServerName    string `json:"server_name"`
	ServerAddress string `json:"server_address"`
	ServerPort    int    `json:"server_port"`
	NetworkKind   string `json:"network_kind"`
	Module        string `json:"module"`
	ColorCode     int    `json:"color_code"`
	DMRSlot       string `json:"dmr_slot"`
	RXHz          int64  `json:"rx_hz"`
	TXHz          int64  `json:"tx_hz"`
	UseMode       string `json:"use_mode"`
}

var cfgMu sync.Mutex

var (
	callsignRx = regexp.MustCompile(`^[A-Z0-9/\-]{3,16}$`)
	dmrRx      = regexp.MustCompile(`^[0-9]{4,9}$`)
)

func loadConfig() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	var c Config
	if b, err := os.ReadFile(configPath); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.DMRSlot == "" {
		c.DMRSlot = "2"
	}
	if c.UseMode == "" {
		c.UseMode = "hotspot"
	}
	return c
}

func saveConfig(c Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := os.WriteFile(configPath, b, 0o644); err != nil {
		return err
	}
	return writeMMDVMIni(c)
}

func configAsMap() map[string]any {
	c := loadConfig()
	return map[string]any{
		"callsign": c.Callsign, "dmr_id": c.DMRID, "protocol": c.Protocol,
		"server_name": c.ServerName, "server_address": c.ServerAddress, "server_port": c.ServerPort,
		"network_kind": c.NetworkKind, "module": c.Module, "color_code": c.ColorCode,
		"dmr_slot": c.DMRSlot, "rx_hz": c.RXHz, "tx_hz": c.TXHz, "use_mode": c.UseMode,
	}
}

func on(proto, want string) string {
	if strings.EqualFold(proto, want) {
		return "1"
	}
	return "0"
}

// writeMMDVMIni renders a working MMDVM-Host.ini for the MMDVM_HS modem. Network
// sections point at localhost gateway ports (the gateways arrive in a later stage);
// MMDVMHost itself opens the modem and shows as active regardless.
func writeMMDVMIni(c Config) error {
	if err := os.MkdirAll(filepath.Dir(mmdvmIni), 0o755); err != nil {
		return err
	}
	cs := c.Callsign
	if cs == "" {
		cs = "N0CALL"
	}
	id := c.DMRID
	if id == "" {
		id = "0000000"
	}
	duplex := "0"
	if strings.EqualFold(c.UseMode, "repeater") {
		duplex = "1"
	}
	ini := fmt.Sprintf(`[General]
Callsign=%s
Id=%s
Timeout=180
Duplex=%d
RFModeHang=10
NetModeHang=3
Display=None
Daemon=0

[Info]
RXFrequency=%d
TXFrequency=%d
Power=1
Latitude=0.0
Longitude=0.0
Height=0
Location=PU2PNY-V2
Description=PU2PNY-V2 lean
URL=https://xlx026.net

[Log]
DisplayLevel=0
FileLevel=1
FilePath=/var/log
FileRoot=MMDVM

[CW Id]
Enable=0

[Modem]
Port=%s
Protocol=uart
Speed=%d
TXInvert=1
RXInvert=0
PTTInvert=0
TXDelay=100
RXOffset=0
TXOffset=0
RXLevel=50
TXLevel=50
RFLevel=100
TXDCOffset=0
RXDCOffset=0
Trace=0
Debug=0

[D-Star]
Enable=%s

[DMR]
Enable=%s
ColorCode=%d
SelfOnly=0
EmbeddedLCOnly=0
DumpTAData=0

[System Fusion]
Enable=%s

[P25]
Enable=0

[NXDN]
Enable=0

[D-Star Network]
Enable=%s
GatewayAddress=127.0.0.1
GatewayPort=20010
LocalPort=20011

[DMR Network]
Enable=%s
Address=127.0.0.1
Port=62031
Jitter=360
Local=62032

[System Fusion Network]
Enable=%s
LocalAddress=127.0.0.1
LocalPort=3200
GatewayAddress=127.0.0.1
GatewayPort=4200

[MQTT]
Enable=1
Host=127.0.0.1
Port=1883
`,
		cs, id, duplexInt(duplex), c.RXHz, c.TXHz, modemPort, modemBaud,
		on(c.Protocol, "DSTAR"), on(c.Protocol, "DMR"), cc(c.ColorCode), on(c.Protocol, "YSF"),
		on(c.Protocol, "DSTAR"), on(c.Protocol, "DMR"), on(c.Protocol, "YSF"))
	return os.WriteFile(mmdvmIni, []byte(ini), 0o644)
}

func duplexInt(s string) int {
	if s == "1" {
		return 1
	}
	return 0
}
func cc(v int) int {
	if v < 0 || v > 15 {
		return 1
	}
	return v
}

// ---- handlers --------------------------------------------------------------

func configHandlerV3(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, configAsMap()) }

func identityHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", 405)
		return
	}
	var in struct {
		Callsign string `json:"callsign"`
		DMRID    string `json:"dmr_id"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	in.Callsign = strings.ToUpper(strings.TrimSpace(in.Callsign))
	in.DMRID = strings.TrimSpace(in.DMRID)
	if !callsignRx.MatchString(in.Callsign) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "indicativo inválido"})
		return
	}
	if !dmrRx.MatchString(in.DMRID) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "DMR ID inválido (6 a 9 dígitos)"})
		return
	}
	c := loadConfig()
	c.Callsign, c.DMRID = in.Callsign, in.DMRID
	if err := saveConfig(c); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar"})
		return
	}
	go restartRadio()
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Identidade salva e MMDVMHost reiniciando."})
}

func protocolProfilesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		c := loadConfig()
		profiles := map[string]any{}
		if c.Protocol != "" && c.RXHz > 0 {
			profiles[c.Protocol] = map[string]any{
				"rx_hz": c.RXHz, "tx_hz": c.TXHz, "use_mode": c.UseMode,
				"server_name": c.ServerName, "server_address": c.ServerAddress,
				"server_port": c.ServerPort, "network_kind": c.NetworkKind,
				"module": c.Module, "color_code": c.ColorCode, "dmr_slot": c.DMRSlot,
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles, "active": c.Protocol})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	var in struct {
		Action   string `json:"action"`
		Protocol string `json:"protocol"`
	}
	if json.Unmarshal(body, &in) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "save":
		r.Body = io.NopCloser(bytes.NewReader(body))
		protocolApplyHandler(w, r)
	case "activate":
		proto := strings.ToUpper(strings.TrimSpace(in.Protocol))
		c := loadConfig()
		if proto == "" || proto != c.Protocol || c.RXHz <= 0 {
			writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "perfil ainda não configurado"})
			return
		}
		if err := writeMMDVMIni(c); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "falha ao aplicar perfil"})
			return
		}
		go restartRadio()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "active": proto, "message": "Perfil aplicado. MMDVMHost reiniciando; gateway de rede ainda pendente nesta etapa."})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "ação de perfil inválida"})
	}
}

func protocolApplyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", 405)
		return
	}
	var in struct {
		Protocol      string `json:"protocol"`
		ServerName    string `json:"server_name"`
		ServerAddress string `json:"server_address"`
		ServerPort    int    `json:"server_port"`
		NetworkKind   string `json:"network_kind"`
		Module        string `json:"module"`
		ColorCode     int    `json:"color_code"`
		DMRSlot       string `json:"dmr_slot"`
		RXHz          int64  `json:"rx_hz"`
		TXHz          int64  `json:"tx_hz"`
		UseMode       string `json:"use_mode"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "pedido inválido"})
		return
	}
	proto := strings.ToUpper(strings.TrimSpace(in.Protocol))
	valid := map[string]bool{"DMR": true, "DSTAR": true, "YSF": true}
	if !valid[proto] {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "protocolo não suportado nesta fase (DMR/YSF/DSTAR)"})
		return
	}
	c := loadConfig()
	if c.Callsign == "" || c.DMRID == "" {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "salve o indicativo e o DMR ID antes de configurar o protocolo"})
		return
	}
	if in.RXHz < 1000000 || in.RXHz > 1300000000 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "frequência RX inválida; informe em Hz"})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.UseMode))
	if mode == "" {
		mode = "hotspot"
	}
	if mode != "hotspot" && mode != "repeater" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "modo deve ser hotspot ou repeater"})
		return
	}
	if mode == "hotspot" {
		in.TXHz = in.RXHz
	} else if in.TXHz < 1000000 || in.TXHz > 1300000000 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "frequência TX inválida; informe em Hz"})
		return
	}
	in.ServerAddress = strings.TrimSpace(in.ServerAddress)
	if in.ServerAddress == "" || in.ServerPort < 1 || in.ServerPort > 65535 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "informe endereço e porta válidos do servidor/refletor"})
		return
	}
	in.ServerName = strings.TrimSpace(in.ServerName)
	if in.ServerName == "" {
		in.ServerName = in.ServerAddress
	}
	in.NetworkKind = strings.TrimSpace(in.NetworkKind)
	if in.NetworkKind == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "selecione o tipo de rede"})
		return
	}
	in.Module = strings.ToUpper(strings.TrimSpace(in.Module))
	if in.Module != "" && (len(in.Module) != 1 || in.Module[0] < 'A' || in.Module[0] > 'Z') {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "módulo deve ser uma letra de A a Z"})
		return
	}
	if proto == "DMR" {
		if in.ColorCode < 0 || in.ColorCode > 15 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Color Code deve ser de 0 a 15"})
			return
		}
		if in.ColorCode == 0 {
			in.ColorCode = 1
		}
		if in.DMRSlot == "" {
			in.DMRSlot = "2"
		}
		if in.DMRSlot != "1" && in.DMRSlot != "2" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "slot DMR deve ser 1 ou 2"})
			return
		}
	}
	in.UseMode = mode
	c.Protocol = proto
	c.ServerName = in.ServerName
	c.ServerAddress = in.ServerAddress
	c.ServerPort = in.ServerPort
	c.NetworkKind = in.NetworkKind
	c.Module = in.Module
	c.ColorCode = in.ColorCode
	if in.DMRSlot != "" {
		c.DMRSlot = in.DMRSlot
	}
	c.RXHz = in.RXHz
	c.TXHz = in.TXHz
	c.UseMode = in.UseMode
	if err := saveConfig(c); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar"})
		return
	}
	go restartRadio()
	writeJSON(w, 200, map[string]any{"ok": true, "changed": true,
		"message": "Perfil salvo. MMDVMHost reiniciando. Os gateways (link ao refletor) chegam no próximo estágio."})
}
