package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Display manager for PU2PNY-V2 Universal:
// Supports Nextion (modem via MQTT OR USB/serial via ON7LDS NextionDriver PTY),
// OLED (I2C SSD1306/SH1106 via ArduiPi_OLED), HD44780, LCDproc, and TFTSurenoo.
// Enforces strict single-owner port arbitration: never lets two processes share a serial port.

type DisplayConfig struct {
	Type           string `json:"type"`            // none, nextion, oled, hd44780, lcdproc, tft
	Connection     string `json:"connection"`      // modem, usb, i2c, network
	Port           string `json:"port"`            // /dev/ttyUSB0, modem, i2c-1, localhost
	Speed          int    `json:"speed"`           // 9600 or 115200
	Layout         int    `json:"layout"`          // 0=G4KLX, 2=ON7LDS, 3=ON7LDS DIY
	UseNextionDrv  bool   `json:"use_nextion_drv"` // true for ON7LDS NextionDriver PTY on USB/serial
	Brightness     int    `json:"brightness"`      // 0-100
	IdleBrightness int    `json:"idle_brightness"` // 0-100
	Rotate         bool   `json:"rotate"`
	Invert         bool   `json:"invert"`
	OLEDType       int    `json:"oled_type"` // 3=SSD1306 128x64 I2C, 6=SH1106 128x64 I2C
	Scroll         bool   `json:"scroll"`
	LogoSaver      bool   `json:"logo_saver"`
}

func displayConfigPath() string { return setupStatePath("display.json") }

func defaultDisplayConfig() DisplayConfig {
	return DisplayConfig{
		Type:           "none",
		Connection:     "modem",
		Port:           "modem",
		Speed:          9600,
		Layout:         2,
		Brightness:     60,
		IdleBrightness: 20,
		OLEDType:       3,
		Scroll:         true,
		LogoSaver:      true,
	}
}

func loadDisplayConfig() DisplayConfig {
	d := defaultDisplayConfig()
	if b, err := os.ReadFile(displayConfigPath()); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	if d.Speed == 0 {
		d.Speed = 9600
	}
	if d.Brightness <= 0 || d.Brightness > 100 {
		d.Brightness = 60
	}
	if d.OLEDType == 0 {
		d.OLEDType = 3
	}
	return d
}

func saveDisplayConfig(d DisplayConfig) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := writeSetupState("display.json", b); err != nil {
		return err
	}
	return writeDisplayConfigs(d)
}

func detectDisplays() map[string]any {
	oledDetected := false
	oledAddr := ""
	if _, err := os.Stat("/dev/i2c-1"); err == nil {
		out := runOut("i2cdetect -y 1 2>/dev/null")
		if strings.Contains(out, " 3c ") || strings.Contains(out, " 3c\n") {
			oledDetected, oledAddr = true, "0x3C"
		} else if strings.Contains(out, " 3d ") || strings.Contains(out, " 3d\n") {
			oledDetected, oledAddr = true, "0x3D"
		}
	}
	usbPorts := []string{}
	for _, pat := range []string{"/dev/ttyUSB*", "/dev/ttyACM*"} {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			usbPorts = append(usbPorts, m)
		}
	}
	return map[string]any{
		"oled": map[string]any{
			"detected": oledDetected,
			"bus":      "/dev/i2c-1",
			"address":  oledAddr,
		},
		"nextion": map[string]any{
			"usb_ports":       usbPorts,
			"modem_supported": true,
		},
		"supported": []string{"none", "nextion", "oled", "hd44780", "lcdproc", "tft"},
	}
}

func displayRuntimeMap(d DisplayConfig) map[string]any {
	state := "Inativo"
	if procAlive("MMDVM-Display") {
		state = "Ativo"
	}
	return map[string]any{
		"type":            d.Type,
		"connection":      d.Connection,
		"port":            d.Port,
		"layout":          d.Layout,
		"brightness":      d.Brightness,
		"idle_brightness": d.IdleBrightness,
		"rotate":          d.Rotate,
		"state":           state,
		"nextion_driver":  procAlive("NextionDriver-pu2pny"),
	}
}

