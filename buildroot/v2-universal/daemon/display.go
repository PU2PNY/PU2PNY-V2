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
// OLED (I2C SSD1306/SH1106 via ArduiPi_OLED), LED (status LEDs), HD44780, LCDproc, and TFTSurenoo.
// Enforces strict single-owner port arbitration: never lets two processes share a serial port.
// 100% aligned with panel/display.html payload and response fields.

type DisplayConfig struct {
	Type           string `json:"type"`                      // none, nextion, oled, led, hd44780, lcdproc, tft
	ScreenType     string `json:"screen_type,omitempty"`     // alias used by panel/display.html (oled, led, nextion)
	Enabled        bool   `json:"enabled"`                   // Nextion via MMDVM enabled checkbox
	Renderer       string `json:"renderer,omitempty"`        // pu2pny-modern-v2 or mmdvmhost-native
	ModelProfile   string `json:"model_profile,omitempty"`   // e.g. auto, nextion-24-320x240
	Resolution     string `json:"resolution,omitempty"`      // e.g. 320x240
	NextionFace    string `json:"nextion_face,omitempty"`    // front, back, dual
	Connection     string `json:"connection"`                // modem, usb, i2c, network
	Port           string `json:"port"`                      // /dev/ttyUSB0, modem, i2c-1, localhost
	Speed          int    `json:"speed"`                     // 9600 or 115200
	Layout         int    `json:"layout"`                    // 0=G4KLX, 2=ON7LDS, 3=ON7LDS DIY
	UseNextionDrv  bool   `json:"use_nextion_drv"`           // true for ON7LDS NextionDriver PTY on USB/serial
	Brightness     int    `json:"brightness"`                // 0-100
	IdleBrightness int    `json:"idle_brightness"`           // 0-100
	Rotation       int    `json:"rotation"`                  // 0, 90, 180, 270
	Rotate         bool   `json:"rotate"`                    // true when Rotation == 180 or 270
	Invert         bool   `json:"invert"`
	MMDVMInfo      bool   `json:"mmdvm_info"`
	OLEDType       int    `json:"oled_type"` // 3=SSD1306 128x64 I2C, 6=SH1106 128x64 I2C
	Scroll         bool   `json:"scroll"`
	LogoSaver      bool   `json:"logo_saver"`
}

func displayConfigPath() string { return setupStatePath("display.json") }

func defaultDisplayConfig() DisplayConfig {
	return DisplayConfig{
		Type:           "none",
		ScreenType:     "oled",
		Renderer:       "mmdvmhost-native",
		NextionFace:    "front",
		Connection:     "modem",
		Port:           "modem",
		Speed:          9600,
		Layout:         2,
		Brightness:     80,
		IdleBrightness: 20,
		Rotation:       0,
		MMDVMInfo:      true,
		OLEDType:       3,
		Scroll:         true,
		LogoSaver:      true,
	}
}

func normalizeDisplayConfig(d *DisplayConfig) {
	if strings.TrimSpace(d.ScreenType) != "" && (strings.TrimSpace(d.Type) == "" || strings.EqualFold(d.Type, "none")) {
		d.Type = strings.ToLower(strings.TrimSpace(d.ScreenType))
	}
	if strings.TrimSpace(d.Type) != "" {
		d.Type = strings.ToLower(strings.TrimSpace(d.Type))
		if d.ScreenType == "" && (d.Type == "oled" || d.Type == "led" || d.Type == "nextion") {
			d.ScreenType = d.Type
		}
	}
	if d.Rotation == 180 || d.Rotation == 270 {
		d.Rotate = true
	} else if d.Rotate && d.Rotation == 0 {
		d.Rotation = 180
	}
	if d.Speed == 0 {
		d.Speed = 9600
	}
	if d.Brightness < 0 || d.Brightness > 100 {
		d.Brightness = 80
	}
	if d.OLEDType == 0 {
		d.OLEDType = 3
	}
	if d.Type == "nextion" && d.Enabled && d.Connection == "" {
		d.Connection = "modem"
	}
}

func loadDisplayConfig() DisplayConfig {
	d := defaultDisplayConfig()
	if b, err := os.ReadFile(displayConfigPath()); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	normalizeDisplayConfig(&d)
	return d
}

func saveDisplayConfig(d DisplayConfig) error {
	normalizeDisplayConfig(&d)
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
	if _, err := os.Stat("/dev/i2c-1"); err != nil {
		// Load Raspberry Pi hardware I2C controller + i2c-dev on demand (also covers live OTA without reboot)
		_ = runOut("modprobe i2c-bcm2835 2>/dev/null || modprobe i2c-bcm2708 2>/dev/null || true; modprobe i2c-dev 2>/dev/null || true")
	}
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

	displaysList := []map[string]any{
		{
			"class":      "oled",
			"model":      "SSD1306/SH1106 I2C",
			"resolution": "128x64",
			"transport":  "/dev/i2c-1 " + oledAddr,
			"detected":   oledDetected,
		},
		{
			"class":      "nextion",
			"model":      "Nextion (Modem/USB)",
			"resolution": "auto",
			"transport":  nonEmpty(strings.Join(usbPorts, ","), "modem"),
			"detected":   len(usbPorts) > 0,
		},
		{
			"class":      "led",
			"model":      "MMDVM_HS / Raspberry Pi Status LEDs",
			"resolution": "status",
			"transport":  "hardware",
			"detected":   true,
		},
	}

	return map[string]any{
		"displays": displaysList,
		"oled": map[string]any{
			"detected": oledDetected,
			"bus":      "/dev/i2c-1",
			"address":  oledAddr,
		},
		"nextion": map[string]any{
			"usb_ports":       usbPorts,
			"modem_supported": true,
		},
		"supported": []string{"none", "nextion", "oled", "led", "hd44780", "lcdproc", "tft"},
	}
}

func displayRuntimeMap(d DisplayConfig) map[string]any {
	active := procAlive("MMDVM-Display") || (d.Type == "led")
	state := "waiting"
	if active {
		state = "configured"
	} else if d.Type != "" && d.Type != "none" {
		state = "configured"
	}
	driver := "MMDVM-Display"
	if d.Type == "led" {
		driver = "MMDVM_HS LED"
	} else if procAlive("NextionDriver-pu2pny") {
		driver = "NextionDriver ON7LDS + MMDVM-Display"
	}
	return map[string]any{
		"active":             active,
		"physical_confirmed": active && d.Type != "none",
		"type":               d.Type,
		"screen_type":        d.ScreenType,
		"connection":         d.Connection,
		"port":               d.Port,
		"layout":             d.Layout,
		"resolution":         d.Resolution,
		"integration":        d.Connection,
		"driver":             driver,
		"writer":             driver,
		"brightness":         d.Brightness,
		"idle_brightness":    d.IdleBrightness,
		"rotation":           d.Rotation,
		"rotate":             d.Rotate,
		"state":              state,
		"nextion_driver":     procAlive("NextionDriver-pu2pny"),
	}
}

// writeDisplayConfigs renders MMDVM-Display.ini (and NextionDriver.ini when ON7LDS USB/serial
// is selected), guaranteeing that two programs NEVER open the same physical serial port.
func writeDisplayConfigs(d DisplayConfig) error {
	normalizeDisplayConfig(&d)
	if err := os.MkdirAll(mmdvmDir, 0o755); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.display"))
	_ = os.Remove(filepath.Join(mmdvmDir, "enable.nextiondriver"))

	t := strings.ToLower(strings.TrimSpace(d.Type))
	if t == "" || t == "none" || t == "dummy" || t == "led" {
		// LED mode relies on MMDVM_HS hardware LEDs (no external display process needed)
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
			dispNextionPort = "modem"
			useNxDrv = false
		} else if d.UseNextionDrv && (d.Layout == 2 || d.Layout == 3) {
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
	det := detectDisplays()
	det["ok"] = true
	det["config"] = d
	det["runtime"] = displayRuntimeMap(d)
	det["state"] = displayRuntimeMap(d)["state"]
	writeJSON(w, 200, det)
}

func displayOverrideHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		d := loadDisplayConfig()
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"type":          d.Type,
			"screen_type":   d.ScreenType,
			"enabled":       d.Enabled,
			"renderer":      d.Renderer,
			"model_profile": d.ModelProfile,
			"resolution":    d.Resolution,
			"nextion_face":  d.NextionFace,
			"layout":        d.Layout,
			"rotation":      d.Rotation,
			"brightness":    d.Brightness,
			"mmdvm_info":    d.MMDVMInfo,
			"config":        d,
			"runtime":       displayRuntimeMap(d),
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	in := loadDisplayConfig()
	// Decode incoming JSON and explicitly map screen_type -> type so panel/display.html applies OLED/LED/Nextion directly
	var raw map[string]any
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&raw) != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "configuração de display inválida"})
		return
	}
	b, _ := json.Marshal(raw)
	_ = json.Unmarshal(b, &in)
	if st, ok := raw["screen_type"].(string); ok && strings.TrimSpace(st) != "" {
		in.ScreenType = strings.ToLower(strings.TrimSpace(st))
		in.Type = in.ScreenType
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