// writeDisplayConfigs renders MMDVM-Display.ini (and NextionDriver.ini when ON7LDS USB/serial
// is selected), guaranteeing that two programs NEVER open the same physical serial port.
func writeDisplayConfigs(d DisplayConfig) error {
	if err := os.MkdirAll(mmdvmDir, 0o755); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.display"))
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.nextiondriver"))

	t := strings.ToLower(strings.TrimSpace(d.Type))
	if t == "" || t == "none" || t == "dummy" {
		return nil
	}

	// Single-owner serial guard: if Nextion uses physical modem port, MUST go through
	// MMDVM-Host MQTT (Port=modem), NEVER open /dev/ttyAMA0 directly from NextionDriver!
	modemPort := detectModemPortPath()
	nxPort := strings.TrimSpace(d.Port)
	useNxDrv := false
	dispNextionPort := nxPort

	if t == "nextion" {
		if d.Connection == "modem" || nxPort == "" || nxPort == "modem" || nxPort == modemPort || nxPort == "/dev/serial0" || nxPort == "/dev/ttyAMA0" {
			// Connected via MMDVM_HS modem UART -> route cleanly through MMDVM-Host MQTT
			dispNextionPort = "modem"
			useNxDrv = false
		} else if d.UseNextionDrv && (d.Layout == 2 || d.Layout == 3) {
			// Separate USB-TTL Nextion with ON7LDS NextionDriver:
			// NextionDriver exclusively owns physical USB port and exposes PTY to MMDVM-Display.
			useNxDrv = true
			dispNextionPort = "/run/2pny-nextiondriver/ttyNextionDriver"
		}
	}

	dispType := "Dummy"
	switch t {
	case "nextion":
		dispType = "Nextion"
	case "oled":
		dispType = "OLED"
	case "hd44780":
		dispType = "HD44780"
	case "lcdproc":
		dispType = "LCDproc"
	case "tft", "tftsurenoo":
		dispType = "TFTSurenoo"
	default:
		return nil
	}

	ini := fmt.Sprintf(`[General]
Display=%s
TemperatureInF=0
Daemon=0

[Log]
MQTTLevel=1
DisplayLevel=1

[MQTT]
Host=127.0.0.1
Port=1883
Keepalive=60
Auth=0
Name=display
HostMQTTName=host
InfoMQTTName=info
HostConfName=MMDVM-Host

[Nextion]
Port=%s
Speed=%d
Brightness=%d
IdleBrightness=%d
DisplayClock=1
UTC=0
ScreenLayout=%d

[OLED]
Type=%d
Brightness=%d
Invert=%d
Scroll=%d
Rotate=%d
Cast=0
LogoScreensaver=%d

[HD44780]
Rows=2
Columns=16
I2CAddress=0x20
DisplayClock=1
UTC=0

[LCDproc]
Address=localhost
Port=13666
DimOnIdle=0
DisplayClock=1
UTC=0

[TFT Surenoo]
Port=%s
Brightness=%d
ScreenLayout=0
`,
		dispType,
		nonEmpty(dispNextionPort, "modem"), d.Speed, d.Brightness, d.IdleBrightness, d.Layout,
		d.OLEDType, d.Brightness, boolInt(d.Invert), boolInt(d.Scroll), boolInt(d.Rotate), boolInt(d.LogoSaver),
		nonEmpty(nxPort, "modem"), d.Brightness,
	)

	if err := os.WriteFile(filepath.Join(mmdvmDir, "MMDVM-Display.ini"), []byte(ini), 0o644); err != nil {
		return err
	}
	touchFlag("enable.display")

	if useNxDrv {
		nxIni := fmt.Sprintf(`[NextionDriver]
Port=%s
LogLevel=1
DataFilesPath=/usr/local/share/pu2pny/hosts/
GroupsFile=groups.txt
DMRidFile=DMRIds.dat
RemoveDim=0
SleepWhenInactive=0
ShowProgressBar=1
CheckFrequency=0
`, nxPort)
		if err := os.WriteFile(filepath.Join(mmdvmDir, "NextionDriver.ini"), []byte(nxIni), 0o644); err != nil {
			return err
		}
		touchFlag("enable.nextiondriver")
	}
	return nil
}

func displayDetectionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !requireOrigin(w, r) {
		return
	}
	d := loadDisplayConfig()
	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"detected":  detectDisplays(),
		"config":    d,
		"runtime":   displayRuntimeMap(d),
		"supported": []string{"none", "nextion", "oled", "hd44780", "lcdproc", "tft"},
	})
}

func displayOverrideHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		d := loadDisplayConfig()
		writeJSON(w, 200, map[string]any{"ok": true, "config": d, "runtime": displayRuntimeMap(d)})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in DisplayConfig
	in = loadDisplayConfig()
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "configuração de display inválida"})
		return
	}
	if err := saveDisplayConfig(in); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "falha ao salvar configuração de display"})
		return
	}
	go restartRadio()
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"config":  in,
		"runtime": displayRuntimeMap(in),
		"message": "Configuração de display salva e aplicada sem disputa de porta serial.",
	})
}
